package diskmgmt

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"nas-panel/common"
)

// ═══════════════════════════════════════════════════════════
// 待操作队列 — 用户操作先暂存，确认后统一应用
// ═══════════════════════════════════════════════════════════

// PendingOp represents a pending folder operation
type PendingOp struct {
	ID         int    `json:"id"`
	Action     string `json:"action"` // create, update, delete
	FolderName string `json:"folder_name"`
	FolderPath string `json:"folder_path"`
	Pool       string `json:"pool"`
	Permission string `json:"permission"`
	ValidUsers string `json:"valid_users"`
	RecycleBin bool   `json:"recycle_bin"`
	SambaShare bool   `json:"samba_share"`
	NFSExport  bool   `json:"nfs_export"`
	// NFSNoRootSquash 显式开启 NFS no_root_squash（默认 root_squash 安全基线）
	NFSNoRootSquash bool `json:"nfs_no_root_squash"`
	// NFSNoRootSquashSet 区分「未传」（继承现有值）与「显式传 false」
	NFSNoRootSquashSet bool   `json:"-"`
	QuotaGB            int    `json:"quota_gb"`
	CreatedAt          string `json:"created_at"`
}

// OperationLog represents a completed operation log entry
type OperationLog struct {
	ID        int    `json:"id"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	Detail    string `json:"detail"`
	Result    string `json:"result"` // success, error
	Error     string `json:"error,omitempty"`
	CreatedAt string `json:"created_at"`
}

func initPendingDB() *sql.DB {
	db := initConfigDB()
	if db == nil {
		return nil
	}
	db.Exec(`CREATE TABLE IF NOT EXISTS pending_ops (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		action TEXT NOT NULL,
		folder_name TEXT NOT NULL,
		folder_path TEXT NOT NULL,
		pool TEXT NOT NULL DEFAULT '',
		permission TEXT NOT NULL DEFAULT 'readwrite',
		valid_users TEXT NOT NULL DEFAULT '',
		recycle_bin INTEGER NOT NULL DEFAULT 0,
		samba_share INTEGER NOT NULL DEFAULT 1,
		nfs_export INTEGER NOT NULL DEFAULT 0,
		nfs_no_root_squash INTEGER NOT NULL DEFAULT 0,
		quota_gb INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`)
	db.Exec(`CREATE TABLE IF NOT EXISTS operation_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		action TEXT NOT NULL,
		target TEXT NOT NULL,
		detail TEXT NOT NULL DEFAULT '',
		result TEXT NOT NULL DEFAULT 'success',
		error TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`)

	// Auto-cleanup: keep only last 1000 logs
	cleanupOldLogs(db)

	return db
}

// cleanupOldLogs keeps only the last 1000 operation log entries
func cleanupOldLogs(db *sql.DB) {
	var count int
	db.QueryRow("SELECT COUNT(*) FROM operation_logs").Scan(&count)
	if count > 1000 {
		db.Exec("DELETE FROM operation_logs WHERE id NOT IN (SELECT id FROM operation_logs ORDER BY id DESC LIMIT 1000)")
		log.Printf("[LOG] 日志清理: %d → 1000 条", count)
	}
}

// AddPendingOp adds a pending operation（传 PendingOp 结构体，新增字段编译期强制携带）
func AddPendingOp(op PendingOp) error {
	db := initPendingDB()
	if db == nil {
		return fmt.Errorf("数据库未初始化")
	}
	_, err := db.Exec(`INSERT INTO pending_ops (action, folder_name, folder_path, pool, permission, valid_users, recycle_bin, samba_share, nfs_export, nfs_no_root_squash, quota_gb)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		op.Action, op.FolderName, op.FolderPath, op.Pool, op.Permission, op.ValidUsers,
		boolToInt(op.RecycleBin), boolToInt(op.SambaShare), boolToInt(op.NFSExport),
		boolToInt(op.NFSNoRootSquash), op.QuotaGB)
	if err != nil {
		log.Printf("[PENDING] 添加待操作失败: %v", err)
		return err
	}
	log.Printf("[PENDING] 已暂存: %s %s", op.Action, op.FolderName)
	return nil
}

