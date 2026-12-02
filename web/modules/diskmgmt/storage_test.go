package diskmgmt

import (
	"fmt"
	"os/exec"
	"testing"
)

// realExitError 执行一个真实会以非零状态退出的命令，返回该命令产生的
// 真正 *exec.ExitError（而非手写的 fmt.Errorf 占位错误）。用于区分
// 「命令真的跑过、只是退出码非 0」与「命令根本没跑起来/探测器本身故障」
// 两类错误——battle 2-itemB 的核心区分点。
func realExitError(t *testing.T) error {
	t.Helper()
	err := exec.Command("false").Run()
	if err == nil {
		t.Fatal("exec.Command(\"false\").Run() 未返回 error，测试环境异常")
	}
	if _, ok := err.(*exec.ExitError); !ok {
		t.Fatalf("预期 *exec.ExitError，got %T: %v", err, err)
	}
	return err
}

// realExitErrorWithStderr 构造一个真实的 *exec.ExitError，并把其 Stderr 字段
// 覆盖为指定内容，模拟 findmnt 在不同失败场景下的真实输出形态：
//   - 正常"未挂载/路径不存在"：findmnt 静默退出 1，stderr 为空（见
//     findmntTargetOrFailClosed 上方注释对实测行为的记录）。
//   - 权限拒绝/参数错误/其它真实错误：findmnt 会把诊断文本写到 stderr
//     （如 "Permission denied"、"未识别的选项"/"unknown option"），
//     此时即便 error 类型仍是 *exec.ExitError，也不能当作"未挂载"放行。
//
// 必须用真实 *exec.ExitError 类型（而非自定义 error）构造，否则
// findmntTargetOrFailClosed 里的类型断言/错误检查测不到生产代码实际会走的路径
// （同 config_sync_errors_test.go 的 fakeExitErrorWithStderr 先例）。
func realExitErrorWithStderr(t *testing.T, stderr string) error {
	t.Helper()
	exitErr, ok := realExitError(t).(*exec.ExitError)
	if !ok {
		t.Fatalf("realExitError 未返回 *exec.ExitError")
	}
	exitErr.Stderr = []byte(stderr)
	return exitErr
}

// Item 1/2 回归：isSystemDisk/isDiskInUse 的底层探测命令（findmnt/pvs/cat
// mdstat/lsblk）一旦返回 error，此前用 `out, _ := ...` 丢弃错误、直接按空
// 输出继续判断——探测失败等同于"认为是空闲盘"，属于失败开放（fail-open）。
// 现在任一探测命令出错都必须 fail-closed：isSystemDisk 返回 true（当作系统
// 盘拒绝），isDiskInUse 返回 true（当作已占用拒绝），防止在探测异常时误判
// 成"安全可擦除"而继续 wipefs/pvcreate。

func withStubExecOutputErr(t *testing.T, failNames map[string]error) {
	t.Helper()
	origExec := sudoExecFn
	origOutput := sudoOutputFn
	origExecOutput := execOutputFn
	run := func(name string, args ...string) (string, error) {
		if err, ok := failNames[name]; ok {
			return "", err
		}
		return "", nil
	}
	sudoExecFn = run
	sudoOutputFn = run
	execOutputFn = run
	t.Cleanup(func() {
		sudoExecFn = origExec
		sudoOutputFn = origOutput
		execOutputFn = origExecOutput
	})
}

func TestIsSystemDiskFailsClosedOnProbeError(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		"findmnt": fmt.Errorf("findmnt: device or resource busy"),
	})
	if !isSystemDisk("/dev/sdx") {
		t.Error("findmnt 探测出错时 isSystemDisk 应 fail-closed 返回 true，got false")
	}
}

// 批次2-itemB 回归：findmnt 对"设备未挂载/分区不存在"这种正常状态，退出码
// 是非 0（man findmnt："exit value is ... 1 on any error (e.g. ... the
// device path or mountpoint does not exist)"）——这是命令真的跑起来了、
// 只是没有东西可显示，不是探测器本身故障。isSystemDisk 此前把这种真实
// *exec.ExitError 和"findmnt 根本跑不起来"一视同仁，统统 fail-closed 返回
// true，导致所有未挂载的主设备和不存在的分区号都被误判成系统盘拒绝——
// 真正空闲、可以继续走 isDiskInUse 检查的盘也进不去。
//
// 本用例：主设备 findmnt 返回真实 *exec.ExitError（模拟"未挂载"），且所有
// 分区号探测同样返回真实 *exec.ExitError（模拟"分区不存在"）——这是一块
// 完全空闲、未挂载任何东西的盘，isSystemDisk 应返回 false，允许继续走后续
// isDiskInUse 等检查，而不是在这一步就被拒绝。
func TestIsSystemDiskAllowsProceedingWhenFindmntExitsNonZeroForUnmounted(t *testing.T) {
	exitErr := realExitError(t)
	withStubExecOutputErr(t, map[string]error{
		"findmnt": exitErr,
	})
	if isSystemDisk("/dev/sdx") {
		t.Error("findmnt 对未挂载设备/不存在分区返回真实 *exec.ExitError 时，isSystemDisk 应返回 false（允许继续检查），got true")
	}
}

