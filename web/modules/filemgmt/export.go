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

// recycleActorRoot 在 dir 中定位 ".../.recycle/<actor>" 这一段,返回该段
// 的绝对路径(即 <share 或池根>/.recycle/<actor>)。dir 本身恰为该路径时
// 原样返回;找不到 "/.recycle/" 这一字面段时(调用方传入异常路径,理论上
// 不会发生,防御性兜底)原样返回 dir,使上层循环退化为只处理 dir 自身。
func recycleActorRoot(dir string) string {
	marker := string(filepath.Separator) + recycleDirName + string(filepath.Separator)
	idx := strings.Index(dir, marker)
	if idx < 0 {
		return dir
	}
	rest := dir[idx+len(marker):]
	actor := rest
	if sepIdx := strings.IndexRune(rest, filepath.Separator); sepIdx >= 0 {
		actor = rest[:sepIdx]
	}
	return dir[:idx] + marker + actor
}

// mkdirRecycleDir 创建回收站目标目录(resolveRecycleTarget 算出的
// <share 或池根>/.recycle/<admin>/... 路径,嵌套删除时 dir 可能比
// .recycle/<admin> 更深)。
//
// 先走零特权 os.MkdirAll——面板进程(fm)对自己属主的共享/池根通常直接成功。
// 仅当失败原因是权限被拒(os.IsPermission,涵盖池根为 mkfs 留下的
// root:root 0755 这一真实场景,对照 diskmgmt.EnsurePoolStructure 对
// public 目录的同一处理)才回退 sudoExecFn("mkdir"),随后对从 dir 向上
// 直到并包含 recycleActorRoot(dir)(即 .recycle/<admin> 本身)的每一级
// 目录依次 chmod 700 + chown actor——而不是只处理叶子目录 dir。
//
// 原因(真机验收复现,见任务报告):sudo mkdir -p 建出的中间目录(如嵌套
// 删除 public/acc/deep.txt 时的 .recycle/fm/public)全部继承 root:root
// 0755,只字面对齐叶子目录会漏掉这些祖先层。之后回收站"合并式恢复"把
// deep.txt 移回原位虽能成功(叶子目录 acc 归 actor,文件可被摘除),但
// mergeTreeRestore 末尾清理空源目录 .recycle/fm/public/acc 时,actor 对
// 其 root:root 属主的父目录(.recycle/fm/public)无写权限,os.Remove 必然
// EACCES——于是恢复流程报"子项成功但清理源目录失败",并永久遗留空目录。
// 把 .recycle/<admin> 到 dir 的整条祖先链一并归 actor,使该用户今后对
// 自己的回收站子树(mkdir、删除、合并恢复清理空目录)全程可写,不需要
// 反复 sudo。安全边界:循环在 recycleActorRoot(dir) 处停止,不会越过
// 它继续上探到 .recycle 根、共享目录或池根本身——这些目录仍保持原属主,
// 不同 actor 的回收站子树互不影响。
//
// 不递归处理回收站内已存在的文件/子目录——被回收的文件/目录本身的
// 属主不变,这里只负责把"承载它们的目录骨架"归到 actor 名下。
func mkdirRecycleDir(dir, actor string) error {
	err := os.MkdirAll(dir, 0700)
	if err == nil || !os.IsPermission(err) {
		return err
	}
	if out, serr := sudoExecFn("mkdir", "-p", dir); serr != nil {
		return fmt.Errorf("创建回收站目录失败: %s: %w", out, serr)
	}
	base := recycleActorRoot(dir)
	for cur := dir; ; cur = filepath.Dir(cur) {
		if out, serr := sudoExecFn("chmod", "700", cur); serr != nil {
			return fmt.Errorf("设置回收站目录权限失败: %s: %w", out, serr)
		}
		if out, serr := sudoExecFn("chown", actor+":"+actor, cur); serr != nil {
			return fmt.Errorf("设置回收站目录属主失败: %s: %w", out, serr)
		}
		if cur == base {
			break
		}
	}
	return nil
}
