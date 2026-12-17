package filemgmt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"nas-panel/modules/diskmgmt"
)

// ---------------------------------------------------------------------------
// mkdirRecycleDir / MoveToRecycle 权限回退(修复:池根 root:root 0755 时
// os.MkdirAll 直接 permission denied,无法建 .recycle/<admin>/...)
// ---------------------------------------------------------------------------

// recordingSudoExec 记录每次调用的完整参数,供断言精确命令形状;results 按
// 调用顺序出队,为空则默认成功("", nil)。
func recordingSudoExec(t *testing.T, results ...error) (*[][]string, func(name string, args ...string) (string, error)) {
	t.Helper()
	calls := &[][]string{}
	idx := 0
	fn := func(name string, args ...string) (string, error) {
		*calls = append(*calls, append([]string{name}, args...))
		var err error
		if idx < len(results) {
			err = results[idx]
		}
		idx++
		if err != nil {
			return "boom", err
		}
		return "", nil
	}
	return calls, fn
}

func withSudoExecFn(t *testing.T, fn func(name string, args ...string) (string, error)) {
	t.Helper()
	old := sudoExecFn
	sudoExecFn = fn
	t.Cleanup(func() { sudoExecFn = old })
}

// makeUnwritableParent 建一个 0500(r-x,无写位)的父目录,在其下指定一个尚不
// 存在的子目录路径,使 os.MkdirAll 在该子路径上必然撞 permission denied。
// root 会无视权限位直接成功,调用方须自行用 os.Geteuid()==0 跳过(与
// mutate_test.go TestHandleCopy 既有模式一致)。
func makeUnwritableParent(t *testing.T) (dir string, cleanup func()) {
	t.Helper()
	base := t.TempDir()
	locked := filepath.Join(base, "locked")
	if err := os.MkdirAll(locked, 0500); err != nil {
		t.Fatalf("建受限父目录失败: %v", err)
	}
	cleanup = func() { os.Chmod(locked, 0700) } // 确保 t.TempDir() 自身清理时能删
	return filepath.Join(locked, "admin", "sub"), cleanup
}

func TestMkdirRecycleDirPermissionDeniedFallsBackToSudo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视权限位,os.MkdirAll 不会失败,回退路径无法触达")
	}
	dir, cleanup := makeUnwritableParent(t)
	defer cleanup()

	calls, fn := recordingSudoExec(t)
	withSudoExecFn(t, fn)

	if err := mkdirRecycleDir(dir, "alice"); err != nil {
		t.Fatalf("mkdirRecycleDir 应在回退 sudo 后成功, err=%v", err)
	}

	want := [][]string{
		{"mkdir", "-p", dir},
		{"chmod", "700", dir},
		{"chown", "alice:alice", dir},
	}
	if len(*calls) != len(want) {
		t.Fatalf("sudo 调用次数 = %d, want %d, got %v", len(*calls), len(want), *calls)
	}
	for i, w := range want {
		if fmt.Sprint((*calls)[i]) != fmt.Sprint(w) {
			t.Fatalf("第 %d 次 sudo 调用 = %v, want %v", i, (*calls)[i], w)
		}
	}
}

func TestMkdirRecycleDirSuccessDoesNotCallSudo(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "admin", "sub")

	calls, fn := recordingSudoExec(t)
	withSudoExecFn(t, fn)

	if err := mkdirRecycleDir(dir, "alice"); err != nil {
		t.Fatalf("mkdirRecycleDir 在无权限问题时应直接成功, err=%v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("os.MkdirAll 成功时不应触发任何 sudo 调用, got %v", *calls)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("目录应已创建: stat err=%v", err)
	}
}

// TestMkdirRecycleDirNonPermissionErrorDoesNotFallBack 验证非权限错误(此处用
// 一个已存在的同名*文件*占位,触发 ENOTDIR/EEXIST 类错误而非 EACCES)原样
// 返回,不触发 sudo 回退——回退只应对权限被拒这一种失败原因生效。
func TestMkdirRecycleDirNonPermissionErrorDoesNotFallBack(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0644); err != nil {
		t.Fatalf("建占位文件失败: %v", err)
	}
	dir := filepath.Join(blocker, "sub") // blocker 是文件,其下不能建目录

	calls, fn := recordingSudoExec(t)
	withSudoExecFn(t, fn)

	err := mkdirRecycleDir(dir, "alice")
	if err == nil {
		t.Fatalf("mkdirRecycleDir 应因 blocker 非目录而失败")
	}
	if os.IsPermission(err) == false && len(*calls) != 0 {
		t.Fatalf("非权限错误不应触发任何 sudo 调用, got %v", *calls)
	}
	if len(*calls) != 0 {
		t.Fatalf("非权限错误(ENOTDIR)不应触发 sudo 回退, got %v calls", *calls)
	}
}

