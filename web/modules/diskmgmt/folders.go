package diskmgmt

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nas-panel/common"
)

// SharedFolder represents a shared directory in a storage volume
type SharedFolder struct {
	Name            string `json:"name"`
	Path            string `json:"path,omitempty"`
	Pool            string `json:"pool"`
	PoolName        string `json:"pool_name"`
	Source          string `json:"source"`
	Owner           string `json:"owner,omitempty"`
	Size            string `json:"size"`
	SambaShare      bool   `json:"samba_share"`
	NFSExport       bool   `json:"nfs_export,omitempty"`
	FTPAccess       bool   `json:"ftp_access,omitempty"`
	WebDAVAccess    bool   `json:"webdav_access,omitempty"`
	S3Access        bool   `json:"s3_access,omitempty"`
	Permission      string `json:"permission"`
	ValidUsers      string `json:"valid_users"`
	WriteUsers      string `json:"write_users,omitempty"`
	NFSNoRootSquash bool   `json:"nfs_no_root_squash,omitempty"`
	RecycleBin      bool   `json:"recycle_bin"`
	QuotaGB         int    `json:"quota_gb"`
	QuotaUsed       string `json:"quota_used"`
	Description     string `json:"description,omitempty"`
}

// handleListFolders lists all shared folders under storage spaces
func handleListFolders(w http.ResponseWriter, r *http.Request) {
	var folders []SharedFolder
	mounts := getExistingDataMounts()
	poolSeq := 0
	for _, m := range mounts {
		poolSeq++
		mountPoint := m["mount"]
		if !strings.HasPrefix(mountPoint, "/data") {
			continue
		}
		displayName := fmt.Sprintf("存储空间%d", poolSeq)
		poolName := extractPoolName(mountPoint)

		entries, err := os.ReadDir(mountPoint)
		if err != nil {
			out, _ := common.SudoOutput("ls", "-1", mountPoint)
			for _, name := range strings.Split(out, "\n") {
				name = strings.TrimSpace(name)
				if name == "" {
					continue
				}
				folder := SharedFolder{Name: name, Pool: displayName, PoolName: poolName}
				folders = append(folders, folder)
			}
			continue
		}

		for _, entry := range entries {
			if !entry.IsDir() || entry.Name() == "#recycle" || entry.Name() == ".recycle" {
				continue
			}
			folderPath := filepath.Join(mountPoint, entry.Name())
			folder := SharedFolder{Name: entry.Name(), Path: folderPath, Pool: displayName, PoolName: poolName}
			size, _ := common.CachedDirSize(folderPath, 60*time.Second)
			folder.Size = size
			folders = append(folders, folder)
		}
	}

	smbConf, _ := common.SudoOutput("cat", "/etc/samba/smb.conf")
	smbMap := parseSambaShares(smbConf)
	metaMap := make(map[string]FolderMeta) // path → meta（folders.db 权威源）
	for _, m := range GetAllFolderMeta() {
		metaMap[m.Path] = m
	}
	for i := range folders {
		enrichSharedFolder(&folders[i], metaMap, smbMap, smbConf)
	}

	quotaMap := make(map[string]map[string][2]string)
	for _, m := range mounts {
		mp := m["mount"]
		if !strings.HasPrefix(mp, "/data") {
			continue
		}
		out, err := common.SudoOutput("/usr/sbin/xfs_quota", "-x", "-c", "report -p -N", mp)
		if err != nil {
			continue
		}
		quotaMap[mp] = make(map[string][2]string)
		for _, line := range strings.Split(out, "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 4 && fields[0] != "#0" {
				usedKB, _ := strconv.ParseFloat(fields[1], 64)
				hardKB, _ := strconv.Atoi(fields[3])
				usedGB := fmt.Sprintf("%.1f", usedKB/1024/1024)
				limitGB := fmt.Sprintf("%d", hardKB/1024/1024)
				quotaMap[mp][fields[0]] = [2]string{usedGB, limitGB}
			}
		}
	}

	for i, f := range folders {
		for mp, projects := range quotaMap {
			if strings.HasPrefix(f.Path, mp+"/") {
				poolName := extractPoolName(mp)
				projName := projectName(poolName, f.Name)
				if quota, ok := projects[projName]; ok {
					usedGB, _ := strconv.ParseFloat(quota[0], 64)
					limitGB, _ := strconv.Atoi(quota[1])
					folders[i].QuotaGB = limitGB
					folders[i].QuotaUsed = fmt.Sprintf("%.1fG", usedGB)
				}
				break
			}
		}
	}

	common.JSONResponse(w, map[string]interface{}{"folders": folders})
}

