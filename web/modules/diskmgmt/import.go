package diskmgmt

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"nas-panel/common"
	"nas-panel/modules/system"
)

// ImportablePool 一个可导入的既有存储池（LVM 卷组）
type ImportablePool struct {
	VGName string   `json:"vg_name"`
	PVs    []string `json:"pvs"`
	Size   string   `json:"size"`
	LVName string   `json:"lv_name"`
	LVPath string   `json:"lv_path"`
	FSType string   `json:"fstype"`
}

// detectImportablePools 扫描 LVM 卷组，返回未被挂载（可导入）的池。
func detectImportablePools() []ImportablePool {
	pools, _ := detectImportablePoolsOrFailClosed()
	return pools
}

// detectImportablePoolsOrFailClosed 同 detectImportablePools，但额外把 pvs
// 探测本身的失败显式返回给调用方（根因1a：磁盘上存在某个 VG 不等于它是
// "可安全导入"的 VG，handleImportPool 必须能区分"探测到的可导入列表里确实
// 没有这个 VG"与"探测命令本身失败、列表不可信"两种情况，后者必须
// fail-closed 拒绝，不能当作"VG 不存在"处理）。probeFailed=true 时返回的
// 池列表必然为空，调用方不应使用。
func detectImportablePoolsOrFailClosed() (pools []ImportablePool, probeFailed bool) {
	pvsOut, err := sudoOutputFn("/usr/sbin/pvs", "--noheadings", "-o", "pv_name,vg_name")
	if err != nil {
		return nil, true
	}
	vgPVs := map[string][]string{}
	for _, line := range strings.Split(pvsOut, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) >= 2 && f[1] != "" {
			vgPVs[f[1]] = append(vgPVs[f[1]], f[0])
		}
	}

	// 已挂载的 /data 卷（= 活动池），导入时跳过
	mounted := map[string]bool{}
	for _, m := range getExistingDataMounts() {
		mounted[m["device"]] = true
	}

	var result []ImportablePool
	for vg, pvs := range vgPVs {
		// 根因1d：此前 lvsOut, _ := ... 直接丢弃错误——lvs 查询失败时
		// lvsOut 可能是错误文本（如 "lvs: 查询失败"），被当成正常输出继续
		// 用 strings.Fields 解析，既可能静默漏掉这个 VG 下的真实 LV（列表
		// 不完整但 probeFailed 仍报 false），也可能把错误文本误解析成看起
		// 来合法的 LV 条目。任一 VG 的 lvs 查询失败，整个可导入列表就不可
		// 信，必须整体 fail-closed（调用方 handleImportPool 据此拒绝整个
		// 导入请求），不能只跳过这一个 VG 继续构造"看起来完整"的列表。
		lvsOut, lvsErr := sudoOutputFn("/usr/sbin/lvs", "--noheadings", "-o", "lv_name,lv_path", vg)
		if lvsErr != nil {
			return nil, true
		}
		for _, line := range strings.Split(lvsOut, "\n") {
			f := strings.Fields(strings.TrimSpace(line))
			if len(f) < 2 {
				continue
			}
			lvName, lvPath := f[0], f[1]
			// df --output=source 对 LVM 卷返回 /dev/mapper/vg-lv，而 lv_path 返回 /dev/vg/lv，
			// 两个字符串不等；归一化成 dm 形式一起比对，否则已挂载的池会被误判为可导入。
			dmPath := "/dev/mapper/" + strings.ReplaceAll(strings.TrimPrefix(lvPath, "/dev/"), "/", "-")
			if mounted[lvPath] || mounted[dmPath] {
				continue
			}
			sizeOut, _ := sudoOutputFn("/usr/sbin/lvs", "--noheadings", "--units", "g", "-o", "lv_size", vg+"/"+lvName)
			// blkid 读超级块需 root，必须走 sudo（S1-R3c：此前 ExecOutput 不带 sudo，
			// fm 下 FSType 静默读空，可导入池列表显示空文件系统类型）
			fsOut, _ := sudoOutputFn("blkid", "-s", "TYPE", "-o", "value", lvPath)
			result = append(result, ImportablePool{
				VGName: vg, PVs: pvs, Size: strings.TrimSpace(sizeOut),
				LVName: lvName, LVPath: lvPath, FSType: strings.TrimSpace(fsOut),
			})
		}
	}
	return result, false
}