func TestMkdirRecycleDirSudoMkdirFailurePropagates(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视权限位,os.MkdirAll 不会失败,回退路径无法触达")
	}
	dir, cleanup := makeUnwritableParent(t)
	defer cleanup()

	wantErr := errors.New("sudo: a password is required")
	calls, fn := recordingSudoExec(t, wantErr)
	withSudoExecFn(t, fn)

	err := mkdirRecycleDir(dir, "alice")
	if err == nil {
		t.Fatalf("sudo mkdir 失败时 mkdirRecycleDir 应返回错误")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("错误应包装原始 sudo 错误, got %v", err)
	}
	if len(*calls) != 1 {
		t.Fatalf("mkdir 失败后不应再尝试 chmod/chown, got %v", *calls)
	}
}

func TestMkdirRecycleDirSudoChmodFailurePropagates(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视权限位,os.MkdirAll 不会失败,回退路径无法触达")
	}
	dir, cleanup := makeUnwritableParent(t)
	defer cleanup()

	wantErr := errors.New("chmod: operation not permitted")
	calls, fn := recordingSudoExec(t, nil, wantErr)
	withSudoExecFn(t, fn)

	err := mkdirRecycleDir(dir, "alice")
	if err == nil {
		t.Fatalf("sudo chmod 失败时 mkdirRecycleDir 应返回错误")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("错误应包装原始 sudo 错误, got %v", err)
	}
	if len(*calls) != 2 {
		t.Fatalf("chmod 失败后不应再尝试 chown, got %v", *calls)
	}
}

// ---------------------------------------------------------------------------
// renameIntoRecycle 权限回退(同一类问题:os.Rename 在同一文件系统内也是
// 目录项操作,源目录不可写时与 os.MkdirAll 撞同一枚 EACCES)
// ---------------------------------------------------------------------------

func TestRenameIntoRecycleSuccessDoesNotCallSudo(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "a.txt")
	if err := os.WriteFile(src, []byte("x"), 0644); err != nil {
		t.Fatalf("建源文件失败: %v", err)
	}
	dst := filepath.Join(root, "b.txt")

	calls, fn := recordingSudoExec(t)
	withSudoExecFn(t, fn)

	if err := renameIntoRecycle(src, dst); err != nil {
		t.Fatalf("renameIntoRecycle 在无权限问题时应直接成功, err=%v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("os.Rename 成功时不应触发任何 sudo 调用, got %v", *calls)
	}
	if _, err := os.Lstat(dst); err != nil {
		t.Fatalf("目标应已存在: %v", err)
	}
}

func TestRenameIntoRecyclePermissionDeniedFallsBackToSudo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视权限位,os.Rename 不会失败,回退路径无法触达")
	}
	base := t.TempDir()
	locked := filepath.Join(base, "locked")
	if err := os.MkdirAll(locked, 0755); err != nil {
		t.Fatalf("建受限目录失败: %v", err)
	}
	src := filepath.Join(locked, "a.txt")
	if err := os.WriteFile(src, []byte("x"), 0644); err != nil {
		t.Fatalf("建源文件失败: %v", err)
	}
	dst := filepath.Join(locked, "b.txt")
	if err := os.Chmod(locked, 0500); err != nil { // r-x,去写位:os.Rename 需要对 locked 有写权限才能摘除/写入目录项
		t.Fatalf("chmod 受限目录失败: %v", err)
	}
	defer os.Chmod(locked, 0700) // 确保 t.TempDir() 自身清理时能删

	calls, fn := recordingSudoExec(t)
	withSudoExecFn(t, fn)

	if err := renameIntoRecycle(src, dst); err != nil {
		t.Fatalf("renameIntoRecycle 应在回退 sudo 后成功, err=%v", err)
	}
	want := [][]string{{"mv", src, dst}}
	if fmt.Sprint(*calls) != fmt.Sprint(want) {
		t.Fatalf("sudo 调用 = %v, want %v", *calls, want)
	}
}

