package diskmgmt

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// 批次2-itemC 回归测试：handlePoolExtend（表单 POST，pool.go）和
// handlePoolExtendStream（SSE，pool_extend.go）都只对请求里的 vg_name 做了
// 语法层面的白名单校验（common.IsValidLVMName），从未验证这个名字真的对应
// 一个当前存活、受管理的卷组——只要字符合法，哪怕 vg_name 是用户编的、
// 系统上根本不存在的名字，handlePoolExtend 一样会继续执行 pvcreate/
// vgextend/lvextend；handlePoolExtendStream 更进一步，连 pvcreate 之前的
// wipefs（清除磁盘签名，不可逆）也会先跑。这与 handlePoolDelete 现有的
// vgs 真实性闸门（pool.go ~614-623，vgsOutputContainsVGName）不一致——
// 删除路径验证了目标 VG 真的存在，扩容路径完全没有。现在两个 handler
// 都必须在任何破坏性命令之前，用同样的 vgs 探测核实 vg_name 真实存在，
// vgs 探测失败或目标 VG 不存在都必须 fail-closed 拒绝，不得继续执行。

// withFakeValidateBlockDevice 把 validateBlockDeviceFn 替换为跳过 os.Stat
// 存在性检查的假实现，仅用于驱动 handlePoolExtend/handlePoolExtendStream
// 走到 vgs 闸门代码（单测环境没有、也不应该创建真实 /dev/sdX 节点）；设备
// 白名单校验本身由 common/validate_test.go 独立覆盖，不是这里的测试目标。
func withFakeValidateBlockDevice(t *testing.T) {
	t.Helper()
	orig := validateBlockDeviceFn
	validateBlockDeviceFn = func(device string) error {
		if device == "" {
			return errAny
		}
		return nil
	}
	t.Cleanup(func() { validateBlockDeviceFn = orig })
}

// withFakeLivePoolByVGName 把 findLivePoolByVGNameFn 替换为固定返回
// (pool, true)（仅当请求 vg_name 匹配 pool.Name 时），绕开
// buildStorageOverview() 的真实 df/lsblk/vgs 探测链。t.Cleanup 还原原始值
// （默认实现，行为与生产一致）。
func withFakeLivePoolByVGName(t *testing.T, pool PoolSummary) {
	t.Helper()
	orig := findLivePoolByVGNameFn
	findLivePoolByVGNameFn = func(vgName string) (PoolSummary, bool) {
		if vgName == pool.Name {
			return pool, true
		}
		return PoolSummary{}, false
	}
	t.Cleanup(func() { findLivePoolByVGNameFn = orig })
}

// postPoolExtend 构造一次 handlePoolExtend 的表单 POST 请求。
func postPoolExtend(t *testing.T, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/disk/pool/extend", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handlePoolExtend(rec, req)
	return rec
}

