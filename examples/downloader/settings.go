// settings.go 管理下载中心的用户可调配置：全局限速（下载/上传 KiB/s）与
// 做种策略（比率上限/时长上限）。持久化为 DATA_DIR/settings.json（0600），
// 并提供换算到 aria2 JSON-RPC 选项的辅助方法（limitOptions 用于
// changeGlobalOption，taskSeedOptions 用于新建任务的默认选项）。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// Settings 是 settings.json 的内容模型，字段与 JSON key 对应（见设计文档
// §REST API `/api/settings`）。
type Settings struct {
	MaxDownloadKiB int     `json:"maxDownloadKiB"`
	MaxUploadKiB   int     `json:"maxUploadKiB"`
	SeedRatio      float64 `json:"seedRatio"`
	SeedTimeMin    int     `json:"seedTimeMin"`
}

// defaultSettings 返回出厂默认值：不限速、做种比率 1.0（下满一倍即可停止
// 做种）、不限做种时长。
func defaultSettings() Settings {
	return Settings{
		MaxDownloadKiB: 0,
		MaxUploadKiB:   0,
		SeedRatio:      1.0,
		SeedTimeMin:    0,
	}
}

// validate 校验所有字段均为非负数；SeedRatio 允许为 0（语义是「不按比率
// 限制做种」，taskSeedOptions 里 0 时不下发 seed-ratio 选项）。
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
	return nil
}

// loadSettings 从 path 读取 settings.json。文件不存在时返回默认值且
// error 为 nil（首次启动的正常状态）；文件存在但 JSON 损坏或内容未通过
// validate 时，返回默认值与非 nil error——调用方应记日志后继续用默认值
// 运行，不应因配置文件损坏而启动失败。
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
	defer os.Remove(tmpName) // rename 成功后这是 no-op（文件已不在该路径）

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

// limitOptions 把 KiB/s 限速换算为 aria2 changeGlobalOption 所需的
// 字节/秒字符串选项；0 表示不限（aria2 的 "0" 语义正是不限制）。
func (s Settings) limitOptions() map[string]string {
	return map[string]string{
		"max-download-limit": kibToBytesString(s.MaxDownloadKiB),
		"max-upload-limit":   kibToBytesString(s.MaxUploadKiB),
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
