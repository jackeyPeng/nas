package diskmgmt

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// ═══════════════════════════════════════════════════
// batch2 handleReplaceDisk 托管范围校验 + TOCTOU 修复：
//
// 现状问题（根因2）：handleReplaceDisk 在拿锁（common.LockDiskOp）之前只做了
// newDevice 的系统盘/占用检查和 raid0 拒绝，从未验证：
//   a) mdDevice 当前确实是一个真实存在、面板能查到成员的"活的"阵列——
//      mdadm --detail 查询失败时，不能当作"无成员"继续往下执行
//      --fail/--remove/--add 等破坏性命令。
//   b) oldDevice 是否真的是 mdDevice 当前的成员盘——如果不是，对一个不相关
//      的设备执行 mdadm --manage --fail/--remove 没有意义且危险。
//   c) 这些校验必须在拿到锁之后（或锁内重新校验），否则存在 TOCTOU 窗口：
//      校验通过到真正执行 --fail 之间，阵列状态可能已经被另一个并发请求
//      改变（成员已被别的请求替换/移除）。
//
// 这些闸门必须都在 mdadm --manage ... --fail（第一条破坏性命令）之前生效，
// 任一不满足都 fail-closed 拒绝，且不执行任何 mdadm --fail/--remove/--add
// 或 wipefs 命令。
// ═══════════════════════════════════════════════════

// postReplaceDisk 构造一次 handleReplaceDisk 的表单 POST 请求。
func postReplaceDisk(t *testing.T, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/disk/replace", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handleReplaceDisk(rec, req)
	return rec
}

func replaceDiskForm() url.Values {
	form := url.Values{}
	form.Set("md_device", "/dev/md0")
	form.Set("old_device", "/dev/sdb")
	form.Set("new_device", "/dev/sdc")
	form.Set("confirm", "yes")
	return form
}

// noDestructiveMdadmCalls 断言没有任何 mdadm --fail/--remove/--add 或 wipefs
// 命令被执行——用于所有拒绝路径的用例，确保闸门确实挡在第一条破坏性命令
// 之前，而不是挡在中间某一步（那样前面几步已经造成了破坏）。
func noDestructiveMdadmCalls(t *testing.T, stub *stubExec) {
	t.Helper()
	for _, c := range stub.calls {
		if c.name != "/usr/sbin/mdadm" {
			continue
		}
		for _, a := range c.args {
			if a == "--fail" || a == "--remove" || a == "--add" {
				t.Errorf("闸门拒绝后不应执行 mdadm %v", c.args)
			}
		}
	}
	if stub.countCalls("/usr/sbin/wipefs") != 0 {
		t.Error("闸门拒绝后不应执行 wipefs")
	}
}

// TestHandleReplaceDisk_RejectsWhenMdDetailQueryFails 验证：mdadm --detail
// 查询失败时必须 fail-closed 拒绝，不能当作"无成员"继续执行换盘。
func TestHandleReplaceDisk_RejectsWhenMdDetailQueryFails(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/mdadm": {Fn: func(args []string) (string, error) {
			if len(args) > 0 && args[0] == "--detail" {
				return "mdadm: 查询失败", errAny
			}
			return "", nil
		}},
		"/proc/mdstat": {Out: ""},
		"cat":          {Out: ""},
	})

	rec := postReplaceDisk(t, replaceDiskForm())
	if rec.Code == http.StatusOK {
		t.Fatalf("mdadm --detail 查询失败时应 fail-closed 拒绝，got 200, body=%s", rec.Body.String())
	}
	noDestructiveMdadmCalls(t, stub)
}

// TestHandleReplaceDisk_RejectsWhenMemberListEmpty 验证：mdadm --detail 成功
// 但解析不出任何成员盘时必须拒绝，不能当作"该阵列没有需要保护的成员"。
func TestHandleReplaceDisk_RejectsWhenMemberListEmpty(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/mdadm": {Fn: func(args []string) (string, error) {
			if len(args) > 0 && args[0] == "--detail" {
				return "/dev/md0:\n        Version : 1.2\n     Raid Level : raid1\n", nil
			}
			return "", nil
		}},
	})

	rec := postReplaceDisk(t, replaceDiskForm())
	if rec.Code == http.StatusOK {
		t.Fatalf("成员列表为空时应拒绝，got 200, body=%s", rec.Body.String())
	}
	noDestructiveMdadmCalls(t, stub)
}

// TestHandleReplaceDisk_RejectsWhenOldDeviceNotMember 验证：old_device 不在
// mdadm --detail 解析出的当前成员列表里时必须拒绝。
func TestHandleReplaceDisk_RejectsWhenOldDeviceNotMember(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/mdadm": {Fn: func(args []string) (string, error) {
			if len(args) > 0 && args[0] == "--detail" {
				// 阵列当前成员是 sdx/sdy，不包含请求里的 old_device=/dev/sdb
				return "   0   8  16  0  active sync  /dev/sdx\n   1   8  32  1  active sync  /dev/sdy\n", nil
			}
			return "", nil
		}},
	})

	rec := postReplaceDisk(t, replaceDiskForm())
	if rec.Code == http.StatusOK {
		t.Fatalf("old_device 不是当前成员时应拒绝，got 200, body=%s", rec.Body.String())
	}
	noDestructiveMdadmCalls(t, stub)
}