// TestHandlePoolExtend_RejectsWhenVGNameDoesNotExist 验证：vgs 探测到的
// 卷组列表里根本没有请求携带的 vg_name 时，handlePoolExtend 必须拒绝，
// 且不能执行 pvcreate/vgextend/lvextend 中的任何一条。
func TestHandlePoolExtend_RejectsWhenVGNameDoesNotExist(t *testing.T) {
	withNoopSleep(t)
	withFakeValidateBlockDevice(t)
	stub := withStubExec(t, map[string]cmdResponse{
		"findmnt":       {Fn: findmntResponder(map[string]string{}, "xfs")},
		"/usr/sbin/vgs": {Out: "  vg_other\n"},
	})

	form := url.Values{}
	form.Set("device", "/dev/sdx")
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postPoolExtend(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("vg_name 不在真实 vgs 列表里时应拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("/usr/sbin/pvcreate") != 0 {
		t.Error("vg_name 不存在时不应执行 pvcreate")
	}
	if stub.countCalls("/usr/sbin/vgextend") != 0 {
		t.Error("vg_name 不存在时不应执行 vgextend")
	}
	if stub.countCalls("/usr/sbin/lvextend") != 0 {
		t.Error("vg_name 不存在时不应执行 lvextend")
	}
}

// TestHandlePoolExtend_RejectsWhenVgsProbeFails 验证：vgs 命令本身执行失败
// （探测器故障，无法确认目标 VG 是否存在）时必须 fail-closed 拒绝，不能
// 当作"VG 不存在"或"VG 存在"的任一种确定状态继续执行。
func TestHandlePoolExtend_RejectsWhenVgsProbeFails(t *testing.T) {
	withNoopSleep(t)
	withFakeValidateBlockDevice(t)
	stub := withStubExec(t, map[string]cmdResponse{
		"findmnt":       {Fn: findmntResponder(map[string]string{}, "xfs")},
		"/usr/sbin/vgs": {Out: "vgs: command failed", Err: errAny},
	})

	form := url.Values{}
	form.Set("device", "/dev/sdx")
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postPoolExtend(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("vgs 探测失败时应 fail-closed 拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("/usr/sbin/pvcreate") != 0 {
		t.Error("vgs 探测失败时不应执行 pvcreate")
	}
}

// TestHandlePoolExtend_ProceedsWhenVGNameExists 验证：vg_name 真的在 vgs
// 真实列表里、且属于面板纳管池时，闸门不应误拦正常扩容请求（避免
// fail-closed 修复变成 fail-always）。
func TestHandlePoolExtend_ProceedsWhenVGNameExists(t *testing.T) {
	withNoopSleep(t)
	withFakeValidateBlockDevice(t)
	withFakeLivePoolByVGName(t, PoolSummary{Type: "lvm", Name: "vg_nas", Device: "/dev/vg_nas"})
	stub := withStubExec(t, map[string]cmdResponse{
		"findmnt":       {Fn: findmntResponder(map[string]string{"/dev/vg_nas/data": "/mnt/data"}, "xfs")},
		"/usr/sbin/vgs": {Out: "  vg_nas\n"},
	})

	form := url.Values{}
	form.Set("device", "/dev/sdx")
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postPoolExtend(t, form)
	if rec.Code != http.StatusOK {
		t.Fatalf("vg_name 真实存在时应正常扩容，got %d, body=%s", rec.Code, rec.Body.String())
	}
	if !stub.wasCalledWith("/usr/sbin/pvcreate", "-f", "/dev/sdx") {
		t.Error("vg_name 存在时 pvcreate 应正常执行")
	}
	if !stub.wasCalledWith("/usr/sbin/vgextend", "vg_nas", "/dev/sdx") {
		t.Error("vg_name 存在时 vgextend 应正常执行")
	}
}

// TestHandlePoolExtend_RejectsWhenVGUnmanaged 验证批次2-根因1核心场景：
// vgs 真实查到 vg_name 存在（不是编的名字），但这个卷组不属于面板纳管的
// 存储池（没有对应 /data 挂载点，即"野卷组"）——此前的实现只核实了 vgs
// 存在性，这里必须额外核实 findLivePoolByVGNameFn 能找到它，否则必须
// fail-closed 拒绝，且 pvcreate/vgextend/lvextend 都不能执行。
func TestHandlePoolExtend_RejectsWhenVGUnmanaged(t *testing.T) {
	withNoopSleep(t)
	withFakeValidateBlockDevice(t)
	// 故意不调用 withFakeLivePoolByVGName，让 findLivePoolByVGNameFn 走默认
	// 生产实现——测试环境没有真实 /data 挂载，buildStorageOverview() 必然
	// 返回空池列表，模拟"vgs 存在但未纳管"的野卷组场景。
	stub := withStubExec(t, map[string]cmdResponse{
		"findmnt":       {Fn: findmntResponder(map[string]string{}, "xfs")},
		"/usr/sbin/vgs": {Out: "  vg_nas\n"},
	})

	form := url.Values{}
	form.Set("device", "/dev/sdx")
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postPoolExtend(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("vg_name 存在但未纳管（无对应 /data 挂载）时应拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("/usr/sbin/pvcreate") != 0 {
		t.Error("vg_name 未纳管时不应执行 pvcreate")
	}
	if stub.countCalls("/usr/sbin/vgextend") != 0 {
		t.Error("vg_name 未纳管时不应执行 vgextend")
	}
	if stub.countCalls("/usr/sbin/lvextend") != 0 {
		t.Error("vg_name 未纳管时不应执行 lvextend")
	}
}

// TestHandlePoolExtendStream_RejectsWhenVGNameDoesNotExist 验证流式扩容
// 路径：vg_name 不在真实 vgs 列表里时必须拒绝，且第一条破坏性命令
// wipefs 也不应执行（闸门必须在 wipefs 之前，不仅是 pvcreate 之前）。
func TestHandlePoolExtendStream_RejectsWhenVGNameDoesNotExist(t *testing.T) {
	withNoopSleep(t)
	withFakeValidateBlockDevice(t)
	stub := withStubExec(t, map[string]cmdResponse{
		"findmnt":       {Fn: findmntResponder(map[string]string{}, "xfs")},
		"/usr/sbin/vgs": {Out: "  vg_other\n"},
	})

	req, rec := withSSE("GET", "/api/disk/pool/extend-stream", map[string]string{
		"device":  "/dev/sdx",
		"vg_name": "vg_nas",
		"confirm": "yes",
	})
	handlePoolExtendStream(rec, req)

	events := decodePoolEvents(t, parseSSE(rec.Body.String()))
	last := events[len(events)-1]
	if last.Status != "error" {
		t.Fatalf("vg_name 不存在时应发 error 事件，got last=%+v", last)
	}
	if stub.countCalls("/usr/sbin/wipefs") != 0 {
		t.Error("vg_name 不存在时不应执行 wipefs（闸门必须在第一条破坏性命令之前）")
	}
	if stub.countCalls("/usr/sbin/pvcreate") != 0 {
		t.Error("vg_name 不存在时不应执行 pvcreate")
	}
}

// TestHandlePoolExtendStream_RejectsWhenVGUnmanaged 验证流式扩容路径的
// 批次2-根因1核心场景：vgs 真实查到 vg_name 存在，但不属于面板纳管池
// （无对应 /data 挂载），必须 fail-closed 拒绝，且第一条破坏性命令 wipefs
// 也不能执行。
func TestHandlePoolExtendStream_RejectsWhenVGUnmanaged(t *testing.T) {
	withNoopSleep(t)
	// 同 TestHandlePoolExtend_RejectsWhenVGUnmanaged：故意不注入
	// findLivePoolByVGNameFn 假实现，走默认生产组合（测试环境无真实 /data
	// 挂载 → buildStorageOverview() 空池列表 → 判定为未纳管）。
	stub := withStubExec(t, map[string]cmdResponse{
		"findmnt":       {Fn: findmntResponder(map[string]string{}, "xfs")},
		"/usr/sbin/vgs": {Out: "  vg_nas\n"},
	})

	req, rec := withSSE("GET", "/api/disk/pool/extend-stream", map[string]string{
		"device":  "/dev/sdx",
		"vg_name": "vg_nas",
		"confirm": "yes",
	})
	handlePoolExtendStream(rec, req)

	events := decodePoolEvents(t, parseSSE(rec.Body.String()))
	last := events[len(events)-1]
	if last.Status != "error" {
		t.Fatalf("vg_name 存在但未纳管时应发 error 事件，got last=%+v", last)
	}
	if stub.countCalls("/usr/sbin/wipefs") != 0 {
		t.Error("vg_name 未纳管时不应执行 wipefs（闸门必须在第一条破坏性命令之前）")
	}
	if stub.countCalls("/usr/sbin/pvcreate") != 0 {
		t.Error("vg_name 未纳管时不应执行 pvcreate")
	}
}

// TestHandlePoolExtendStream_RejectsWhenVgsProbeFails 验证流式路径同样对
// vgs 探测失败 fail-closed。
func TestHandlePoolExtendStream_RejectsWhenVgsProbeFails(t *testing.T) {
	withNoopSleep(t)
	withFakeValidateBlockDevice(t)
	stub := withStubExec(t, map[string]cmdResponse{
		"findmnt":       {Fn: findmntResponder(map[string]string{}, "xfs")},
		"/usr/sbin/vgs": {Out: "vgs: command failed", Err: errAny},
	})

	req, rec := withSSE("GET", "/api/disk/pool/extend-stream", map[string]string{
		"device":  "/dev/sdx",
		"vg_name": "vg_nas",
		"confirm": "yes",
	})
	handlePoolExtendStream(rec, req)

	events := decodePoolEvents(t, parseSSE(rec.Body.String()))
	last := events[len(events)-1]
	if last.Status != "error" {
		t.Fatalf("vgs 探测失败时应 fail-closed 发 error 事件，got last=%+v", last)
	}
	if stub.countCalls("/usr/sbin/wipefs") != 0 {
		t.Error("vgs 探测失败时不应执行 wipefs")
	}
}
