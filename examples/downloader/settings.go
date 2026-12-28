// settings.go 管理下载中心的用户可调配置：全局限速（下载/上传 KiB/s）、
// 做种策略（比率上限/时长上限）以及时段限速（启用标志、时间段、时段内限速）。
// 持久化为 DATA_DIR/settings.json（0600），并提供换算到 aria2 JSON-RPC
// 选项的辅助方法（limitOptionsFor 用于 changeGlobalOption，taskSeedOptions
// 用于新建任务的默认选项）。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Settings 是 settings.json 的内容模型，字段与 JSON key 对应（见设计文档
// §REST API `/api/settings`）。向后兼容：旧 settings.json 缺少 Schedule*
// 字段时，JSON 反序列化为零值（ScheduleEnabled=false），validate 不校验
// 时间串格式，可正常加载。
type Settings struct {
	MaxDownloadKiB int     `json:"maxDownloadKiB"`
	MaxUploadKiB   int     `json:"maxUploadKiB"`
	SeedRatio      float64 `json:"seedRatio"`
	SeedTimeMin    int     `json:"seedTimeMin"`

	ScheduleEnabled     bool   `json:"scheduleEnabled"`
	ScheduleStart       string `json:"scheduleStart"`       // "HH:MM" 限速时段开始（含）
	ScheduleEnd         string `json:"scheduleEnd"`         // "HH:MM" 限速时段结束（不含）
	ScheduleDownloadKiB int    `json:"scheduleDownloadKiB"` // 时段内下行限速 KiB/s，0=不限
	ScheduleUploadKiB   int    `json:"scheduleUploadKiB"`   // 时段内上行限速 KiB/s，0=不限
}

// defaultSettings 返回出厂默认值。
func defaultSettings() Settings {
	return Settings{
		MaxDownloadKiB:      0,
		MaxUploadKiB:        0,
		SeedRatio:           1.0,
		SeedTimeMin:         0,
		ScheduleEnabled:     false,
		ScheduleStart:       "09:00",
		ScheduleEnd:         "23:00",
		ScheduleDownloadKiB: 0,
		ScheduleUploadKiB:   0,
	}
}

// validate 校验所有字段；SeedRatio 允许为 0（语义是「不按比率限制做种」）。
// ScheduleEnabled 为 false 时不校验时间串格式，保证旧配置文件向后兼容。
func (s Settings) validate() error {
	if s.MaxDownloadKiB < 0 {
		return fmt.Errorf("maxDownloadKiB 不能为负数")
	}
	if s.MaxUploadKiB < 0 {
		return fmt.Errorf("maxUploadKiB 不能为负数")
	}
	if s.SeedRatio < 0 {
		return fmt.Errorf("seedRatio 不能为负数")
	}
	if s.SeedTimeMin < 0 {
		return fmt.Errorf("seedTimeMin 不能为负数")
	}
	if s.ScheduleDownloadKiB < 0 {
		return fmt.Errorf("scheduleDownloadKiB 不能为负数")
	}
	if s.ScheduleUploadKiB < 0 {
		return fmt.Errorf("scheduleUploadKiB 不能为负数")
	}
	if s.ScheduleEnabled {
		sm, ok1 := parseHHMM(s.ScheduleStart)
		em, ok2 := parseHHMM(s.ScheduleEnd)
		if !ok1 {
			return fmt.Errorf("scheduleStart 格式非法（需 HH:MM，0≤HH≤23，0≤MM≤59）")
		}
		if !ok2 {
			return fmt.Errorf("scheduleEnd 格式非法（需 HH:MM，0≤HH≤23，0≤MM≤59）")
		}
		if sm == em {
			return fmt.Errorf("scheduleStart 与 scheduleEnd 不能相同")
		}
	}
	return nil
}