func TestRenameIntoRecycleNonPermissionErrorDoesNotFallBack(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "missing.txt") // 源不存在 → ENOENT,非权限错误
	dst := filepath.Join(root, "b.txt")

	calls, fn := recordingSudoExec(t)
	withSudoExecFn(t, fn)

	err := renameIntoRecycle(src, dst)
	if err == nil {
		t.Fatalf("源不存在时 renameIntoRecycle 应返回错误")
	}
	if os.IsPermission(err) {
		t.Fatalf("预期 ENOENT 而非权限错误, got %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("非权限错误不应触发 sudo 回退, got %v", *calls)
	}
}

func TestRenameIntoRecycleSudoMvFailurePropagates(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视权限位,os.Rename 不会失败,回退路径无法触达")
	}
	base := t.TempDir()
	locked := filepath.Join(base, "locked")
	if err := os.MkdirAll(locked, 0755); err != nil {
		t.Fatalf("建受限目录失败: %v", err)
	}
	src := filepath.Join(locked, "a.txt")
	if err := os.WriteFile(src, []byte("x"), 0644); err != nil {
		t.Fatalf("建源文件失败: %v", err)
	}
	dst := filepath.Join(locked, "b.txt")
	if err := os.Chmod(locked, 0500); err != nil {
		t.Fatalf("chmod 受限目录失败: %v", err)
	}
	defer os.Chmod(locked, 0700)

	wantErr := errors.New("sudo: a password is required")
	calls, fn := recordingSudoExec(t, wantErr)
	withSudoExecFn(t, fn)

	err := renameIntoRecycle(src, dst)
	if err == nil {
		t.Fatalf("sudo mv 失败时 renameIntoRecycle 应返回错误")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("错误应包装原始 sudo 错误, got %v", err)
	}
	if len(*calls) != 1 {
		t.Fatalf("预期恰好一次 sudo 调用, got %v", *calls)
	}
}

