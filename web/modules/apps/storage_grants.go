package apps

import (
	"encoding/json"
	"fmt"

	"nas-panel/modules/diskmgmt"
)

// storageGrant 记录单条 manifest storage 路径的授权模式判定结果。
type storageGrant struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
}

const storageModeACL = "acl"
const storageModeChown = "chown"

// lookupSharedFolderFn 是 diskmgmt.LookupSharedFolder 的测试缝：
// 单测通过替换此变量注入假实现，不依赖真实 folders.db。
var lookupSharedFolderFn = diskmgmt.LookupSharedFolder

// resolveStorageGrants 按入参顺序逐条判定每个 storage 路径是 acl 还是 chown 模式。
// folders.db 查询失败立即返回 error（fail-closed：调用方必须中止安装/升级，
// 不得回落 chown——把共享目录 chown 给应用用户会打断 SMB force user 访问语义）。
func resolveStorageGrants(paths []string) ([]storageGrant, error) {
	grants := make([]storageGrant, 0, len(paths))
	for _, p := range paths {
		_, ok, err := lookupSharedFolderFn(p)
		if err != nil {
			return nil, fmt.Errorf("查询共享文件夹失败(%s): %w", p, err)
		}
		mode := storageModeChown
		if ok {
			mode = storageModeACL
		}
		grants = append(grants, storageGrant{Path: p, Mode: mode})
	}
	return grants, nil
}

// encodeStorageGrants 将授权列表序列化为 JSON 字符串；空/nil 列表返回 ""。
func encodeStorageGrants(grants []storageGrant) string {
	if len(grants) == 0 {
		return ""
	}
	b, err := json.Marshal(grants)
	if err != nil {
		return ""
	}
	return string(b)
}

// decodeStorageGrants 将 JSON 字符串反序列化为授权列表；空串或解析失败返回 nil。
func decodeStorageGrants(s string) []storageGrant {
	if s == "" {
		return nil
	}
	var grants []storageGrant
	if err := json.Unmarshal([]byte(s), &grants); err != nil {
		return nil
	}
	return grants
}

// applyStorageGrant 对单条 storage 授权执行落地操作：
//   - acl 模式：经 nas-app-provision.sh grant-storage-acl 给共享目录挂应用用户 ACL（不改属主）。
//   - chown 模式：ensureDirFn 创建目录后 ChownApp 设置属主（现有非共享目录行为不变）。
func applyStorageGrant(exec Executor, id string, g storageGrant) error {
	if g.Mode == storageModeACL {
		return exec.GrantStorageACL(id, g.Path)
	}
	if err := ensureDirFn(g.Path); err != nil {
		return fmt.Errorf("创建 storage 路径 %s 失败: %w", g.Path, err)
	}
	if err := exec.ChownApp(id, g.Path); err != nil {
		return fmt.Errorf("设置 storage 路径 %s 属主失败: %w", g.Path, err)
	}
	return nil
}