// enrichSharedFolder 用权威源富化一个共享文件夹条目的权限/协议字段。
// 优先级：folders.db 元数据（真相源）> smb.conf 解析（未纳管目录兜底）。
// smb.conf 是生成物，SyncAllConfigs 失败/滞后时以 DB 为准，UI 不再漂移
// （storage-permission-model §八 #4 / 双源真相修复）。
func enrichSharedFolder(f *SharedFolder, metaMap map[string]FolderMeta, smbMap map[string]map[string]string, smbConf string) {
	if m, ok := metaMap[f.Path]; ok {
		f.Source = "managed"
		f.SambaShare = m.SambaShare
		f.NFSExport = m.NFSExport
		f.NFSNoRootSquash = m.NFSNoRootSquash
		f.Permission = m.Permission
		f.ValidUsers = m.ValidUsers
		f.WriteUsers = m.WriteUsers
		f.RecycleBin = m.RecycleBin
		if m.QuotaGB > 0 {
			f.QuotaGB = m.QuotaGB
		}
		return
	}
	// 未纳管目录：从 smb.conf 兜底推断（旧部署/手工建的共享）
	f.Source = "local"
	if smb, ok := smbMap[f.Path]; ok {
		f.SambaShare = true
		if smb["read_only"] == "yes" {
			f.Permission = "readonly"
		} else {
			f.Permission = "readwrite"
		}
		f.ValidUsers = smb["valid_users"]
		f.WriteUsers = smb["write_list"]
		f.RecycleBin = hasRecycleBin(smbConf, f.Name)
	} else {
		f.Permission = "noaccess"
	}
	if isNFSExported(f.Path) {
		f.NFSExport = true
	}
}

func hasRecycleBin(conf, shareName string) bool {
	inShare := false
	for _, line := range strings.Split(conf, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "["+shareName+"]" {
			inShare = true
			continue
		}
		if inShare && strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			break
		}
		if inShare && strings.Contains(strings.ToLower(trimmed), "recycle") {
			return true
		}
	}
	return false
}

// validateFolderNameAndPool 校验 create_folder 公共必填参数（pool 必须在
// /data 下、name 不含路径穿越、name 符合系统用户名规则）。从
// handleCreateFolder 机械抽取，供该 handler 与 createFolderKernel 共用，
// 保证两条路径（表单提交 / AI 工具）校验规则恒一致。
func validateFolderNameAndPool(pool, name string) error {
	if pool == "" || name == "" {
		return fmt.Errorf("pool 和 name 必填")
	}
	if !strings.HasPrefix(pool, "/data") {
		return fmt.Errorf("pool 必须在 /data 下")
	}
	if strings.Contains(name, "/") || strings.Contains(name, "..") {
		return fmt.Errorf("名称不能包含 / 或 ..")
	}
	if !isValidFolderName(name) {
		return fmt.Errorf("文件夹名只能包含小写字母、数字、下划线和短横线，且以小写字母开头（2-32 位）")
	}
	return nil
}

// applyCreateFolder 是 executeCreateFolder+SyncAllConfigs 的公共收尾：
// 从 handleCreateFolder 机械抽取，供该 handler 与 createFolderKernel 共用。
func applyCreateFolder(op PendingOp) error {
	if err := executeCreateFolder(op); err != nil {
		return fmt.Errorf("创建文件夹失败: %w", err)
	}
	if err := SyncAllConfigs(); err != nil {
		return fmt.Errorf("配置同步失败: %w", err)
	}
	return nil
}

// createFolderKernel 是 create_folder AI 工具的内核：pool/name/permission/
// quotaGB 四个参数（对齐 AI 工具 schema），valid_users 留空（开放共享，
// 与表单路径默认行为一致）、recycle_bin/nfs 均为 false、nfs_no_root_squash
// 显式 false（新文件夹默认 root_squash 安全基线，同 handleCreateFolder）。
// 复用 validateFolderNameAndPool/applyCreateFolder，不复制校验或执行逻辑。
func createFolderKernel(pool, name, permission string, quotaGB int) error {
	if err := validateFolderNameAndPool(pool, name); err != nil {
		return err
	}
	if permission == "" {
		permission = "readwrite"
	}
	if quotaGB < 0 {
		return fmt.Errorf("quota_gb 必须是非负整数")
	}
	op := PendingOp{
		Action:             "create",
		FolderName:         name,
		FolderPath:         filepath.Join(pool, name),
		Pool:               pool,
		Permission:         permission,
		SambaShare:         permission != "noaccess",
		NFSNoRootSquashSet: true,
		QuotaGB:            quotaGB,
	}
	return applyCreateFolder(op)
}