// TestHandleReplaceDisk_RejectsWhenPermissionDetectionFails 验证：newDevice
// 的系统盘/占用检测本身依赖的底层查询失败时（权限问题等）必须 fail-closed
// 拒绝，不能把探测失败当成"不是系统盘/未被占用"。isSystemDisk/isDiskInUse
// 内部已经各自 fail-closed（见 storage.go），这里验证 handleReplaceDisk 整体
// 行为：pvs 查询失败 → isDiskInUse 返回 true → 拒绝。
func TestHandleReplaceDisk_RejectsWhenPermissionDetectionFails(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "pvs: 权限不足", Err: errAny},
	})

	rec := postReplaceDisk(t, replaceDiskForm())
	if rec.Code == http.StatusOK {
		t.Fatalf("底层占用检测失败时应 fail-closed 拒绝，got 200, body=%s", rec.Body.String())
	}
	noDestructiveMdadmCalls(t, stub)
}

// TestHandleReplaceDisk_SucceedsForLegitimateManagedArray 验证：合法场景——
// 阵列可查询、old_device 确实是当前成员、md_device 确实是面板纳管池——闸门
// 不应误拦正常换盘流程。用 withFakeLivePoolByDevice 注入 findLivePoolByDeviceFn，
// 绕开 buildStorageOverview() 的真实探测链（同 pool_test.go 的 withFakeLivePool
// 既有模式）。
func TestHandleReplaceDisk_SucceedsForLegitimateManagedArray(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/mdadm": {Fn: func(args []string) (string, error) {
			if len(args) > 0 && args[0] == "--detail" {
				return "   0   8  16  0  active sync  /dev/sdb\n   1   8  32  1  active sync  /dev/sdy\n", nil
			}
			return "", nil
		}},
	})
	withNoopSleep(t)
	withFakeLivePoolByDevice(t, PoolSummary{Type: "raid1", Device: "/dev/md0"})

	rec := postReplaceDisk(t, replaceDiskForm())
	if rec.Code != http.StatusOK {
		t.Fatalf("合法托管阵列换盘应成功，got %d, body=%s", rec.Code, rec.Body.String())
	}
	if !stub.wasCalledWith("/usr/sbin/mdadm", "--manage", "/dev/md0", "--fail", "/dev/sdb") {
		t.Error("合法场景应执行 mdadm --fail")
	}
	if !stub.wasCalledWith("/usr/sbin/mdadm", "--manage", "/dev/md0", "--remove", "/dev/sdb") {
		t.Error("合法场景应执行 mdadm --remove")
	}
	if !stub.wasCalledWith("/usr/sbin/mdadm", "--manage", "/dev/md0", "--add", "/dev/sdc") {
		t.Error("合法场景应执行 mdadm --add")
	}
}

// withFakeLivePoolByDevice 把 findLivePoolByDeviceFn 替换为固定返回
// (pool, true)（仅当请求设备匹配时），绕开 buildStorageOverview() 的真实
// df/lsblk/mdadm 探测链。t.Cleanup 还原原始值（默认实现，行为与生产一致）。
func withFakeLivePoolByDevice(t *testing.T, pool PoolSummary) {
	t.Helper()
	orig := findLivePoolByDeviceFn
	findLivePoolByDeviceFn = func(poolDevice string) (PoolSummary, bool) {
		if poolDevice == pool.Device {
			return pool, true
		}
		return PoolSummary{}, false
	}
	t.Cleanup(func() { findLivePoolByDeviceFn = orig })
}

// TestHandleReplaceDisk_RejectsWhenMdDeviceNotManagedPool 验证根因2核心场景：
// mdadm --detail 对 md_device 查询成功、old_device 也确实是其当前成员——但
// md_device 本身不属于面板纳管池列表（例如：阵列存在于系统中，但不是通过
// 面板创建/纳管，没有对应的 /data 挂载点）。只用 mdadm --detail 无法证明
// "纳管归属"，必须额外验证 md_device 在 findLivePoolByDeviceFn 返回的纳管
// 池列表中，否则 fail-closed 拒绝，且不得执行任何破坏性命令。
func TestHandleReplaceDisk_RejectsWhenMdDeviceNotManagedPool(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/mdadm": {Fn: func(args []string) (string, error) {
			if len(args) > 0 && args[0] == "--detail" {
				return "   0   8  16  0  active sync  /dev/sdb\n   1   8  32  1  active sync  /dev/sdy\n", nil
			}
			return "", nil
		}},
	})
	withNoopSleep(t)
	// 纳管池列表里只有 /dev/md1，请求的 /dev/md0 不在其中——未纳管阵列。
	withFakeLivePoolByDevice(t, PoolSummary{Type: "raid1", Device: "/dev/md1"})

	rec := postReplaceDisk(t, replaceDiskForm())
	if rec.Code == http.StatusOK {
		t.Fatalf("md_device 不属于面板纳管池时应 fail-closed 拒绝，got 200, body=%s", rec.Body.String())
	}
	noDestructiveMdadmCalls(t, stub)
}
