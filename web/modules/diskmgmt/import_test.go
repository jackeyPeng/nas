package diskmgmt

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ═══════════════════════════════════════════════════
// batch2 handleImportPool 安全前置校验：
//
// 现状问题（根因1）：handleImportPool 在执行 vgchange -ay（首个有系统效果的
// 命令）之前，完全不校验：
//   a) 请求携带的 vg_name 是否真的在 detectImportablePools() 返回的「可导入」
//      列表里——磁盘上存在某个 VG 不等于它是"未挂载、可安全导入"的 VG，面板
//      不应该对任意叫得出名字的卷组执行 vgchange/mount。
//   b) 目标 VG 的逻辑卷是否唯一——VG 内有多个 LV 时代码只是"取第一个"
//      （for 循环 break），哪个 LV 被导入全凭 lvs 输出顺序，是歧义操作。
//   c) /data/nas1 是否已经被挂载——已占用的挂载点上再 mount 一次会产生
//      双重挂载/覆盖现有挂载的风险。
//
// 这三道闸门必须都在 vgchange -ay 之前生效，任一不满足都 fail-closed 拒绝，
// 且不执行任何系统变更命令。
// ═══════════════════════════════════════════════════

// postImportPool 构造一次 handleImportPool 的表单 POST 请求。
func postImportPool(t *testing.T, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/disk/import/pool", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handleImportPool(rec, req)
	return rec
}

// TestHandleImportPool_RejectsWhenVGNotInImportableList 验证：vg_name 不在
// detectImportablePools() 真实返回的可导入列表里时必须拒绝，不能执行
// vgchange/mount 等任何系统变更命令。
func TestHandleImportPool_RejectsWhenVGNotInImportableList(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		// pvs 探测：只有 vg_other 这个卷组，vg_nas 根本不存在
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_other\n"},
		"/usr/sbin/lvs": {Out: "  data  /dev/vg_other/data\n"},
		"df":            {Out: "Filesystem Size Used Avail Use% Mounted\n"},
	})

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("vg_name 不在可导入列表里时应拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("/usr/sbin/vgchange") != 0 {
		t.Error("vg_name 不在可导入列表时不应执行 vgchange")
	}
	if stub.countCalls("mount") != 0 {
		t.Error("vg_name 不在可导入列表时不应执行 mount")
	}
}

// TestHandleImportPool_RejectsWhenImportableListProbeFails 验证：探测可导入
// 列表所需的 pvs 查询本身失败时必须 fail-closed 拒绝，不能当作"列表为空"
// 或"VG 不存在"的确定状态继续执行。
func TestHandleImportPool_RejectsWhenImportableListProbeFails(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "pvs: 设备或资源忙", Err: errAny},
	})

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("pvs 探测失败时应 fail-closed 拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("/usr/sbin/vgchange") != 0 {
		t.Error("pvs 探测失败时不应执行 vgchange")
	}
}

// TestHandleImportPool_RejectsWhenLVAmbiguous 验证：目标 VG 存在但解析出
// 多个（歧义的）LV 时必须拒绝，不能静默取"第一个"继续挂载。
func TestHandleImportPool_RejectsWhenLVAmbiguous(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_nas\n"},
		"/usr/sbin/lvs": {Fn: func(args []string) (string, error) {
			// detectImportablePools 按 vg 调用一次（不带 vg 过滤之外的参数），
			// handleImportPool 内部再按 vgName 查一次——两处都应该看到同一个
			// VG 下有两个 LV：data、data2。
			return "  data  /dev/vg_nas/data\n  data2  /dev/vg_nas/data2\n", nil
		}},
		"df": {Out: "Filesystem Size Used Avail Use% Mounted\n"},
	})

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("VG 下有多个歧义 LV 时应拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("mount") != 0 {
		t.Error("LV 歧义时不应执行 mount")
	}
	if stub.countCalls("vgchange") != 0 && stub.countCalls("/usr/sbin/vgchange") != 0 {
		t.Error("LV 歧义时不应执行 vgchange")
	}
}

// TestHandleImportPool_RejectsWhenMountPointAlreadyMounted 验证：/data/nas1
// 已经被挂载时必须拒绝，不能在已占用的挂载点上再次 mount。
func TestHandleImportPool_RejectsWhenMountPointAlreadyMounted(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_nas\n"},
		"/usr/sbin/lvs": {Out: "  data  /dev/vg_nas/data\n"},
		"df":            {Out: "Filesystem Size Used Avail Use% Mounted\n"},
		"findmnt": {Fn: func(args []string) (string, error) {
			// findmntTargetOrFailClosed("findmnt","-n","-o","TARGET", device)
			// 这里模拟 /data/nas1 已经挂载着另一个设备。
			for _, a := range args {
				if a == "/data/nas1" {
					return "/data/nas1", nil
				}
			}
			return "", nil
		}},
	})

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("/data/nas1 已挂载时应拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("mount") != 0 {
		t.Error("/data/nas1 已挂载时不应再次执行 mount")
	}
	if stub.countCalls("/usr/sbin/vgchange") != 0 {
		t.Error("/data/nas1 已挂载时不应执行 vgchange（闸门必须在第一条变更命令之前）")
	}
}

