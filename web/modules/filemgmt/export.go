package filemgmt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"nas-panel/common"
)

// sudoExecFn 默认指向 common.SudoExec;对照 diskmgmt/seams.go 的同名 seam
// 与同一注入惯例——生产路径不变,测试替换包级变量并 t.Cleanup 还原。
// MoveToRecycle 的权限回退(见下方 mkdirRecycleDir、renameIntoRecycle)
// 需要特权 mkdir/chmod/chown/mv,sudoers 白名单已放行 "/bin/mkdir -p
// /data/*"、"/bin/chmod * /data/*"、"/bin/chmod -R * /data/*"、
// "/bin/chown -R *"、"/bin/mv /data/* /data/*" 等条目(scripts/setup.sh),
// 覆盖本函数会用到的 /data/<pool>/.recycle/... 路径形状,不需要新增白名单。
var sudoExecFn = common.SudoExec

// ResolvePoolPath 导出既有 resolvePoolPath（池根解析+穿越/符号链接
// fail-closed），签名不变，供任务引擎等跨模块调用方直接复用，不走 HTTP
// 自环。薄导出层，逻辑全部在 resolvePoolPath 里。
func ResolvePoolPath(rel string) (string, error) {
	return resolvePoolPath(rel)
}

// RelPoolPath 把池内绝对路径换算为池根相对路径（ResolvePoolPath 的逆
// 运算），供扫描器（如 tasks 模块的 photo_dedupe）把 filepath.WalkDir
// 拿到的绝对路径转回 Step.Args["src"] 要求的池内相对形式。absPath 必须
// 已经在池根内，否则返回 ErrNotInPool。
func RelPoolPath(absPath string) (string, error) {
	root := normalizedRoot()
	clean := filepath.Clean(absPath)
	if clean != root && !strings.HasPrefix(clean, root+string(filepath.Separator)) {
		return "", ErrNotInPool
	}
	rel, err := filepath.Rel(root, clean)
	if err != nil {
		return "", err
	}
	if rel == "." {
		return "", nil
	}
	return filepath.ToSlash(rel), nil
}

// SetPoolRootOverrideForTest 覆盖池根（仅供测试）。filemgmt 自己的测试
// 直接写包级变量 poolRootOverride（path_test.go 既有模式）；本函数是
// 导出入口，供 tasks 等跨包测试（F1 Task 4 的 photo_dedupe 扫描器需要
// 一个真实池根 fixture 供 ResolvePoolPath/MoveToRecycle 联调）在不进本
// 包内部也能注入同一套覆盖机制。生产代码不得调用。
func SetPoolRootOverrideForTest(root string) {
	poolRootOverride = root
}

// 哨兵错误（F1 Task 3）：MoveToRecycle 的调用方用 errors.Is 判定并映射
// HTTP 码/文案，而不是解析错误文本——handleDelete 重构后的调用点示范。
var (
	// ErrNotInPool 等同 resolvePoolPath 的失败语义（路径越界/穿越/符号链接
	// 逃逸）；MoveToRecycle 自身不重复做这层校验（调用方应先过
	// ResolvePoolPath，这里命中通常是池根本身）。
	ErrNotInPool = errors.New("不在池根内")
	// ErrIsRecycleContent 对应 handleDelete 的 ".recycle 内容拒绝"守卫
	// （字面路径 + EvalSymlinks 双判定）。
	ErrIsRecycleContent = errors.New("回收站内容请在回收站页管理")
	// ErrIsShareRoot 对应"不能删除共享文件夹本身"守卫。
	ErrIsShareRoot = errors.New("不能删除共享文件夹本身,请在存储页操作")
	// ErrNotFound 对应源不存在（os.IsNotExist 判）。
	ErrNotFound = errors.New("源不存在")
	// ErrBadActor 对应 actor 用户名含 "/" 或 ".." 的非法校验。
	ErrBadActor = errors.New("删除者用户名非法")
)

