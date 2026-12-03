package diskmgmt

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"nas-panel/common"
	"nas-panel/modules/system"
)

// PoolStatus represents storage pool overview
type PoolStatus struct {
	VGName     string   `json:"vg_name"`
	VGSize     string   `json:"vg_size"`
	VGFree     string   `json:"vg_free"`
	TotalGB    string   `json:"total_gb"`
	UsedGB     string   `json:"used_gb"`
	FreeGB     string   `json:"free_gb"`
	UsePercent string   `json:"use_percent"`
	PVs        []PVInfo `json:"pvs"`
	LVs        []LVInfo `json:"lvs"`
	Exists     bool     `json:"exists"`
}

type PVInfo struct {
	Name string `json:"name"`
	VG   string `json:"vg"`
	Size string `json:"size"`
	Free string `json:"free"`
	Disk string `json:"disk"`
}

type LVInfo struct {
	Name   string `json:"name"`
	VG     string `json:"vg"`
	Size   string `json:"size"`
	Path   string `json:"path"`
	Mount  string `json:"mount"`
	FSType string `json:"fstype"`
}

// handlePoolStatus returns LVM storage pool status
func handlePoolStatus(w http.ResponseWriter, r *http.Request) {
	pool := PoolStatus{Exists: false}

	// Check if any VG exists
	vgsOut, _ := common.SudoOutput("vgs", "--noheadings", "--units", "g", "-o", "vg_name,vg_size,vg_free")
	vgsOut = strings.TrimSpace(vgsOut)
	if vgsOut != "" {
		pool.Exists = true
		for _, line := range strings.Split(vgsOut, "\n") {
			fields := strings.Fields(strings.TrimSpace(line))
			if len(fields) >= 3 {
				pool.VGName = fields[0]
				pool.VGSize = fields[1]
				pool.VGFree = fields[2]
			}
		}
	}

	// Get PVs
	pvsOut, _ := common.SudoOutput("pvs", "--noheadings", "--units", "g", "-o", "pv_name,vg_name,pv_size,pv_free")
	for _, line := range strings.Split(pvsOut, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		pv := PVInfo{}
		if len(fields) >= 1 {
			pv.Name = fields[0]
		}
		if len(fields) >= 2 {
			pv.VG = fields[1]
		}
		if len(fields) >= 3 {
			pv.Size = fields[2]
		}
		if len(fields) >= 4 {
			pv.Free = fields[3]
		}
		// Extract disk name from PV path
		if strings.HasPrefix(pv.Name, "/dev/") {
			disk := pv.Name[5:]
			// Remove partition number for display
			disk = strings.TrimRight(disk, "0123456789")
			pv.Disk = "/dev/" + disk
		}
		pool.PVs = append(pool.PVs, pv)
	}

	// Get LVs
	lvsOut, _ := common.SudoOutput("lvs", "--noheadings", "--units", "g", "-o", "lv_name,vg_name,lv_size,lv_path")
	for _, line := range strings.Split(lvsOut, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		lv := LVInfo{}
		if len(fields) >= 1 {
			lv.Name = fields[0]
		}
		if len(fields) >= 2 {
			lv.VG = fields[1]
		}
		if len(fields) >= 3 {
			lv.Size = fields[2]
		}
		if len(fields) >= 4 {
			lv.Path = fields[3]
		}
		// Get mount and fstype from findmnt
		if lv.Path != "" {
			mntOut, _ := common.ExecOutput("findmnt", "-n", "-o", "TARGET,FSTYPE", "--source", lv.Path)
			mntFields := strings.Fields(mntOut)
			if len(mntFields) >= 1 {
				lv.Mount = mntFields[0]
			}
			if len(mntFields) >= 2 {
				lv.FSType = mntFields[1]
			}
		}
		pool.LVs = append(pool.LVs, lv)
	}

	// Calculate total/used/free in GB
	if pool.Exists {
		pool.TotalGB = strings.TrimRight(pool.VGSize, "gG")
		pool.FreeGB = strings.TrimRight(pool.VGFree, "gG")
		// Parse and compute used
		totalF := parseFloatSafe(pool.TotalGB)
		freeF := parseFloatSafe(pool.FreeGB)
		usedF := totalF - freeF
		pool.UsedGB = fmt.Sprintf("%.1f", usedF)
		if totalF > 0 {
			pool.UsePercent = fmt.Sprintf("%.0f", (usedF/totalF)*100)
		}
	}

	common.JSONResponse(w, map[string]interface{}{"pool": pool})
}