// TestHandleImportPool_RejectsWhenMountCheckProbeFails 验证：/data/nas1 是否
// 已挂载的 findmnt 探测本身失败（非"未挂载"的空 stderr 退出）时必须
// fail-closed 拒绝，不能把任意探测错误当成"未挂载"处理。
func TestHandleImportPool_RejectsWhenMountCheckProbeFails(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_nas\n"},
		"/usr/sbin/lvs": {Out: "  data  /dev/vg_nas/data\n"},
		"df":            {Out: "Filesystem Size Used Avail Use% Mounted\n"},
		"findmnt":       {Out: "findmnt: 权限不足", Err: errAny},
	})

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("findmnt 探测失败时应 fail-closed 拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("mount") != 0 {
		t.Error("findmnt 探测失败时不应执行 mount")
	}
}

// TestHandleImportPool_ReportsPrjquotaRemountFailure 验证：xfs 场景下
// `mount -o remount,prjquota` 失败时必须在响应里如实报告失败/警告，不能
// 吞掉错误后仍回复"存储池已导入并挂载到..."这种与实际不符的假成功。
func TestHandleImportPool_ReportsPrjquotaRemountFailure(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_nas\n"},
		"/usr/sbin/lvs": {Out: "  data  /dev/vg_nas/data\n"},
		"df":            {Out: "Filesystem Size Used Avail Use% Mounted\n"},
		"findmnt": {Fn: func(args []string) (string, error) {
			if len(args) > 0 && args[len(args)-1] == "FSTYPE" {
				return "xfs", nil
			}
			for _, a := range args {
				if a == "FSTYPE" {
					return "xfs", nil
				}
			}
			return "", nil
		}},
		"mount": {Fn: func(args []string) (string, error) {
			for _, a := range args {
				if a == "remount,prjquota" {
					return "mount: 权限不足，无法 remount", errAny
				}
			}
			return "", nil
		}},
		"blkid": {Out: "11111111-2222-3333-4444-555555555555"},
	})

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code != http.StatusOK {
		t.Fatalf("mount 成功、仅 remount prjquota 失败时主流程应仍返回200（非破坏性，已挂载的事实不应回滚），got %d, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "prjquota") && !strings.Contains(rec.Body.String(), "quota") {
		t.Errorf("remount prjquota 失败时响应应如实包含相关警告信息，got body=%s", rec.Body.String())
	}
	_ = stub
}

// TestDetectImportablePoolsOrFailClosed_FailsClosedWhenPerVGLvsErrors 验证
// 根因1d：detectImportablePoolsOrFailClosed 按 VG 循环查询 lvs 时，若某个
// VG 的 lvs 查询本身失败（而不是"该 VG 下没有 LV"），此前错误被
// `lvsOut, _ := sudoOutputFn(...)` 直接丢弃，该 VG 静默贡献 0 条结果，
// 导致可导入列表"看起来完整"但实际漏掉了这个 VG（或者更隐蔽地漏掉了
// 这个 VG 下某条本应存在的 LV）——调用方拿到一个不完整但 probeFailed=false
// 的列表，无法区分"这个 VG 确实没有可导入的 LV"与"查询失败、数据不可信"。
// 必须整体 fail-closed：任一 VG 的 lvs 查询失败，整个探测判定为失败。
func TestDetectImportablePoolsOrFailClosed_FailsClosedWhenPerVGLvsErrors(t *testing.T) {
	withStubExec(t, map[string]cmdResponse{
		// 两个 VG：vg_nas（目标）和 vg_other（lvs 查询会失败）。
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_nas\n  /dev/sdc  vg_other\n"},
		"/usr/sbin/lvs": {Fn: func(args []string) (string, error) {
			for _, a := range args {
				if a == "vg_other" {
					return "lvs: 查询失败", errAny
				}
			}
			return "  data  /dev/vg_nas/data\n", nil
		}},
		"df": {Out: "Filesystem Size Used Avail Use% Mounted\n"},
	})

	pools, probeFailed := detectImportablePoolsOrFailClosed()
	if !probeFailed {
		t.Fatalf("某个 VG 的 lvs 查询失败时应整体 probeFailed=true，got false, pools=%v", pools)
	}
	if len(pools) != 0 {
		t.Errorf("probeFailed=true 时返回的池列表应为空，got %v", pools)
	}
}