// TestMoveToRecycleFallsBackToSudoWhenShareUnwritable 端到端验证:
// MoveToRecycle 在共享目录本身对当前(非 root)进程不可写时,mkdirRecycleDir
// 与 renameIntoRecycle 都正确回退到 sudo 并最终成功。
//
// 对照真实场景——EnsurePoolStructure 把 public 建成 nasUser:nasusers
// 2775 后,管理员删除 public 下文件通常全程零特权;但若 public(或池根
// 散落文件场景下的池根本身)仍是未完成属主对齐的 root:root 0755(如
// EnsurePoolStructure 未跑完、或属主被外部改动),os.MkdirAll(.recycle)
// 和 os.Rename 会在同一个不可写目录上撞同一枚 EACCES——因为 os.Rename
// 在同一文件系统内就是"摘除旧目录项、写入新目录项"的目录级操作,和
// mkdir 一样需要父目录的写位。这正是两处都要回退的原因,测试全程保持
// public 为 0555(不像早期版本那样在建完 .recycle 后就还原成 0755),
// 如实复现"public 本身对面板进程就是不可写"这一持续性配置状态。
func TestMoveToRecycleFallsBackToSudoWhenShareUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视权限位,os.MkdirAll/os.Rename 不会失败,回退路径无法触达")
	}
	root := t.TempDir()
	sharePath := filepath.Join(root, "public")
	if err := os.MkdirAll(sharePath, 0755); err != nil {
		t.Fatalf("建共享目录失败: %v", err)
	}
	srcFile := filepath.Join(sharePath, "a.txt")
	if err := os.WriteFile(srcFile, []byte("data"), 0644); err != nil {
		t.Fatalf("建源文件失败: %v", err)
	}
	// public 本身对当前(非 root)测试进程全程不可写,模拟属主未对齐
	// 删除者身份的持续性配置状态(不是建完 .recycle 后就恢复可写)。
	if err := os.Chmod(sharePath, 0555); err != nil {
		t.Fatalf("chmod 共享目录失败: %v", err)
	}
	t.Cleanup(func() { os.Chmod(sharePath, 0755) })

	old := poolRootOverride
	poolRootOverride = root
	t.Cleanup(func() { poolRootOverride = old })

	oldMeta := getFolderMetaFn
	getFolderMetaFn = func() []diskmgmt.FolderMeta {
		return []diskmgmt.FolderMeta{{Name: "public", Path: sharePath, RecycleBin: true}}
	}
	t.Cleanup(func() { getFolderMetaFn = oldMeta })

	// 真实 sudo 以 root 身份运行,不受 public 0555 权限位约束;测试进程
	// 做不到真实提权,这个假身份记录调用形状,并仅在"特权操作本身执行
	// 期间"临时放宽 public 权限来真正落盘,模拟"特权跨过这层检查"的
	// 效果——每次操作后立刻还原 public 为 0555,验证 public 本身的权限
	// 状态并未被此次删除永久改变,也验证 mkdir 和 mv 都各自独立回退。
	calls := &[][]string{}
	withSudoExecFn(t, func(name string, args ...string) (string, error) {
		*calls = append(*calls, append([]string{name}, args...))
		switch name {
		case "mkdir":
			if len(args) == 2 && args[0] == "-p" {
				os.Chmod(sharePath, 0755)
				err := os.MkdirAll(args[1], 0700)
				os.Chmod(sharePath, 0555)
				if err != nil {
					return err.Error(), err
				}
			}
		case "chmod", "chown":
			// 测试进程非 root,对应目录已存在即可,不做真实 chown/chmod。
		case "mv":
			if len(args) == 2 {
				os.Chmod(sharePath, 0755)
				err := os.Rename(args[0], args[1])
				os.Chmod(sharePath, 0555)
				if err != nil {
					return err.Error(), err
				}
			}
		}
		return "", nil
	})

	dst, err := MoveToRecycle(srcFile, "alice")
	if err != nil {
		t.Fatalf("MoveToRecycle 应在 sudo 回退后成功, err=%v", err)
	}
	wantDst := filepath.Join(sharePath, recycleDirName, "alice", "a.txt")
	if dst != wantDst {
		t.Fatalf("回收站目标 = %q, want %q", dst, wantDst)
	}
	if _, err := os.Lstat(srcFile); !os.IsNotExist(err) {
		t.Fatalf("源文件应已被移走, stat err=%v", err)
	}
	if _, err := os.Lstat(dst); err != nil {
		t.Fatalf("回收站目标应存在, stat err=%v", err)
	}
	wantMkdir := []string{"mkdir", "-p", filepath.Join(sharePath, recycleDirName, "alice")}
	wantMv := []string{"mv", srcFile, dst}
	var sawMkdir, sawMv bool
	for _, c := range *calls {
		if fmt.Sprint(c) == fmt.Sprint(wantMkdir) {
			sawMkdir = true
		}
		if fmt.Sprint(c) == fmt.Sprint(wantMv) {
			sawMv = true
		}
	}
	if !sawMkdir {
		t.Fatalf("public 不可写时应触发 mkdir 的 sudo 回退, got %v", *calls)
	}
	if !sawMv {
		t.Fatalf("public 不可写时应触发 mv 的 sudo 回退, got %v", *calls)
	}
}

// ---------------------------------------------------------------------------
// recycleActorRoot / mkdirRecycleDir 祖先链归属(嵌套删除修复:池根为
// root:root 0755 时,sudo mkdir -p 建出的中间目录全部继承 root:root,
// 只字面对齐叶子目录会漏掉 .recycle/<admin> 到叶子之间的祖先层,
// 导致之后合并恢复清理空源目录时 EACCES、永久遗留空目录)
// ---------------------------------------------------------------------------

func TestRecycleActorRoot(t *testing.T) {
	cases := []struct {
		name string
		dir  string
		want string
	}{
		{
			name: "嵌套路径返回_.recycle/actor",
			dir:  filepath.Join("/data/nas1/public", recycleDirName, "fm", "public", "acc"),
			want: filepath.Join("/data/nas1/public", recycleDirName, "fm"),
		},
		{
			name: "dir恰为.recycle/actor返回自身",
			dir:  filepath.Join("/data/nas1/public", recycleDirName, "fm"),
			want: filepath.Join("/data/nas1/public", recycleDirName, "fm"),
		},
		{
			name: "路径不含.recycle段原样返回dir",
			dir:  filepath.Join("/data/nas1", "locked", "admin", "sub"),
			want: filepath.Join("/data/nas1", "locked", "admin", "sub"),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := recycleActorRoot(c.dir); got != c.want {
				t.Fatalf("recycleActorRoot(%q) = %q, want %q", c.dir, got, c.want)
			}
		})
	}
}