// GetPendingOps returns all pending operations
func GetPendingOps() []PendingOp {
	db := initPendingDB()
	if db == nil {
		return nil
	}
	rows, err := db.Query("SELECT id, action, folder_name, folder_path, pool, permission, valid_users, recycle_bin, samba_share, nfs_export, nfs_no_root_squash, quota_gb, created_at FROM pending_ops ORDER BY id")
	if err != nil {
		return nil
	}
	defer rows.Close()

	var ops []PendingOp
	for rows.Next() {
		var op PendingOp
		var rb, smb, nfs, nrs int
		rows.Scan(&op.ID, &op.Action, &op.FolderName, &op.FolderPath, &op.Pool, &op.Permission, &op.ValidUsers, &rb, &smb, &nfs, &nrs, &op.QuotaGB, &op.CreatedAt)
		op.RecycleBin = rb != 0
		op.SambaShare = smb != 0
		op.NFSExport = nfs != 0
		op.NFSNoRootSquash = nrs != 0
		ops = append(ops, op)
	}
	return ops
}

// PendingCount returns the number of pending operations
func PendingCount() int {
	db := initPendingDB()
	if db == nil {
		return 0
	}
	var count int
	db.QueryRow("SELECT COUNT(*) FROM pending_ops").Scan(&count)
	return count
}

// applyPendingMu 串行化整个 ApplyPendingOps：GetPendingOps() 先整表查询出
// 一份快照，循环跑完逐条执行后才按 succeededIDs 回去逐条 DELETE——这中间
// 没有任何互斥保护。两次几乎同时的调用（用户手快点了两次"应用"按钮，或
// 两个浏览器 tab 同时点）会各自拿到包含同一批尚未被删除队列项的快照，
// 导致同一条 op 被 executeCreateFolder/executeUpdateFolder/
// executeDeleteFolder 实际执行两次（mkdir 对已存在目录幂等不报错，但
// chown/ensureFolderUser/ApplyHomeACL/setFolderQuota/rm -rf 等副作用都会
// 被重复触发，delete 场景下第二次执行还会在元数据已被第一次调用清除后对
// 同一 path 再跑一次 rm -rf/配额清理，徒增风险）。整条应用流程本身是低频
// 管理操作（同 quotaMu/syncAllMu 的先例），用一把粗粒度 sync.Mutex 整体
// 串行化即可，不需要更细粒度的锁（批次5-item6 修复）。
var applyPendingMu sync.Mutex