// TestHandleImportPool_RejectsWhenOtherVGLvsProbeFails 验证端到端行为：即使
// 请求的 vg_name（vg_nas）本身的 lvs 查询会成功，只要可导入列表探测过程中
// 任意一个 VG（这里是 vg_other）的 lvs 查询失败，handleImportPool 也必须
// fail-closed 拒绝整个导入请求，不执行 vgchange/mount——因为此时
// detectImportablePoolsOrFailClosed 返回的列表本身不可信，不能作为
// "vg_nas 确实在可导入列表里"的证据。
func TestHandleImportPool_RejectsWhenOtherVGLvsProbeFails(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_nas\n  /dev/sdc  vg_other\n"},
		"/usr/sbin/lvs": {Fn: func(args []string) (string, error) {
			for _, a := range args {
				if a == "vg_other" {
					return "lvs: 查询失败", errAny
				}
			}
			return "  data  /dev/vg_nas/data\n", nil
		}},
		"df": {Out: "Filesystem Size Used Avail Use% Mounted\n"},
	})

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code == http.StatusOK {
		t.Fatalf("可导入列表探测过程中任一 VG 的 lvs 查询失败时应 fail-closed 拒绝，got 200, body=%s", rec.Body.String())
	}
	if stub.countCalls("/usr/sbin/vgchange") != 0 {
		t.Error("lvs 探测失败时不应执行 vgchange")
	}
	if stub.countCalls("mount") != 0 {
		t.Error("lvs 探测失败时不应执行 mount")
	}
}

// ═══════════════════════════════════════════════════
// 批次2-根因3：rebuildFoldersFromDisk 元数据重建静默吞错
//
// 现状问题：rebuildFoldersFromDisk 返回 void，os.ReadDir 失败直接 return
// （无任何信号），且循环内每次 SyncFolderMeta 调用的返回值被完全丢弃——
// 哪怕某个/所有目录的元数据写入失败，handleImportPool 依然无条件走到
// "存储池已导入并挂载到..." 成功响应、emit storage.pool_imported 成功
// 事件。挂载本身可能确实成功了，但"共享文件夹元数据已重建"这件事在部分/
// 全部失败时被谎报为成功——用户会看到挂载点却看不到任何共享文件夹，且
// 响应/事件都显示"成功"，没有任何线索指向元数据重建失败。
//
// 修复要求：rebuildFoldersFromDisk 必须返回扫描错误/每条元数据写入失败的
// 信息；handleImportPool 必须将其汇入响应（警告字段，遵循既有 quotaWarning/
// fstabWarning/syncWarning 模式），且元数据重建部分/全部失败时不能 emit
// 代表"完全成功"的事件、响应必须如实反映挂载点真实状态。
// ═══════════════════════════════════════════════════

// TestHandleImportPool_ReportsFolderScanFailure 验证：rebuildFoldersFromDisk
// 对挂载点的 os.ReadDir 扫描失败时，响应必须显式报告这一失败（不能悄悄
// 丢弃后仍报告"已导入"且不带任何警告）。挂载本身已经成功（非破坏性事实
// 不回滚），但元数据重建失败必须对调用方可见。
func TestHandleImportPool_ReportsFolderScanFailure(t *testing.T) {
	// 目标挂载点是一个不存在/不可读的路径，强制 os.ReadDir 失败——用唯一的
	// 临时子路径代替真实常量挂载点 "/data/nas1"，避免依赖/碰触真实系统路径。
	// rebuildFoldersFromDisk 直接以 mountPoint 作为参数调用，handleImportPool
	// 内部该参数固定为 "/data/nas1"，这里改用单元级测试直接调用该函数验证
	// 返回值；端到端响应层的可见性由下面的失败注入 syncFolderMetaFn 用例覆盖。
	err := rebuildFoldersFromDisk("/nonexistent-path-for-test-" + t.Name())
	if err == nil {
		t.Fatal("挂载点扫描失败（os.ReadDir 出错）时 rebuildFoldersFromDisk 必须返回非 nil error，不能静默吞掉")
	}
}

