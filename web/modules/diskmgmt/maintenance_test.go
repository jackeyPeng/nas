package diskmgmt

import (
	"errors"
	"strings"
	"testing"
)

// TestWipeReplacementDisk_ReturnsWipefsFailure 是 item 3 的核心回归：换盘流程里
// `common.SudoExec("/usr/sbin/wipefs", "-a", newDevice)` 此前直接丢弃返回值，
// 不管新盘签名有没有真的擦掉，handleReplaceDisk 都会继续往下走到 mdadm --add，
// 把带旧签名/旧超级块的盘加入阵列。现在 wipefs 失败必须被如实返回，不能悄悄吞掉。
func TestWipeReplacementDisk_ReturnsWipefsFailure(t *testing.T) {
	orig := sudoExecFn
	sudoExecFn = func(name string, args ...string) (string, error) {
		if name != "/usr/sbin/wipefs" {
			t.Fatalf("command = %q, want /usr/sbin/wipefs", name)
		}
		if len(args) != 2 || args[0] != "-a" || args[1] != "/dev/sdb1" {
			t.Fatalf("args = %v, want [-a /dev/sdb1]", args)
		}
		return "wipefs: 设备忙", errors.New("设备忙")
	}
	t.Cleanup(func() { sudoExecFn = orig })

	err := wipeReplacementDisk("/dev/sdb1")
	if err == nil {
		t.Fatal("err = nil, want wipefs 失败被传播")
	}
	if !strings.Contains(err.Error(), "设备忙") {
		t.Errorf("err = %v, 应包含真实失败原因", err)
	}
}

func TestWipeReplacementDisk_SuccessReturnsNilError(t *testing.T) {
	orig := sudoExecFn
	sudoExecFn = func(name string, args ...string) (string, error) {
		return "", nil
	}
	t.Cleanup(func() { sudoExecFn = orig })

	if err := wipeReplacementDisk("/dev/sdb1"); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}