// ApplyPendingOps applies all pending operations and clears the queue
func ApplyPendingOps(r *http.Request) ([]string, error) {
	applyPendingMu.Lock()
	defer applyPendingMu.Unlock()

	db := initPendingDB()
	if db == nil {
		return nil, fmt.Errorf("数据库未初始化")
	}

	ops := GetPendingOps()
	if len(ops) == 0 {
		return nil, nil
	}

	// 问题 5 修复：此前循环结束后无条件 `DELETE FROM pending_ops` 清空整张表——
	// 哪怕某条 op 执行失败（results 里标了 "✗"、operation_logs 也记了 "error"），
	// 它在 pending_ops 表里的那一行照样被删掉，等于这条失败的操作永久从队列
	// 消失、永远无法重试，用户只能回到 UI 手动重新填一遍。现在按 ID 精确删除：
	// 只清掉本次真正执行成功的 op，失败的保留在表里，下次 ApplyPendingOps
	// 会再次尝试（且不会重新执行已经成功过的那些）。
	var results []string
	var succeededIDs []int
	for _, op := range ops {
		var err error
		switch op.Action {
		case "create":
			err = executeCreateFolder(op)
		case "update":
			err = executeUpdateFolder(op)
		case "delete":
			err = executeDeleteFolder(op)
		}

		detail := fmt.Sprintf("%s %s (pool=%s, perm=%s, users=%s)", op.Action, op.FolderName, op.Pool, op.Permission, op.ValidUsers)
		if err != nil {
			logOp(op.Action, op.FolderName, detail, "error", err.Error())
			results = append(results, fmt.Sprintf("✗ %s %s: %v", op.Action, op.FolderName, err))
		} else {
			logOp(op.Action, op.FolderName, detail, "success", "")
			results = append(results, fmt.Sprintf("✓ %s %s", op.Action, op.FolderName))
			succeededIDs = append(succeededIDs, op.ID)
		}
		// Audit log entry for the actual filesystem change
		result := "success"
		auditDetail := fmt.Sprintf("%s 共享文件夹 %s (pool=%s, perm=%s)", map[string]string{"create": "创建", "update": "更新", "delete": "删除"}[op.Action], op.FolderName, op.Pool, op.Permission)
		if err != nil {
			result = "error"
			auditDetail += " 失败: " + err.Error()
		}
		common.LogAuditRequest(r, "STORAGE", "存储变更", auditDetail, result)
		if result == "success" {
			common.EmitEvent("storage", common.EventSuccess, "storage.pending_applied", nil, auditDetail)
		} else {
			common.EmitEvent("storage", common.EventError, "storage.pending_failed", nil, auditDetail)
		}
	}

	// 只删除本轮成功的 op，失败的留在队列里等待重试
	for _, id := range succeededIDs {
		db.Exec("DELETE FROM pending_ops WHERE id = ?", id)
	}

	// Sync configs and reload services（SyncAllConfigs 内部已含 reloadServices，勿重复调用）。
	// Bug 3 修复：此前返回的 error 被直接丢弃，上面每条 op 的创建/更新/删除即使
	// 全部执行成功，只要 Samba/NFS 托管配置重投影失败，调用方也完全看不出来——
	// "配置已应用"响应照常返回，用户以为共享已经按新配置生效，实际磁盘上的
	// smb.conf/exports 可能还是旧内容。现在把这个失败作为 error 向上返回，但
	// 不丢弃已经执行成功的 results（队列已清空、文件系统变更已落地，不是
	// "整体失败"，是"操作已执行但收尾同步失败"，调用方需要同时看到两者）。
	if err := syncAllConfigsFn(); err != nil {
		return results, fmt.Errorf("待操作已全部执行，但同步 Samba/NFS 托管配置失败: %w", err)
	}

	return results, nil
}

// DiscardPendingOps clears the pending queue without applying
func DiscardPendingOps() {
	db := initPendingDB()
	if db == nil {
		return
	}
	db.Exec("DELETE FROM pending_ops")
	log.Printf("[PENDING] 已清空待操作队列")
}

// executeCreateFolder actually creates a folder
//
// Item 3 修复：此前 mkdir/chown/SyncFolderMeta 的返回值被整条丢弃——mkdir
// 失败时 chown 会对不存在的路径报错（同样被丢弃），SyncFolderMeta 仍把该
// 文件夹写成"已存在"的元数据，函数最终返回 nil，ApplyPendingOps 据此打
// "✓ create"并把队列项清除。结果是元数据声称文件夹存在、磁盘上其实没有，
// 且操作已从队列消失、不可重试。现在任何一步失败都如实返回 error，
// 该队列项保留在队列里（ApplyPendingOps 只在全部成功后才清空队列）。
func executeCreateFolder(op PendingOp) error {
	folderPath := op.FolderPath
	if folderPath == "" {
		folderPath = filepath.Join(op.Pool, op.FolderName)
	}

	// Create directory
	if out, err := sudoExecFn("mkdir", "-p", folderPath); err != nil {
		return fmt.Errorf("创建目录失败: %s: %v", out, err)
	}

	// 非 public 文件夹：GenerateSambaConfig 用 force user=<文件夹名> 做文件级隔离，
	// 必须存在同名系统用户/组。public（由 EnsurePoolStructure 创建）走 nasUser。
	if op.FolderName != "public" {
		ensureFolderUser(op.FolderName)
		if out, err := sudoExecFn("chown", "-R", op.FolderName+":"+op.FolderName, folderPath); err != nil {
			return fmt.Errorf("目录已创建，但设置属主失败: %s: %v", out, err)
		}
		// S1: 共享目录属主是专属隔离用户(755)，fm 面板进去建不了 share 级
		// .recycle(48 强化验收实证:share级回收站 missing)。挂管理 ACL(与用户
		// home 同一机制,路径形状校验天然覆盖共享目录),默认 ACL 让后续新建
		// 文件自动带 fm 管理权。public 属主本就是 NAS_USER,无需 ACL。
		// ApplyHomeACL 按设计失败只记日志（见 common.ApplyHomeACL 注释：
		// ACL 是管理员便利层，用户本身仍可通过 SMB 正常访问），不在此中止。
		common.ApplyHomeACL(folderPath, getNASUser())
	} else {
		nasUser := getNASUser()
		if out, err := sudoExecFn("chown", "-R", nasUser+":"+nasUser, folderPath); err != nil {
			return fmt.Errorf("目录已创建，但设置属主失败: %s: %v", out, err)
		}
	}

	// Sync metadata（新文件夹默认 root_squash；no_root_squash 由 op 显式携带）
	if err := SyncFolderMeta(FolderMeta{
		Name: op.FolderName, Path: folderPath, Pool: op.Pool,
		Permission: op.Permission, ValidUsers: op.ValidUsers,
		SambaShare: op.SambaShare, NFSExport: op.NFSExport,
		NFSNoRootSquash: op.NFSNoRootSquash,
		RecycleBin:      op.RecycleBin, QuotaGB: op.QuotaGB,
	}); err != nil {
		return fmt.Errorf("目录已创建，但元数据写入失败: %v", err)
	}

	// quota_gb>0 时落地 XFS project 配额。此前只把 quota_gb 存进 folders.db
	// 元数据，setFolderQuota 仅在专用配额 API 里被调用，创建时带的配额从未生效
	// （57 验收实测抓到）。失败如实报错（如池未启用 prjquota），不静默忽略。
	if op.QuotaGB > 0 {
		if err := setFolderQuota(op.Pool, folderPath, filepath.Base(op.Pool), op.FolderName, op.QuotaGB); err != nil {
			return fmt.Errorf("文件夹已创建，但配额设置失败: %v", err)
		}
	}

	return nil
}

