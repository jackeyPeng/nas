package diskmgmt

import (
	"strings"
	"testing"
)

// TestBuildSambaManagedBlockInheritACLs 验证每个托管共享段都输出 inherit acls = yes
// （应用 storage 共享目录 ACL 授权依赖默认 ACL 继承；缺少它时 Samba 按 create mask
// 把 ACL mask 压成 0，应用用户读不到 SMB 新建文件，真机实测）。
func TestBuildSambaManagedBlockInheritACLs(t *testing.T) {
	metas := []FolderMeta{
		{Name: "photos", Path: "/data/nas1/photos", SambaShare: true, Permission: "readwrite"},
		{Name: "public", Path: "/data/nas1/public", SambaShare: true, Permission: "readwrite"},
	}
	block := buildSambaManagedBlock(metas, "fm")
	if got := strings.Count(block, "inherit acls = yes"); got != 2 {
		t.Fatalf("期望每个共享段各一条 inherit acls = yes（2 条），got %d:\n%s", got, block)
	}
	// 不导出的共享不出现该段
	block2 := buildSambaManagedBlock([]FolderMeta{
		{Name: "photos", Path: "/data/nas1/photos", SambaShare: false},
	}, "fm")
	if strings.Contains(block2, "inherit acls = yes") {
		t.Fatalf("非 SambaShare 共享不应生成段: \n%s", block2)
	}
}
