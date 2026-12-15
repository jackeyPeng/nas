package backup

import "testing"

// 防回归：默认脚本路径必须仍是生产绝对路径。有人为了测试把默认值改成临时目录，
// 会让生产环境备份静默失效。
func TestBackupDataScriptPathDefaultIsProduction(t *testing.T) {
	if backupDataScriptPathDefault != "/opt/nas/scripts/backup-data.sh" {
		t.Fatalf("默认备份脚本路径被改动: %q", backupDataScriptPathDefault)
	}
}