// ensureFolderUser 幂等创建文件夹专属系统用户/组（用于 SMB force user 文件级隔离）。
// 用户/组已存在时 groupadd -f / useradd 会返回非零，忽略即可。
func ensureFolderUser(name string) {
	common.SudoExec("groupadd", "-f", name)
	common.SudoExec("useradd", "-M", "-s", "/usr/sbin/nologin", "-g", name, name)
}

// executeUpdateFolder updates permissions.
// 文件夹级更新路径（存储页对话框）不携带 write_users：必须从 DB 读现有
// 按用户元数据并合并保留，否则会把矩阵配置的 write_users 抹掉，
// 回退文件夹级 writable=yes，只读用户静默获得写权限。
func executeUpdateFolder(op PendingOp) error {
	existing := findFolderMeta(op.FolderPath, op.FolderName)
	perm, valid, write := mergeFolderUpdate(existing, op)
	m := FolderMeta{
		Name: op.FolderName, Path: op.FolderPath, Pool: op.Pool,
		Permission: perm, ValidUsers: valid, WriteUsers: write,
		SambaShare: op.SambaShare, NFSExport: op.NFSExport,
		RecycleBin: op.RecycleBin, QuotaGB: op.QuotaGB,
	}
	// nfs_no_root_squash 三态解析（纯函数，见 resolveNFSNoRootSquash）
	m.NFSNoRootSquash = resolveNFSNoRootSquash(existing, op)
	// Item 3 修复：SyncFolderMeta 失败时必须如实返回，否则 ApplyPendingOps
	// 会把"权限其实没改成功"报告为"✓ update"。
	if err := SyncFolderMeta(m); err != nil {
		return fmt.Errorf("更新元数据失败: %v", err)
	}
	return nil
}

// resolveNFSNoRootSquash 三态决策：op 显式携带（Set=true）用 op 的值，
// 否则继承现有值，避免权限对话框未提供该字段时把 NFS 选项静默重置。
func resolveNFSNoRootSquash(existing *FolderMeta, op PendingOp) bool {
	if op.NFSNoRootSquashSet {
		return op.NFSNoRootSquash
	}
	if existing != nil {
		return existing.NFSNoRootSquash
	}
	return false
}