// 批次2-itemB 回归：findmnt 命令本身不可用/权限异常等真正的探测器故障
// （非 *exec.ExitError，如 exec.Command 构造/启动阶段失败）仍必须
// fail-closed——这类错误无法区分"未挂载"与"故障"，继续判断是不安全的。
func TestIsSystemDiskFailsClosedWhenFindmntTrulyUnavailable(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		"findmnt": fmt.Errorf("exec: \"findmnt\": executable file not found in $PATH"),
	})
	if !isSystemDisk("/dev/sdx") {
		t.Error("findmnt 命令本身不可用时 isSystemDisk 应仍然 fail-closed 返回 true，got false")
	}
}

// 批次2-itemB-fix2 回归：findmnt 返回的 *exec.ExitError 不能一概当作"未挂载"
// 放行——权限拒绝、参数错误等真实错误同样以 *exec.ExitError 的形态出现（命令
// 确实跑起来了，只是因为权限/参数问题以非 0 退出），此前的实现只看错误类型
// 不看 stderr 内容，会把这些真实错误误判成"未挂载"而继续判断，安全边界不够。
// 下面三个用例覆盖：权限拒绝、未识别选项（参数错误）、英文/本地化权限文案。

func TestIsSystemDiskFailsClosedWhenFindmntPermissionDenied(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		"findmnt": realExitErrorWithStderr(t, "findmnt: cannot open /proc/self/mountinfo: Permission denied\n"),
	})
	if !isSystemDisk("/dev/sdx") {
		t.Error("findmnt 因权限拒绝以 *exec.ExitError 退出时 isSystemDisk 应 fail-closed 返回 true，got false")
	}
}

func TestIsSystemDiskFailsClosedWhenFindmntUnrecognizedOption(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		"findmnt": realExitErrorWithStderr(t, "findmnt: unknown option '--bogus'\nTry 'findmnt --help' for more information.\n"),
	})
	if !isSystemDisk("/dev/sdx") {
		t.Error("findmnt 因参数错误以 *exec.ExitError 退出时 isSystemDisk 应 fail-closed 返回 true，got false")
	}
}

func TestIsSystemDiskFailsClosedWhenFindmntStderrNonEmptyOtherError(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		// 任意非空 stderr 文案，不在"已知安全放行"白名单内，都必须 fail-closed，
		// 不能把放行面扩大成"只要是 *exec.ExitError 就放行减去几个已知坏文案"。
		"findmnt": realExitErrorWithStderr(t, "findmnt: internal error: unexpected state\n"),
	})
	if !isSystemDisk("/dev/sdx") {
		t.Error("findmnt 返回非空 stderr 的 *exec.ExitError 时 isSystemDisk 应 fail-closed 返回 true，got false")
	}
}

// 确认"真正未挂载/不存在"这一安全放行场景的典型特征——findmnt 静默退出 1，
// stderr 为空——继续被正确识别为可放行，不因本次收紧而被误杀。
func TestIsSystemDiskAllowsProceedingWhenFindmntExitsNonZeroWithEmptyStderr(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		"findmnt": realExitErrorWithStderr(t, ""),
	})
	if isSystemDisk("/dev/sdx") {
		t.Error("findmnt 静默退出1（stderr 为空，真实未挂载场景）时 isSystemDisk 应允许继续检查，got true")
	}
}

func TestIsDiskInUseFailsClosedOnPvsProbeError(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		"/usr/sbin/pvs": fmt.Errorf("pvs: read failed"),
	})
	if !isDiskInUse("/dev/sdx") {
		t.Error("pvs 探测出错时 isDiskInUse 应 fail-closed 返回 true，got false")
	}
}

func TestIsDiskInUseFailsClosedOnMdstatProbeError(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		"cat": fmt.Errorf("cat: /proc/mdstat: permission denied"),
	})
	if !isDiskInUse("/dev/sdx") {
		t.Error("mdstat 探测出错时 isDiskInUse 应 fail-closed 返回 true，got false")
	}
}

func TestIsDiskInUseFailsClosedOnLsblkProbeError(t *testing.T) {
	withStubExecOutputErr(t, map[string]error{
		"lsblk": fmt.Errorf("lsblk: device not found"),
	})
	if !isDiskInUse("/dev/sdx") {
		t.Error("lsblk 探测出错时 isDiskInUse 应 fail-closed 返回 true，got false")
	}
}