// MoveToRecycle 把池内文件/目录移入回收站（.recycle keeptree 既有布局），
// 返回回收站内绝对路径。
//
// 内含 handleDelete 的全部守卫（Task 3 机械抽取，顺序逐字保留）：
// 池根不可删、.recycle 内容拒绝（字面路径+EvalSymlinks 双判定）、
// 共享文件夹根拒绝、源不存在 404 语义（os.IsNotExist 判）、
// actor 用户名白名单校验、resolveRecycleTarget+recycleConflictFree 防覆盖。
//
// actor 为空时用 common.GetNASUser()（对齐 recycleAdminUser 的 HTTP
// 层兜底，内核调用方没有 *http.Request 可取 JWT 身份）。
//
// 错误语义：返回值用 errors.Is 判定 ErrNotInPool/ErrIsRecycleContent/
// ErrIsShareRoot/ErrNotFound/ErrBadActor 之一；其余（文件系统 I/O 错误等）
// 原样包装返回，不归入哨兵集合。
func MoveToRecycle(srcAbs, actor string) (string, error) {
	if srcAbs == normalizedRoot() {
		return "", fmt.Errorf("不能删除池根: %w", ErrNotInPool)
	}
	// 防套娃(对照 handleDelete Task 10 review Important#1)：基于解析后
	// 路径判定，先字面段再 EvalSymlinks 双判定，堵池内符号链接指向
	// .recycle 的绕过。
	if litRel, relErr := filepath.Rel(normalizedRoot(), srcAbs); relErr == nil && pathHasRecycleSegment(litRel) {
		return "", ErrIsRecycleContent
	}
	if realSrc, evalErr := filepath.EvalSymlinks(srcAbs); evalErr == nil {
		realRel, relErr := filepath.Rel(normalizedRoot(), realSrc)
		if relErr == nil && pathHasRecycleSegment(realRel) {
			return "", ErrIsRecycleContent
		}
	}
	// (源不存在时 EvalSymlinks 报错跳过真实路径判定，由下方 Lstat 统一 404)
	meta, found := ownerShareOfVia(srcAbs)
	if found && srcAbs == filepath.Clean(meta.Path) {
		return "", ErrIsShareRoot
	}
	if _, err := os.Lstat(srcAbs); err != nil {
		return "", ErrNotFound
	}

	if actor == "" {
		actor = common.GetNASUser()
	}
	// actor 用户名纵深校验(对照 handleDelete Task 10 review Minor#3)。
	if strings.Contains(actor, "/") || strings.Contains(actor, "..") {
		return "", ErrBadActor
	}

	recycleTarget, err := resolveRecycleTarget(srcAbs, actor)
	if err != nil {
		return "", err
	}
	recycleTarget = recycleConflictFree(recycleTarget)

	if err := mkdirRecycleDir(filepath.Dir(recycleTarget), actor); err != nil {
		return "", err
	}
	if err := renameIntoRecycle(srcAbs, recycleTarget); err != nil {
		return "", err
	}

	return recycleTarget, nil
}

// renameIntoRecycle 把 srcAbs 移到 recycleTarget。
//
// 先走零特权 os.Rename——绝大多数场景(共享目录属主已对齐删除者,如
// EnsurePoolStructure 建出的 public 2775)直接成功。
//
// 仅当失败原因是权限被拒(os.IsPermission)才回退 sudoExecFn("mv", ...):
// os.Rename 在同一文件系统内是纯粹的目录项操作,需要对 srcAbs 所在目录
// 有写权限才能摘除旧目录项——这与 mkdirRecycleDir 要解决的是同一类问题
// (池根/共享目录为 root:root 0755 等未完成属主对齐的配置),且往往同时
// 发生:上面的 mkdirRecycleDir 刚把 .recycle/<admin> 建出来,若那一步
// 本身就是靠 sudo 回退才成功的,说明 recycleTarget 的上级目录(共享目录
// 或池根)对当前非特权进程本来就不可写,随后这次 os.Rename 本质是在同一
// 不可写目录里"删旧名、建新名",大概率撞上同一枚 EACCES——因此这里同样
// 需要权限回退,而不能假定 mkdirRecycleDir 成功后 Rename 必然顺利。
// sudoers 白名单已放行 "/bin/mv /data/* /data/*"(scripts/setup.sh),
// srcAbs/recycleTarget 均已被 resolvePoolPath/resolveRecycleTarget 锚定
// 在池根内,不需要新增白名单。
func renameIntoRecycle(srcAbs, recycleTarget string) error {
	err := os.Rename(srcAbs, recycleTarget)
	if err == nil || !os.IsPermission(err) {
		return err
	}
	if out, serr := sudoExecFn("mv", srcAbs, recycleTarget); serr != nil {
		return fmt.Errorf("移入回收站失败: %s: %w", out, serr)
	}
	return nil
}

// mkdirRecycleDir 创建回收站目标目录(resolveRecycleTarget 算出的
// <share 或池根>/.recycle/<admin>/... 路径)。
//
// 先走零特权 os.MkdirAll——面板进程(fm)对自己属主的共享/池根通常直接成功。
// 仅当失败原因是权限被拒(os.IsPermission,涵盖池根为 mkfs 留下的
// root:root 0755 这一真实场景,对照 diskmgmt.EnsurePoolStructure 对
// public 目录的同一处理)才回退 sudoExecFn("mkdir"/"chmod"/"chown"),
// 范围严格限定在 dir 这一个本次要创建的目录本身,不递归处理、不触碰
// 其父目录(.recycle、池根)的属主权限。其余错误(磁盘满、路径非法等)
// 原样返回,不触发特权回退。
//
// chmod 0700 + chown actor 对齐此前 os.MkdirAll(dir, 0700) 的权限语义,
// 并把属主落到删除操作者本人,使后续同一用户的删除/恢复无需再次 sudo。
func mkdirRecycleDir(dir, actor string) error {
	err := os.MkdirAll(dir, 0700)
	if err == nil || !os.IsPermission(err) {
		return err
	}
	if out, serr := sudoExecFn("mkdir", "-p", dir); serr != nil {
		return fmt.Errorf("创建回收站目录失败: %s: %w", out, serr)
	}
	if out, serr := sudoExecFn("chmod", "700", dir); serr != nil {
		return fmt.Errorf("设置回收站目录权限失败: %s: %w", out, serr)
	}
	if out, serr := sudoExecFn("chown", actor+":"+actor, dir); serr != nil {
		return fmt.Errorf("设置回收站目录属主失败: %s: %w", out, serr)
	}
	return nil
}