// handleImportList 返回可导入的存储池列表
func handleImportList(w http.ResponseWriter, r *http.Request) {
	pools := detectImportablePools()
	if pools == nil {
		pools = []ImportablePool{}
	}
	common.JSONResponse(w, map[string]interface{}{"pools": pools})
}

// handleImportPool 导入（激活+挂载+重建元数据）。非破坏性：不 wipe、不 format、不 remove。
func handleImportPool(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	common.LockDiskOp()
	defer common.UnlockDiskOp()

	vgName := r.FormValue("vg_name")
	if vgName == "" {
		jsonError(w, "缺少 vg_name", http.StatusBadRequest)
		return
	}
	if r.FormValue("confirm") != "yes" {
		jsonError(w, "请确认导入", http.StatusBadRequest)
		return
	}

	// 0a. 根因1a：vg_name 必须真的出现在 detectImportablePools() 的可导入列表
	// 里，而不是磁盘上随便存在的任意 VG 名字。探测本身失败（pvs 查询出错）
	// 必须 fail-closed 拒绝，不能当作"列表为空"继续往下执行 vgchange/mount。
	importable, probeFailed := detectImportablePoolsOrFailClosed()
	if probeFailed {
		jsonError(w, "探测可导入存储池失败，为安全起见已拒绝导入", http.StatusInternalServerError)
		return
	}
	var matched *ImportablePool
	for i := range importable {
		if importable[i].VGName == vgName {
			matched = &importable[i]
			break
		}
	}
	if matched == nil {
		jsonError(w, "指定的卷组不在可导入列表中（可能已挂载、不存在，或非本机可安全导入的卷组）", http.StatusBadRequest)
		return
	}

	// 0b. 根因1b：目标 VG 的逻辑卷必须唯一，不能在歧义（>1 个 LV）时静默
	// 取"第一个"继续挂载——哪个 LV 被导入不应该是未定义行为。
	lvsOut, lvsErr := sudoOutputFn("/usr/sbin/lvs", "--noheadings", "-o", "lv_name,lv_path", vgName)
	if lvsErr != nil {
		jsonError(w, "查询逻辑卷失败，为安全起见已拒绝导入", http.StatusInternalServerError)
		return
	}
	var lvPath string
	lvCount := 0
	for _, line := range strings.Split(lvsOut, "\n") {
		f := strings.Fields(strings.TrimSpace(line))
		if len(f) >= 2 {
			lvCount++
			lvPath = f[1]
		}
	}
	if lvCount == 0 {
		jsonError(w, "未找到逻辑卷", http.StatusInternalServerError)
		return
	}
	if lvCount > 1 {
		jsonError(w, fmt.Sprintf("卷组 %s 下存在 %d 个逻辑卷，无法确定导入目标，已拒绝", vgName, lvCount), http.StatusConflict)
		return
	}

	// 0c. 根因1c：/data/nas1 是否已经被挂载——已占用的挂载点上再 mount 一次
	// 会产生双重挂载/覆盖现有挂载的风险。复用 storage.go 的
	// findmntTargetOrFailClosed：findmnt -n -o TARGET 既接受设备也接受挂载点
	// 作为查询键，传挂载点本身即可判断"这个路径当前是否已经是某次挂载的
	// TARGET"；探测本身失败（非"未挂载"的空 stderr 退出）必须 fail-closed。
	mountPoint := "/data/nas1"
	if existingTarget, trulyFailed := findmntTargetOrFailClosed(mountPoint); trulyFailed {
		jsonError(w, "检测挂载点状态失败，为安全起见已拒绝导入", http.StatusInternalServerError)
		return
	} else if existingTarget != "" {
		jsonError(w, mountPoint+" 已被挂载，拒绝重复挂载", http.StatusConflict)
		return
	}

	// 1. 激活卷组（幂等）
	if out, err := sudoExecFn("/usr/sbin/vgchange", "-ay", vgName); err != nil {
		jsonError(w, fmt.Sprintf("激活卷组失败: %s", strings.TrimSpace(out)), http.StatusInternalServerError)
		return
	}

	// 2. 创建挂载点并挂载
	if out, err := sudoExecFn("mkdir", "-p", mountPoint); err != nil {
		jsonError(w, fmt.Sprintf("创建挂载点失败: %s", strings.TrimSpace(out)), http.StatusInternalServerError)
		return
	}
	if out, err := sudoExecFn("mount", lvPath, mountPoint); err != nil {
		jsonError(w, fmt.Sprintf("挂载失败: %s", strings.TrimSpace(out)), http.StatusInternalServerError)
		return
	}

	// 3. 检测文件系统类型；xfs 重新挂载加 prjquota（面板目录配额依赖该挂载
	// 选项）。挂载本身已经成功（非破坏性事实不回滚），但 remount 失败不能
	// 被直接丢弃——此前 common.SudoExec(...) 的返回值完全未检查，remount
	// 失败会被静默吞掉，面板后续以为配额已启用，实际 prjquota 从未生效。
	// 现在显式检查并汇入下面的 warning 字段，与 fstabWarning/syncWarning
	// 同款模式，如实告知调用方。
	fsOut, _ := execOutputFn("findmnt", "-n", "-o", "FSTYPE", "--source", lvPath)
	fsType := strings.TrimSpace(fsOut)
	quotaWarning := ""
	if fsType == "xfs" {
		if out, err := sudoExecFn("mount", "-o", "remount,prjquota", mountPoint); err != nil {
			quotaWarning = "挂载成功，但启用 prjquota 失败（目录配额功能可能不可用): " + strings.TrimSpace(out)
		}
	}

	// 4. fstab（按 UUID，避免设备名漂移）。blkid 读超级块需 root，必须走 sudo；
	// 挂载本身已经成功，fstab 写入失败不回滚挂载（导入是非破坏性操作），但必须
	// 显式告知调用方持久化未完成，而不是静默吞错后谎称"已导入"（S1-R3c）。
	uuidOut, _ := sudoOutputFn("blkid", "-s", "UUID", "-o", "value", lvPath)
	uuid := strings.TrimSpace(uuidOut)
	fstabWarning := ""
	if err := writeFstab(uuid, mountPoint, fsType); err != nil {
		fstabWarning = "挂载成功，但写入 fstab 持久化失败（重启后需重新导入）: " + err.Error()
	}

	// 5. 重建共享文件夹元数据（目录扫描，不新建目录）。根因3：此前返回值
	// 被完全丢弃，扫描失败/部分目录元数据写入失败都会被无条件当作"已导入"
	// 成功上报。现在与下面的 fstabWarning/syncWarning 同款模式汇入响应。
	folderWarning := ""
	if err := rebuildFoldersFromDisk(mountPoint); err != nil {
		folderWarning = "挂载成功，但重建共享文件夹元数据失败（部分/全部共享文件夹可能不可见): " + err.Error()
	}

	// 6. 重生成 SMB/NFS 托管配置——Bug 3 修复：此前返回的 error 被直接丢弃，
	// 导入响应永远报告"存储池已导入并挂载到..."成功，即便 Samba/NFS 配置
	// 实际没有同步成功（托管共享对这个新导入的池还是不可见/不可写）。改为
	// 与上面 fstabWarning 同款模式，汇入响应的 warning 字段，不中止/不回滚
	// 已完成的挂载（导入本身是非破坏性操作，这点与 fstabWarning 的注释一致）。
	syncWarning := ""
	if err := syncAllConfigsFn(); err != nil {
		syncWarning = "挂载成功，但同步 Samba/NFS 托管配置失败（共享可能暂不可见）: " + err.Error()
	}

	auditDetail := "vg=" + vgName
	if quotaWarning != "" {
		auditDetail += " warning=" + quotaWarning
	}
	if fstabWarning != "" {
		auditDetail += " warning=" + fstabWarning
	}
	if folderWarning != "" {
		auditDetail += " warning=" + folderWarning
	}
	if syncWarning != "" {
		auditDetail += " warning=" + syncWarning
	}
	common.LogAuditRequest(r, "STORAGE", "导入存储池", auditDetail, "success")
	resp := map[string]interface{}{
		"message":    "存储池已导入并挂载到 " + mountPoint,
		"vg_name":    vgName,
		"mountpoint": mountPoint,
	}
	// 四个 warning 都可能同时存在（prjquota 启用失败 + fstab 持久化失败 +
	// 共享文件夹元数据重建失败 + 配置同步失败互相独立），拼成一个字符串
	// 字段返回，与既有响应结构（仅一个 warning 键）保持一致，前端已有的
	// "存在 warning 字段就弹提示"逻辑不用为新增字段单独改。
	var warnings []string
	for _, wmsg := range []string{quotaWarning, fstabWarning, folderWarning, syncWarning} {
		if wmsg != "" {
			warnings = append(warnings, wmsg)
		}
	}
	if len(warnings) > 0 {
		resp["warning"] = strings.Join(warnings, "；")
	}
	// 根因3：挂载本身非破坏性操作已经成功，不回滚，但如果任一后置步骤
	// （含共享文件夹元数据重建）部分/全部失败，emit 的事件不能继续宣称
	// "完全成功"——与 pool.go/maintenance.go 等既有 EventWarn 用法一致，
	// 只要存在任意 warning 就把事件类型降级为 EventWarn。
	eventType := common.EventSuccess
	if len(warnings) > 0 {
		eventType = common.EventWarn
	}
	common.EmitEvent("storage", eventType, "storage.pool_imported",
		map[string]interface{}{"vg": vgName}, "")
	system.ScheduleRegistryRefresh()
	common.JSONResponse(w, resp)
}