// findFolderMeta 按 path（事实源主键）优先、name 兜底查找现有元数据。
func findFolderMeta(path, name string) *FolderMeta {
	metas := GetAllFolderMeta()
	for i := range metas {
		if path != "" && metas[i].Path == path {
			return &metas[i]
		}
	}
	for i := range metas {
		if name != "" && metas[i].Name == name {
			return &metas[i]
		}
	}
	return nil
}

// mergeFolderUpdate 合并文件夹级更新与现有按用户元数据。纯函数，便于单测。
// 规则：
//   - op.ValidUsers 空 → 保留现有 valid_users（对话框未编辑用户列表时不清空）
//   - write_users 始终继承现有值，并裁剪保持 write ⊆ valid 不变式
//   - valid 为空时 write 一并清空（模型自洽：无 valid 即开放共享或禁用）
//   - write 非空且 perm != noaccess → perm 反向同步为 readwrite（与矩阵路径一致）
func mergeFolderUpdate(existing *FolderMeta, op PendingOp) (perm, valid, write string) {
	perm = op.Permission
	valid = strings.TrimSpace(op.ValidUsers)
	if existing == nil {
		return perm, valid, ""
	}
	if valid == "" {
		valid = strings.TrimSpace(existing.ValidUsers)
	}
	write = strings.TrimSpace(existing.WriteUsers)
	if valid == "" {
		return perm, valid, ""
	}
	write = intersectUserList(write, valid)
	if write != "" && perm != "noaccess" {
		perm = "readwrite"
	}
	return perm, valid, write
}

