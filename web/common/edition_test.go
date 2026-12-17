package common

import (
	"os"
	"path/filepath"
	"testing"
)

// resetEdition 恢复包级 currentEdition 到零值，供每个用例 t.Cleanup 使用，
// 避免测试间串包级状态（edition 是包级单例，和 InitAuth 等同一类问题）。
func resetEdition(t *testing.T) {
	t.Cleanup(func() {
		editionMu.Lock()
		currentEdition = ""
		editionMu.Unlock()
	})
}

func TestNormalizeEdition(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want Edition
		ok   bool
	}{
		{"nas", "nas", EditionNAS, true},
		{"hub", "hub", EditionHub, true},
		{"home 别名", "home", EditionNAS, true},
		{"server 别名", "server", EditionHub, true},
		{"大写 HUB 带空白", " HUB ", EditionHub, true},
		{"大写 NAS", "NAS", EditionNAS, true},
		{"混合大小写 Home", "Home", EditionNAS, true},
		{"非法值", "pro", "", false},
		{"空字符串", "", "", false},
		{"只有空白", "   ", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := normalizeEdition(c.in)
			if ok != c.ok {
				t.Fatalf("normalizeEdition(%q) ok = %v, want %v", c.in, ok, c.ok)
			}
			if ok && got != c.want {
				t.Errorf("normalizeEdition(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestInitEdition(t *testing.T) {
	t.Run("文件内容 nas", func(t *testing.T) {
		resetEdition(t)
		dir := t.TempDir()
		writeEditionFile(t, dir, "nas")
		InitEdition(dir)
		if got := CurrentEdition(); got != EditionNAS {
			t.Errorf("CurrentEdition() = %q, want %q", got, EditionNAS)
		}
	})

	t.Run("文件内容 hub", func(t *testing.T) {
		resetEdition(t)
		dir := t.TempDir()
		writeEditionFile(t, dir, "hub")
		InitEdition(dir)
		if got := CurrentEdition(); got != EditionHub {
			t.Errorf("CurrentEdition() = %q, want %q", got, EditionHub)
		}
	})

	t.Run("文件内容 home 旧值归一到 nas", func(t *testing.T) {
		resetEdition(t)
		dir := t.TempDir()
		writeEditionFile(t, dir, "home")
		InitEdition(dir)
		if got := CurrentEdition(); got != EditionNAS {
			t.Errorf("CurrentEdition() = %q, want %q", got, EditionNAS)
		}
	})

	t.Run("文件内容 server 旧值归一到 hub", func(t *testing.T) {
		resetEdition(t)
		dir := t.TempDir()
		writeEditionFile(t, dir, "server")
		InitEdition(dir)
		if got := CurrentEdition(); got != EditionHub {
			t.Errorf("CurrentEdition() = %q, want %q", got, EditionHub)
		}
	})

	t.Run("文件内容非法即使 base.db 存在也按 nas", func(t *testing.T) {
		resetEdition(t)
		dir := t.TempDir()
		writeEditionFile(t, dir, "enterprise")
		writeBaseDB(t, dir)
		InitEdition(dir)
		if got := CurrentEdition(); got != EditionNAS {
			t.Errorf("CurrentEdition() = %q, want %q", got, EditionNAS)
		}
	})

	t.Run("缺文件但 base.db 存在回退 hub", func(t *testing.T) {
		resetEdition(t)
		dir := t.TempDir()
		writeBaseDB(t, dir)
		InitEdition(dir)
		if got := CurrentEdition(); got != EditionHub {
			t.Errorf("CurrentEdition() = %q, want %q", got, EditionHub)
		}
	})

	t.Run("缺文件且无 base.db 回退 nas", func(t *testing.T) {
		resetEdition(t)
		dir := t.TempDir()
		InitEdition(dir)
		if got := CurrentEdition(); got != EditionNAS {
			t.Errorf("CurrentEdition() = %q, want %q", got, EditionNAS)
		}
	})

	t.Run("空 dataDir 不 panic 按 nas", func(t *testing.T) {
		resetEdition(t)
		InitEdition("")
		if got := CurrentEdition(); got != EditionNAS {
			t.Errorf("CurrentEdition() = %q, want %q", got, EditionNAS)
		}
	})
}

func writeEditionFile(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "edition"), []byte(content), 0644); err != nil {
		t.Fatalf("写 edition 文件失败: %v", err)
	}
}

func writeBaseDB(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "base.db"), []byte{}, 0644); err != nil {
		t.Fatalf("写 base.db 占位文件失败: %v", err)
	}
}