// rebuildFoldersFromDisk 扫描挂载点下的目录，重建 folders.db 元数据。
// public → 所有人读写 + NFS；其它目录 → 视为用户 home（valid_users=目录名）。
//
// 根因3：此前返回 void，os.ReadDir 失败直接 return（无任何信号），且循环内
// 每次 SyncFolderMeta 调用的返回值被完全丢弃——哪怕某个/所有目录的元数据
// 写入失败，调用方 handleImportPool 依然无条件走到"已导入"成功响应、emit
// 成功事件。现在显式返回错误：扫描失败直接返回该错误；扫描成功但部分/
// 全部目录的元数据写入失败时，返回汇总了所有失败目录名的 error，调用方必须
// 将其体现在响应里，不能静默吞掉。
func rebuildFoldersFromDisk(mountPoint string) error {
	entries, err := os.ReadDir(mountPoint)
	if err != nil {
		return fmt.Errorf("扫描挂载点 %s 失败: %w", mountPoint, err)
	}
	var failed []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if name == "#recycle" || name == "lost+found" || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(mountPoint, name)
		var syncErr error
		if name == "public" {
			syncErr = syncFolderMetaFn(FolderMeta{Name: "public", Path: path, Pool: mountPoint, Permission: "readwrite", SambaShare: true, NFSExport: true})
		} else {
			syncErr = syncFolderMetaFn(FolderMeta{Name: name, Path: path, Pool: mountPoint, Permission: "readwrite", ValidUsers: name, SambaShare: true})
		}
		if syncErr != nil {
			failed = append(failed, name+"("+syncErr.Error()+")")
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("以下目录元数据写入失败: %s", strings.Join(failed, ", "))
	}
	return nil
}