// handleCreateFolder creates a shared folder (deferred to pending queue)
func handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	pool := r.FormValue("pool")
	name := r.FormValue("name")
	permission := r.FormValue("permission")
	validUsers := r.FormValue("valid_users")
	recycleBin := r.FormValue("recycle_bin")
	quotaGBStr := r.FormValue("quota_gb")
	nfsExport := r.FormValue("nfs")

	if err := validateFolderNameAndPool(pool, name); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := validateValidUsersField(validUsers); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if permission == "" {
		permission = "readwrite"
	}

	quotaGB := 0
	if quotaGBStr != "" {
		var err error
		quotaGB, err = strconv.Atoi(quotaGBStr)
		if err != nil || quotaGB < 0 {
			jsonError(w, "quota_gb 必须是非负整数", http.StatusBadRequest)
			return
		}
	}

	folderPath := filepath.Join(pool, name)
	recycle := recycleBin == "yes"
	nfs := nfsExport == "yes"
	nfsNoRootSquash := r.FormValue("nfs_no_root_squash") == "yes"

	op := PendingOp{
		Action:     "create",
		FolderName: name,
		FolderPath: folderPath,
		Pool:       pool,
		Permission: permission,
		ValidUsers: validUsers,
		RecycleBin: recycle,
		SambaShare: permission != "noaccess",
		NFSExport:  nfs,
		// 创建路径显式携带（含 false）：新文件夹的 NFS 语义由本次请求完整决定
		NFSNoRootSquash:    nfsNoRootSquash,
		NFSNoRootSquashSet: true,
		QuotaGB:            quotaGB,
	}
	if err := applyCreateFolder(op); err != nil {
		common.JSONResponse(w, map[string]interface{}{"error": err.Error()})
		return
	}

	common.JSONResponse(w, map[string]interface{}{
		"message": fmt.Sprintf("文件夹 %s 已创建", name),
		"name":    name,
		"pool":    pool,
	})
	common.LogAuditRequest(r, "STORAGE", "创建共享文件夹", fmt.Sprintf("%s -> %s (perm=%s)", name, folderPath, permission), "success")
	common.EmitEvent("storage", common.EventInfo, "storage.folder_created",
		map[string]interface{}{"name": name, "path": folderPath, "perm": permission}, "")
}

// handleDeleteFolder deletes a shared folder (deferred to pending queue)
func handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	path := r.FormValue("path")
	confirm := r.FormValue("confirm")

	if path == "" {
		jsonError(w, "path 必填", http.StatusBadRequest)
		return
	}
	// Clean 后仍须在 /data/ 下（加固轮1 #1，阻断 /data/../etc 穿越）
	cleanedPath, err := common.ValidateDataPath(path, false)
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	path = cleanedPath
	if confirm != "yes" {
		jsonError(w, "请加 confirm=yes 确认删除", http.StatusBadRequest)
		return
	}

	if err := AddPendingOp(PendingOp{
		Action: "delete", FolderName: filepath.Base(path), FolderPath: path,
		Pool: filepath.Dir(path), SambaShare: true,
	}); err != nil {
		common.JSONResponse(w, map[string]interface{}{"error": "加入待应用队列失败: " + err.Error()})
		return
	}

	common.JSONResponse(w, map[string]interface{}{
		"message": fmt.Sprintf("文件夹 %s 已加入待应用队列", filepath.Base(path)),
		"pending": true,
	})
	common.LogAuditRequest(r, "STORAGE", "删除共享文件夹", fmt.Sprintf("%s -> %s", filepath.Base(path), path), "pending")
	common.EmitEvent("storage", common.EventWarn, "storage.folder_deleted",
		map[string]interface{}{"name": filepath.Base(path), "path": path}, "")
}

