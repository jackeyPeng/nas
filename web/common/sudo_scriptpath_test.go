package common

import "testing"

// 防回归：ACL 脚本默认路径必须仍是生产绝对路径，且测试覆盖入口要能完整恢复。
func TestNasHomeACLScriptDefaultIsProduction(t *testing.T) {
	if NasHomeACLScriptDefault != "/opt/nas/scripts/nas-home-acl.sh" {
		t.Fatalf("默认 ACL 脚本路径被改动: %q", NasHomeACLScriptDefault)
	}
	if nasHomeACLScriptPath != NasHomeACLScriptDefault {
		t.Fatalf("默认运行时路径 %q 与常量 %q 不一致", nasHomeACLScriptPath, NasHomeACLScriptDefault)
	}
	restore := SetHomeACLScriptForTest("/tmp/absent-acl.sh")
	if nasHomeACLScriptPath != "/tmp/absent-acl.sh" {
		t.Fatalf("覆盖失败: %q", nasHomeACLScriptPath)
	}
	restore()
	if nasHomeACLScriptPath != NasHomeACLScriptDefault {
		t.Fatalf("恢复失败: %q", nasHomeACLScriptPath)
	}
}