// withFakeSyncFolderMeta 把 syncFolderMetaFn 替换为对指定文件夹名返回固定
// 失败、其余正常成功的假实现，用于驱动 rebuildFoldersFromDisk 的部分失败
// 路径，不依赖真实全局 sqlite 单例连接。
func withFakeSyncFolderMeta(t *testing.T, failNames map[string]bool) {
	t.Helper()
	orig := syncFolderMetaFn
	syncFolderMetaFn = func(m FolderMeta) error {
		if failNames[m.Name] {
			return errAny
		}
		return nil
	}
	t.Cleanup(func() { syncFolderMetaFn = orig })
}

// withFakeSyncFolderMetaFailAll 把 syncFolderMetaFn 替换为对任意文件夹名都
// 返回失败的假实现。用于端到端测试里驱动 rebuildFoldersFromDisk 走部分
// 失败路径时，不依赖"某个固定名字的子目录真实存在于 /data/nas1"这种随
// 宿主机状态漂移的假设——只要扫描到的目录不为空，就必然触发失败。
func withFakeSyncFolderMetaFailAll(t *testing.T) {
	t.Helper()
	orig := syncFolderMetaFn
	syncFolderMetaFn = func(m FolderMeta) error { return errAny }
	t.Cleanup(func() { syncFolderMetaFn = orig })
}

// TestRebuildFoldersFromDisk_ReportsPerFolderMetaWriteFailure 验证：扫描本身
// 成功，但某个目录的 SyncFolderMeta 写入失败时，rebuildFoldersFromDisk 必须
// 返回能体现"部分失败"的错误，不能让调用方以为全部目录都重建成功。
func TestRebuildFoldersFromDisk_ReportsPerFolderMetaWriteFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "public"), 0o755); err != nil {
		t.Fatalf("创建测试目录失败: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "alice"), 0o755); err != nil {
		t.Fatalf("创建测试目录失败: %v", err)
	}

	withFakeSyncFolderMeta(t, map[string]bool{"alice": true})

	err := rebuildFoldersFromDisk(dir)
	if err == nil {
		t.Fatal("alice 目录的元数据写入失败时 rebuildFoldersFromDisk 必须返回非 nil error，不能静默吞掉")
	}
}

// TestRebuildFoldersFromDisk_SucceedsWhenAllMetaWritesOK 验证：扫描成功、
// 所有目录的元数据写入也都成功时，不应误报失败（避免 fail-closed 修复
// 变成 fail-always）。
func TestRebuildFoldersFromDisk_SucceedsWhenAllMetaWritesOK(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "public"), 0o755); err != nil {
		t.Fatalf("创建测试目录失败: %v", err)
	}

	withFakeSyncFolderMeta(t, map[string]bool{})

	if err := rebuildFoldersFromDisk(dir); err != nil {
		t.Fatalf("所有元数据写入成功时不应返回 error, got %v", err)
	}
}

// TestHandleImportPool_ReportsPartialFolderMetaFailure 端到端验证：导入
// 流程中 rebuildFoldersFromDisk 的某个目录元数据写入失败时，响应必须包含
// 相应警告（与 quotaWarning/fstabWarning/syncWarning 同款模式），不能让
// "存储池已导入并挂载到..." 的响应看起来毫无保留地成功。
func TestHandleImportPool_ReportsPartialFolderMetaFailure(t *testing.T) {
	mountPoint := "/data/nas1"
	// 导入流程里 mount 命令本身被 stub 掉，不会真的挂载，但
	// rebuildFoldersFromDisk 对 mountPoint 的 os.ReadDir 是真实系统调用——
	// /data/nas1 在不同测试机上可能不存在、为空，或已经有不可预知名字的
	// 真实子目录（开发机上恰好有一个与测试假设的名字不同的目录）。不能
	// 依赖"某个固定名字的子目录存在"来驱动失败路径，否则测试行为随宿主机
	// 状态漂移。syncFolderMetaFn 的假实现改为无条件对任意目录名返回失败，
	// 这样只要 /data/nas1 下至少存在一个条目就必然触发部分失败；如果该
	// 路径在测试机上恰好不存在/不可读，扫描本身失败同样属于"部分失败"
	// 大类，断言保持宽松（只要求出现相关警告文案，不区分具体子原因）。
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_nas\n"},
		"/usr/sbin/lvs": {Out: "  data  /dev/vg_nas/data\n"},
		"df":            {Out: "Filesystem Size Used Avail Use% Mounted\n"},
		"findmnt": {Fn: func(args []string) (string, error) {
			for _, a := range args {
				if a == "FSTYPE" {
					return "xfs", nil
				}
			}
			return "", nil
		}},
		"blkid": {Out: "11111111-2222-3333-4444-555555555555"},
	})
	withFakeSyncFolderMetaFailAll(t)
	_ = mountPoint

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code != http.StatusOK {
		t.Fatalf("元数据部分失败时主流程应仍返回200（挂载本身非破坏性，不回滚），got %d, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "warning") {
		t.Errorf("元数据重建失败（扫描失败或 SyncFolderMeta 失败）时响应必须包含 warning 字段，got body=%s", rec.Body.String())
	}
	_ = stub
}