// handlePoolCreate creates LVM storage pool from multiple disks
func handlePoolCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	common.LockDiskOp()
	defer common.UnlockDiskOp()

	vgName := r.FormValue("vg_name")
	if vgName == "" {
		vgName = "vg_nas"
	}
	lvName := r.FormValue("lv_name")
	if lvName == "" {
		lvName = "data"
	}
	mountPoint := r.FormValue("mountpoint")
	if mountPoint == "" {
		mountPoint = "/data"
	}
	fstype := r.FormValue("fstype")
	if fstype == "" {
		fstype = "ext4"
	}
	devicesStr := r.FormValue("devices")
	confirm := r.FormValue("confirm")

	if devicesStr == "" {
		jsonError(w, "请选择至少一块磁盘", http.StatusBadRequest)
		return
	}
	// 白名单校验：设备列表逐个过 /dev/ 块设备白名单（加固轮1 #1）
	devices, err := validateBlockDeviceListFn(devicesStr)
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	// VG/LV 名只允许 LVM 命名字符，防止拼进 lvPath/命令
	if vgName != "" && !common.IsValidLVMName(vgName) {
		jsonError(w, "非法 VG 名称", http.StatusBadRequest)
		return
	}
	if lvName != "" && !common.IsValidLVMName(lvName) {
		jsonError(w, "非法 LV 名称", http.StatusBadRequest)
		return
	}
	if confirm != "yes" {
		jsonError(w, "请加 confirm=yes 确认", http.StatusBadRequest)
		return
	}
	if !strings.HasPrefix(mountPoint, "/data") {
		jsonError(w, "挂载点必须在 /data 下", http.StatusBadRequest)
		return
	}

	var steps []string

	// 0. 统一失败关闭的全设备预检（Item 1 修复）：此前 isSystemDisk 检查与
	// pvcreate 在同一次循环迭代中交错执行——多盘建池时，前面的盘已经被
	// pvcreate 破坏性写入之后，才检查到后面某块盘是系统盘/已被占用并中止，
	// 此时前面盘的数据已经丢失。现在所有设备必须先逐一通过 isSystemDisk +
	// isDiskInUse 预检，全部通过后才进入下面的破坏性 pvcreate 循环；
	// isSystemDisk/isDiskInUse 自身已在 storage.go 改为探测出错 fail-closed。
	for _, dev := range devices {
		dev = strings.TrimSpace(dev)
		if isSystemDisk(dev) {
			jsonError(w, fmt.Sprintf("不允许使用系统盘 %s", dev), http.StatusBadRequest)
			return
		}
		if isDiskInUse(dev) {
			jsonError(w, fmt.Sprintf("磁盘 %s 已在使用中（已属于某个池/阵列或带有文件系统签名）", dev), http.StatusBadRequest)
			return
		}
	}

	// 1. pvcreate（全部设备预检通过后才执行，任意设备的破坏性写入都不会
	// 发生在其他设备预检失败之前）
	for _, dev := range devices {
		dev = strings.TrimSpace(dev)
		out, err := sudoExecFn("/usr/sbin/pvcreate", "-f", dev)
		if err != nil {
			jsonError(w, fmt.Sprintf("pvcreate 失败: %s", out), http.StatusInternalServerError)
			return
		}
		steps = append(steps, "pvcreate "+dev)
	}

	// 2. vgcreate
	vgArgs := append([]string{"-f", vgName}, devices...)
	out, err := sudoExecFn("/usr/sbin/vgcreate", vgArgs...)
	if err != nil {
		jsonError(w, fmt.Sprintf("vgcreate 失败: %s", out), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "vgcreate "+vgName+" ("+devicesStr+")")

	// 3. lvcreate
	out, err = sudoExecFn("/usr/sbin/lvcreate", "-y", "-l", "100%FREE", "-n", lvName, vgName)
	if err != nil {
		jsonError(w, fmt.Sprintf("lvcreate 失败: %s", out), http.StatusInternalServerError)
		return
	}
	lvPath := "/dev/" + vgName + "/" + lvName
	steps = append(steps, "lvcreate "+lvName+" (100%FREE)")

	// 4. format
	mkfsCmd := "mkfs." + fstype
	mkfsArgs := []string{"-F"}
	if fstype == "xfs" {
		mkfsArgs = []string{"-f"}
	}
	mkfsArgs = append(mkfsArgs, lvPath)
	out, err = sudoExecFn(mkfsCmd, mkfsArgs...)
	if err != nil {
		jsonError(w, fmt.Sprintf("格式化失败: %s", out), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "格式化 "+lvPath+" 为 "+fstype)

	// 5. mkdir
	// Item 4 修复：此前 mkdir 失败被直接丢弃，挂载点目录可能不存在，但流程
	// 继续往下走 mount/chown，产生更难定位的失败或者"挂载"到了错误的已有
	// 目录上。mkdir 失败必须中止，不能带着不确定的目录状态继续。
	if mountPoint != "/data" {
		if out, err := sudoExecFn("mkdir", "-p", mountPoint); err != nil {
			jsonError(w, fmt.Sprintf("创建挂载点目录失败: %s: %v", out, err), http.StatusInternalServerError)
			return
		}
		steps = append(steps, "创建目录 "+mountPoint)
	}

	// 6. mount
	// Item 4 修复：mount 失败此前同样被丢弃，后续 fstab/chown 会在一个空
	// 目录（而不是真正挂载的 LV）上操作，之后的权限设置/后续写入实际落在
	// 底层磁盘而非 LV 上。mount 失败必须中止。
	var mountOut string
	var mountErr error
	if fstype == "xfs" {
		mountOut, mountErr = sudoExecFn("mount", "-o", "prjquota", lvPath, mountPoint)
	} else {
		mountOut, mountErr = sudoExecFn("mount", lvPath, mountPoint)
	}
	if mountErr != nil {
		jsonError(w, fmt.Sprintf("挂载失败: %s: %v", mountOut, mountErr), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "挂载 "+lvPath+" → "+mountPoint)

	// 7. fstab — blkid 读超级块需 root，必须走 sudo；失败显式返回（S1-R3c）
	uuidOut, _ := sudoOutputFn("blkid", "-s", "UUID", "-o", "value", lvPath)
	uuid := strings.TrimSpace(uuidOut)
	if err := writeFstab(uuid, mountPoint, fstype); err != nil {
		jsonError(w, fmt.Sprintf("写入 fstab 失败: %s", err.Error()), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "写入 fstab (UUID="+uuid+")")

	// 8. 创建 public/home 结构并设置权限
	// Item 1/4 修复：此前直接对整个 mountPoint 做 chown -R，mountPoint 可以
	// 是 /data 本身（上面的校验只要求以 /data 开头，默认值就是 /data）——
	// 对 /data 做递归 chown 会连带改写该目录下所有已存在、与本次建池无关的
	// 其他池/文件的属主，波及范围不可控。改用 stream.go 建池流程统一使用的
	// EnsurePoolStructure：只对它自己创建的 public/、<nasUser>/ 子目录做
	// 精确的非递归范围 chown -R，不触碰 mountPoint 下任何其他既有内容；同时
	// 补齐 folders.db 元数据与 Samba/NFS 托管配置，与向导建池路径行为一致。
	nasUser := common.GetNASUser()
	if nasUser == "" {
		nasUser = "root"
	}
	if err := EnsurePoolStructure(mountPoint, nasUser); err != nil {
		jsonError(w, fmt.Sprintf("创建目录结构失败: %v", err), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "设置权限 "+nasUser)

	system.ScheduleRegistryRefresh()
	common.JSONResponse(w, map[string]interface{}{
		"message":    "存储池创建完成",
		"steps":      steps,
		"vg_name":    vgName,
		"lv_name":    lvName,
		"mountpoint": mountPoint,
		"total":      "已合并 " + fmt.Sprintf("%d", len(devices)) + " 块盘",
	})
}

// handlePoolExtend extends existing LVM pool with new disk
func handlePoolExtend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	common.LockDiskOp()
	defer common.UnlockDiskOp()

	vgName := r.FormValue("vg_name")
	if vgName == "" {
		vgName = "vg_nas"
	}
	device := r.FormValue("device")
	lvName := r.FormValue("lv_name")
	if lvName == "" {
		lvName = "data"
	}
	confirm := r.FormValue("confirm")

	if device == "" {
		jsonError(w, "请选择磁盘", http.StatusBadRequest)
		return
	}
	// 白名单校验（加固轮1 #1）
	if err := validateBlockDeviceFn(device); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if vgName != "" && !common.IsValidLVMName(vgName) {
		jsonError(w, "非法 VG 名称", http.StatusBadRequest)
		return
	}
	if lvName != "" && !common.IsValidLVMName(lvName) {
		jsonError(w, "非法 LV 名称", http.StatusBadRequest)
		return
	}
	if confirm != "yes" {
		jsonError(w, "请加 confirm=yes 确认", http.StatusBadRequest)
		return
	}
	if isSystemDisk(device) {
		jsonError(w, "不允许使用系统盘", http.StatusBadRequest)
		return
	}
	if isDiskInUse(device) {
		jsonError(w, "磁盘已在使用中（已属于某个池/阵列或带有文件系统签名）", http.StatusBadRequest)
		return
	}
	// 批次2-itemC 修复：此前只校验 vg_name 语法合法（IsValidLVMName），从未
	// 核实它真的对应当前存活、受管理的卷组——哪怕 vg_name 是用户编的、系统上
	// 根本不存在的名字，pvcreate/vgextend/lvextend 一样会继续执行（vgextend
	// 对不存在的 VG 会报错，但 pvcreate 已经把目标设备初始化为物理卷，产生了
	// 不必要的破坏性副作用）。这里在任何破坏性命令之前，用与 handlePoolDelete
	// lvm 分支（pool.go ~614-623）一致的 vgs 真实性闸门核实 vg_name 存在，
	// vgs 探测失败或目标 VG 不存在都 fail-closed 拒绝。
	vgsOut, vgsErr := sudoOutputFn("/usr/sbin/vgs", "--noheadings", "-o", "vg_name")
	if vgsErr != nil {
		jsonError(w, fmt.Sprintf("无法确认卷组 %s 是否存在（vgs 执行失败），为安全起见拒绝扩容: %s", vgName, vgsErr.Error()), http.StatusInternalServerError)
		return
	}
	if !vgsOutputContainsVGName(vgsOut, vgName) {
		jsonError(w, fmt.Sprintf("卷组 %s 不存在，为安全起见拒绝扩容", vgName), http.StatusConflict)
		return
	}
	// 批次2-根因1修复：上面的 vgs 检查只能证明"卷组存在"，不能证明它属于
	// 面板纳管的存储池——系统上可能存在面板之外创建、从未挂载到 /data 的
	// "野卷组"，vgs 对它一样会列出来。这里用 findLivePoolByVGNameFn（基于
	// buildStorageOverview() 的权威口径：只有在 getExistingDataMounts() 找到
	// 对应 /data 挂载点的卷组才算纳管）再做一次服务端重解析，证明 vg_name
	// 确实是面板当前能看到的纳管池之一，才允许进入破坏性步骤。
	if _, ok := findLivePoolByVGNameFn(vgName); !ok {
		jsonError(w, fmt.Sprintf("拒绝扩容：卷组 %s 不属于当前面板纳管的存储池", vgName), http.StatusConflict)
		return
	}

	var steps []string

	// 1. pvcreate
	out, err := sudoExecFn("/usr/sbin/pvcreate", "-f", device)
	if err != nil {
		jsonError(w, fmt.Sprintf("pvcreate 失败: %s", out), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "pvcreate "+device)

	// 2. vgextend
	out, err = sudoExecFn("/usr/sbin/vgextend", vgName, device)
	if err != nil {
		jsonError(w, fmt.Sprintf("vgextend 失败: %s", out), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "vgextend "+vgName+" + "+device)

	// 3. lvextend
	lvPath := "/dev/" + vgName + "/" + lvName
	out, err = sudoExecFn("/usr/sbin/lvextend", "-l", "+100%FREE", lvPath)
	if err != nil {
		jsonError(w, fmt.Sprintf("lvextend 失败: %s", out), http.StatusInternalServerError)
		return
	}
	steps = append(steps, "lvextend "+lvName+" +100%FREE")

	// 4. resize filesystem（按实际文件系统类型选择 xfs_growfs/resize2fs，xfs 用挂载点而非设备路径）
	growStep, _, growErr := growFilesystemByDevice(lvPath)
	if growErr != nil {
		jsonError(w, fmt.Sprintf("resize 失败: %s", growErr.Error()), http.StatusInternalServerError)
		return
	}
	steps = append(steps, growStep)

	system.ScheduleRegistryRefresh()
	common.JSONResponse(w, map[string]interface{}{
		"message": "存储池扩容完成",
		"steps":   steps,
		"device":  device,
		"vg_name": vgName,
	})
}

// poolUsageKernel 是 PoolUsage() 导出的内核：只读 vgs 查询 + 换算，
// 逻辑与 handlePoolStatus 的 VG 用量计算分支一致（机械抽取，不改既有
// 行为）。vgs 无输出（池不存在）时返回 ErrPoolNotExist。
func poolUsageKernel() (totalGB, usedGB float64, usePercent int, err error) {
	vgsOut, _ := common.SudoOutput("vgs", "--noheadings", "--units", "g", "-o", "vg_name,vg_size,vg_free")
	vgsOut = strings.TrimSpace(vgsOut)
	if vgsOut == "" {
		// 无 LVM VG：可能是 RAID/直挂池（产品形态固定挂载点 /data/nas1）。
		// F2 真机验收实抓：raid1 直挂机上水位 cron 因 ErrPoolNotExist 永远
		// 静默跳过、周报存储显示 0 B——补 findmnt+df 回退分支。
		if src, _ := common.ExecOutput("findmnt", "-n", "-o", "SOURCE", "/data/nas1"); strings.TrimSpace(src) != "" {
			dfOut, _ := common.ExecOutput("df", "-BG", "--output=size,used", "/data/nas1")
			if t, u, ok := parseDfSizeUsedGB(dfOut); ok {
				pct := 0
				if t > 0 {
					pct = int(u / t * 100)
				}
				return t, u, pct, nil
			}
		}
		return 0, 0, 0, ErrPoolNotExist
	}
	var vgSize, vgFree string
	for _, line := range strings.Split(vgsOut, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 3 {
			vgSize = fields[1]
			vgFree = fields[2]
		}
	}
	totalGB = parseFloatSafe(strings.TrimRight(vgSize, "gG"))
	freeGB := parseFloatSafe(strings.TrimRight(vgFree, "gG"))
	usedGB = totalGB - freeGB
	if totalGB > 0 {
		usePercent = int((usedGB / totalGB) * 100)
	}
	return totalGB, usedGB, usePercent, nil
}

// parseDfSizeUsedGB 解析 `df -BG --output=size,used <mnt>` 输出（首行表头，
// 次行形如 "50G 2G"），返回 (totalGB, usedGB, ok)。纯函数，供单测。
func parseDfSizeUsedGB(dfOut string) (totalGB, usedGB float64, ok bool) {
	lines := strings.Split(strings.TrimSpace(dfOut), "\n")
	if len(lines) < 2 {
		return 0, 0, false
	}
	f := strings.Fields(lines[len(lines)-1])
	if len(f) < 2 {
		return 0, 0, false
	}
	t := parseFloatSafe(strings.TrimRight(f[0], "Gg"))
	u := parseFloatSafe(strings.TrimRight(f[1], "Gg"))
	if t <= 0 {
		return 0, 0, false
	}
	return t, u, true
}

func parseFloatSafe(s string) float64 {
	s = strings.TrimSpace(strings.TrimRight(s, "gG "))
	var f float64
	fmt.Sscanf(s, "%f", &f)
	return f
}

// firstLine 返回多行输出的首行（trim 空白），用于 findmnt 对多挂载点（bind mount）
// LV/设备的输出可能是多行的情况——只取首行避免脏值破坏挂载点判据与
// RemoveFolderMetaByMountPrefix（Minor finding，见 handlePoolDelete 调用处注释）。
func firstLine(s string) string {
	return strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
}

// findLivePoolByTypeDevice 在实时 overview.Pools 中查找与 (poolType, poolDevice)
// 精确匹配的池（consensus P0-A1）。handlePoolDelete 必须用这个结果而不是直接信任
// 表单值——客户端提交的 pool_type/pool_device 可能已经过期（池已被删/改）或被
// 篡改成任意系统命令会直接执行的设备路径。纯函数，供单测；overview 由调用方
// 传入（通常是 buildStorageOverview() 的实时结果）。
func findLivePoolByTypeDevice(pools []PoolSummary, poolType, poolDevice string) (PoolSummary, bool) {
	for _, p := range pools {
		if p.Type == poolType && p.Device == poolDevice {
			return p, true
		}
	}
	return PoolSummary{}, false
}

// findLivePoolByDevice 在实时 overview.Pools 中查找与 poolDevice 精确匹配的
// RAID 类型池（raid0/raid1/raid5/raid6），不要求调用方提前知道 pool_type。
// handleReplaceDisk 的表单只有 md_device，没有 pool_type——这是
// findLivePoolByTypeDevice（要求 type+device 都匹配）在换盘场景下无法直接
// 套用的原因。只用 mdadm --detail 能证明"阵列存在、old_device 是当前成员"，
// 但不能证明 md_device 属于面板纳管池（例如系统上存在一个面板之外创建、
// 从未挂载到 /data 的阵列）——mdadm --detail 对这类"野阵列"一样会成功返回。
// 这里的设备匹配基于 buildStorageOverview() 的权威口径：只有在
// getExistingDataMounts() 能找到对应 /data 挂载点的阵列才会出现在
// overview.Pools 里，这正是"纳管"的实际定义。纯函数，供单测；overview 由
// 调用方传入。
func findLivePoolByDevice(pools []PoolSummary, poolDevice string) (PoolSummary, bool) {
	for _, p := range pools {
		if p.Device != poolDevice {
			continue
		}
		switch p.Type {
		case "raid0", "raid1", "raid5", "raid6":
			return p, true
		}
	}
	return PoolSummary{}, false
}

// findLivePoolByVGName 在实时 overview.Pools 中查找与 vgName 精确匹配的
// LVM 类型池（批次2-根因1修复）。handlePoolExtend/handlePoolExtendStream
// 此前只用 vgs 核实 vg_name 在系统上"存在"，但 vgs 对面板之外创建、从未
// 挂载到 /data 的"野卷组"一样会列出来——这不能证明 vg_name 属于面板纳管
// 的存储池。这里的匹配基于 buildStorageOverview() 的权威口径：只有在
// getExistingDataMounts() 能找到对应 /data 挂载点的卷组才会以
// Type=="lvm"、Name==<VG名>（extractVGName 解析自挂载设备）的形式出现在
// overview.Pools 里，这正是"纳管"的实际定义，与 findLivePoolByDevice 对
// RAID 池的处理方式对称。纯函数，供单测；overview 由调用方传入。
func findLivePoolByVGName(pools []PoolSummary, vgName string) (PoolSummary, bool) {
	for _, p := range pools {
		if p.Type == "lvm" && p.Name == vgName {
			return p, true
		}
	}
	return PoolSummary{}, false
}

// expandPartitions 展开整盘设备自身及其分区设备名（sda → sda, sda1..sda9；
// nvme0n1 → nvme0n1, nvme0n1p1..p9）。用于 single 分支系统盘闸门——
// isSystemDisk 内部已经做了同样的分区展开判断，这里是在破坏性命令之前
// 显式枚举待检查设备列表，方便表驱动测试覆盖「分区是系统盘但整盘设备名不是」
// 的情况（legacy MBR /dev/sda1 作为 /boot 场景）。纯函数。
func expandPartitions(device string) []string {
	devs := []string{device}
	for i := 1; i <= 9; i++ {
		devs = append(devs, fmt.Sprintf("%s%d", device, i))
		devs = append(devs, fmt.Sprintf("%sp%d", device, i))
	}
	return devs
}

// anySystemDisk 对一组设备路径逐个调用 isSystemDisk，命中任意一个即返回 true
// 及命中的设备（供 jsonError 文案使用）。纯粹的组合器，便于单测注入
// isSystemDisk 的替身（见 pool_test.go 对应用例改走可注入版本）。
func anySystemDisk(devices []string, checker func(string) bool) (string, bool) {
	for _, d := range devices {
		if checker(d) {
			return d, true
		}
	}
	return "", false
}

// handlePoolDelete destroys a storage pool and releases all its disks
func handlePoolDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	common.LockDiskOp()
	defer common.UnlockDiskOp()

	poolType := r.FormValue("pool_type")
	poolDevice := r.FormValue("pool_device")
	poolName := r.FormValue("pool_name")
	confirmName := r.FormValue("confirm_name")
	confirm := r.FormValue("confirm")
	common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s", poolType, poolDevice, poolName), "pending")
	common.EmitEvent("storage", common.EventWarn, "storage.pool_deleted",
		map[string]interface{}{"type": poolType, "device": poolDevice}, "")

	if confirm != "yes" {
		jsonError(w, "请加 confirm=yes 确认", http.StatusBadRequest)
		return
	}
	if poolName == "" || confirmName == "" || confirmName != poolName {
		jsonError(w, "确认名不匹配，请输入存储池名称", http.StatusBadRequest)
		return
	}

	// consensus P0-A1：服务端重解析 —— 不信任表单直接携带的 pool_type/pool_device，
	// 必须在实时 overview 中精确匹配到同一个池，否则可能对已变化/不存在的池、
	// 或被篡改的任意设备路径执行 wipefs/vgremove/mdadm --stop 等破坏性操作。
	livePool, found := findLivePoolFn(poolType, poolDevice)
	if !found {
		common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=池不存在或已变化", poolType, poolDevice, poolName), "rejected")
		jsonError(w, "存储池不存在或状态已变化，请刷新后重试", http.StatusConflict)
		return
	}
	_ = livePool

	var steps []string
	// 本次删池涉及的挂载点，收集后统一清理 folders.db 元数据（见 switch 之后）。
	var deletedMountPoints []string
	// 本次删池涉及的设备 UUID（A3：拆除磁盘前采集，用于 fstab 判据(c)——池未挂载时
	// findmnt 查不到挂载点，只有 UUID 行能命中残留的 fstab 条目）。采集失败（空值）
	// 的条目在 filterFstabForDeletedPool 内部会被跳过，不阻断删除流程。
	var deletedUUIDs []string
	// Requirement 2（持久化恢复，验收复查后收紧）：跨 switch 分支共享，
	// 记录本次删除在 pool_delete_recovery 表中的行 ID，0 表示尚未建立。
	// 【重要】这个函数自己不再清除该记录——无论最终是完全成功、部分
	// 失败还是配置清理失败，记录都保留到数据库里，直到管理员通过
	// /api/disk/pool/delete/recovery/confirm 显式确认之后才会被清除。
	// 理由：HTTP 响应"已经写出"不等于"客户端已经收到"（连接可能已断、
	// 代理可能已超时放弃），拿这个信号自动做出不可逆的清除决定本身就是
	// 不可靠的。参见 pool_delete_recovery.go 顶部注释第 2 点。
	var recoveryID int64

	switch poolType {
	case "lvm":
		// 1. Find VG name + member PVs BEFORE any destructive action
		// （consensus P0-A1：系统盘闸门必须在 lvremove/vgremove/wipefs 之前判定）
		// consensus R2 Item B：extractVGName 从错误的"两分支都返回
		// filepath.Base"修正为支持 mapper/LV 路径形态后，这里新增两道闸门
		// （均在 lvremove 循环即第一条破坏性命令之前）：
		//   a) vgName 必须在 `vgs -o vg_name` 真实存在的卷组列表里，否则
		//      说明名称解析失败或卷组已不存在，409 拒绝；
		//   b) pvs 成功但 memberPVs 为空——真实存在的 VG 必有成员 PV，
		//      空集合意味着名称/状态异常，这是比"pvs 执行失败"更隐蔽的
		//      异常（不报错但查不到东西），同样安全拒绝，不能让后续
		//      lvremove/vgremove 在成员列表为空的情况下裸奔。
		vgName := extractVGName(poolDevice)
		if vgName == "" {
			vgName = "vg_nas"
		}
		vgsOut, vgsErr := sudoOutputFn("/usr/sbin/vgs", "--noheadings", "-o", "vg_name")
		if vgsErr != nil {
			jsonError(w, fmt.Sprintf("无法确认卷组 %s 是否存在（vgs 执行失败），为安全起见拒绝删除: %s", vgName, vgsErr.Error()), http.StatusInternalServerError)
			return
		}
		if !vgsOutputContainsVGName(vgsOut, vgName) {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=卷组%s不存在或名称解析失败", poolType, poolDevice, poolName, vgName), "rejected")
			jsonError(w, fmt.Sprintf("卷组 %s 不存在或名称解析失败", vgName), http.StatusConflict)
			return
		}
		// pvs 失败时不能静默当"无成员"处理——memberPVs 为空、后续破坏照常执行，
		// 这些 PV 就永远查不出来了，磁盘留着 LVM2_member 签名复现幽灵盘（Minor finding）。
		// 这里选择"安全拒绝删除"：pvs 报错时中止，不执行任何破坏性操作，让用户重试。
		pvsOut, pvsErr := sudoOutputFn("/usr/sbin/pvs", "--noheadings", "-o", "pv_name", "-S", "vg_name="+vgName)
		if pvsErr != nil {
			jsonError(w, fmt.Sprintf("无法确认卷组 %s 的物理卷成员（pvs 执行失败），为安全起见拒绝删除: %s", vgName, pvsErr.Error()), http.StatusInternalServerError)
			return
		}
		memberPVs := strings.Fields(pvsOut)
		if len(memberPVs) == 0 {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=卷组%s成员PV为空", poolType, poolDevice, poolName, vgName), "rejected")
			jsonError(w, fmt.Sprintf("卷组 %s 没有查到任何物理卷成员，为安全起见拒绝删除", vgName), http.StatusInternalServerError)
			return
		}
		// consensus P0-A1：系统盘闸门 —— 对每个即将被 wipefs/pvremove 的成员 PV
		// 做系统盘检查。任一命中立即放弃整个删除，不执行任何破坏动作。
		if dev, hit := anySystemDisk(memberPVs, isSystemDisk); hit {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=成员盘%s是系统盘", poolType, poolDevice, poolName, dev), "rejected")
			jsonError(w, fmt.Sprintf("拒绝删除：卷组成员 %s 是系统盘", dev), http.StatusConflict)
			return
		}

		// Requirement 2（持久化恢复）：在第一条不可逆命令（lvremove/vgremove）
		// 之前，把本次删除涉及的全部成员 PV 落盘记录。写入失败说明持久化
		// 不可靠，必须 fail-closed 拒绝删除——不能在"连恢复记录都保存不了"
		// 的前提下执行不可逆操作（否则崩溃后没有任何落盘信息可供恢复，
		// 等同于完全没有实现这个要求）。
		var recErr error
		recoveryID, recErr = recordPoolDeleteStart(poolType, poolDevice, poolName, memberPVs)
		if recErr != nil {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=无法建立持久化恢复记录: %s", poolType, poolDevice, poolName, recErr.Error()), "rejected")
			jsonError(w, fmt.Sprintf("无法建立持久化恢复记录，为安全起见拒绝删除（避免崩溃后无法识别残留设备): %s", recErr.Error()), http.StatusInternalServerError)
			return
		}

		// 2. Find and unmount all LVs in this VG，然后 lvremove
		// Bug 2 修复：此前 umount/lvremove/vgremove/pvremove/wipefs 全部忽略返回的
		// error，任一条失败（如设备忙、权限问题）都会被当成功继续执行后续破坏性
		// 步骤，最终仍统一报告"存储池已删除"——用户以为磁盘已安全释放，实际上
		// LV/VG/PV 签名可能原样留着，复接后又以旧池身份出现（幽灵池）。现在每条
		// 破坏性命令都检查 error，失败立即中止并返回明确错误，不再继续执行。
		lvsOut, lvsErr := sudoOutputFn("/usr/sbin/lvs", "--noheadings", "-o", "lv_name,lv_path", vgName)
		if lvsErr != nil {
			jsonError(w, fmt.Sprintf("无法枚举卷组 %s 的逻辑卷（lvs 执行失败），为安全起见中止删除: %s", vgName, lvsErr.Error()), http.StatusInternalServerError)
			return
		}
		for _, line := range strings.Split(lvsOut, "\n") {
			fields := strings.Fields(strings.TrimSpace(line))
			if len(fields) >= 2 {
				lvPath := fields[1]
				// Find mountpoint — findmnt 对多挂载点（bind mount）LV 会输出多行，
				// 只取首行，避免脏值破坏判据(a)与 RemoveFolderMetaByMountPrefix（Minor finding）。
				mntOut, _ := execOutputFn("findmnt", "-n", "-o", "TARGET", "--source", lvPath)
				mountPoint := firstLine(mntOut)
				if mountPoint != "" {
					if _, err := sudoExecFn("umount", "-l", mountPoint); err != nil {
						jsonError(w, fmt.Sprintf("卸载 %s 失败，为安全起见中止删除（已完成步骤: %s): %s", mountPoint, strings.Join(steps, "; "), err.Error()), http.StatusInternalServerError)
						return
					}
					steps = append(steps, "卸载 "+mountPoint)
					deletedMountPoints = append(deletedMountPoints, mountPoint)
				}
				// 采集 UUID（A3），必须在 lvremove 之前——LV 被删后再读超级块就晚了。
				// 失败不阻断删除（尽力而为，仅用于事后 fstab 清理判据），但留痕。
				if uuidOut, err := sudoOutputFn("lsblk", "-no", "UUID", lvPath); err == nil {
					if uuid := strings.TrimSpace(uuidOut); uuid != "" {
						deletedUUIDs = append(deletedUUIDs, uuid)
					}
				}
				if _, err := sudoExecFn("/usr/sbin/lvremove", "-f", lvPath); err != nil {
					jsonError(w, fmt.Sprintf("删除 LV %s 失败，为安全起见中止删除（已完成步骤: %s): %s", lvPath, strings.Join(steps, "; "), err.Error()), http.StatusInternalServerError)
					return
				}
				steps = append(steps, "删除 LV "+lvPath)
			}
		}
		// 3. Remove VG（成员列表已在闸门前存下，不再重新查询）
		if _, err := sudoExecFn("/usr/sbin/vgremove", "-f", vgName); err != nil {
			jsonError(w, fmt.Sprintf("删除 VG %s 失败，为安全起见中止删除（已完成步骤: %s): %s", vgName, strings.Join(steps, "; "), err.Error()), http.StatusInternalServerError)
			return
		}
		steps = append(steps, "删除 VG "+vgName)
		// vgremove 是本分支的第一条不可逆命令，越过后更新恢复记录阶段。
		// 【验收复查收紧】此前更新失败只追加一条警告继续往下执行
		// pvremove/wipefs——但阶段更新失败说明持久化记录已经不可信，
		// 继续执行更多不可逆命令只会让"记录与实际状态的落差"进一步
		// 扩大。现在一旦阶段更新失败，立即停止，不再执行任何后续的
		// pvremove/wipefs；已经执行的 vgremove 不可撤销，但接下来的
		// 破坏性操作全部停止，恢复记录原样保留供人工核实。
		if phaseErr := updatePoolDeletePhase(recoveryID, "vg_removed"); phaseErr != nil {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s vg_already_removed=true phase_update_failed=%s", poolType, poolDevice, poolName, phaseErr.Error()), "partial_failure")
			jsonError(w, fmt.Sprintf(
				"卷组 %s 已删除，但更新持久化恢复记录阶段失败，为安全起见中止后续物理卷清理（已完成步骤: %s）。记录已保留，请人工核实并通过恢复确认接口处理: %s",
				vgName, strings.Join(steps, "; "), phaseErr.Error(),
			), http.StatusInternalServerError)
			return
		}
		// 4. Remove PVs — 用闸门前存下的成员列表
		//
		// issue #6（部分失败恢复性）：VG 一旦被删，buildStorageOverview 就再也
		// 看不到这个池了——下面这个循环如果像之前那样"任一 PV 失败就立即中止"，
		// 后面还没处理的 PV 会被永久放弃：没有池实体可以重试删除，用户也不知道
		// 具体是哪几块盘残留了 LVM2_member 签名（幽灵盘，裸机复接后以旧池身份
		// 复现）。这个系统目前没有持久化的池状态（overview 全部来自实时查询），
		// 在不引入新状态存储的前提下做不到"可恢复的部分失败"，所以改为保守的
		// 补救策略：VG 已经不可挽回地删除后，继续尝试每一个成员 PV 的
		// pvremove+wipefs，不因单个失败而放弃其余的，最后把所有失败的设备
		// 明确列出来，让用户知道具体要去手工处理哪些盘（而不是一句"中止删除"
		// 让人以为还有池可以重试）。
		var pvFailures []string
		var pvCleaned []string
		for _, pvName := range memberPVs {
			if !strings.HasPrefix(pvName, "/dev/") {
				continue
			}
			if _, err := sudoExecFn("/usr/sbin/pvremove", "-f", pvName); err != nil {
				pvFailures = append(pvFailures, fmt.Sprintf("%s(pvremove: %s)", pvName, err.Error()))
				continue
			}
			if _, err := sudoExecFn("/usr/sbin/wipefs", "-a", pvName); err != nil {
				pvFailures = append(pvFailures, fmt.Sprintf("%s(wipefs: %s)", pvName, err.Error()))
				continue
			}
			pvCleaned = append(pvCleaned, pvName)
			steps = append(steps, "释放 "+pvName)
		}
		if len(pvFailures) > 0 {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s vg_already_removed=true pv_failures=%s", poolType, poolDevice, poolName, strings.Join(pvFailures, ", ")), "partial_failure")
			// 具体残留设备清单经由下面的响应体交付给调用方。【验收复查收紧】
			// 不再自动清除持久化恢复记录——HTTP 响应"已写出"不等于客户端
			// 已经收到；记录原样保留，只能由管理员核实磁盘层面状态之后，
			// 通过 /api/disk/pool/delete/recovery/confirm 显式清除。
			jsonError(w, fmt.Sprintf(
				"卷组 %s 已删除，但以下物理卷未能完全释放，请手动处理（否则重新插入/组装时可能以残留 LVM 签名复现）: %s；已成功释放: %s。持久化恢复记录已保留（id=%d），核实处理完毕后请通过恢复确认接口清除",
				vgName, strings.Join(pvFailures, "; "), strings.Join(pvCleaned, ", "), recoveryID,
			), http.StatusInternalServerError)
			return
		}
		// 【验收复查收紧】pv_cleaned 是本分支最后一个阶段标记，所有破坏性
		// 命令在此之前已经全部执行完毕，阶段更新失败不会再引出进一步的
		// 破坏性操作——但依然不能悄悄吞掉，必须如实计入 steps，让管理员
		// 知道恢复记录的 Phase 字段可能与实际不一致。
		if phaseErr := updatePoolDeletePhase(recoveryID, "pv_cleaned"); phaseErr != nil {
			steps = append(steps, "警告: "+phaseErr.Error())
		}

	case "raid1", "raid0", "raid5", "raid6":
		// 1. Get member disks BEFORE any destructive action
		// （consensus P0-A1：系统盘闸门必须在 umount/mdadm --stop/--zero-superblock 之前判定）
		// consensus R1 Fix 1：detail 失败不能静默当"无成员"处理——memberDisks 为空会让
		// 系统盘闸门空转通过，umount/--stop 照常执行，而成员盘的 zero-superblock/wipefs
		// 全被跳过，留下带 RAID 超级块的幽灵成员盘（可能被开机自动重组）。对齐 lvm 分支
		// 对 pvs 失败的安全拒绝模式：detail 失败或解析结果为空都中止，不执行任何破坏动作。
		detailOut, detailErr := sudoOutputFn("/usr/sbin/mdadm", "--detail", poolDevice)
		if detailErr != nil {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=mdadm --detail执行失败", poolType, poolDevice, poolName), "rejected")
			jsonError(w, fmt.Sprintf("无法确认阵列 %s 的成员（mdadm --detail 执行失败），为安全起见拒绝删除: %s", poolDevice, detailErr.Error()), http.StatusInternalServerError)
			return
		}
		memberDisks := parseMdMemberDisks(detailOut)
		if len(memberDisks) == 0 {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=未能解析出阵列成员", poolType, poolDevice, poolName), "rejected")
			jsonError(w, fmt.Sprintf("无法确认阵列 %s 的成员（未能解析出阵列成员），为安全起见拒绝删除", poolDevice), http.StatusInternalServerError)
			return
		}
		if dev, hit := anySystemDisk(memberDisks, isSystemDisk); hit {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=成员盘%s是系统盘", poolType, poolDevice, poolName, dev), "rejected")
			jsonError(w, fmt.Sprintf("拒绝删除：阵列成员 %s 是系统盘", dev), http.StatusConflict)
			return
		}

		// Requirement 2（持久化恢复）：同 lvm 分支，在第一条不可逆命令
		// （mdadm --stop）之前落盘记录本次删除涉及的全部成员盘。
		var recErr error
		recoveryID, recErr = recordPoolDeleteStart(poolType, poolDevice, poolName, memberDisks)
		if recErr != nil {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=无法建立持久化恢复记录: %s", poolType, poolDevice, poolName, recErr.Error()), "rejected")
			jsonError(w, fmt.Sprintf("无法建立持久化恢复记录，为安全起见拒绝删除（避免崩溃后无法识别残留设备): %s", recErr.Error()), http.StatusInternalServerError)
			return
		}

		// 2. Unmount
		// Bug 2 修复：同 lvm 分支，umount/mdadm --stop/--zero-superblock/wipefs 均检查
		// error，失败立即中止，不再继续执行后续破坏性步骤或虚报删除成功。
		mntOut, _ := execOutputFn("findmnt", "-n", "-o", "TARGET", "--source", poolDevice)
		mountPoint := firstLine(mntOut)
		if mountPoint != "" {
			if _, err := sudoExecFn("umount", "-l", mountPoint); err != nil {
				jsonError(w, fmt.Sprintf("卸载 %s 失败，为安全起见中止删除（已完成步骤: %s): %s", mountPoint, strings.Join(steps, "; "), err.Error()), http.StatusInternalServerError)
				return
			}
			steps = append(steps, "卸载 "+mountPoint)
			deletedMountPoints = append(deletedMountPoints, mountPoint)
		}
		// 采集 UUID（A3），必须在 mdadm --stop 之前——阵列停止后设备节点就消失了。
		// 失败不阻断删除（尽力而为，仅用于事后 fstab 清理判据），但留痕。
		if uuidOut, err := sudoOutputFn("blkid", "-s", "UUID", "-o", "value", poolDevice); err == nil {
			if uuid := strings.TrimSpace(uuidOut); uuid != "" {
				deletedUUIDs = append(deletedUUIDs, uuid)
			}
		}
		// E8（真机实锤）：采集该阵列在 mdadm.conf 里对应的 ARRAY 行 UUID，
		// 同样必须在 --stop 之前——stop 后 --detail --scan 再也扫不到该设备。
		// 失败不阻断删除（尽力而为），但必须留痕，否则 mdadm.conf 残留问题
		// 会在事后排查时无从下手。
		mdadmConfUUID, mdadmConfUUIDErr := raidArrayUUID(nil, poolDevice)
		if mdadmConfUUIDErr != nil {
			steps = append(steps, "警告: 未能读取阵列 UUID，mdadm.conf 可能残留 ARRAY 行: "+mdadmConfUUIDErr.Error())
		}
		// 3. Stop RAID
		if _, err := sudoExecFn("/usr/sbin/mdadm", "--stop", poolDevice); err != nil {
			jsonError(w, fmt.Sprintf("停止阵列 %s 失败，为安全起见中止删除（已完成步骤: %s): %s", poolDevice, strings.Join(steps, "; "), err.Error()), http.StatusInternalServerError)
			return
		}
		steps = append(steps, "停止 "+poolDevice)
		// mdadm --stop 是本分支的第一条不可逆命令，越过后更新恢复记录阶段。
		// 【验收复查收紧】与 lvm 分支的 vg_removed 同理：更新失败说明持久化
		// 记录已经不可信，必须立即停止，不再执行后续的 zero-superblock/
		// wipefs（否则记录与实际状态的落差会进一步扩大）。已经执行的
		// --stop 不可撤销，但接下来的破坏性操作全部停止，记录原样保留。
		if phaseErr := updatePoolDeletePhase(recoveryID, "array_stopped"); phaseErr != nil {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s array_already_stopped=true phase_update_failed=%s", poolType, poolDevice, poolName, phaseErr.Error()), "partial_failure")
			jsonError(w, fmt.Sprintf(
				"阵列 %s 已停止，但更新持久化恢复记录阶段失败，为安全起见中止后续成员盘清理（已完成步骤: %s）。记录已保留，请人工核实并通过恢复确认接口处理: %s",
				poolDevice, strings.Join(steps, "; "), phaseErr.Error(),
			), http.StatusInternalServerError)
			return
		}
		// 4. Zero superblocks only on THIS array's member disks
		//
		// issue #6：同 lvm 分支——mdadm --stop 已经执行且不可逆，阵列设备节点
		// 已经消失，buildStorageOverview 不会再识别出这个池。下面如果任一成员盘
		// 失败就中止，后面的盘会被永久放弃且无池实体可重试。改为补救策略：
		// 继续处理每一块成员盘，收集失败项，最后完整列出哪些盘残留了 RAID
		// 超级块需要手工处理。
		var diskFailures []string
		var diskCleaned []string
		for _, disk := range memberDisks {
			if _, err := sudoExecFn("/usr/sbin/mdadm", "--zero-superblock", disk); err != nil {
				diskFailures = append(diskFailures, fmt.Sprintf("%s(zero-superblock: %s)", disk, err.Error()))
				continue
			}
			if _, err := sudoExecFn("/usr/sbin/wipefs", "-a", disk); err != nil {
				diskFailures = append(diskFailures, fmt.Sprintf("%s(wipefs: %s)", disk, err.Error()))
				continue
			}
			diskCleaned = append(diskCleaned, disk)
			steps = append(steps, "释放 "+disk)
		}
		if len(diskFailures) > 0 {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s array_already_stopped=true disk_failures=%s", poolType, poolDevice, poolName, strings.Join(diskFailures, ", ")), "partial_failure")
			// 具体残留设备清单经由下面的响应体交付给调用方。【验收复查收紧】
			// 不再自动清除持久化恢复记录——HTTP 响应"已写出"不等于客户端
			// 已经收到；记录原样保留，只能由管理员核实磁盘层面状态之后，
			// 通过 /api/disk/pool/delete/recovery/confirm 显式清除。
			jsonError(w, fmt.Sprintf(
				"阵列 %s 已停止，但以下成员盘未能完全清除签名，请手动处理（否则重新组装时可能残留 RAID 超级块复现）: %s；已成功释放: %s。持久化恢复记录已保留（id=%d），核实处理完毕后请通过恢复确认接口清除",
				poolDevice, strings.Join(diskFailures, "; "), strings.Join(diskCleaned, ", "), recoveryID,
			), http.StatusInternalServerError)
			return
		}
		// disks_cleaned 之后仅剩 mdadm.conf 的 ARRAY 行清理（配置层面，非
		// 破坏性磁盘命令），阶段更新失败不会再引出进一步的破坏性操作——
		// 但依然不能悄悄吞掉，如实计入 steps。
		if phaseErr := updatePoolDeletePhase(recoveryID, "disks_cleaned"); phaseErr != nil {
			steps = append(steps, "警告: "+phaseErr.Error())
		}
		// 5. 清理 mdadm.conf 里该阵列的 ARRAY 行（E8：此前这条分支从不清理，
		// 删池成功后 conf 仍留被删阵列的行；重建新池后旧 UUID+新 UUID 两条
		// 同指一个设备名的 ARRAY 行共存，initramfs 同带，重启装配命名冲突
		// 风险）。mdadmConfUUID 为空（上面采集失败）时 removeRAIDConfigByUUID
		// 原样跳过，不会误删其他阵列的行。
		if mdadmConfUUID != "" {
			if cleanupWarning, cleanupErr := removeRAIDConfigByUUID(nil, mdadmConfUUID); cleanupErr != nil {
				steps = append(steps, "清理 mdadm.conf ARRAY 行失败: "+cleanupErr.Error())
			} else if cleanupWarning != "" {
				steps = append(steps, cleanupWarning)
			} else {
				steps = append(steps, "清理 mdadm.conf ARRAY 行")
			}
		}

	case "single":
		// consensus P0-A1：系统盘闸门 —— single 分支检查 poolDevice 本身及其
		// 展开出的分区，在 umount/wipefs 之前放弃整个删除。
		if dev, hit := anySystemDisk(expandPartitions(poolDevice), isSystemDisk); hit {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=%s是系统盘", poolType, poolDevice, poolName, dev), "rejected")
			jsonError(w, fmt.Sprintf("拒绝删除：%s 是系统盘", dev), http.StatusConflict)
			return
		}
		// Independent disk: unmount + wipe
		// Bug 2 修复：umount/wipefs 检查 error，失败立即中止，不再继续执行后续
		// 破坏性步骤或虚报删除成功。
		mntOut, _ := execOutputFn("findmnt", "-n", "-o", "TARGET", "--source", poolDevice)
		mountPoint := firstLine(mntOut)
		if mountPoint != "" {
			if _, err := sudoExecFn("umount", "-l", mountPoint); err != nil {
				jsonError(w, fmt.Sprintf("卸载 %s 失败，为安全起见中止删除（已完成步骤: %s): %s", mountPoint, strings.Join(steps, "; "), err.Error()), http.StatusInternalServerError)
				return
			}
			steps = append(steps, "卸载 "+mountPoint)
			deletedMountPoints = append(deletedMountPoints, mountPoint)
		}
		// consensus P0-A1：umount 之后、wipefs 之前，确认该设备已无任何挂载
		// （findmnt 输出为空）——umount -l 是 lazy umount，设备可能仍被某些
		// 挂载命名空间/bind mount 引用，此时 wipefs 会破坏仍在使用的文件系统。
		if remaining := strings.TrimSpace(func() string {
			out, _ := execOutputFn("findmnt", "-n", "-o", "TARGET", "--source", poolDevice)
			return out
		}()); remaining != "" {
			jsonError(w, fmt.Sprintf("拒绝删除：%s 仍有挂载点 %s 未卸载", poolDevice, remaining), http.StatusConflict)
			return
		}
		// 采集 UUID（A3），必须在 wipefs 之前——wipefs 一跑超级块就被抹了。
		// 失败不阻断删除（尽力而为，仅用于事后 fstab 清理判据），但留痕。
		if uuidOut, err := sudoOutputFn("blkid", "-s", "UUID", "-o", "value", poolDevice); err == nil {
			if uuid := strings.TrimSpace(uuidOut); uuid != "" {
				deletedUUIDs = append(deletedUUIDs, uuid)
			}
		}
		// Requirement 2（持久化恢复）：wipefs 是本分支唯一且不可逆的命令，
		// 执行之前落盘记录（此分支只有一个"成员"即 poolDevice 本身）。
		var recErr error
		recoveryID, recErr = recordPoolDeleteStart(poolType, poolDevice, poolName, []string{poolDevice})
		if recErr != nil {
			common.LogAuditRequest(r, "STORAGE", "删除存储池", fmt.Sprintf("type=%s device=%s name=%s rejected=无法建立持久化恢复记录: %s", poolType, poolDevice, poolName, recErr.Error()), "rejected")
			jsonError(w, fmt.Sprintf("无法建立持久化恢复记录，为安全起见拒绝删除（避免崩溃后无法识别残留设备): %s", recErr.Error()), http.StatusInternalServerError)
			return
		}
		if _, err := sudoExecFn("/usr/sbin/wipefs", "-a", poolDevice); err != nil {
			// wipefs 本身失败：该设备尚未越过任何不可逆步骤。【验收复查收紧】
			// 此前认为"没有不可逆操作发生，记录可以放心清除"，但这个判断本身
			// 依赖"wipefs 返回非零就等于设备完全没被动过"——sudoExecFn 失败
			// 可能发生在 wipefs 已经部分写入之后（例如写到一半被信号中断、
			// I/O 错误发生在多个签名区域中的某一个之后），不能笼统当作"全无
			// 影响"处理。为保持行为一致、避免任何需要重新论证的特殊豁免，
			// 这里同样保留恢复记录，交由管理员核实设备实际状态后通过恢复
			// 确认接口清除，而不是由本函数自动判定"这次失败无需保留记录"。
			jsonError(w, fmt.Sprintf(
				"清除 %s 签名失败，为安全起见中止删除（已完成步骤: %s): %s。持久化恢复记录已保留（id=%d），核实设备实际状态后请通过恢复确认接口处理",
				poolDevice, strings.Join(steps, "; "), err.Error(), recoveryID,
			), http.StatusInternalServerError)
			return
		}
		steps = append(steps, "释放 "+poolDevice)
		// wiped 是本分支唯一且最后的破坏性步骤，阶段更新失败不会再引出
		// 进一步破坏性操作，但依然不能悄悄吞掉，如实计入 steps。
		if phaseErr := updatePoolDeletePhase(recoveryID, "wiped"); phaseErr != nil {
			steps = append(steps, "警告: "+phaseErr.Error())
		}

	default:
		jsonError(w, fmt.Sprintf("未知池类型: %s", poolType), http.StatusBadRequest)
		return
	}

	// Clean fstab entries for the deleted pool only（Fix 5b：旧逻辑按前缀 /data/nas
	// 删所有行，separate 模式多池机器删一个池会把其他保留池的开机挂载一起抹掉）。
	// lvmVgName 只在 LVM 分支非空，用于按 /dev/mapper/<vg>- 或 /dev/<vg>/ 前缀
	// 识别该池的 LVM 设备行；RAID/single 分支只靠挂载点精确匹配 + UUID 判据(c)。
	lvmVgName := ""
	if poolType == "lvm" {
		lvmVgName = extractVGName(poolDevice)
		if lvmVgName == "" {
			lvmVgName = "vg_nas"
		}
	}
	// Bug 2 修复：磁盘层已全部成功拆除（走到这里说明 switch 分支内的破坏性命令
	// 都没有报错），但收尾的配置清理（fstab/folders.db/Samba&NFS 托管配置重投影）
	// 仍可能失败。此前这些失败只是追加一条"失败"文案进 steps，最终响应永远走
	// 统一的"存储池已删除"成功文案——前端据此直接弹"删除成功"，用户看不出
	// folders.db 残留、fstab 没清、Samba 共享没重投影这些后续隐患。现在收尾阶段
	// 统一用 configCleanupFailed 标记是否有任何一步失败，响应文案据此区分
	// "完全成功" vs "磁盘已拆除但配置清理存在问题"，并把 HTTP 状态码也改为
	// 207（Multi-Status：部分成功）而不是 200，避免前端把失败当成功处理。
	var configCleanupFailed bool
	fstabData, fstabReadErr := sudoOutputFn("cat", "/etc/fstab")
	if fstabReadErr != nil {
		steps = append(steps, "读取 fstab 失败，跳过清理: "+fstabReadErr.Error())
		configCleanupFailed = true
	} else if fstabData != "" {
		content := filterFstabForDeletedPool(fstabData, deletedMountPoints, deletedUUIDs, lvmVgName)
		if content != fstabData {
			if err := common.SafeWriteFile("/etc/fstab", content); err != nil {
				steps = append(steps, "清理 fstab 失败: "+err.Error())
				configCleanupFailed = true
			} else {
				steps = append(steps, "清理 fstab")
			}
		}
	}

	// 清理 folders.db 元数据 + 重投影托管配置（与 reset.go/stream.go 整体重置同一套做法，
	// 权威源模式：只拆磁盘不清 folders.db 的话，下次 SyncAllConfigs 会照着残留元数据把
	// 已删池的 Samba/NFS 共享重新生成回来，见 reset.go 同类注释）。
	for _, mount := range deletedMountPoints {
		if n, err := RemoveFolderMetaByMountPrefix(mount); err != nil {
			steps = append(steps, "清理 folders.db 失败("+mount+"): "+err.Error())
			configCleanupFailed = true
		} else if n > 0 {
			steps = append(steps, fmt.Sprintf("清理 folders.db: %s (%d 行)", mount, n))
		}
	}
	if len(deletedMountPoints) > 0 {
		if _, err := sudoExecFn("rm", "-f", "/opt/nas/data/.last_reload"); err != nil {
			steps = append(steps, "清除 .last_reload 缓存失败(不影响数据安全，但托管配置可能不会立即重投影): "+err.Error())
			configCleanupFailed = true
		}
		if err := SyncAllConfigs(); err != nil {
			steps = append(steps, "重新生成托管配置失败: "+err.Error())
			configCleanupFailed = true
		} else {
			steps = append(steps, "重新生成 Samba/NFS 托管配置")
		}
	}

	system.ScheduleRegistryRefresh()
	// Requirement 2（修正）：写响应 ≠ 调用方收到响应。HTTP 写操作在网络层、
	// 代理层、浏览器崩溃、人直接关掉终端等场景下都可能让响应体从未被人
	// 实际看到——而这个函数到这里为止已经执行了不可逆的磁盘擦除/阵列拆除。
	// 之前"写完响应就清除恢复记录"的逻辑等于假设响应一定送达，一旦假设
	// 不成立（例如 handler 写完 200 后进程被杀 / 客户端早已断开 / 反代网关
	// 超时丢弃了响应体），恢复记录被清掉而操作员对本次销毁动作一无所知，
	// 失去了恢复记录本应提供的兜底。
	//
	// 修正后的规则：无论是下面的 207 部分成功还是 200 完全成功，恢复记录都
	// 不在这里自动清除，而是保留到管理员通过专门的确认接口
	// POST /api/disk/pool/delete/recovery/confirm（见 pool_delete_recovery.go
	// 的 confirmPoolDeleteRecovery/handlePoolDeleteRecoveryConfirm）主动确认
	// 已经核实过本次操作结果为止。该接口不执行任何擦除/阵列操作，只做
	// 数据库记录的清除，因此让管理员晚一步手动确认不会带来额外的破坏性
	// 风险，换来的是"记录是否还在"与"操作员是否已经看到并确认结果"严格
	// 对应，不再依赖"响应写成功=信息已送达"这个不成立的假设。
	if configCleanupFailed {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		common.JSONResponse(w, map[string]interface{}{
			"message":     fmt.Sprintf("存储池磁盘已拆除，但配置清理存在问题，请检查详情（共 %d 步）", len(steps)),
			"steps":       steps,
			"warning":     true,
			"recovery_id": recoveryID,
			"note":        "恢复记录已保留，请核实本次操作结果后通过 /api/disk/pool/delete/recovery/confirm 手动确认清除",
		})
		return
	}
	common.JSONResponse(w, map[string]interface{}{
		"message":     fmt.Sprintf("存储池已删除，释放 %d 步", len(steps)),
		"steps":       steps,
		"recovery_id": recoveryID,
		"note":        "恢复记录已保留，请核实本次操作结果后通过 /api/disk/pool/delete/recovery/confirm 手动确认清除",
	})
}

// ensure json import is used
var _ = json.Marshal

// filterFstabForDeletedPool 从 fstab 内容中删除属于被删池的行，保留其余行原样不变（Fix 5b）。
// 判据二选一命中即删：
//
//	(a) 挂载点（fields[1]）精确等于 deletedMounts 中某一项；
//	(b) 仅当 lvmVgName 非空（LVM 分支）——源设备（fields[0]）以 "/dev/mapper/<vgName>-"
//	    或 "/dev/<vgName>/" 为前缀。
//
// RAID/single 分支调用时 lvmVgName 传空串，只用判据 (a)，避免误删其他 separate 模式
// 下保留池（旧逻辑按 /data/nas 前缀删所有行，会把同机器其他池的开机挂载一起抹掉）。
// 注释行、空行原样保留；字段不足 2 列的行原样保留。
// filterFstabForDeletedPool 新增判据 (c)（A3）：UUID 行精确匹配 deletedUUIDs——
// 池处于未挂载状态时删除（findmnt 查不到挂载点，deletedMounts 为空），判据 (a)/(b)
// 都不命中，真机常见的 "UUID=xxx /data/nasN xfs ..." 行会残留，下次开机 systemd
// 等不到对应设备，进 emergency mode。调用方在拆除磁盘前（lvremove/mdadm --stop/
// wipefs 之前）用 blkid 采集 UUID 传入；采集失败（空值）的条目直接跳过，不影响
// 其他判据。
func filterFstabForDeletedPool(fstab string, deletedMounts []string, deletedUUIDs []string, lvmVgName string) string {
	deletedSet := map[string]bool{}
	for _, m := range deletedMounts {
		deletedSet[m] = true
	}
	deletedUUIDSet := map[string]bool{}
	for _, u := range deletedUUIDs {
		u = strings.TrimSpace(u)
		if u != "" {
			deletedUUIDSet["UUID="+u] = true
		}
	}
	mapperPrefix, vgPathPrefix := "", ""
	if lvmVgName != "" {
		mapperPrefix = "/dev/mapper/" + lvmVgName + "-"
		vgPathPrefix = "/dev/" + lvmVgName + "/"
	}

	lines := strings.Split(fstab, "\n")
	var newLines []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			newLines = append(newLines, line)
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			newLines = append(newLines, line)
			continue
		}
		// 判据 (a)：挂载点精确匹配
		if deletedSet[fields[1]] {
			continue
		}
		// 判据 (b)：仅 LVM 分支，源设备按 vgName 前缀匹配
		if lvmVgName != "" && (strings.HasPrefix(fields[0], mapperPrefix) || strings.HasPrefix(fields[0], vgPathPrefix)) {
			continue
		}
		// 判据 (c)：UUID 行精确匹配被删池的 UUID（A3：未挂载池删除时只剩这行能命中）
		if deletedUUIDSet[fields[0]] {
			continue
		}
		newLines = append(newLines, line)
	}
	return strings.Join(newLines, "\n")
}

// vgsOutputContainsVGName 判断 `vgs --noheadings -o vg_name` 的输出中是否
// 精确包含给定 vgName（逐行 trim 后精确比较，不用 Contains 子串匹配——避免
// "vg_nas" 误命中"vg_nas_backup"这类前缀相似但实际是另一个卷组的情况）。
// 纯函数，供 handlePoolDelete 的 lvm 分支闸门单测。
func vgsOutputContainsVGName(vgsOut, vgName string) bool {
	if vgName == "" {
		return false
	}
	for _, line := range strings.Split(vgsOut, "\n") {
		if strings.TrimSpace(line) == vgName {
			return true
		}
	}
	return false
}

// parseMdMemberDisks extracts member disk paths from "mdadm --detail" output.
// Example input line: "   0       8       16        0      active sync   /dev/sdb"
// Returns: ["/dev/sdb", "/dev/sdc", ...]
func parseMdMemberDisks(output string) []string {
	var disks []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, "active") && !strings.Contains(line, "spare") {
			continue
		}
		// Find /dev/ path in the line
		for _, field := range strings.Fields(line) {
			if strings.HasPrefix(field, "/dev/") {
				disks = append(disks, field)
			}
		}
	}
	return disks
}
