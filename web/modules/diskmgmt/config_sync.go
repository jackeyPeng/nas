package diskmgmt

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nas-panel/common"
	"nas-panel/modules/system"

	_ "modernc.org/sqlite"
)

var (
	configDB     *sql.DB
	configDBOnce sync.Once
)

// rclone restart 去抖：短时间多次 SyncAllConfigs 只对 rclone-s3/webdav 重启一次，
// 避免 systemctl restart 风暴触发 systemd start-limit（StartLimitBurst=5/10s）。
var (
	rcloneReloadMu    sync.Mutex
	rcloneReloadTm    = map[string]*time.Timer{}
	rcloneReloadDelay = 2 * time.Second
	// rcloneRestartCmd 执行实际重启（测试可替换）。
	rcloneRestartCmd = func(service string) {
		common.SudoExec("systemctl", "restart", service)
	}
)

// configDBPath returns the path to the config metadata database
func configDBPath() string {
	dir := "/opt/nas/data"
	if d := os.Getenv("NAS_DATA_DIR"); d != "" {
		dir = d
	}
	os.MkdirAll(dir, 0755)
	return filepath.Join(dir, "folders.db")
}

// initConfigDB opens the SQLite metadata database and seeds it from existing folders
func initConfigDB() *sql.DB {
	configDBOnce.Do(func() {
		var err error
		configDB, err = common.OpenSQLite(configDBPath())
		if err != nil {
			log.Printf("[CONFIG_SYNC] 无法打开元数据库: %v", err)
			return
		}
	})
	if configDB == nil {
		return nil
	}
	ensureFoldersSchema(configDB)
	return configDB
}

// ensureFoldersSchema 幂等：每次调用确保 folders 表存在，空表时从文件系统补种。
// 不依赖 sync.Once，folders.db 若在运行中被删除/损坏，下一次访问自动重建。
func ensureFoldersSchema(db *sql.DB) {
	db.Exec(`CREATE TABLE IF NOT EXISTS folders (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		path TEXT NOT NULL UNIQUE,
		pool TEXT NOT NULL,
		permission TEXT NOT NULL DEFAULT 'readwrite',
		valid_users TEXT NOT NULL DEFAULT '',
		write_users TEXT NOT NULL DEFAULT '',
		recycle_bin INTEGER NOT NULL DEFAULT 0,
		samba_share INTEGER NOT NULL DEFAULT 1,
		nfs_export INTEGER NOT NULL DEFAULT 0,
		nfs_no_root_squash INTEGER NOT NULL DEFAULT 0,
		quota_gb INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL DEFAULT (datetime('now')),
		updated_at TEXT NOT NULL DEFAULT (datetime('now'))
	)`)
	// 迁移：老库补 write_users 列（幂等，检测列是否存在）
	migrateWriteUsersColumn(db)
	// 空表时从文件系统补种
	var count int
	db.QueryRow("SELECT COUNT(*) FROM folders").Scan(&count)
	if count == 0 {
		seedFromFileSystem(db)
	}
}