// loadSettings 从 path 读取 settings.json。文件不存在时返回默认值且
// error 为 nil；文件存在但 JSON 损坏或内容未通过 validate 时，返回默认值
// 与非 nil error——调用方应记日志后继续用默认值运行，不应因配置文件损坏
// 而启动失败。
func loadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultSettings(), nil
		}
		return defaultSettings(), fmt.Errorf("读取 settings.json 失败: %w", err)
	}

	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return defaultSettings(), fmt.Errorf("解析 settings.json 失败: %w", err)
	}
	if err := s.validate(); err != nil {
		return defaultSettings(), fmt.Errorf("settings.json 内容非法: %w", err)
	}
	return s, nil
}

// saveSettings 校验后原子写入 path：同目录临时文件（0600）写完 fsync 后
// rename，避免写到一半进程崩溃导致配置文件损坏。
func saveSettings(path string, s Settings) error {
	if err := s.validate(); err != nil {
		return err
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化 settings 失败: %w", err)
	}

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename 成功后这是 no-op

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("写入临时文件失败: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("设置临时文件权限失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换 settings.json 失败: %w", err)
	}
	return nil
}

// parseHHMM 解析 "HH:MM" 格式字符串为自午夜 0 点起的分钟数（0–1439）。
// 格式不合法或数值越界时返回 (0, false)。
func parseHHMM(s string) (int, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	hh, err1 := strconv.Atoi(s[:2])
	mm, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil {
		return 0, false
	}
	if hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

// inSchedule 返回 now 是否落在 [start, end) 时间段内。
// start > end 表示跨午夜（如 22:00–06:00）；start == end 或任一格式非法
// 时返回 false。
func inSchedule(now time.Time, start, end string) bool {
	sm, ok1 := parseHHMM(start)
	em, ok2 := parseHHMM(end)
	if !ok1 || !ok2 || sm == em {
		return false
	}
	nm := now.Hour()*60 + now.Minute()
	if sm < em {
		// 普通时段：[sm, em)
		return nm >= sm && nm < em
	}
	// 跨午夜时段：[sm, 1440) ∪ [0, em)
	return nm >= sm || nm < em
}

// effectiveLimits 根据当前时刻计算实际生效的下行/上行限速（KiB/s）。
// 启用时段限速且 now 落在时段内时，返回时段内限速并置 scheduleActive=true；
// 否则返回基础限速，scheduleActive=false。
func effectiveLimits(s Settings, now time.Time) (downKiB, upKiB int, scheduleActive bool) {
	if s.ScheduleEnabled && inSchedule(now, s.ScheduleStart, s.ScheduleEnd) {
		return s.ScheduleDownloadKiB, s.ScheduleUploadKiB, true
	}
	return s.MaxDownloadKiB, s.MaxUploadKiB, false
}

// limitOptionsFor 把 KiB/s 限速换算为 aria2 changeGlobalOption 所需的
// 字节/秒字符串选项；0 表示不限（aria2 的 "0" 语义正是不限制）。
func limitOptionsFor(downKiB, upKiB int) map[string]string {
	return map[string]string{
		"max-download-limit": kibToBytesString(downKiB),
		"max-upload-limit":   kibToBytesString(upKiB),
	}
}

func kibToBytesString(kib int) string {
	if kib <= 0 {
		return "0"
	}
	return strconv.Itoa(kib * 1024)
}

// taskSeedOptions 返回新建任务时下发的做种策略选项：SeedRatio/SeedTimeMin
// 为 0 时视为「不限制该维度」，不下发对应键（与 aria2 的「省略即默认」
// 语义一致，避免显式写 0 被误解读为立即停止做种）。
func (s Settings) taskSeedOptions() map[string]string {
	opts := map[string]string{}
	if s.SeedRatio > 0 {
		opts["seed-ratio"] = strconv.FormatFloat(s.SeedRatio, 'f', -1, 64)
	}
	if s.SeedTimeMin > 0 {
		opts["seed-time"] = strconv.Itoa(s.SeedTimeMin)
	}
	return opts
}
