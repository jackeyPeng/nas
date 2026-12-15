package filemgmt

import (
	"os"
	"path/filepath"
	"testing"

	"nas-panel/common"
)

// TestMain 把 ApplyHomeACL 的脚本路径固定到不存在的临时路径。真实脚本只存在于
// 已部署机器（/opt/nas/scripts/nas-home-acl.sh），本包多个用例会走到 ApplyHomeACL：
// 不固定路径的话，开发机上它失败、测试机上它经 sudo 真执行，两条分支不同。
func TestMain(m *testing.M) {
	restore := common.SetHomeACLScriptForTest(filepath.Join(os.TempDir(), "nas-test-absent-home-acl.sh"))
	code := m.Run()
	restore()
	os.Exit(code)
}