// TestMkdirRecycleDirChownsAncestorChain 验证嵌套删除场景(dir 比
// .recycle/<admin> 更深)下,sudo 回退会对 dir 向上直到并包含
// .recycle/<admin> 的每一级目录逐一 chmod+chown,且不会越过
// .recycle/<admin> 继续上探到 .recycle 本身或共享目录。
func TestMkdirRecycleDirChownsAncestorChain(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 无视权限位,os.MkdirAll 不会失败,回退路径无法触达")
	}
	base := t.TempDir()
	share := filepath.Join(base, "share")
	recycleRoot := filepath.Join(share, recycleDirName)
	if err := os.MkdirAll(recycleRoot, 0755); err != nil {
		t.Fatalf("建 .recycle 根失败: %v", err)
	}
	// 把 .recycle 根设为无写位,使其下 "alice" 这一级不存在且不可创建,
	// 从而让 os.MkdirAll(dir, 0700) 在 alice 这一级就撞 EACCES——与真机
	// "池根/共享为 root:root 0755"的场景同构:sudo mkdir -p 要补的正是
	// alice 及其下所有中间层。
	if err := os.Chmod(recycleRoot, 0500); err != nil {
		t.Fatalf("chmod .recycle 根失败: %v", err)
	}
	t.Cleanup(func() { os.Chmod(recycleRoot, 0700) }) // 确保 t.TempDir() 自身清理时能删

	dir := filepath.Join(recycleRoot, "alice", "public", "acc")

	calls, fn := recordingSudoExec(t)
	withSudoExecFn(t, func(name string, args ...string) (string, error) {
		out, err := fn(name, args...)
		// 真实 sudo 以 root 身份运行,不受 .recycle 根 0500 权限位约束;
		// 测试进程做不到真实提权,这里在"特权操作执行期间"临时放宽权限
		// 来真正落盘 mkdir,验证完调用形状后 chmod/chown 不依赖真实生效
		// (对应目录已存在即可,同 TestMoveToRecycleFallsBackToSudoWhenShareUnwritable
		// 既有模式)。
		if name == "mkdir" && len(args) == 2 && args[0] == "-p" {
			os.Chmod(recycleRoot, 0700)
			mkErr := os.MkdirAll(args[1], 0700)
			os.Chmod(recycleRoot, 0500)
			if mkErr != nil {
				return mkErr.Error(), mkErr
			}
			return "", nil
		}
		return out, err
	})

	if err := mkdirRecycleDir(dir, "alice"); err != nil {
		t.Fatalf("mkdirRecycleDir 应在回退 sudo 后成功, err=%v", err)
	}

	actorRoot := filepath.Join(recycleRoot, "alice")
	want := [][]string{
		{"mkdir", "-p", dir},
		{"chmod", "700", dir},
		{"chown", "alice:alice", dir},
		{"chmod", "700", filepath.Join(recycleRoot, "alice", "public")},
		{"chown", "alice:alice", filepath.Join(recycleRoot, "alice", "public")},
		{"chmod", "700", actorRoot},
		{"chown", "alice:alice", actorRoot},
	}
	if len(*calls) != len(want) {
		t.Fatalf("sudo 调用次数 = %d, want %d, got %v", len(*calls), len(want), *calls)
	}
	for i, w := range want {
		if fmt.Sprint((*calls)[i]) != fmt.Sprint(w) {
			t.Fatalf("第 %d 次 sudo 调用 = %v, want %v", i, (*calls)[i], w)
		}
	}

	notWant := [][]string{
		{"chmod", "700", recycleRoot},
		{"chown", "alice:alice", recycleRoot},
		{"chmod", "700", share},
		{"chown", "alice:alice", share},
	}
	for _, nw := range notWant {
		for _, c := range *calls {
			if fmt.Sprint(c) == fmt.Sprint(nw) {
				t.Fatalf("不应对 .recycle 根或共享目录本身执行 chmod/chown, got %v in %v", nw, *calls)
			}
		}
	}
}
