package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultSettings(t *testing.T) {
	s := defaultSettings()
	if s.MaxDownloadKiB != 0 || s.MaxUploadKiB != 0 || s.SeedRatio != 1.0 || s.SeedTimeMin != 0 {
		t.Fatalf("defaultSettings 不符合预期: %+v", s)
	}
}

func TestSettingsValidate(t *testing.T) {
	cases := []struct {
		name    string
		s       Settings
		wantErr bool
	}{
		{"全部合法", Settings{0, 0, 1.0, 0}, false},
		{"SeedRatio 为 0 合法", Settings{0, 0, 0, 0}, false},
		{"MaxDownloadKiB 负数", Settings{-1, 0, 1.0, 0}, true},
		{"MaxUploadKiB 负数", Settings{0, -1, 1.0, 0}, true},
		{"SeedRatio 负数", Settings{0, 0, -0.5, 0}, true},
		{"SeedTimeMin 负数", Settings{0, 0, 1.0, -1}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.s.validate()
			if c.wantErr && err == nil {
				t.Fatalf("期望出错但未出错")
			}
			if !c.wantErr && err != nil {
				t.Fatalf("期望无错但出错: %v", err)
			}
		})
	}
}

func TestLoadSettingsMissingFile(t *testing.T) {
	dir := t.TempDir()
	s, err := loadSettings(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatalf("文件不存在时应返回 nil error, got: %v", err)
	}
	if s != defaultSettings() {
		t.Fatalf("文件不存在时应返回默认值, got: %+v", s)
	}
}

func TestLoadSettingsBadJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err == nil {
		t.Fatalf("坏 JSON 应返回非 nil error")
	}
	if s != defaultSettings() {
		t.Fatalf("坏 JSON 应回退默认值, got: %+v", s)
	}
}

func TestLoadSettingsInvalidValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"maxDownloadKiB":-1,"maxUploadKiB":0,"seedRatio":1.0,"seedTimeMin":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err == nil {
		t.Fatalf("非法取值应返回非 nil error")
	}
	if s != defaultSettings() {
		t.Fatalf("非法取值应回退默认值, got: %+v", s)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	want := Settings{MaxDownloadKiB: 128, MaxUploadKiB: 64, SeedRatio: 2.5, SeedTimeMin: 30}

	if err := saveSettings(path, want); err != nil {
		t.Fatalf("saveSettings 失败: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat 失败: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("settings.json 权限应为 0600, got %o", perm)
	}

	got, err := loadSettings(path)
	if err != nil {
		t.Fatalf("loadSettings 失败: %v", err)
	}
	if got != want {
		t.Fatalf("往返不一致: want %+v, got %+v", want, got)
	}
}

func TestSaveSettingsRejectsInvalid(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := saveSettings(path, Settings{MaxDownloadKiB: -1}); err == nil {
		t.Fatalf("非法 settings 应被拒绝写入")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("拒绝写入时不应产生文件")
	}
}

func TestLimitOptions(t *testing.T) {
	cases := []struct {
		kibDown, kibUp int
		wantDown       string
		wantUp         string
	}{
		{0, 0, "0", "0"},
		{128, 0, "131072", "0"},
		{0, 256, "0", "262144"},
	}
	for _, c := range cases {
		s := Settings{MaxDownloadKiB: c.kibDown, MaxUploadKiB: c.kibUp}
		got := s.limitOptions()
		if got["max-download-limit"] != c.wantDown {
			t.Errorf("max-download-limit: want %s, got %s", c.wantDown, got["max-download-limit"])
		}
		if got["max-upload-limit"] != c.wantUp {
			t.Errorf("max-upload-limit: want %s, got %s", c.wantUp, got["max-upload-limit"])
		}
	}
}

func TestTaskSeedOptions(t *testing.T) {
	// 均为 0：两个键都不应出现。
	s := Settings{SeedRatio: 0, SeedTimeMin: 0}
	opts := s.taskSeedOptions()
	if _, ok := opts["seed-ratio"]; ok {
		t.Errorf("SeedRatio=0 不应下发 seed-ratio")
	}
	if _, ok := opts["seed-time"]; ok {
		t.Errorf("SeedTimeMin=0 不应下发 seed-time")
	}

	s = Settings{SeedRatio: 1.5, SeedTimeMin: 30}
	opts = s.taskSeedOptions()
	if opts["seed-ratio"] != "1.5" {
		t.Errorf("seed-ratio: want 1.5, got %s", opts["seed-ratio"])
	}
	if opts["seed-time"] != "30" {
		t.Errorf("seed-time: want 30, got %s", opts["seed-time"])
	}
}
