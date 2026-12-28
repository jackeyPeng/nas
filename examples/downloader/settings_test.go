package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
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
		{"全部合法", Settings{MaxDownloadKiB: 0, MaxUploadKiB: 0, SeedRatio: 1.0, SeedTimeMin: 0}, false},
		{"SeedRatio 为 0 合法", Settings{SeedRatio: 0}, false},
		{"MaxDownloadKiB 负数", Settings{MaxDownloadKiB: -1, SeedRatio: 1.0}, true},
		{"MaxUploadKiB 负数", Settings{MaxUploadKiB: -1, SeedRatio: 1.0}, true},
		{"SeedRatio 负数", Settings{SeedRatio: -0.5}, true},
		{"SeedTimeMin 负数", Settings{SeedRatio: 1.0, SeedTimeMin: -1}, true},
		{"时段下载限速负数", Settings{ScheduleDownloadKiB: -1}, true},
		{"时段上传限速负数", Settings{ScheduleUploadKiB: -1}, true},
		{"启用时段且时间合法", Settings{ScheduleEnabled: true, ScheduleStart: "09:00", ScheduleEnd: "23:00"}, false},
		{"启用时段但时间非法", Settings{ScheduleEnabled: true, ScheduleStart: "9:00", ScheduleEnd: "23:00"}, true},
		{"启用时段但起止相同", Settings{ScheduleEnabled: true, ScheduleStart: "09:00", ScheduleEnd: "09:00"}, true},
		{"未启用时段允许旧配置空时间", Settings{}, false},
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

func TestLoadSettingsLegacyJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	legacy := []byte(`{"maxDownloadKiB":128,"maxUploadKiB":64,"seedRatio":1.5,"seedTimeMin":30}`)
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadSettings(path)
	if err != nil {
		t.Fatalf("旧 settings.json 应可加载: %v", err)
	}
	if got.ScheduleEnabled || got.ScheduleStart != "" || got.ScheduleEnd != "" {
		t.Fatalf("旧 settings.json 应保留时段字段零值，got %+v", got)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	want := Settings{MaxDownloadKiB: 128, MaxUploadKiB: 64, SeedRatio: 2.5, SeedTimeMin: 30, ScheduleEnabled: true, ScheduleStart: "22:00", ScheduleEnd: "06:00", ScheduleDownloadKiB: 64, ScheduleUploadKiB: 32}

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

func TestLimitOptionsFor(t *testing.T) {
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
		got := limitOptionsFor(c.kibDown, c.kibUp)
		if got["max-download-limit"] != c.wantDown {
			t.Errorf("max-download-limit: want %s, got %s", c.wantDown, got["max-download-limit"])
		}
		if got["max-upload-limit"] != c.wantUp {
			t.Errorf("max-upload-limit: want %s, got %s", c.wantUp, got["max-upload-limit"])
		}
	}
}

func TestParseHHMM(t *testing.T) {
	cases := []struct {
		input string
		want  int
		ok    bool
	}{
		{"00:00", 0, true},
		{"09:05", 545, true},
		{"23:59", 1439, true},
		{"9:05", 0, false},
		{"24:00", 0, false},
		{"12:60", 0, false},
		{"12-00", 0, false},
	}
	for _, c := range cases {
		got, ok := parseHHMM(c.input)
		if got != c.want || ok != c.ok {
			t.Errorf("parseHHMM(%q) = (%d, %t), want (%d, %t)", c.input, got, ok, c.want, c.ok)
		}
	}
}

func TestInSchedule(t *testing.T) {
	utc := time.UTC
	cases := []struct {
		name       string
		now        time.Time
		start, end string
		want       bool
	}{
		{"normal start included", time.Date(2026, 1, 1, 9, 0, 0, 0, utc), "09:00", "23:00", true},
		{"normal end excluded", time.Date(2026, 1, 1, 23, 0, 0, 0, utc), "09:00", "23:00", false},
		{"cross midnight evening", time.Date(2026, 1, 1, 22, 0, 0, 0, utc), "22:00", "06:00", true},
		{"cross midnight morning", time.Date(2026, 1, 2, 5, 59, 0, 0, utc), "22:00", "06:00", true},
		{"cross midnight end excluded", time.Date(2026, 1, 2, 6, 0, 0, 0, utc), "22:00", "06:00", false},
		{"equal bounds invalid", time.Date(2026, 1, 1, 9, 0, 0, 0, utc), "09:00", "09:00", false},
	}
	for _, c := range cases {
		if got := inSchedule(c.now, c.start, c.end); got != c.want {
			t.Errorf("%s: inSchedule() = %t, want %t", c.name, got, c.want)
		}
	}
}

func TestEffectiveLimits(t *testing.T) {
	s := Settings{MaxDownloadKiB: 500, MaxUploadKiB: 100, ScheduleEnabled: true, ScheduleStart: "09:00", ScheduleEnd: "23:00", ScheduleDownloadKiB: 50, ScheduleUploadKiB: 10}
	if down, up, active := effectiveLimits(s, time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)); down != 50 || up != 10 || !active {
		t.Fatalf("时段内 effectiveLimits = (%d, %d, %t), want (50, 10, true)", down, up, active)
	}
	if down, up, active := effectiveLimits(s, time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)); down != 500 || up != 100 || active {
		t.Fatalf("时段外 effectiveLimits = (%d, %d, %t), want (500, 100, false)", down, up, active)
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