// seedFromFileSystem scans /data for existing folders and populates metadata
func seedFromFileSystem(db *sql.DB) {
	mounts := getExistingDataMounts()
	for _, m := range mounts {
		entries, err := os.ReadDir(m["mount"])
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || entry.Name() == "#recycle" || entry.Name() == ".recycle" {
				continue
			}
			path := filepath.Join(m["mount"], entry.Name())
			name := entry.Name()

			// Check Samba
			smbConf, _ := common.SudoOutput("cat", "/etc/samba/smb.conf")
			smbMap := parseSambaShares(smbConf)
			smb, hasSamba := smbMap[path]
			perm := "readwrite"
			validUsers := ""
			writeUsers := ""
			recycle := false
			samba := hasSamba
			if hasSamba {
				if smb["read_only"] == "yes" {
					perm = "readonly"
				}
				validUsers = smb["valid_users"]
				writeUsers = smb["write_list"]
				recycle = hasRecycleBin(smbConf, name)
			}

			// Check NFS
			nfs := isNFSExported(path)

			// seed 兼容：既有 NFS 导出历史上一直是 no_root_squash，
			// 补种时保留现状（与 migrateWriteUsersColumn 的迁移语义一致）
			_, err = db.Exec(`INSERT OR IGNORE INTO folders (name, path, pool, permission, valid_users, write_users, recycle_bin, samba_share, nfs_export, nfs_no_root_squash)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				name, path, m["mount"], perm, validUsers, writeUsers, boolToInt(recycle), boolToInt(samba), boolToInt(nfs), boolToInt(nfs))
			if err != nil {
				log.Printf("[CONFIG_SYNC] seed 失败 %s: %v", name, err)
			} else {
				log.Printf("[CONFIG_SYNC] seed: %s (samba=%v nfs=%v)", name, samba, nfs)
			}
		}
	}
	log.Printf("[CONFIG_SYNC] seed 完成")
}

// FolderMeta represents a folder's metadata stored in SQLite
type FolderMeta struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	Pool       string `json:"pool"`
	Permission string `json:"permission"`
	ValidUsers string `json:"valid_users"`
	WriteUsers string `json:"write_users"`
	RecycleBin bool   `json:"recycle_bin"`
	SambaShare bool   `json:"samba_share"`
	NFSExport  bool   `json:"nfs_export"`
	// NFSNoRootSquash 显式允许 NFS 客户端 root 保留 root 权限（no_root_squash）。
	// 默认 false = root_squash（安全基线）；仅管理员按文件夹显式开启。
	NFSNoRootSquash bool   `json:"nfs_no_root_squash"`
	QuotaGB         int    `json:"quota_gb"`
	CreatedAt       string `json:"created_at"`
}

// migrateWriteUsersColumn adds the write_users column to an existing folders
// table if it is missing (idempotent, safe to run on every startup).
func migrateWriteUsersColumn(db *sql.DB) {
	if !folderColumnExists(db, "write_users") {
		if _, err := db.Exec(`ALTER TABLE folders ADD COLUMN write_users TEXT NOT NULL DEFAULT ''`); err != nil {
			log.Printf("[CONFIG_SYNC] 添加 write_users 列失败: %v", err)
			return
		}
		log.Printf("[CONFIG_SYNC] 已迁移: folders 表新增 write_users 列")
	}
	if !folderColumnExists(db, "nfs_no_root_squash") {
		if _, err := db.Exec(`ALTER TABLE folders ADD COLUMN nfs_no_root_squash INTEGER NOT NULL DEFAULT 0`); err != nil {
			log.Printf("[CONFIG_SYNC] 添加 nfs_no_root_squash 列失败: %v", err)
			return
		}
		// 升级兼容：老部署的 NFS 导出一直是 no_root_squash（历史默认），
		// 迁移时保留已导出文件夹的现状，避免升级后 NFS root 客户端静默断写。
		// 新建/新导出默认 root_squash，管理员可在面板按文件夹显式开启。
		db.Exec(`UPDATE folders SET nfs_no_root_squash=1 WHERE nfs_export=1`)
		log.Printf("[CONFIG_SYNC] 已迁移: folders 表新增 nfs_no_root_squash 列（既有导出保留 no_root_squash）")
	}
}

// folderColumnExists 检查 folders 表是否已有指定列。
func folderColumnExists(db *sql.DB, column string) bool {
	rows, err := db.Query(`PRAGMA table_info(folders)`)
	if err != nil {
		log.Printf("[CONFIG_SYNC] 检查 folders 列失败: %v", err)
		return true // 查询失败时按存在处理，避免重复 ALTER 报错刷屏
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			continue
		}
		if name == column {
			return true
		}
	}
	return false
}

// SyncFolderMeta upserts a folder's metadata (folders.db 是共享文件夹唯一权威源)。
// 传整个 FolderMeta 而非散列参数：给表加新字段时所有调用点编译期强制携带，
// 杜绝某条写入路径漏字段把其他路径的配置抹掉（write_users 事故的结构性修复）。
//
// Item 3 修复：返回 error 而非仅 log.Printf。此前调用方（尤其 pending_ops.go
// 的 executeCreateFolder/executeUpdateFolder）完全看不到这里的失败，DB 写入
// 失败时队列仍把该条操作标记"✓"并清出队列——元数据与磁盘/用户预期三者可能
// 已经不一致，却没有任何可恢复的信号。大多数既有调用点（import.go、
// pool bootstrap 等 best-effort 场景）按语句丢弃返回值即可，不受影响。
func SyncFolderMeta(m FolderMeta) error {
	db := initConfigDB()
	if db == nil {
		return fmt.Errorf("元数据库未初始化")
	}

	// Upsert: insert or update
	_, err := db.Exec(`INSERT INTO folders (name, path, pool, permission, valid_users, write_users, samba_share, nfs_export, nfs_no_root_squash, recycle_bin, quota_gb, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))
		ON CONFLICT(path) DO UPDATE SET
			name=excluded.name, pool=excluded.pool, permission=excluded.permission,
			valid_users=excluded.valid_users, write_users=excluded.write_users,
			samba_share=excluded.samba_share,
			nfs_export=excluded.nfs_export, nfs_no_root_squash=excluded.nfs_no_root_squash,
			recycle_bin=excluded.recycle_bin,
			quota_gb=excluded.quota_gb, updated_at=datetime('now')`,
		m.Name, m.Path, m.Pool, m.Permission, m.ValidUsers, m.WriteUsers,
		boolToInt(m.SambaShare), boolToInt(m.NFSExport), boolToInt(m.NFSNoRootSquash),
		boolToInt(m.RecycleBin), m.QuotaGB)
	if err != nil {
		log.Printf("[CONFIG_SYNC] 同步元数据失败: %v", err)
		return fmt.Errorf("同步元数据失败: %w", err)
	}
	return nil
}

// RemoveFolderMeta removes a folder from metadata.
// Item 3 修复：返回 error，理由同 SyncFolderMeta。
func RemoveFolderMeta(folderPath string) error {
	db := initConfigDB()
	if db == nil {
		return fmt.Errorf("元数据库未初始化")
	}
	if _, err := db.Exec("DELETE FROM folders WHERE path = ?", folderPath); err != nil {
		return fmt.Errorf("删除元数据失败: %w", err)
	}
	return nil
}

// RemoveFolderMetaByMountPrefix 删除被拆池/重置的挂载点下的所有 folders.db 元数据行
// （pool 列存的就是挂载点，如 /data/nas1；path 以 "挂载点/" 为前缀兜底覆盖 pool 列缺失/不一致的脏数据）。
// 存储重置/拆池只调系统命令清磁盘，若不清这张表，SyncAllConfigs 会照着残留元数据重新生成
// smb.conf/exports 的 Z1 托管段，造成"池已删但共享配置还在"的脏数据。
func RemoveFolderMetaByMountPrefix(mountPoint string) (int64, error) {
	db := initConfigDB()
	if db == nil {
		return 0, fmt.Errorf("无法打开元数据库")
	}
	return deleteFoldersByMountPrefix(db, mountPoint)
}

// deleteFoldersByMountPrefix 是 RemoveFolderMetaByMountPrefix 的可测部分：接收已打开的 *sql.DB，
// 不依赖全局单例，方便用 t.TempDir() 建临时 sqlite 测试 SQL 条件本身。
func deleteFoldersByMountPrefix(db *sql.DB, mountPoint string) (int64, error) {
	mountPoint = strings.TrimSuffix(mountPoint, "/")
	if mountPoint == "" {
		return 0, fmt.Errorf("挂载点为空")
	}
	res, err := db.Exec("DELETE FROM folders WHERE pool = ? OR path = ? OR path LIKE ?",
		mountPoint, mountPoint, mountPoint+"/%")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// GetAllFolderMeta returns all folder metadata
func GetAllFolderMeta() []FolderMeta {
	db := initConfigDB()
	if db == nil {
		return nil
	}
	rows, err := db.Query("SELECT id, name, path, pool, permission, valid_users, write_users, recycle_bin, samba_share, nfs_export, nfs_no_root_squash, quota_gb, created_at FROM folders ORDER BY id")
	if err != nil {
		log.Printf("[CONFIG_SYNC] 查询元数据失败: %v", err)
		return nil
	}
	defer rows.Close()

	var result []FolderMeta
	result = make([]FolderMeta, 0)
	for rows.Next() {
		var m FolderMeta
		var rb, smb, nfs, nrs int
		// 加固(TODO #34):检查 Scan 错误——此前 NULL 列(手工种库缺 NOT NULL DEFAULT '')
		// 会让 Scan 中途失败但错误被吞,行以半填充零值进入结果(如 RecycleBin=false),
		// 症状是 Name/Path 正常而依赖后续列的功能静默异常(删除误走池根回退、回收站页 shares 为空)。
		// 现在:坏行跳过 + 日志记列级错误,fail-visible。
		if err := rows.Scan(&m.ID, &m.Name, &m.Path, &m.Pool, &m.Permission, &m.ValidUsers, &m.WriteUsers, &rb, &smb, &nfs, &nrs, &m.QuotaGB, &m.CreatedAt); err != nil {
			log.Printf("[CONFIG_SYNC] 跳过无法解析的 folders 行(id 未知): %v", err)
			continue
		}
		m.RecycleBin = rb != 0
		m.SambaShare = smb != 0
		m.NFSExport = nfs != 0
		m.NFSNoRootSquash = nrs != 0
		result = append(result, m)
	}
	if err := rows.Err(); err != nil {
		log.Printf("[CONFIG_SYNC] 遍历元数据行出错: %v", err)
	}
	return result
}

// LookupSharedFolder 按 Clean 后的路径精确查找 folders.db 中已管理的共享文件夹。
// 命中返回 (meta, true, nil)；未命中返回 (FolderMeta{}, false, nil)；folders.db
// 打不开或查询失败返回非 nil error。fail-closed 语义：调用方拿到 error 必须中止
// 安装/升级，不得回落 chown 模式——把共享目录整目录 chown 给应用用户会打断
// SMB force user 的访问语义。
// 刻意用新鲜连接而非 package 级 configDBOnce 单例：initConfigDB 的失败会被
// sync.Once 永久粘死，这里每次自行打开，坏库当场报错。
func LookupSharedFolder(p string) (FolderMeta, bool, error) {
	db, err := common.OpenSQLite(configDBPath())
	if err != nil {
		return FolderMeta{}, false, fmt.Errorf("打开 folders.db 失败: %w", err)
	}
	defer db.Close()
	ensureFoldersSchema(db)

	var m FolderMeta
	var rb, smb, nfs, nrs int
	row := db.QueryRow("SELECT id, name, path, pool, permission, valid_users, write_users, recycle_bin, samba_share, nfs_export, nfs_no_root_squash, quota_gb, created_at FROM folders WHERE path = ?",
		path.Clean(strings.TrimSpace(p)))
	if err := row.Scan(&m.ID, &m.Name, &m.Path, &m.Pool, &m.Permission, &m.ValidUsers, &m.WriteUsers, &rb, &smb, &nfs, &nrs, &m.QuotaGB, &m.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return FolderMeta{}, false, nil
		}
		return FolderMeta{}, false, fmt.Errorf("查询 folders 失败: %w", err)
	}
	m.RecycleBin = rb != 0
	m.SambaShare = smb != 0
	m.NFSExport = nfs != 0
	m.NFSNoRootSquash = nrs != 0
	return m, true, nil
}

// ═══════════════════════════════════════════════════════════
// 配置生成引擎
// ═══════════════════════════════════════════════════════════

const managedStart = "# === Z1 MANAGED SHARES START ==="
const managedEnd = "# === Z1 MANAGED SHARES END ==="

// buildSambaManagedBlock 构造 smb.conf 的 Z1 托管段完整文本（含 START/END 标记）。
// 从 GenerateSambaConfig 抽出的纯函数——两者逐字节行为不变，供
// CheckConfigConsistency（consensus P1-B/C2）与 generateManagedBlock 复用，
// 避免"期望输出"与"实际写盘内容"用两套独立实现、必然逐渐漂移的问题。
func buildSambaManagedBlock(metas []FolderMeta, nasUser string) string {
	var sb strings.Builder
	sb.WriteString(managedStart + "\n")
	for _, m := range metas {
		if !m.SambaShare {
			continue
		}

		// 文件夹类型决定 force user/group 与 mask：
		//   public → 全用户读写，force user=nasUser，force group=nasusers，mask 0775
		//   home   → 用户主目录，force user=owner，mask 0700
		isPublic := m.Name == "public"
		forceUser := nasUser
		forceGroup := nasUser
		mask := "0775"
		if isPublic {
			forceGroup = "nasusers"
		} else {
			forceUser = m.Name
			forceGroup = m.Name
			mask = "0700"
		}

		writeMode, writeList, validLine := smbManagedLines(m, nasUser)

		// inherit acls = yes：建文件时保留默认 ACL（不按 create mask 把 ACL
		// mask 压成 0）。应用 storage 共享目录的 ACL 授权依赖它——真机实测
		// 私有共享 create mask=0700 时默认 ACL 里 nasapp-<id> 条目变成
		// effective:---，应用读不到 SMB 新建文件；开启后无默认 ACL 的共享
		// 行为不变（无条目可继承，mask 仍由 mode 决定）。
		sb.WriteString(fmt.Sprintf(`
[%s]
   path = %s
   browseable = yes
   inherit acls = yes
   %s
%s%s   create mask = %s
   directory mask = %s
   force user = %s
   force group = %s
`, m.Name, m.Path, writeMode, validLine, writeList, mask, mask, forceUser, forceGroup))

		if m.RecycleBin {
			// per-share 回收站（TODO #25 / Architecture v1.0 第十条）：
			// .recycle/<user>/ 存于共享目录内，删除=rename（跨设备移动不再 copy+delete），
			// 恢复=rename 回原路径，保留目录树上下文。hide files 对 SMB 客户端隐藏。
			//
			// 批次5-item7 修复：vfs objects 是 share 级参数，不会与 [global]
			// 段合并——这里原先只写 `vfs objects = recycle`，会把 [global]
			// 的 `catia fruit streams_xattr` 整体覆盖掉，导致开了回收站的
			// 共享对 macOS 客户端失去 fruit 兼容（资源分叉/扩展属性/posix
			// rename 行为异常）。docs/protocol-service-configs.md §1.5 已
			// 记录此问题，候选修法是显式把 global 模块带上再加 recycle，
			// 这里落地该修法。
			sb.WriteString(`   vfs objects = catia fruit streams_xattr recycle
   recycle:repository = .recycle/%U
   recycle:keeptree = yes
   recycle:versions = yes
   recycle:touch = yes
   recycle:directory_mode = 0700
   hide files = /.recycle/
`)
		}
	}
	sb.WriteString(managedEnd + "\n")
	return sb.String()
}

// isCatFileNotExist 判断 `sudo cat <path>` 的失败是否为"文件不存在"这一
// 合法场景（smb.conf/exports 首次生成、文件被意外删除等），不应当被当作
// 真实故障拦截；其余失败（权限不够、sudo 鉴权失败、I/O 错误等）必须向上
// 传播，不能被当成"空文件"静默吞掉继续往下写（Bug 3）。
// cat 在文件不存在时以 exit 1 退出，stderr 形如：
//
//	cat: /etc/samba/smb.conf: No such file or directory   (C/英文 locale)
//	cat: /etc/samba/smb.conf: 没有那个文件或目录            (zh_CN locale)
//
// os/exec 的 *exec.ExitError.Stderr 在用 Output()（非 CombinedOutput()）时
// 会保留最多 32KB 的 stderr 内容，SudoOutput 正是用 Output()，因此可以在
// 这里按子串匹配两种 locale 文案，不依赖 errors.Is/Unwrap 到特定错误类型
// （sudo 包装了一层，底层仍是 *exec.ExitError）。
func isCatFileNotExist(err error) bool {
	if err == nil {
		return false
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return false
	}
	stderr := string(exitErr.Stderr)
	return strings.Contains(stderr, "No such file or directory") ||
		strings.Contains(stderr, "没有那个文件或目录")
}

// GenerateSambaConfig generates the managed section of smb.conf from metadata
func GenerateSambaConfig() error {
	metas := GetAllFolderMeta()
	if metas == nil {
		return fmt.Errorf("无法读取元数据")
	}
	return generateSambaConfigWithMetas(metas)
}

// generateSambaConfigWithMetas 是 GenerateSambaConfig 的可测核心：接收已加载的
// metas，不依赖 GetAllFolderMeta()/initConfigDB() 的全局单例 sqlite 连接（该
// 连接路径受 NAS_DATA_DIR 影响且用 sync.Once 固定，不便在单测中按用例切换）。
// 行为与 GenerateSambaConfig 剩余部分逐字节一致，仅把"取 metas"这一步剥离出去。
func generateSambaConfigWithMetas(metas []FolderMeta) error {
	nasUser := getNASUser()
	managedBlock := buildSambaManagedBlock(metas, nasUser)

	// Read current smb.conf — Bug 3 修复：此前 SudoOutput 的 error 被直接丢弃
	// (current, _ :=)，cat 因权限/sudo 鉴权失败而非"文件不存在"返回空字符串时，
	// 会被当成"配置文件原本就是空的"，继而用 replaceManagedBlock 在空文本基础上
	// 拼出的新内容覆盖写回，可能把 smb.conf 里用户手写的非托管配置段整个抹掉。
	// 现在区分"文件不存在"（合法、按空内容继续）与其他失败（中止并返回错误）。
	current, readErr := sudoOutputFn("cat", "/etc/samba/smb.conf")
	if readErr != nil && !isCatFileNotExist(readErr) {
		return fmt.Errorf("读取 smb.conf 失败: %w", readErr)
	}

	// Replace or append managed section
	newConf := replaceManagedBlock(current, managedBlock)
	if newConf == current {
		return nil // No change
	}

	// Write back — Bug 3 修复：此前 SafeWriteFile 的 error 被直接丢弃，写失败
	// （磁盘满/权限问题）时上层 SyncAllConfigs 却认为本次同步成功，folders.db
	// 元数据与磁盘上实际的 smb.conf 从此不一致，且这种不一致不会被任何后续
	// 调用重新发现（除非内容恰好再变化一次）。现在失败必须返回错误，由调用方
	// （SyncAllConfigs）决定如何向用户/日志呈现。
	if err := safeWriteFileFn("/etc/samba/smb.conf", newConf); err != nil {
		return fmt.Errorf("写入 smb.conf 失败: %w", err)
	}
	log.Printf("[CONFIG_SYNC] Samba 配置已更新 (%d 个共享)", len(metas))
	return nil
}

// buildNFSManagedBlock 构造 /etc/exports 的 Z1 托管段完整文本（含 START/END 标记）。
// 从 GenerateNFSConfig 抽出的纯函数，理由同 buildSambaManagedBlock（consensus P1-B/C2）。
func buildNFSManagedBlock(metas []FolderMeta) string {
	var sb strings.Builder
	sb.WriteString(managedStart + "\n")
	// 所有服务对所有网段开放：NFS 导出用 *（不再限制本机网段）
	for _, m := range metas {
		if !m.NFSExport {
			continue
		}
		// 家用可用性优先（2026-09-24 产品决策，反转 09-21 的 root_squash 安全基线）：
		// rw 一律 no_root_squash,insecure（挂载即可写、NAT 后客户端可挂），选项见 nfsExportOpts
		sb.WriteString(fmt.Sprintf("%s *(%s)\n", m.Path, nfsExportOpts(m)))
	}
	sb.WriteString(managedEnd + "\n")
	return sb.String()
}

// GenerateNFSConfig generates the managed section of /etc/exports from metadata
func GenerateNFSConfig() error {
	metas := GetAllFolderMeta()
	if metas == nil {
		return fmt.Errorf("无法读取元数据")
	}
	return generateNFSConfigWithMetas(metas)
}

// generateNFSConfigWithMetas 是 GenerateNFSConfig 的可测核心，理由同
// generateSambaConfigWithMetas。
func generateNFSConfigWithMetas(metas []FolderMeta) error {
	managedBlock := buildNFSManagedBlock(metas)

	// Bug 3 修复：同 GenerateSambaConfig，读取失败区分"文件不存在"（合法，按
	// 空内容继续）与其他失败（中止返回错误，不拿空内容覆盖手写的 exports）。
	current, readErr := sudoOutputFn("cat", "/etc/exports")
	if readErr != nil && !isCatFileNotExist(readErr) {
		return fmt.Errorf("读取 exports 失败: %w", readErr)
	}
	newConf := replaceManagedBlock(current, managedBlock)
	if newConf != current {
		// Bug 3 修复：写入的 error 此前被丢弃——写失败时 exportfs 对着没更新的
		// 旧文件重新生效，表面"同步成功"实际配置没变，必须向上传播。
		if err := safeWriteFileFn("/etc/exports", newConf); err != nil {
			return fmt.Errorf("写入 exports 失败: %w", err)
		}
		log.Printf("[CONFIG_SYNC] NFS 配置已更新")
	}

	// Bug 2 修复：此前 newConf == current 时整个函数直接 return nil，连
	// exportfs -a 都不执行。如果上一次调用已经把新内容写进 /etc/exports，
	// 但那一次的 exportfs -a 失败了（比如内核模块未加载/路径暂时不可导出），
	// 配置文件内容从此与 current 相同，之后任何一次重试只要 content 没变化
	// 就会被这个分支短路，exportfs 永远不会被重新执行，用户看到的"重试"
	// 其实什么都没做却汇报成功。exportfs -a 是幂等的只读式重新装载命令
	// （不修改 /etc/exports，只是让内核导出表与文件内容重新对齐），即使本次
	// 内容未变化也无条件执行一次，确保重试场景下内核导出表最终与文件内容
	// 一致；执行失败必须向上传播，不能被"内容未变化"掩盖。
	if _, err := sudoExecFn("exportfs", "-a"); err != nil {
		return fmt.Errorf("exportfs -a 执行失败: %w", err)
	}
	return nil
}

// syncAllMu 串行化整条「folders.db → smb.conf/exports 投影 → 服务重载」链路：
// SyncAllConfigs 有 12 个调用点（folders/import/pending_ops/pool/reset/stream/
// users 等），并发编辑场景下多个 goroutine 同时生成配置+reload 服务可能交错
// （已知问题 §八 #7，如 A 写完 smb.conf 还没 reload，B 已经读到旧 metas 覆盖写回），
// 整体串行化后同一时刻只有一条链路在跑。已核实无重入：SyncAllConfigs 内部不
// 调用 applyPendingOps 或任何会回调自身的函数，不存在同一 goroutine 二次
// Lock 的死锁风险。单管理员场景锁竞争可忽略，不用 RWMutex/TryLock。
var syncAllMu sync.Mutex

// SyncAllConfigs regenerates all configs from metadata and reloads services
func SyncAllConfigs() error {
	syncAllMu.Lock()
	defer syncAllMu.Unlock()

	var errs []string
	changed := false

	if err := GenerateSambaConfig(); err != nil {
		errs = append(errs, "Samba: "+err.Error())
	} else {
		changed = true
	}

	if err := GenerateNFSConfig(); err != nil {
		errs = append(errs, "NFS: "+err.Error())
	} else {
		changed = true
	}

	if changed {
		// Bug 2 修复：reloadServices 此前返回值是 void，Samba reload 与
		// fallback restart 两步都失败时只会 log.Printf，SyncAllConfigs 对此
		// 一无所知——配置文件已经写好但 smbd 进程仍在用旧配置服务，调用方
		// （pool/import/pending_ops/stream 等）却会认为整次同步成功。现在
		// 必须捕获并汇入 errs，让"配置写成功但服务没真正生效"也算同步失败。
		if err := reloadServices(); err != nil {
			errs = append(errs, "服务重载: "+err.Error())
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("配置同步失败: %s", strings.Join(errs, "; "))
	}

	if changed {
		system.ScheduleRegistryRefresh()
	}
	return nil
}

// reloadServices reloads all services after config changes.
//
// Bug 2 修复：此前返回值是 void，smbd reload 与 fallback restart 两步全部
// 失败时只 log.Printf，调用方 SyncAllConfigs 无从得知"配置文件已更新但
// smbd 进程仍在跑旧配置"这个不一致状态，永远汇报同步成功。现在 reload 与
// restart 都失败才算 Samba 重载失败并向上返回错误；reload 失败但 restart
// 成功仍视为最终达到了目的（服务确实用上了新配置），不报错，只留日志。
// FTP/WebDAV/S3 三个分支维持原先"尽力而为、只记日志"的次要路径不变——
// 这几个在 TASK-8 拍板里不是本次 Bug 2 的范围，改动面保持最小。
func reloadServices() error {
	// Samba: graceful reload (no disconnect)；两个 seam 调用都改走
	// sudoOutputFn/sudoExecFn（此前直接调 common.SudoOutput/SudoExec，
	// 测试无法注入失败场景）。
	var reloadErr error
	if out, err := sudoOutputFn("systemctl", "reload", "smbd"); err != nil {
		log.Printf("[CONFIG_SYNC] smbd reload 失败: %s", out)
		// Fallback: restart
		if _, rerr := sudoExecFn("systemctl", "restart", "smbd"); rerr != nil {
			log.Printf("[CONFIG_SYNC] smbd restart 兜底也失败: %v", rerr)
			reloadErr = fmt.Errorf("smbd reload 失败(%v)且 restart 兜底也失败(%v)", err, rerr)
		} else {
			log.Printf("[CONFIG_SYNC] smbd 已重启")
		}
	} else {
		log.Printf("[CONFIG_SYNC] smbd 已重载配置")
	}

	// NFS: exportfs -a already called in GenerateNFSConfig, no restart needed

	// FTP: reload config
	if isServiceActive("vsftpd") {
		common.SudoExec("systemctl", "reload", "vsftpd")
		log.Printf("[CONFIG_SYNC] vsftpd 已重载")
	}

	// WebDAV/S3: restart（rclone 不支持 reload）。去抖合并：短时间多次配置同步
	// 只重启一次，避免 systemctl restart 风暴触发 systemd start-limit。
	if isServiceActive("rclone-webdav") {
		restartRcloneDebounced("rclone-webdav")
	}

	if isServiceActive("rclone-s3") {
		restartRcloneDebounced("rclone-s3")
	}

	// Record reload timestamp
	markReloaded()
	return reloadErr
}

// restartRcloneDebounced 合并短时间内的多次 rclone restart 请求：
// 每次调用重置计时器，rcloneReloadDelay 内无新请求才执行一次 restart（trailing），
// 既避免 start-limit 风暴，又保证最终配置生效。
func restartRcloneDebounced(service string) {
	rcloneReloadMu.Lock()
	defer rcloneReloadMu.Unlock()
	if t, ok := rcloneReloadTm[service]; ok {
		t.Stop()
	}
	rcloneReloadTm[service] = time.AfterFunc(rcloneReloadDelay, func() {
		rcloneRestartCmd(service)
		log.Printf("[CONFIG_SYNC] %s 已重启（合并）", service)
		rcloneReloadMu.Lock()
		delete(rcloneReloadTm, service)
		rcloneReloadMu.Unlock()
	})
}

// isServiceActive checks if a systemd service is active.
//
// 改走 sudoOutputFn seam（此前直接调 common.SudoOutput）：reloadServices 的
// 单测需要对 vsftpd/rclone-webdav/rclone-s3 这几个 isServiceActive 分支做
// 确定性控制，否则测试机上恰好真的跑着 vsftpd 时，Bug 2 的 reloadServices
// 单测会去真实执行 sudo systemctl reload vsftpd（任务书明确禁止测试触达
// 真实磁盘/服务）。生产路径行为不变，默认仍是 common.SudoOutput。
func isServiceActive(name string) bool {
	out, err := sudoOutputFn("systemctl", "is-active", name)
	return err == nil && strings.TrimSpace(out) == "active"
}

// verifyServiceConfig checks if a running service matches the config on disk
func verifyServiceConfig() []string {
	var issues []string

	// Compare config mtime against last reload timestamp
	reloadFile := "/opt/nas/data/.last_reload"
	reloadStamp, _ := common.SudoOutput("cat", reloadFile)
	reloadStamp = strings.TrimSpace(reloadStamp)

	configMtime, _ := common.SudoOutput("stat", "-c", "%Y", "/etc/samba/smb.conf")
	configMtime = strings.TrimSpace(configMtime)

	if reloadStamp == "" {
		// No reload recorded yet, skip check
		return nil
	}

	if configMtime > reloadStamp {
		issues = append(issues, "Samba 配置文件已更新但服务可能未重载，请点击修复配置")
	}

	return issues
}

// markReloaded writes the current config mtime as the last reload timestamp
func markReloaded() {
	reloadFile := "/opt/nas/data/.last_reload"
	configMtime, _ := common.SudoOutput("stat", "-c", "%Y", "/etc/samba/smb.conf")
	common.SafeWriteFile(reloadFile, strings.TrimSpace(configMtime))
}

// ═══════════════════════════════════════════════════════════
// 一致性检查
// ═══════════════════════════════════════════════════════════

// ConfigIssues represents configuration consistency problems
type ConfigIssues struct {
	HasIssues bool     `json:"has_issues"`
	Issues    []string `json:"issues"`
}

// CheckConfigConsistency compares file system + metadata + config files
func CheckConfigConsistency() ConfigIssues {
	var issues ConfigIssues

	metas := GetAllFolderMeta()

	// 1. Check: folders in metadata but directory missing
	for _, m := range metas {
		if _, err := os.Stat(m.Path); os.IsNotExist(err) {
			issues.HasIssues = true
			issues.Issues = append(issues.Issues, fmt.Sprintf("文件夹 %s 在元数据中存在但目录已丢失: %s（已自动清理）", m.Name, m.Path))
			// Auto-cleanup: remove stale metadata entry
			RemoveFolderMeta(m.Path)
		}
	}

	// 2.（已移除）池根下未纳管目录扫描——filemgmt 时代池根直属目录是合法用户数据
	// （上传/新建目录权限对齐有专门的池根直属 0644 分支，回收站有 (根目录 nasN) 伪共享），
	// 旧「目录存在但未在面板中管理」检查会把正常文件管理操作误报为配置不一致；
	// 真实配置漂移由下面 smb.conf / exports 托管段与 folders.db 的对账覆盖。

	// 3. Check: smb.conf managed section matches metadata
	// consensus P1-B/C2：此前 expectedSamba 算出来直接 `_ =` 丢弃，只检查托管段
	// 标记存在性，标记在、内容和 folders.db 已经不一致（配置漂移）的场景完全
	// 检测不出来。现在提取文件里 managedStart…managedEnd 之间的实际内容，与
	// generateManagedBlock 的期望输出比对（归一化行尾空白/末尾换行后精确比较）；
	// 标记存在但内容一致不报——本函数保持只报告不自动修复。
	smbConf, _ := common.SudoOutput("cat", "/etc/samba/smb.conf")
	expectedSamba := generateManagedBlock(metas, "samba")
	actualSambaSection, hasSambaBlock := extractManagedSection(smbConf)
	if len(metas) > 0 && !hasSambaBlock {
		issues.HasIssues = true
		issues.Issues = append(issues.Issues, "Samba 配置缺少 Z1 托管段标记")
	}
	// If no managed folders but block still exists, flag as stale
	if len(metas) == 0 && hasSambaBlock {
		issues.HasIssues = true
		issues.Issues = append(issues.Issues, "Samba 配置存在残留的 Z1 托管段标记（无托管文件夹）")
	}
	if len(metas) > 0 && hasSambaBlock && managedSectionDrifted(actualSambaSection, expectedSamba) {
		issues.HasIssues = true
		issues.Issues = append(issues.Issues, "Samba/NFS 托管段与 folders.db 不一致（配置漂移）")
	}

	// 4. Check: exports managed section matches metadata
	exports, _ := common.SudoOutput("cat", "/etc/exports")
	expectedNFS := generateManagedBlock(metas, "nfs")
	actualNFSSection, hasNFSBlock := extractManagedSection(exports)
	if len(metas) > 0 && !hasNFSBlock {
		issues.HasIssues = true
		issues.Issues = append(issues.Issues, "NFS 配置缺少 Z1 托管段标记")
	}
	if len(metas) == 0 && hasNFSBlock {
		issues.HasIssues = true
		issues.Issues = append(issues.Issues, "NFS 配置存在残留的 Z1 托管段标记（无托管文件夹）")
	}
	if len(metas) > 0 && hasNFSBlock && managedSectionDrifted(actualNFSSection, expectedNFS) {
		issues.HasIssues = true
		issues.Issues = append(issues.Issues, "Samba/NFS 托管段与 folders.db 不一致（配置漂移）")
	}

	// 5. Check: services have loaded the latest config
	serviceIssues := verifyServiceConfig()
	if len(serviceIssues) > 0 {
		issues.HasIssues = true
		issues.Issues = append(issues.Issues, serviceIssues...)
	}

	return issues
}

// ═══════════════════════════════════════════════════════════
// 辅助函数
// ═══════════════════════════════════════════════════════════

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// nfsExportOpts 生成单个文件夹的 NFS 导出选项。
// 产品定位是家用/小白用户，可用性优先：默认 no_root_squash + insecure，
// 让客户端"挂载即可写"，不出现看不懂的权限报错。
//   - insecure：允许 >=1024 源端口。NAT 后的客户端源端口会被重映射为高位端口，
//     默认 secure 会被 mountd 以 "illegal port" 拒绝（表现为 access denied）。
//   - no_root_squash：客户端 root 保持 root，挂载后可直接写入，
//     避免"挂上了却 Permission denied"的困惑。
//
// NFSNoRootSquash 字段保留（DB 兼容），默认已是 no_root_squash，不再影响生成结果。
// readonly 共享一律 ro（不加写相关选项）。
func nfsExportOpts(m FolderMeta) string {
	if m.Permission == "readonly" {
		return "ro,sync,no_subtree_check,insecure"
	}
	return "rw,sync,no_subtree_check,no_root_squash,insecure"
}

// smbShareParams 决定单个 SMB 共享的权限模式。
// 返回 (writeMode, writeList)：
//
//	write_users 非空 → 按用户粒度：read only = yes + write list（write list 覆盖 read only）
//	write_users 为空 → 兼容旧数据：文件夹级 permission 决定 read only / writable
func smbShareParams(m FolderMeta, nasUser string) (string, string) {
	writeList := ""
	writeMode := "writable = yes"
	if strings.TrimSpace(m.WriteUsers) != "" {
		writeMode = "read only = yes"
		writeList = "   write list = " + m.WriteUsers + "\n"
	} else if m.Permission == "readonly" {
		writeMode = "read only = yes"
	}
	return writeMode, writeList
}

// smbManagedLines 决定托管共享段的写模式/write list/valid users 三行。
// public 且无按用户元数据 → 开放共享（不设 valid users，所有认证用户可读写）；
// 其余（含 public 被按用户编辑后）→ valid users + smbShareParams 按用户粒度。
func smbManagedLines(m FolderMeta, nasUser string) (writeMode, writeList, validLine string) {
	writeMode = "writable = yes"
	hasPerUser := strings.TrimSpace(m.ValidUsers) != "" || strings.TrimSpace(m.WriteUsers) != ""
	if m.Name == "public" && !hasPerUser {
		// 开放共享：guest ok 让局域网设备（电视/手机/访客电脑）免账号直接访问，
		// 写入经 force user 统一映射到服务账号。管理员一旦按用户编辑过权限，
		// 走 hasPerUser 分支恢复账号制。
		return writeMode + "\n   guest ok = yes", "", ""
	}
	users := m.ValidUsers
	if users == "" {
		users = m.Name
	}
	validLine = fmt.Sprintf("   valid users = %s\n", users)
	writeMode, writeList = smbShareParams(m, nasUser)
	return writeMode, writeList, validLine
}

// getNASUser returns the NAS service account name used for force user/group.
func getNASUser() string {
	user := common.GetNASUser()
	if user == "" {
		user = os.Getenv("NAS_USER")
	}
	if user == "" {
		user = "root"
	}
	return user
}

// detectLANSubnet 已移除：NFS 导出改为 *（所有网段开放），不再检测本机网段

// replaceManagedBlock replaces or inserts the managed block in config content.
// Strips any existing managed block (everything between the first START marker and
// the last END marker, plus orphaned markers), then appends the fresh block.
func replaceManagedBlock(current, managedBlock string) string {
	startIdx := strings.Index(current, managedStart)
	endIdx := strings.LastIndex(current, managedEnd)

	var body string
	switch {
	case startIdx >= 0 && endIdx >= startIdx:
		// Normal case: strip [first START .. last END] inclusive.
		body = current[:startIdx] + current[endIdx+len(managedEnd):]
	case startIdx >= 0:
		// Orphan START without END: strip from START to EOF.
		body = current[:startIdx]
	case endIdx >= 0:
		// Orphan END without START: strip the stray marker.
		body = current[:endIdx] + current[endIdx+len(managedEnd):]
	default:
		body = current
	}

	// Remove managed shares from body (they'll be regenerated in the managed block)
	metas := GetAllFolderMeta()
	for _, m := range metas {
		body = removeShareFromBody(body, m)
	}

	// Clean up extra whitespace
	body = strings.TrimRight(body, "\n")

	return body + "\n\n" + strings.TrimRight(managedBlock, "\n") + "\n"
}

// removeShareFromBody removes a managed share from the config body (non-managed area)
func removeShareFromBody(body string, m FolderMeta) string {
	lines := strings.Split(body, "\n")
	var result []string

	// For smb.conf: remove [sharename] sections
	skipSection := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sectionName := trimmed[1 : len(trimmed)-1]
			if sectionName == m.Name {
				skipSection = true
				continue
			}
			skipSection = false
		}
		if skipSection {
			continue
		}
		// For exports: remove lines starting with the path
		if strings.HasPrefix(trimmed, m.Path) {
			continue
		}
		result = append(result, line)
	}
	return strings.Join(result, "\n")
}

// generateManagedBlock 生成期望的托管段完整文本，供 CheckConfigConsistency
// 与实际文件内容比对（consensus P1-B/C2）。此前这里是"简化版预览"（samba 只写
// [name]、nfs 只写 "path ..."），与 GenerateSambaConfig/GenerateNFSConfig 真正
// 写盘的内容完全不是一回事，没法做有意义的内容比对——现在直接复用同一套
// buildSambaManagedBlock/buildNFSManagedBlock，期望输出与实际写盘内容由同一份
// 代码生成，不会出现"期望"和"实际"两套独立实现各自漂移的问题。
func generateManagedBlock(metas []FolderMeta, configType string) string {
	switch configType {
	case "samba":
		return buildSambaManagedBlock(metas, getNASUser())
	case "nfs":
		return buildNFSManagedBlock(metas)
	default:
		return ""
	}
}

// extractManagedSection 从配置文件完整内容中提取 managedStart…managedEnd
// （含标记行）之间的托管段原文。用于 CheckConfigConsistency 比对实际文件内容
// 与期望输出是否一致（consensus P1-B/C2）。找不到完整的 START...END 区间
// （缺标记、或只有孤立的一侧标记）返回 ("", false)——调用方应据此判断"无托管段"
// 而不是当作"空托管段"参与内容比对。多个 START/END 残留时取第一个 START 到
// 最后一个 END（与 replaceManagedBlock 的拆除逻辑保持一致的区间定义）。
func extractManagedSection(content string) (string, bool) {
	startIdx := strings.Index(content, managedStart)
	endIdx := strings.LastIndex(content, managedEnd)
	if startIdx < 0 || endIdx < startIdx {
		return "", false
	}
	return content[startIdx : endIdx+len(managedEnd)], true
}

// normalizeManagedBlock 归一化托管段文本用于比对：统一行尾空白裁剪 + 统一末尾
// 换行，避免因为 cat 读取残留的尾部换行差异、或个别行末尾多一个空格这类无意义
// 差异被误报为"配置漂移"。
func normalizeManagedBlock(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
}

// managedSectionDrifted 判断实际文件内容中的托管段与期望输出是否一致（纯函数，
// 供单测；比较前都做 normalizeManagedBlock 归一化）。hasSection=false 时表示
// 文件里找不到完整托管段，调用方应依据已有的"缺标记/残留标记"判据处理，不应
// 调这个函数做内容比对。
func managedSectionDrifted(actualSection, expectedSection string) bool {
	return normalizeManagedBlock(actualSection) != normalizeManagedBlock(expectedSection)
}

// ═══════════════════════════════════════════════════════════
// API Handlers
// ═══════════════════════════════════════════════════════════

// handleConfigCheck returns consistency issues
func handleConfigCheck(w http.ResponseWriter, r *http.Request) {
	issues := CheckConfigConsistency()
	if issues.Issues == nil {
		issues.Issues = []string{} // nil slice 会序列化成 null,前端模板 .length 崩溃
	}
	common.JSONResponse(w, map[string]interface{}{
		"has_issues": issues.HasIssues,
		"issues":     issues.Issues,
	})
}

// handleConfigSync regenerates all configs from metadata
func handleConfigSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := SyncAllConfigs(); err != nil {
		common.JSONResponse(w, map[string]interface{}{
			"error": err.Error(),
		})
		return
	}
	common.JSONResponse(w, map[string]interface{}{
		"message": "配置同步完成",
	})
}

// EnsurePoolStructure 在存储池挂载完成后创建 public + 用户 home，写入 folders.db，并重生成托管配置。
// 幂等：目录已存在则跳过创建，元数据用 upsert。由存储向导（wizard.go / stream.go）在池创建后调用。
//
// 要求 3 修复：此前 groupadd/usermod/chmod/chown/SyncFolderMeta 的返回值全部被丢弃——
// 任一步真实失败（如 sudo 不可用、chown 目标不存在、folders.db 写入失败），函数依旧
// 走到最后返回 SyncAllConfigs() 的结果，调用方会看到"创建完成"，但 public/home 的
// 属主、组、权限或元数据可能与期望不一致。现在每一步失败都终止并返回明确错误，调用方
// （pool.go handlePoolCreate / stream.go 建池流程）已经把本函数的 error 当真失败处理，
// 不需要改调用点。
func EnsurePoolStructure(mountPoint, nasUser string) error {
	// 公共组 nasusers：setup.sh [2/9] 已创建并加入 nasUser，这里兜底确保存在。
	// groupadd -f：组已存在时返回码仍是 0，这里的失败代表 sudo/系统层面出了问题。
	if out, err := sudoExecFn("groupadd", "-f", "nasusers"); err != nil {
		return fmt.Errorf("创建组 nasusers 失败: %s: %w", out, err)
	}
	if out, err := sudoExecFn("usermod", "-a", "-G", "nasusers", nasUser); err != nil {
		return fmt.Errorf("将用户 %s 加入组 nasusers 失败: %s: %w", nasUser, out, err)
	}

	// 1. public（2775 nasusers，setgid 组级读写）
	// 面板进程以降权用户 fm 运行，对 /data/nas* 这类刚挂载的池（属主通常是
	// mkfs 留下的 root:root 0755）没有写权限，os.MkdirAll/os.Chmod 会直接
	// permission denied。必须走 sudoExecFn（sudoers 已放行 mkdir -p/chmod
	// [-R] 对 /data/* 的操作），而不是本进程的 unprivileged syscall。
	pubPath := filepath.Join(mountPoint, "public")
	if out, err := sudoExecFn("mkdir", "-p", pubPath); err != nil {
		return fmt.Errorf("创建 public 失败: %s: %w", out, err)
	}
	if out, err := sudoExecFn("chmod", "2775", pubPath); err != nil {
		return fmt.Errorf("设置 public 权限失败: %s: %w", out, err)
	}
	for _, sub := range []string{"media", "photos", "documents", "downloads"} {
		p := filepath.Join(pubPath, sub)
		if out, err := sudoExecFn("mkdir", "-p", p); err != nil {
			return fmt.Errorf("创建 public/%s 失败: %s: %w", sub, out, err)
		}
		if out, err := sudoExecFn("chmod", "2775", p); err != nil {
			return fmt.Errorf("设置 public/%s 权限失败: %s: %w", sub, out, err)
		}
	}
	if out, err := sudoExecFn("chown", "-R", nasUser+":nasusers", pubPath); err != nil {
		return fmt.Errorf("设置 public 属主失败: %s: %w", out, err)
	}

	// 2. nasUser home（0700 owner）
	homePath := filepath.Join(mountPoint, nasUser)
	if out, err := sudoExecFn("mkdir", "-p", homePath); err != nil {
		return fmt.Errorf("创建 home 失败: %s: %w", out, err)
	}
	if out, err := sudoExecFn("chmod", "700", homePath); err != nil {
		return fmt.Errorf("设置 home 权限失败: %s: %w", out, err)
	}
	for _, sub := range []string{"media", "photos", "documents", "downloads"} {
		p := filepath.Join(homePath, sub)
		if out, err := sudoExecFn("mkdir", "-p", p); err != nil {
			return fmt.Errorf("创建 home/%s 失败: %s: %w", sub, out, err)
		}
		if out, err := sudoExecFn("chmod", "700", p); err != nil {
			return fmt.Errorf("设置 home/%s 权限失败: %s: %w", sub, out, err)
		}
	}
	// chown home 必须精确限定在 homePath 这个本函数自己创建的子目录范围内
	// （不能对 mountPoint 做递归 chown，见上面调用点的说明），失败必须终止，
	// 否则 home 可能仍归之前的属主/组，与声称的"已创建"不符。
	if out, err := sudoExecFn("chown", "-R", nasUser+":"+nasUser, homePath); err != nil {
		return fmt.Errorf("设置 home 属主失败: %s: %w", out, err)
	}
	// S1-R3c：挂管理员 ACL（幂等），让 fm 面板能浏览该 home；默认 ACL 保证
	// 后续新建文件也继承。失败只记日志不阻断建池主流程——这是有意的降级
	// （ApplyHomeACL 自身文档注明的"管理员便利层"），不属于本次修复范围。
	common.ApplyHomeACL(homePath, nasUser)

	// 3. 写入 folders.db（upsert）：public = samba+nfs；home = 仅 samba。
	// 失败必须终止：元数据写不进去，SyncAllConfigs 生成的 smb.conf/exports
	// 就不会包含刚创建的共享，调用方却会以为整条链路已经成功。
	if err := SyncFolderMeta(FolderMeta{Name: "public", Path: pubPath, Pool: mountPoint, Permission: "readwrite", SambaShare: true, NFSExport: true}); err != nil {
		return fmt.Errorf("写入 public 元数据失败: %w", err)
	}
	if err := SyncFolderMeta(FolderMeta{Name: nasUser, Path: homePath, Pool: mountPoint, Permission: "readwrite", ValidUsers: nasUser, SambaShare: true}); err != nil {
		return fmt.Errorf("写入 home 元数据失败: %w", err)
	}

	// 4. 重生成 SMB + NFS 托管配置
	return SyncAllConfigs()
}

// EnsureUserHome 创建用户主目录 /data/nas1/<username> + 默认子目录，写入 folders.db，并重生成托管配置。
// 供用户创建（users/create.go）复用。
//
// 要求 3 修复：与 EnsurePoolStructure 同样的问题——chmod/chown/SyncFolderMeta 的返回值
// 此前全部被丢弃。调用方 users/create.go 已经在检查本函数返回的 error，这里改为真实
// 传播失败，不需要改调用点。
func EnsureUserHome(username string) error {
	const pool = "/data/nas1"
	homePath := filepath.Join(pool, username)
	// 与 EnsurePoolStructure 同样的原因：fm 对池根目录通常没有写权限，
	// 必须走 sudoExecFn 而不是 os.MkdirAll/os.Chmod。
	if out, err := sudoExecFn("mkdir", "-p", homePath); err != nil {
		return fmt.Errorf("创建 home 失败: %s: %w", out, err)
	}
	if out, err := sudoExecFn("chmod", "700", homePath); err != nil {
		return fmt.Errorf("设置 home 权限失败: %s: %w", out, err)
	}
	for _, sub := range []string{"media", "photos", "documents", "downloads"} {
		p := filepath.Join(homePath, sub)
		if out, err := sudoExecFn("mkdir", "-p", p); err != nil {
			return fmt.Errorf("创建 home/%s 失败: %s: %w", sub, out, err)
		}
		if out, err := sudoExecFn("chmod", "700", p); err != nil {
			return fmt.Errorf("设置 home/%s 权限失败: %s: %w", sub, out, err)
		}
	}
	if out, err := sudoExecFn("chown", "-R", username+":"+username, homePath); err != nil {
		return fmt.Errorf("设置 home 属主失败: %s: %w", out, err)
	}
	// S1-R3c：挂管理员 ACL（幂等）——home 是 0700 username:username，fm 面板
	// 降权运行后天然读不了，ACL 恢复管理员浏览/预览/du 能力，不影响用户互相
	// 隔离（其他用户没有 ACL 授权，仍被 unix 权限位挡住）。失败只记日志，
	// 原因同 EnsurePoolStructure（ACL 是"管理员便利层"，非本次修复范围）。
	common.ApplyHomeACL(homePath, common.GetNASUser())

	// valid_users=username，write_users 留空（owner 默认 writable，后续授权走 write list）
	if err := SyncFolderMeta(FolderMeta{Name: username, Path: homePath, Pool: pool, Permission: "readwrite", ValidUsers: username, SambaShare: true}); err != nil {
		return fmt.Errorf("写入 home 元数据失败: %w", err)
	}
	return SyncAllConfigs()
}
