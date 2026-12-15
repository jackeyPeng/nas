package platform

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

// NormalizeRequested 规范化申请面：路径用 path.Clean 去掉尾斜杠、丢弃空串、
// 去重、升序；MQTT 主题去重排序；Database 去首尾空白。
func NormalizeRequested(g RequestedGrant) RequestedGrant {
	return RequestedGrant{
		Storage:       normalizePaths(g.Storage),
		Database:      strings.TrimSpace(g.Database),
		Cache:         g.Cache,
		MQTTSubscribe: sortedUnique(g.MQTTSubscribe),
		MQTTPublish:   sortedUnique(g.MQTTPublish),
		Notifications: g.Notifications,
	}
}

func normalizePaths(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, p := range in {
		c := path.Clean(strings.TrimSpace(p))
		if c == "" || c == "." {
			continue
		}
		if seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func sortedUnique(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

type grantCanonical struct {
	Storage       []string `json:"storage"`
	Database      string   `json:"database"`
	Cache         bool     `json:"cache"`
	MQTTSubscribe []string `json:"mqtt_subscribe"`
	MQTTPublish   []string `json:"mqtt_publish"`
	Notifications bool     `json:"notifications"`
}

// GrantDigest 只对申请面（RequestedGrant）的规范 JSON 做 sha256，返回 64 位
// 小写十六进制；同一份申请无论输入顺序如何都得到同一摘要。
func GrantDigest(g ApprovedGrant) string {
	n := NormalizeRequested(g.Requested)
	b, err := json.Marshal(grantCanonical{
		Storage: n.Storage, Database: n.Database, Cache: n.Cache,
		MQTTSubscribe: n.MQTTSubscribe, MQTTPublish: n.MQTTPublish,
		Notifications: n.Notifications,
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// GrantDiffResult 描述两次生效授权之间的差异，用于升级时判断是否需要重新征求授权。
//
// 计划文档（Task 4 Interfaces）把这个结构体和下面的 GrantDiff 函数写成同名，
// 但 Go 不允许同一包内类型和函数同名；Step 1 的测试只以函数形式调用
// GrantDiff(...).Escalated，从未以类型身份引用它，因此保留 GrantDiff 这个
// 函数名，结构体改名为 GrantDiffResult。语义与字段完全未变。
type GrantDiffResult struct {
	AddedStorage         []string
	RemovedStorage       []string
	DatabaseChanged      bool
	CacheChanged         bool
	NotificationsChanged bool
	PortChanged          bool
	Escalated            bool
}

// GrantDiff 计算 previous 到 next 的权限差异。Escalated 在新增存储、端口
// 变化、数据库从空变有、或新增发布主题任一成立时为 true。
func GrantDiff(previous, next EffectiveGrant) GrantDiffResult {
	d := GrantDiffResult{
		AddedStorage:         diffPaths(next.Storage, previous.Storage),
		RemovedStorage:       diffPaths(previous.Storage, next.Storage),
		DatabaseChanged:      previous.Database != next.Database,
		CacheChanged:         previous.Cache != next.Cache,
		NotificationsChanged: previous.Notifications != next.Notifications,
		PortChanged:          previous.Port != next.Port,
	}
	d.Escalated = len(d.AddedStorage) > 0 || d.PortChanged ||
		(previous.Database == "" && next.Database != "") ||
		len(diffTopics(next.MQTTPublish, previous.MQTTPublish)) > 0
	return d
}

func diffPaths(next, prev []string) []string {
	have := make(map[string]bool, len(prev))
	for _, p := range normalizePaths(prev) {
		have[p] = true
	}
	out := []string{}
	for _, p := range normalizePaths(next) {
		if !have[p] {
			out = append(out, p)
		}
	}
	return out
}

func diffTopics(next, prev []string) []string { return diffPaths(next, prev) }
