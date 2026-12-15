package filemgmt

import (
	"os"
	"path/filepath"
	"testing"
)

// setupFakePoolNoHome 建一个只有共享目录、没有任何用户 home 的池根。
// home 一律由用例自己用 mkdirHome 显式创建——测试进程的用户名可能是 fm/alice/
// 任何真实账号，夹具若抢先建了同名目录，会让"home 不存在"类用例在有些机器上
// 静默变成另一条分支（已实测：开发机绿、测试机红）。
func setupFakePoolNoHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "public", "photos"), 0755)
	os.Symlink("/etc", filepath.Join(root, "public", "evil")) // 指向池外
	poolRootOverride = root
	t.Cleanup(func() { poolRootOverride = "" })
	return root
}

// mkdirHome 在池根下显式建一个用户 home 目录并返回其路径。
func mkdirHome(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatalf("建 home %s 失败: %v", dir, err)
	}
	return dir
}

func setupFakePool(t *testing.T) string {
	t.Helper()
	root := setupFakePoolNoHome(t)
	mkdirHome(t, root, "fm")
	return root
}

func TestResolvePoolPathAcceptsLegal(t *testing.T) {
	root := setupFakePool(t)
	for _, rel := range []string{"", "public", "public/photos", "fm", "./public"} {
		got, err := resolvePoolPath(rel)
		if err != nil {
			t.Fatalf("resolvePoolPath(%q) 应合法, got err=%v", rel, err)
		}
		want := filepath.Clean(filepath.Join(root, rel))
		if got != want {
			t.Fatalf("resolvePoolPath(%q) = %q, want %q", rel, got, want)
		}
	}
}

func TestResolvePoolPathRejectsTraversal(t *testing.T) {
	setupFakePool(t)
	bad := []string{
		"..", "../..", "public/../../etc", "/etc/passwd", "/data/nas1/public",
		"public/../../../root", "..%2fetc", "public/./../../x",
	}
	for _, rel := range bad {
		if got, err := resolvePoolPath(rel); err == nil {
			t.Fatalf("resolvePoolPath(%q) 应被拒, got %q", rel, got)
		}
	}
}

func TestResolvePoolPathRejectsSymlinkEscape(t *testing.T) {
	setupFakePool(t)
	if got, err := resolvePoolPath("public/evil/passwd"); err == nil {
		t.Fatalf("符号链接逃逸应被拒, got %q", got)
	}
	if got, err := resolvePoolPath("public/evil"); err == nil {
		t.Fatalf("指向池外的符号链接本身应被拒, got %q", got)
	}
}

func TestResolvePoolPathRejectsSymlinkEscapeNonexistentLeaf(t *testing.T) {
	setupFakePool(t)
	// public/evil -> /etc(池外),叶子 newfile.txt 不存在;
	// 若只对叶子整体做 EvalSymlinks 会因 NotExist 被放过,实际写盘会落到 /etc 下。
	if got, err := resolvePoolPath("public/evil/newfile.txt"); err == nil {
		t.Fatalf("中间目录是逃逸符号链接且叶子不存在时应被拒, got %q", got)
	}
}

func TestResolvePoolPathKeepsInnerSymlink(t *testing.T) {
	root := setupFakePool(t)
	os.Symlink(filepath.Join(root, "fm"), filepath.Join(root, "public", "inner"))
	if _, err := resolvePoolPath("public/inner"); err != nil {
		t.Fatalf("池内符号链接应放行: %v", err)
	}
}