// TestIsDiskInUsePvsProbeRoutedThroughSeam 确认 isDiskInUse 的 pvs 探测走的是
// sudoOutputFn seam（而非直接调用 common.SudoOutput），这样测试才能用假执行器
// 控制它的返回值——此前 pvs 探测绕开了所有 seam，withStubExec 无法覆盖它
// （见 pool_extend_test.go 的历史注释）。
func TestIsDiskInUsePvsProbeRoutedThroughSeam(t *testing.T) {
	orig := sudoOutputFn
	called := false
	sudoOutputFn = func(name string, args ...string) (string, error) {
		if name == "/usr/sbin/pvs" {
			called = true
			return "/dev/sdx\n", nil
		}
		return "", nil
	}
	t.Cleanup(func() { sudoOutputFn = orig })

	if !isDiskInUse("/dev/sdx") {
		t.Error("pvs 命中 /dev/sdx 时 isDiskInUse 应返回 true")
	}
	if !called {
		t.Error("isDiskInUse 的 pvs 探测未经过 sudoOutputFn seam，无法被测试控制")
	}
}

// Fix 1a：整盘无 FSTYPE 但子分区带文件系统签名（含未挂载）时，父盘不应停留在
// "unused" —— 否则这块盘会被 overview.go 的 FreeDisks 收录，扩容/向导随后对其
// wipefs，造成数据丢失。
func TestClassifyChildPartition(t *testing.T) {
	cases := []struct {
		name           string
		mountpoint     string
		fstype         string
		parentType     string
		wantChildType  string
		wantParentType string
	}{
		{
			name:       "整盘无fs+子分区xfs未挂载_父盘应为data",
			mountpoint: "", fstype: "xfs", parentType: "unused",
			wantChildType: "data", wantParentType: "data",
		},
		{
			name:       "整盘无fs+子分区ext4未挂载_父盘应为data",
			mountpoint: "", fstype: "ext4", parentType: "unused",
			wantChildType: "data", wantParentType: "data",
		},
		{
			name:       "整盘无fs+子分区swap_父盘应为data",
			mountpoint: "", fstype: "swap", parentType: "unused",
			wantChildType: "swap", wantParentType: "data",
		},
		{
			name:       "子分区挂载根_父盘保持system不被覆盖",
			mountpoint: "/", fstype: "ext4", parentType: "unused",
			wantChildType: "system", wantParentType: "system",
		},
		{
			name:       "系统盘上未挂载分区不应把system降级",
			mountpoint: "", fstype: "xfs", parentType: "system",
			wantChildType: "data", wantParentType: "system",
		},
		{
			name:       "系统盘上swap分区不应把system降级",
			mountpoint: "", fstype: "swap", parentType: "system",
			wantChildType: "swap", wantParentType: "system",
		},
		{
			name:       "子分区挂载非系统路径_父盘变data",
			mountpoint: "/data/nas1", fstype: "xfs", parentType: "unused",
			wantChildType: "data", wantParentType: "data",
		},
		{
			name:       "子分区既无挂载点也无fstype_子unused_父不变",
			mountpoint: "", fstype: "", parentType: "unused",
			wantChildType: "unused", wantParentType: "unused",
		},
		{
			name:       "子分区挂boot_父盘变system",
			mountpoint: "/boot", fstype: "ext4", parentType: "unused",
			wantChildType: "system", wantParentType: "system",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gotChild, gotParent := classifyChildPartition(c.mountpoint, c.fstype, c.parentType)
			if gotChild != c.wantChildType || gotParent != c.wantParentType {
				t.Errorf("classifyChildPartition(%q, %q, %q) = (%q, %q), want (%q, %q)",
					c.mountpoint, c.fstype, c.parentType, gotChild, gotParent, c.wantChildType, c.wantParentType)
			}
		})
	}
}

// Fix 1b：hasFstypeSignature 解析 lsblk -n -r -o NAME,FSTYPE 输出，判断设备自身
// 或任一子分区是否带非空 FSTYPE（含 swap）。
func TestHasFstypeSignature(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want bool
	}{
		{
			name: "有xfs分区",
			out:  "sdb\nsdb1 xfs",
			want: true,
		},
		{
			name: "全空",
			out:  "sdb\nsdb1",
			want: false,
		},
		{
			name: "空输出",
			out:  "",
			want: false,
		},
		{
			name: "只有空白行",
			out:  "\n\n",
			want: false,
		},
		{
			name: "设备自身带fstype",
			out:  "sdb xfs",
			want: true,
		},
		{
			name: "swap签名",
			out:  "sdb\nsdb1 swap",
			want: true,
		},
		{
			name: "多子分区其中一个有fs",
			out:  "nvme0n1\nnvme0n1p1\nnvme0n1p2 ext4",
			want: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := hasFstypeSignature(c.out); got != c.want {
				t.Errorf("hasFstypeSignature(%q) = %v, want %v", c.out, got, c.want)
			}
		})
	}
}
