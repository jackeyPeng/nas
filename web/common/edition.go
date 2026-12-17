package common

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Edition 是面板的版本档位：纯NAS版（nas）或家庭数字中心版（hub）。
// 档位是部署期产物（由 <dataDir>/edition 文件承载），不读环境变量。
type Edition string

const (
	// EditionNAS 纯NAS版：不注册/不初始化 apps、base 模块（涉及 sudo
	// systemctl/useradd/写 unit 的能力面），零值即此档位（fail-safe 最小权限）。
	EditionNAS Edition = "nas"
	// EditionHub 家庭数字中心版：注册 apps/base 全部路由与模块。
	EditionHub Edition = "hub"
)

var (
	editionMu      sync.RWMutex
	currentEdition Edition // 零值 "" 视为 EditionNAS，见 CurrentEdition
)

// normalizeEdition 把原始字符串归一化为 Edition：去首尾空白、转小写；
// nas/home 归一到 EditionNAS，hub/server 归一到 EditionHub（home/server
// 是 v1.4.x 的旧值，仍需兼容读取）；其余值非法，ok 返回 false。
func normalizeEdition(raw string) (Edition, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case string(EditionNAS), "home":
		return EditionNAS, true
	case string(EditionHub), "server":
		return EditionHub, true
	default:
		return "", false
	}
}

// InitEdition 在进程启动（或测试）时调用一次，解析并设置包级当前档位：
//  1. 读 <dataDir>/edition 文件，内容非法则 WARNING 并按 EditionNAS 处理
//     （fail-safe 最小权限，不回退 base.db 检测）；
//  2. 文件不存在则检测 <dataDir>/base.db 是否存在：存在 → EditionHub
//     （老机器升级迁移场景：v1.5 之前的服务器版已有 base.db），否则 EditionNAS；
//  3. dataDir 为空字符串时不 panic，直接按 EditionNAS 处理。
func InitEdition(dataDir string) {
	editionMu.Lock()
	defer editionMu.Unlock()

	if dataDir == "" {
		currentEdition = EditionNAS
		return
	}

	editionPath := filepath.Join(dataDir, "edition")
	raw, err := os.ReadFile(editionPath)
	if err == nil {
		edition, ok := normalizeEdition(string(raw))
		if !ok {
			log.Printf("WARNING: %s 内容非法: %q，按纯NAS版处理", editionPath, string(raw))
			currentEdition = EditionNAS
			return
		}
		currentEdition = edition
		return
	}

	if _, statErr := os.Stat(filepath.Join(dataDir, "base.db")); statErr == nil {
		currentEdition = EditionHub
		return
	}
	currentEdition = EditionNAS
}

// CurrentEdition 返回包级当前档位；零值（未调用 InitEdition 时）视为
// EditionNAS，与模块最小权限的默认假设一致。
func CurrentEdition() Edition {
	editionMu.RLock()
	defer editionMu.RUnlock()
	if currentEdition == "" {
		return EditionNAS
	}
	return currentEdition
}