// handleFolderPermission updates folder permissions (deferred to pending queue)
func handleFolderPermission(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	path := r.FormValue("path")
	permission := r.FormValue("permission")
	validUsers := r.FormValue("valid_users")
	recycleBin := r.FormValue("recycle_bin")

	if path == "" {
		jsonError(w, "path 必填", http.StatusBadRequest)
		return
	}
	// Clean 后仍须在 /data/ 下（加固轮1 #1）
	if cleanedPath, err := common.ValidateDataPath(path, false); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	} else {
		path = cleanedPath
	}
	if err := validateValidUsersField(validUsers); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if permission == "" {
		permission = "readwrite"
	}

	shareName := filepath.Base(path)

	op := PendingOp{
		Action:     "update",
		FolderName: shareName,
		FolderPath: path,
		Pool:       filepath.Dir(path),
		Permission: permission,
		ValidUsers: validUsers,
		RecycleBin: recycleBin == "yes",
		SambaShare: permission != "noaccess",
	}
	// nfs_no_root_squash 三态：表单显式提供 yes/no 才视为「已设置」，
	// 否则 executeUpdateFolder 继承现有值（权限对话框不碰 NFS 选项时不重置）
	if v := r.FormValue("nfs_no_root_squash"); v == "yes" || v == "no" {
		op.NFSNoRootSquash = v == "yes"
		op.NFSNoRootSquashSet = true
	}
	if err := executeUpdateFolder(op); err != nil {
		common.JSONResponse(w, map[string]interface{}{"error": "更新权限失败: " + err.Error()})
		return
	}
	if err := SyncAllConfigs(); err != nil {
		common.JSONResponse(w, map[string]interface{}{"error": "配置同步失败: " + err.Error()})
		return
	}

	common.JSONResponse(w, map[string]interface{}{
		"message": fmt.Sprintf("共享 %s 权限已更新", shareName),
	})
	common.LogAuditRequest(r, "STORAGE", "更新共享文件夹", fmt.Sprintf("%s -> %s (perm=%s)", shareName, path, permission), "success")
}

// parseSambaShares returns map[sharePath]config map
func parseSambaShares(conf string) map[string]map[string]string {
	result := make(map[string]map[string]string)
	var currentName string
	var currentPath string

	for _, line := range strings.Split(conf, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			currentName = strings.Trim(trimmed, "[]")
			currentPath = ""
			continue
		}
		if currentName == "" {
			continue
		}
		if strings.Contains(trimmed, "=") {
			parts := strings.SplitN(trimmed, "=", 2)
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			lowerKey := strings.ToLower(key)

			if lowerKey == "path" {
				currentPath = val
				result[currentPath] = map[string]string{"name": currentName}
			}
			if currentPath != "" {
				if lowerKey == "read only" || lowerKey == "writable" {
					if lowerKey == "read only" {
						result[currentPath]["read_only"] = val
					} else if lowerKey == "writable" {
						if val == "yes" {
							result[currentPath]["read_only"] = "no"
						} else {
							result[currentPath]["read_only"] = "yes"
						}
					}
				}
				if lowerKey == "valid users" {
					result[currentPath]["valid_users"] = val
				}
				if lowerKey == "write list" {
					result[currentPath]["write_list"] = val
				}
			}
		}
	}
	return result
}

func removeSambaShare(conf, shareName string) string {
	lines := strings.Split(conf, "\n")
	var newLines []string
	skip := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			if trimmed == "["+shareName+"]" {
				skip = true
				continue
			} else {
				skip = false
			}
		}
		if !skip {
			newLines = append(newLines, line)
		}
	}
	return strings.Join(newLines, "\n")
}

// isValidFolderName 校验共享文件夹名是否可作为系统用户/组名。
// GenerateSambaConfig 对非 public 文件夹生成 `force user = <文件夹名>`，
// 该名称必须能被 groupadd/useradd 接受（Linux 系统用户名规则）。
func isValidFolderName(name string) bool {
	if len(name) < 2 || len(name) > 32 {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if i == 0 {
			if c < 'a' || c > 'z' {
				return false
			}
			continue
		}
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// isValidSambaUsernameEntry 校验 valid_users 字段中单个用户名条目。
// 与 users.isValidUsername 的白名单语义保持一致（字母开头，字母/数字/
// 下划线/短横线，2-32 位），但本地复制一份：diskmgmt 被 users 包反向
// import（matrix.go/create.go/users.go），不能反过来 import users，
// 否则产生 import cycle。
func isValidSambaUsernameEntry(name string) bool {
	if len(name) < 2 || len(name) > 32 {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
				return false
			}
			continue
		}
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// validateValidUsersField 校验 valid_users 表单字段（逗号分隔的用户名列表）。
// 该值最终被 smbManagedLines 原样拼进 smb.conf 的 "valid users =" 行
// （config_sync.go），不先校验的话，含换行/等号/方括号等字符的值可逃出
// 该行注入任意 smb.conf 指令或新增 share 段（对应 matrix.go #41 同类问题，
// 这里是 create_folder/folder_permission 表单路径的同一个洞）。
// 空字符串合法（表示开放共享，不限制用户），逐条按用户名白名单校验。
func validateValidUsersField(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	for _, u := range strings.Split(raw, ",") {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if !isValidSambaUsernameEntry(u) {
			return fmt.Errorf("valid_users 包含非法用户名: %q", u)
		}
	}
	return nil
}
