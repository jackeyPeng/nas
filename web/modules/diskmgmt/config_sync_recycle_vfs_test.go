package diskmgmt

import (
	"strings"
	"testing"
)

// ═══════════════════════════════════════════════════════════
// 批次5-item7 回归测试：buildSambaManagedBlock 为开启回收站的共享写
// `vfs objects = recycle`。Samba 的 vfs objects 是 share 级参数，不会
// 继承 [global] 段的 `vfs objects = catia fruit streams_xattr`——共享段
// 显式写了自己的 vfs objects 之后，[global] 那份直接被整体覆盖，不是
// "合并"。结果是任何开了回收站的共享，macOS 客户端都会丢失 fruit 兼容
// （资源分叉、扩展属性、posix rename 行为），这个问题已经在
// docs/protocol-service-configs.md §1.5"已知问题"里记录，候选修法正是
// 把 global 模块显式带上：vfs objects = catia fruit streams_xattr recycle。
// ═══════════════════════════════════════════════════════════

func TestBuildSambaManagedBlock_RecycleShare_PreservesFruitVfsObjects(t *testing.T) {
	metas := []FolderMeta{
		{Name: "public", Path: "/data/nas1/public", Permission: "readwrite", SambaShare: true, RecycleBin: true},
	}

	block := buildSambaManagedBlock(metas, getNASUser())

	if strings.Contains(block, "vfs objects = recycle\n") {
		t.Errorf("回收站共享不应只写 vfs objects = recycle（会整体覆盖 [global] 的 catia fruit streams_xattr），got:\n%s", block)
	}
	if !strings.Contains(block, "vfs objects = catia fruit streams_xattr recycle\n") {
		t.Errorf("回收站共享的 vfs objects 应显式带上 global 模块（catia fruit streams_xattr）再加 recycle，got:\n%s", block)
	}
}

// 未开回收站的共享不受影响：不应出现任何 vfs objects 行（沿用 [global] 继承）。
func TestBuildSambaManagedBlock_NoRecycleShare_NoVfsObjectsLine(t *testing.T) {
	metas := []FolderMeta{
		{Name: "alice", Path: "/data/nas1/alice", Permission: "readwrite", ValidUsers: "alice", SambaShare: true},
	}

	block := buildSambaManagedBlock(metas, getNASUser())

	if strings.Contains(block, "vfs objects") {
		t.Errorf("未开回收站的共享不应出现 vfs objects 行，got:\n%s", block)
	}
}
