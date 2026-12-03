package diskmgmt

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"nas-panel/common"
)

// handleReplaceDisk replaces a failed disk in a RAID array
// Steps: 1) mark failed, 2) remove from array, 3) add new disk, 4) wait for rebuild
func handleReplaceDisk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	mdDevice := r.FormValue("md_device")
	oldDevice := r.FormValue("old_device")
	newDevice := r.FormValue("new_device")
	confirm := r.FormValue("confirm")

	if mdDevice == "" || oldDevice == "" || newDevice == "" {
		jsonError(w, "md_device, old_device, new_device required", http.StatusBadRequest)
		return
	}
	if confirm != "yes" {
		jsonError(w, "请加 confirm=yes 确认操作", http.StatusBadRequest)
		return
	}
	if isSystemDisk(newDevice) {
		jsonError(w, "不允许使用系统盘", http.StatusBadRequest)
		return
	}
	if isDiskInUse(newDevice) {
		jsonError(w, "新盘已在存储池中使用，不能用于替换", http.StatusBadRequest)
		return
	}

	common.LockDiskOp()
	defer common.UnlockDiskOp()

	// 根因2：mdDevice 是否真的是一个面板能查到成员的"活的"阵列、old_device
	// 是否确实是其当前成员——必须在拿锁之后（这里）重新查询校验，不能只在
	// 锁外查一次就信任到底。锁外查到"合法"之后、锁内真正执行 --fail 之前
	// 存在时间窗口，阵列状态可能已被另一个并发请求改变（TOCTOU）；把这次
	// 查询挪到锁内、作为进入破坏性步骤前的最后一道闸门，查询结果与后续
	// --fail/--remove/--add 之间不再有可被并发请求打破的间隙。
	//
	// 同一次 --detail 输出同时派生 RAID 级别（替换 A2 原先单独一次
	// mdArrayLevel 查询的 raid0 拒绝）和成员盘列表，避免对同一阵列状态
	// 做两次可能不一致的查询。
	detailOut, detailErr := sudoOutputFn("/usr/sbin/mdadm", "--detail", mdDevice)
	if detailErr != nil {
		common.LogAuditRequest(r, "STORAGE", "更换RAID磁盘", fmt.Sprintf("md=%s old=%s new=%s rejected=mdadm --detail执行失败", mdDevice, oldDevice, newDevice), "rejected")
		jsonError(w, fmt.Sprintf("无法确认阵列 %s 的当前状态（mdadm --detail 执行失败），为安全起见拒绝换盘: %s", mdDevice, detailErr.Error()), http.StatusInternalServerError)
		return
	}
	level, _ := parseMdDetailLevelAndDevices(detailOut)
	if strings.EqualFold(level, "raid0") {
		common.LogAuditRequest(r, "STORAGE", "更换RAID磁盘", fmt.Sprintf("md=%s old=%s new=%s rejected=RAID0无冗余不支持扩容/换盘", mdDevice, oldDevice, newDevice), "rejected")
		jsonError(w, "RAID0 无冗余，不支持扩容/换盘", http.StatusBadRequest)
		return
	}
	memberDisks := parseMdMemberDisks(detailOut)
	if len(memberDisks) == 0 {
		common.LogAuditRequest(r, "STORAGE", "更换RAID磁盘", fmt.Sprintf("md=%s old=%s new=%s rejected=未能解析出阵列成员", mdDevice, oldDevice, newDevice), "rejected")
		jsonError(w, fmt.Sprintf("无法确认阵列 %s 的成员（未能解析出阵列成员），为安全起见拒绝换盘", mdDevice), http.StatusInternalServerError)
		return
	}
	oldIsMember := false
	for _, d := range memberDisks {
		if d == oldDevice {
			oldIsMember = true
			break
		}
	}
	if !oldIsMember {
		common.LogAuditRequest(r, "STORAGE", "更换RAID磁盘", fmt.Sprintf("md=%s old=%s new=%s rejected=old_device不是该阵列当前成员", mdDevice, oldDevice, newDevice), "rejected")
		jsonError(w, fmt.Sprintf("拒绝换盘：%s 不是阵列 %s 当前的成员盘", oldDevice, mdDevice), http.StatusConflict)
		return
	}

	// 根因2（纳管归属）：上面的 mdadm --detail 检查只能证明"阵列存在、
	// old_device 是其当前成员"，不能证明 md_device 本身属于面板纳管的存储
	// 池——系统上可能存在面板之外创建、从未挂载到 /data 的阵列（"野阵列"），
	// mdadm --detail 对它一样会成功返回合法输出，old_device 也可能真的是
	// 其成员。如果只信这两条检查，攻击者/误操作可以对任意野阵列甚至系统
	// 自身用到的阵列执行 --fail/--remove/--add。这里用 findLivePoolByDeviceFn
	// （基于 buildStorageOverview() 的权威口径：只有在 getExistingDataMounts()
	// 找到对应 /data 挂载点的阵列才算纳管）再做一次服务端重解析，证明
	// md_device 确实是面板当前能看到的纳管池之一，才允许进入破坏性步骤。
	// 放在锁内、紧接着成员校验之后、第一条 --fail 之前，避免新增 TOCTOU 间隙。
	if _, ok := findLivePoolByDeviceFn(mdDevice); !ok {
		common.LogAuditRequest(r, "STORAGE", "更换RAID磁盘", fmt.Sprintf("md=%s old=%s new=%s rejected=md_device不属于面板纳管池", mdDevice, oldDevice, newDevice), "rejected")
		jsonError(w, fmt.Sprintf("拒绝换盘：%s 不属于当前面板纳管的存储池", mdDevice), http.StatusConflict)
		return
	}

	var steps []string

	// 1. Mark failed disk
	out, err := sudoExecFn("/usr/sbin/mdadm", "--manage", mdDevice, "--fail", oldDevice)
	if err != nil {
		jsonError(w, fmt.Sprintf("标记故障盘失败: %s（未执行任何后续步骤，阵列状态未改变）", out+": "+err.Error()), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "标记 "+oldDevice+" 为故障")

	// 2. Remove failed disk
	out, err = sudoExecFn("/usr/sbin/mdadm", "--manage", mdDevice, "--remove", oldDevice)
	if err != nil {
		jsonError(w, fmt.Sprintf("移除故障盘失败: %s（已完成步骤: %s；%s 已被标记为故障但未移除，阵列处于降级状态，需人工用 mdadm --manage %s --remove %s 重试或联系管理员）",
			out+": "+err.Error(), strings.Join(steps, "; "), oldDevice, mdDevice, oldDevice), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "移除 "+oldDevice)

	// 3. Wipe new disk
	if err := wipeReplacementDisk(newDevice); err != nil {
		jsonError(w, fmt.Sprintf("清除新盘签名失败: %s（已完成步骤: %s；阵列当前降级运行，%s 已移除但新盘 %s 尚未加入，需人工清除签名后用 mdadm --manage %s --add %s 重试）",
			err.Error(), strings.Join(steps, "; "), oldDevice, newDevice, mdDevice, newDevice), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "清除 "+newDevice+" 签名")

	// 4. Add new disk
	out, err = sudoExecFn("/usr/sbin/mdadm", "--manage", mdDevice, "--add", newDevice)
	if err != nil {
		jsonError(w, fmt.Sprintf("添加新盘失败: %s（已完成步骤: %s；阵列当前降级运行，需人工用 mdadm --manage %s --add %s 重试或联系管理员，重建尚未开始）",
			out+": "+err.Error(), strings.Join(steps, "; "), mdDevice, newDevice), http.StatusInternalServerError)
		return
	}
	steps = append(steps, fmt.Sprintf("添加 %s 到 %s", newDevice, mdDevice))

	// 5. Wait a moment then check rebuild status——这一步只是"重建已经发起、
	// 正在进行"的状态汇报，不代表重建已经完成；steps 里只记录到"已加入阵列"，
	// 不能用"替换盘操作完成"这种措辞暗示重建本身已经结束。
	sleepFn(2 * time.Second)
	rebuildInfo := getRebuildStatus(mdDevice)

	common.EmitEvent("diskmgmt", common.EventWarn, "disk.replaced",
		map[string]interface{}{"md_device": mdDevice, "old": oldDevice, "new": newDevice},
		strings.Join(steps, "；"))

	common.JSONResponse(w, map[string]interface{}{
		"message": "新盘已加入阵列，重建正在进行中（尚未完成，请通过重建状态接口确认完成后再视为恢复）",
		"steps":   steps,
		"rebuild": rebuildInfo,
	})
}

// wipeReplacementDisk 清除换盘流程中新盘上的旧签名/旧超级块。此前直接调
// common.SudoExec 丢弃返回值，wipefs 失败（如设备忙、权限问题）也会被当成
// 成功，带着旧签名的盘被继续加入阵列。现在如实返回错误，调用方据此中止流程。
func wipeReplacementDisk(newDevice string) error {
	out, err := sudoExecFn("/usr/sbin/wipefs", "-a", newDevice)
	if err != nil {
		if out != "" {
			return fmt.Errorf("%s: %s", out, err.Error())
		}
		return err
	}
	return nil
}

// handleScrub starts a RAID scrub (data integrity check)
func handleScrub(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	mdDevice := r.FormValue("md_device")
	confirm := r.FormValue("confirm")

	if mdDevice == "" {
		// Find all md devices and scrub them
		matches, err := filepath.Glob("/dev/md*")
		if err != nil || len(matches) == 0 {
			jsonError(w, "没有找到 RAID 设备", http.StatusInternalServerError)
			return
		}
		var results []string
		for _, md := range matches {
			out, err := common.SudoExec("/usr/sbin/mdadm", "--action=check", md)
			if err != nil {
				results = append(results, fmt.Sprintf("%s: 失败 — %s", md, out))
			} else {
				results = append(results, fmt.Sprintf("%s: 已开始清理", md))
			}
		}
		common.JSONResponse(w, map[string]interface{}{
			"message": "清理已启动",
			"results": results,
		})
		return
	}

	if confirm != "yes" {
		jsonError(w, "请加 confirm=yes 确认", http.StatusBadRequest)
		return
	}

	out, err := common.SudoExec("/usr/sbin/mdadm", "--action=check", mdDevice)
	if err != nil {
		jsonError(w, fmt.Sprintf("清理启动失败: %s", out+": "+err.Error()), http.StatusInternalServerError)
		return
	}

	// Get current sync status
	status := getRebuildStatus(mdDevice)

	common.JSONResponse(w, map[string]interface{}{
		"message": fmt.Sprintf("%s 清理已启动", mdDevice),
		"status":  status,
	})
}

// handleScrubStatus returns current scrub/rebuild status
func handleScrubStatus(w http.ResponseWriter, r *http.Request) {
	mdDevice := r.URL.Query().Get("md_device")
	if mdDevice == "" {
		// Find all md devices
		matches, _ := filepath.Glob("/dev/md*")
		results := make(map[string]interface{})
		for _, md := range matches {
			results[md] = getRebuildStatus(md)
		}
		common.JSONResponse(w, map[string]interface{}{"scrub_status": results})
		return
	}

	common.JSONResponse(w, map[string]interface{}{
		"scrub_status": getRebuildStatus(mdDevice),
	})
}

// getRebuildStatus reads /proc/mdstat for rebuild/sync/check progress
func getRebuildStatus(mdDevice string) map[string]interface{} {
	devName := strings.TrimPrefix(mdDevice, "/dev/")
	data, err := common.ExecOutput("cat", "/proc/mdstat")
	if err != nil {
		return map[string]interface{}{"error": "无法读取 /proc/mdstat"}
	}

	status := map[string]interface{}{
		"device": mdDevice,
		"active": false,
	}

	lines := strings.Split(data, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(line, devName+" ") && !strings.HasPrefix(line, devName+":") {
			continue
		}

		status["active"] = true

		// Check for state
		if strings.Contains(line, "active") {
			status["state"] = "active"
		}
		if strings.Contains(line, "clean") {
			status["state"] = "clean"
		}
		if strings.Contains(line, "degraded") {
			status["state"] = "degraded"
		}

		// The progress line is 1-2 lines after the md device line
		// mdstat format: md0 : ... \n blocks ... \n [>...] check = N%
		found := false
		for offset := 1; offset <= 2 && i+offset < len(lines); offset++ {
			nextLine := strings.TrimSpace(lines[i+offset])
			if strings.Contains(nextLine, "recovery") || strings.Contains(nextLine, "resync") ||
				strings.Contains(nextLine, "check") || strings.Contains(nextLine, "reshape") {
				parts := strings.Fields(nextLine)
				for _, part := range parts {
					if strings.Contains(part, "%") {
						status["progress"] = strings.TrimSuffix(part, "%")
					}
					// Handle key=value format: finish=1.4min, speed=206087K/sec
					if strings.Contains(part, "=") {
						kv := strings.SplitN(part, "=", 2)
						if len(kv) == 2 {
							if kv[0] == "finish" {
								status["eta"] = kv[1]
							}
							if kv[0] == "speed" {
								status["speed"] = kv[1]
							}
						}
					}
				}
				found = true
				break
			}
		}
		if !found {
			status["progress"] = "100"
			status["state"] = "idle"
		}
	}

	return status
}

// handleSMARTScan runs SMART self-test on all or specified disks
func handleSMARTScan(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	device := r.FormValue("device")
	testType := r.FormValue("type")
	if testType == "" {
		testType = "short" // short or long
	}
	// 白名单校验：testType 只允许 short/long，device 若非空必须过块设备白名单（加固轮1 #1）
	if testType != "short" && testType != "long" {
		jsonError(w, "type 只允许 short 或 long", http.StatusBadRequest)
		return
	}
	if device != "" {
		if err := common.ValidateBlockDevice(device); err != nil {
			jsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	confirm := r.FormValue("confirm")
	if confirm != "yes" {
		jsonError(w, "请加 confirm=yes 确认", http.StatusBadRequest)
		return
	}

	var results []map[string]string

	if device != "" {
		// Single disk
		out, err := common.SudoExec("smartctl", "-t", testType, device)
		result := map[string]string{"device": device, "type": testType}
		if err != nil {
			result["status"] = "failed"
			result["detail"] = out
		} else {
			result["status"] = "started"
			result["detail"] = "测试已启动，约需2分钟(short)/数小时(long)"
		}
		results = append(results, result)
	} else {
		// All non-system disks
		disks := getDiskStatus()
		for _, d := range disks {
			if d.Name == "sr0" || d.Name == "zram0" || strings.HasPrefix(d.Name, "loop") {
				continue
			}
			if isSystemDisk(d.Device) {
				continue
			}
			// Only test whole disks, not partitions
			dev := "/dev/" + d.Name
			out, err := common.SudoExec("smartctl", "-t", testType, dev)
			result := map[string]string{"device": dev, "type": testType}
			if err != nil {
				result["status"] = "failed"
				result["detail"] = out
			} else {
				result["status"] = "started"
				result["detail"] = "测试已启动"
			}
			results = append(results, result)
		}
	}

	common.JSONResponse(w, map[string]interface{}{
		"message": fmt.Sprintf("SMART %s 测试已启动 (%d 个磁盘)", testType, len(results)),
		"results": results,
	})
}