// TestHandleImportPool_SucceedsForLegitimateImportableVG 验证：合法场景——
// VG 在可导入列表里、LV 唯一、/data/nas1 未挂载——闸门不应误拦正常导入
// （避免 fail-closed 修复变成 fail-always）。
func TestHandleImportPool_SucceedsForLegitimateImportableVG(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{
		"/usr/sbin/pvs": {Out: "  /dev/sdb  vg_nas\n"},
		"/usr/sbin/lvs": {Out: "  data  /dev/vg_nas/data\n"},
		"df":            {Out: "Filesystem Size Used Avail Use% Mounted\n"},
		"findmnt": {Fn: func(args []string) (string, error) {
			for _, a := range args {
				if a == "FSTYPE" {
					return "xfs", nil
				}
			}
			return "", nil
		}},
		"blkid": {Out: "11111111-2222-3333-4444-555555555555"},
	})

	form := url.Values{}
	form.Set("vg_name", "vg_nas")
	form.Set("confirm", "yes")

	rec := postImportPool(t, form)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法可导入 VG 应成功导入，got %d, body=%s", rec.Code, rec.Body.String())
	}
	if !stub.wasCalledWith("/usr/sbin/vgchange", "-ay", "vg_nas") {
		t.Error("合法场景应执行 vgchange -ay vg_nas")
	}
	if !stub.wasCalledWithPrefix("mount") {
		t.Error("合法场景应执行 mount")
	}
}

// TestWriteFstabUsesSeamsAndNeverTouchesHost 是 2026-12-14 事故的核心回归
// 测试：writeFstab 此前直接调用 common.SudoOutput("cat", "/etc/fstab") +
// common.SafeWriteFile("/etc/fstab", ...)，withStubExec 接管不到这两处
// 调用，go test 在宿主上真实读取/改写了 /etc/fstab。现在 writeFstab 必须
// 全程只经由 sudoOutputFn/safeWriteFileFn 两个 seam 操作 fstab，在
// withStubExec 之下调用它不应产生任何真实宿主副作用：
//  1. 返回值为 nil（stub 对未配置的命令默认放行、写入默认成功）；
//  2. stub 收到过一次 cat /etc/fstab 调用（证明读路径确实走了 seam，
//     而不是跳过读取直接拼内容）；
//  3. stub 恰好记录了一次写入，路径为 "/etc/fstab"，内容包含按 UUID/
//     挂载点/文件系统类型拼出的目标行（证明写路径也走了 seam，且写入
//     内容符合预期格式，而不是写到了别的路径或内容对不上）；
//  4. 没有调用任何 mkdir/mount 等无关命令（writeFstab 本身只应该读写
//     fstab，不应该触发其他系统变更）。
func TestWriteFstabUsesSeamsAndNeverTouchesHost(t *testing.T) {
	stub := withStubExec(t, map[string]cmdResponse{})

	err := writeFstab("11111111-2222-3333-4444-555555555555", "/data/nas1", "xfs")
	if err != nil {
		t.Fatalf("writeFstab 走 seam 时不应返回错误，got %v", err)
	}
	if stub.countCalls("cat") != 1 {
		t.Errorf("应恰好执行一次 cat /etc/fstab，got %d 次; calls=%v", stub.countCalls("cat"), stub.calledNames())
	}
	if !stub.wasCalledWith("cat", "/etc/fstab") {
		t.Error("应执行 cat /etc/fstab 读取既有内容")
	}
	if len(stub.writes) != 1 {
		t.Fatalf("应恰好写入一次，got %d 次写入: %v", len(stub.writes), stub.writes)
	}
	if stub.writes[0].path != "/etc/fstab" {
		t.Errorf("写入路径 = %q, want /etc/fstab", stub.writes[0].path)
	}
	wantLine := "UUID=11111111-2222-3333-4444-555555555555 /data/nas1 xfs defaults,prjquota 0 2"
	if !strings.Contains(stub.writes[0].content, wantLine) {
		t.Errorf("写入内容 = %q, want 包含 %q", stub.writes[0].content, wantLine)
	}
	for _, name := range []string{"mkdir", "mount"} {
		if stub.countCalls(name) != 0 {
			t.Errorf("writeFstab 不应触发 %s，got %d 次", name, stub.countCalls(name))
		}
	}
}