// intersectUserList 返回 keep 中仍存在于 allowed 的用户（保序、去重）。
func intersectUserList(keep, allowed string) string {
	allowSet := make(map[string]bool)
	for _, u := range strings.Split(allowed, ",") {
		if u = strings.TrimSpace(u); u != "" {
			allowSet[u] = true
		}
	}
	seen := make(map[string]bool)
	var out []string
	for _, u := range strings.Split(keep, ",") {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] || !allowSet[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return strings.Join(out, ",")
}

// executeDeleteFolder deletes a folder
func executeDeleteFolder(op PendingOp) error {
	path := op.FolderPath
	if path == "" {
		return fmt.Errorf("路径为空")
	}
	// 防御纵深：即使入队前已校验，执行 rm -rf 前再次 Clean + 白名单（加固轮1 #1）
	cleaned, err := common.ValidateDataPath(path, false)
	if err != nil {
		return err
	}
	path = cleaned

	// Remove Samba share
	smbConf, _ := common.SudoOutput("cat", "/etc/samba/smb.conf")
	if smbConf != "" {
		newConf := removeSambaShare(smbConf, op.FolderName)
		if newConf != smbConf {
			common.SafeWriteFile("/etc/samba/smb.conf", newConf)
		}
	}

	// Remove NFS export
	exportsData, _ := common.SudoOutput("cat", "/etc/exports")
	if exportsData != "" {
		var newLines []string
		for _, line := range strings.Split(exportsData, "\n") {
			fields := strings.Fields(strings.TrimSpace(line))
			if len(fields) >= 1 && fields[0] == path {
				continue
			}
			newLines = append(newLines, line)
		}
		common.SafeWriteFile("/etc/exports", strings.Join(newLines, "\n"))
		common.SudoExec("exportfs", "-a")
	}

	// 批次5-item5 修复：此前删除文件夹只做 rm -rf + RemoveFolderMeta，从未
	// 清理 /etc/projects、/etc/projid 里的 XFS project 配额映射（TODO.md 声称
	// "删除文件夹时自动清理配额"，代码里并不存在这一步）。目录删掉之后，这条
	// 映射继续指向一个已经不存在的路径，残留在文件系统和映射文件里；下次
	// getNextProjectID 算出的新 ID 如果与之冲突，或有人在同一 pool 下新建
	// 同名文件夹复用到这个 projName，会意外继承到残留的配额限制。现在先查
	// 现有元数据，若带 QuotaGB>0 则必须在删目录前清理配额，失败要如实报错，
	// 不能悄悄吞掉导致"✓ delete"却留下孤儿 project 配额。
	if existing := findFolderMeta(path, op.FolderName); existing != nil && existing.QuotaGB > 0 {
		if err := setFolderQuota(existing.Pool, path, filepath.Base(existing.Pool), op.FolderName, 0); err != nil {
			return fmt.Errorf("配额清理失败: %v", err)
		}
	}

	// Delete directory
	// Item 3 修复：rm -rf 失败（如设备忙/权限问题）此前被静默丢弃，紧接着
	// RemoveFolderMeta 照常执行——元数据被删，但目录和数据其实还在磁盘上，
	// 从此变成不再被任何地方追踪的孤儿目录。ApplyPendingOps 仍会把该队列项
	// 从 pending_ops 表清出（既有设计：队列项"已处理"，成败走 results/
	// operation_logs 如实报告，不是"重试队列"），但现在 rm 失败会让这条
	// 结果明确标 "✗ delete ...: 删除目录失败: ..."，而不是静默清掉元数据
	// 后仍报 "✓"——用户至少能看到失败、知道目录和元数据都还需要人工处理。
	if out, err := sudoExecFn("rm", "-rf", path); err != nil {
		return fmt.Errorf("删除目录失败: %s: %v", out, err)
	}

	// Remove metadata
	if err := RemoveFolderMeta(path); err != nil {
		return fmt.Errorf("目录已删除，但元数据清理失败: %v", err)
	}

	return nil
}

// ═══════════════════════════════════════════════════════════
// 操作日志
// ═══════════════════════════════════════════════════════════

func logOp(action, target, detail, result, errMsg string) {
	db := initPendingDB()
	if db == nil {
		return
	}
	db.Exec("INSERT INTO operation_logs (action, target, detail, result, error) VALUES (?, ?, ?, ?, ?)",
		action, target, detail, result, errMsg)
}

// GetOperationLogs returns recent operation logs
func GetOperationLogs(limit int) []OperationLog {
	db := initPendingDB()
	if db == nil {
		return nil
	}
	if limit <= 0 {
		limit = 100
	}
	rows, err := db.Query("SELECT id, action, target, detail, result, COALESCE(error,''), created_at FROM operation_logs ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var logs []OperationLog
	for rows.Next() {
		var l OperationLog
		rows.Scan(&l.ID, &l.Action, &l.Target, &l.Detail, &l.Result, &l.Error, &l.CreatedAt)
		logs = append(logs, l)
	}
	return logs
}

// ═══════════════════════════════════════════════════════════
// API Handlers
// ═══════════════════════════════════════════════════════════

func handlePendingList(w http.ResponseWriter, r *http.Request) {
	ops := GetPendingOps()
	if ops == nil {
		ops = []PendingOp{}
	}
	common.JSONResponse(w, map[string]interface{}{
		"pending": ops,
		"count":   len(ops),
	})
}

func handlePendingApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	results, err := ApplyPendingOps(r)
	if err != nil {
		// Bug 3 修复：此前只要 err != nil 就只回 {"error":...}，丢掉了已经
		// 成功执行的 results——如果失败原因是收尾阶段的 SyncAllConfigs（队列
		// 已清空、文件系统变更已落地），前端只能看到一句笼统错误，看不出
		// "操作其实都做完了，只是配置同步这步出问题"这个关键区别（与数据库
		// 未初始化这种彻底失败、results 恒为 nil 的情况不冲突：那种情况下
		// results 本来就是 nil，一起返回不影响语义）。
		common.JSONResponse(w, map[string]interface{}{
			"error":   err.Error(),
			"results": results,
		})
		return
	}
	common.JSONResponse(w, map[string]interface{}{
		"message": "配置已应用",
		"results": results,
	})
}

func handlePendingDiscard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	DiscardPendingOps()
	common.JSONResponse(w, map[string]interface{}{
		"message": "待操作已清空",
	})
}

func handleOperationLogs(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if l := r.URL.Query().Get("limit"); l != "" {
		fmt.Sscanf(l, "%d", &limit)
	}
	logs := GetOperationLogs(limit)
	if logs == nil {
		logs = []OperationLog{}
	}
	common.JSONResponse(w, map[string]interface{}{
		"logs": logs,
	})
}

func handleOperationLogsClear(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	db := initPendingDB()
	if db != nil {
		db.Exec("DELETE FROM operation_logs")
	}
	common.JSONResponse(w, map[string]interface{}{
		"message": "日志已清空",
	})
}
