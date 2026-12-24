# 应用 storage 共享目录 ACL 授权 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** manifest 的 `permissions.storage` 路径若指向 folders.db 已管理的共享文件夹，安装/升级时不 chown、改用 POSIX ACL 授予 `nasapp-<id>` 读写（含默认继承与存量内容），卸载时撤销 ACL 并归还应用创建的文件属主。

**Architecture:** diskmgmt 导出带 error 的 `LookupSharedFolder` 精确查找共享目录；apps 侧按查找结果把每条 storage 判为 `acl` / `chown` 模式（fail-closed），acl 模式经 `nas-app-provision.sh` 新增的 `grant-storage-acl` / `revoke-storage-acl` 子命令执行；解析结果持久化到 `installed.storage_grants_json` 供卸载/升级撤销。

**Tech Stack:** Go 1.27（net/http、database/sql）、bash + setfacl（Debian 13 acl 包）、PDG 单主干。

**Spec:** `docs/superpowers/specs/2026-12-24-app-storage-acl-grant-design.md`

## Global Constraints

- 本机（开发机）禁止 `go test`、禁止 sudo/脚本执行；只允许 `cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l <pkgs>`。单测由 orchestrator 在测试机（两台测试机，见 nas-deploy）跑。
- 仅改本计划列出的文件；不动 `web/modules/apps/platform/`（provider/runtime/Orchestrator 6d 不在本轮）、不动前端、不改其它 TODO 条目。
- sudoers 不加新条目（`/opt/nas/scripts/nas-app-provision.sh` 整脚本已在白名单）；脚本内做 id/path 校验，不得新增通配放行。
- chown 模式（非共享目录）的行为逐字不变。
- 写进 `docs/`、`scripts/`、注释的内容不得出现内网 IP、内网主机名、口令字面量。
- 测试禁真实 sudo/宿主写（`common/testguard`），禁仓外路径探针（`/tmp`、`~/go/pkg/mod` 等，一律写成包内 `_test.go` 用例）。
- fail-closed：folders.db 查找失败必须中止安装/升级，绝不回落 chown。

## Review Focus

- folders.db 打不开/损坏时 confirm 必须失败，且不得对共享目录调 `chown-app` 或 `grant-storage-acl`（把共享目录 chown 给应用会打断 SMB `force user` 访问）。
- `grant-storage-acl` / `revoke-storage-acl` 不改变共享目录自身属主与权限位，只增删 `nasapp-<id>` 的 ACL 条目（含 `-d` 默认条目与存量递归条目）。
- 卸载顺序：撤销 ACL 必须在 `remove`（含 userdel）之前执行；chown 模式路径不调 revoke；`keepData` 不影响 storage 处理；共享目录与其文件不删除。
- 升级失败回滚：本次新授予、且不在旧授权里的 acl 路径必须撤销；旧授权保留。升级成功只撤销「旧有新无」的 acl 路径。
- 旧库 `installed` 表没有 `storage_grants_json` 列时，读/升级/卸载不报错（ALTER 幂等，空字符串视为无授权记录）。

---

### Task 1: 契约更新（先行）

**Files:**
- Modify: `docs/APP-SPEC.md`（§2 manifest 示例注释、§3.1 storage 条目、§3.3 卸载行）

**Interfaces:**
- Produces: 契约规定 storage 授权语义（后续任务按此实现）。

- [ ] **Step 1**: `docs/APP-SPEC.md` §2 示例里 storage 行注释改为：`// 池内路径；安装时用户确认。非共享目录：核心建目录+chown 应用用户；已是共享文件夹：核心不改属主，以 POSIX ACL 授予应用用户读写（见 §3.1）`
- [ ] **Step 2**: §3.1 的 `- manifest 声明的 storage 路径：核心创建并 chown 应用用户` 改为：
  `- manifest 声明的 storage 路径：若路径不是面板已管理的共享文件夹（folders.db 中无同路径行）→ 核心创建目录并 chown 应用用户；若是已管理的共享文件夹 → 核心不改该目录的属主/权限位，仅以 POSIX ACL 授予 nasapp-<id> 读写（含默认 ACL 继承与存量内容）。收紧路径与共享目录不可判定时 fail-closed 拒绝安装。卸载时撤销 ACL，并把应用创建（属主 nasapp-<id>）的文件归还共享属主；共享目录与其文件不删除，各协议访问规则不变`
- [ ] **Step 3**: §3.3 的 `DELETE /api/apps/<id>` 行末尾追加：`（先撤销 storage ACL 授权再删用户）`
- [ ] **Step 4**: 提交：`git add docs/APP-SPEC.md && git commit -m "docs(spec): storage 共享目录 ACL 授权语义（不改属主，卸载撤销+归还属主）"`

### Task 2: diskmgmt 导出 `LookupSharedFolder` + 边界白名单

**Files:**
- Modify: `web/modules/diskmgmt/config_sync.go`
- Modify: `web/arch_boundary_test.go`
- Test: `web/modules/diskmgmt/export_sharedfolder_test.go`

**Interfaces:**
- Produces: `func LookupSharedFolder(p string) (FolderMeta, bool, error)`（package diskmgmt）。命中 `(meta, true, nil)`；未命中 `(FolderMeta{}, false, nil)`；打不开/查询失败返回非 nil error（调用方 fail-closed）。路径先 `path.Clean(strings.TrimSpace(p))` 再与 `folders.path` 精确比较。实现用新鲜连接 `common.OpenSQLite(configDBPath())`（不依赖 `configDBOnce` 单例，避免失败被永久粘死），先 `ensureFoldersSchema(db)`，`SELECT` 列与 `GetAllFolderMeta` 相同（id,name,path,pool,permission,valid_users,write_users,recycle_bin,samba_share,nfs_export,nfs_no_root_squash,quota_gb,created_at），`sql.ErrNoRows` 返回 false，其余 error 带 `fmt.Errorf("查询 folders 失败: %w", err)`；bool 列转换与 `GetAllFolderMeta` 相同。

- [ ] **Step 1: 写失败测试** `web/modules/diskmgmt/export_sharedfolder_test.go`（package diskmgmt）：`t.Setenv("NAS_DATA_DIR", t.TempDir())`；用 `common.OpenSQLite(configDBPath())` 建库并 `ensureFoldersSchema(db)` 后 `INSERT INTO folders(name,path,pool,permission) VALUES('downloads','/data/nas9/downloads','nas9','readwrite')`（先建行防 seedFromFileSystem）。断言：(a) `LookupSharedFolder("/data/nas9/downloads")` 返回 ok=true 且 meta.Name=="downloads"、err==nil；(b) 输入 `"/data/nas9/downloads/"` 仍 ok=true；(c) `"/data/nas9/other"` 返回 ok=false、err==nil；(d) 另起子测试把 `NAS_DATA_DIR` 设为常规文件下的子路径（`f := filepath.Join(t.TempDir(),"f"); os.WriteFile(f,[]byte("x"),0600); t.Setenv("NAS_DATA_DIR", filepath.Join(f,"sub"))`）→ 返回 err!=nil。
- [ ] **Step 2: 实现** `LookupSharedFolder`，并在 `web/arch_boundary_test.go` 的 `allowedModuleDeps["apps"]` 列表加 `"diskmgmt"`，行尾注释追加：`diskmgmt 是 2026-12-24 新增依赖：manifest storage 路径是否为已管理共享目录的判定（LookupSharedFolder），有意依赖`。
- [ ] **Step 3: 静态检查** `cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l modules/diskmgmt`
- [ ] **Step 4: 提交** `git add web/modules/diskmgmt/config_sync.go web/modules/diskmgmt/export_sharedfolder_test.go web/arch_boundary_test.go && git commit -m "feat(diskmgmt): 导出 LookupSharedFolder（fail-closed 共享路径精确查找）"`

### Task 3: `nas-app-provision.sh` 新增 grant/revoke 子命令

**Files:**
- Modify: `scripts/nas-app-provision.sh`

**Interfaces:**
- Produces: 子命令 `grant-storage-acl <id> <path>` / `revoke-storage-acl <id> <path>`（与 `chown-app` 并列的 case 分支，参数 `$1=ID $2=TARGET`）。
- 校验（两个子命令共用）：`check_id "$ID"`；`USERNAME="nasapp-$ID"`；`id -u "$USERNAME"` 必须存在；`TARGET` 匹配 `^/data/nas[0-9]+/[a-zA-Z][a-zA-Z0-9_-]{0,31}$`；`[ -d "$TARGET" ]` 且 `[ ! -L "$TARGET" ]`；`DIR_OWNER=$(stat -c %U "$TARGET")`、`DIR_GROUP=$(stat -c %G "$TARGET")`。
- grant 执行序列（逐条 `set -e` 生效）：`setfacl -m "u:${USERNAME}:rwx" "$TARGET"` → `setfacl -d -m "u:${USERNAME}:rwx" "$TARGET"` → 若 `DIR_OWNER != USERNAME` 则 `setfacl -d -m "u:${DIR_OWNER}:rwx" "$TARGET"` → `setfacl -R -m "u:${USERNAME}:rwX" "$TARGET"`。
- revoke 执行序列：`setfacl -x "u:${USERNAME}" "$TARGET" 2>/dev/null || true` → `setfacl -d -x "u:${USERNAME}" "$TARGET" 2>/dev/null || true` → `setfacl -R -x "u:${USERNAME}" "$TARGET" 2>/dev/null || true` → 若 `DIR_OWNER != USERNAME` 则 `find "$TARGET" -xdev -user "$USERNAME" -exec chown "$DIR_OWNER:$DIR_GROUP" {} +`。不删除目录/文件，不 chmod/chown 目录本身。
- usage 文本与脚本头注释补充这两个子命令。

- [ ] **Step 1**: 在脚本中实现两个 case 分支与 usage/注释。
- [ ] **Step 2: 校验** `bash -n scripts/nas-app-provision.sh && grep -c "grant-storage-acl\|revoke-storage-acl" scripts/nas-app-provision.sh`（≥4）。
- [ ] **Step 3: 提交** `git add scripts/nas-app-provision.sh && git commit -m "feat(scripts): nas-app-provision.sh 增加 grant/revoke-storage-acl"`

### Task 4: apps 授权模式判定 + Executor 方法

**Files:**
- Create: `web/modules/apps/storage_grants.go`
- Modify: `web/modules/apps/executor.go`
- Modify: `web/modules/apps/executor_test.go`（fakeExecutor）
- Modify: `web/modules/apps/health_test.go`（toggleExecutor 补两方法）
- Test: `web/modules/apps/storage_grants_test.go`

**Interfaces:**
- Produces:
  - `type storageGrant struct { Path string \`json:"path"\`; Mode string \`json:"mode"\` }`
  - `const storageModeACL = "acl"; const storageModeChown = "chown"`
  - `var lookupSharedFolderFn = diskmgmt.LookupSharedFolder`（测试可替换的面）
  - `func resolveStorageGrants(paths []string) ([]storageGrant, error)`：逐条调 `lookupSharedFolderFn(p)`；err!=nil 立即返回 `nil, fmt.Errorf("查询共享文件夹失败(%s): %w", p, err)`；ok=true → Mode `acl`，否则 `chown`；按入参顺序返回。
  - `func encodeStorageGrants(grants []storageGrant) string`（`json.Marshal`，空/ nil 返回 `""`）
  - `func decodeStorageGrants(s string) []storageGrant`（`s==""` 或解析失败返回 nil）
  - `func applyStorageGrant(exec Executor, id string, g storageGrant) error`：acl → `exec.GrantStorageACL(id, g.Path)`；chown → `ensureDirFn(g.Path)` 后 `exec.ChownApp(id, g.Path)`，错误信息分别 `创建 storage 路径 %s 失败: %w`、`设置 storage 路径 %s 属主失败: %w`
  - Executor 接口新增 `GrantStorageACL(id, path string) error` 与 `RevokeStorageACL(id, path string) error`
  - defaultExecutor 实现：`common.SudoExec(appProvisionScript, "grant-storage-acl", id, path)` / `"revoke-storage-acl"`
  - fakeExecutor 实现：记录 `nas-app-provision.sh grant-storage-acl %s %s` / `nas-app-provision.sh revoke-storage-acl %s %s`，失败注入键 `GrantStorageACL` / `RevokeStorageACL`；toggleExecutor 返回 nil

- [ ] **Step 1: 写失败测试** `web/modules/apps/storage_grants_test.go`（替换 `lookupSharedFolderFn` 并在 `t.Cleanup` 恢复）：(a) map 命中 `"/data/nas9/downloads"`、未命中 `"/data/nas1/photos"`，`resolveStorageGrants` 返回 `[{...,acl},{...,chown}]` 且顺序不变；(b) lookup 返回 err 时 `resolveStorageGrants` 返回 err != nil 且 grants 为 nil；(c) `encodeStorageGrants` → `decodeStorageGrants` 往返相等，空串/nil → 解码 nil，非法 JSON → 解码 nil；(d) 通过 fakeExecutor 调 `GrantStorageACL("photos","/data/nas9/downloads")` 后 calls 含 `nas-app-provision.sh grant-storage-acl photos /data/nas9/downloads`，Revoke 同理。
- [ ] **Step 2: 实现** storage_grants.go 与两实现体（grep `ProvisionAppDirs(` 确认无遗漏实现）。
- [ ] **Step 3: 静态检查** `cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l modules/apps`
- [ ] **Step 4: 提交** `git add web/modules/apps/storage_grants.go web/modules/apps/storage_grants_test.go web/modules/apps/executor.go web/modules/apps/executor_test.go web/modules/apps/health_test.go && git commit -m "feat(apps): storage 授权模式判定 + Executor Grant/RevokeStorageACL"`

### Task 5: lifecycle 接线 + `installed.storage_grants_json`

**Files:**
- Modify: `web/modules/apps/lifecycle.go`
- Modify: `web/modules/apps/registry.go`
- Test: `web/modules/apps/lifecycle_storage_acl_test.go`

**Interfaces:**
- Consumes: Task 2 `LookupSharedFolder`；Task 4 `storageGrant`/`resolveStorageGrants`/`encodeStorageGrants`/`decodeStorageGrants`/`applyStorageGrant`/`GrantStorageACL`/`RevokeStorageACL`。
- Produces:
  - `provisionApp(exec Executor, id string, pkg *AppPackage, port int, secret string) ([]storageGrant, error)`：storage 段改为 `grants, err := resolveStorageGrants(pkg.Manifest.Permissions.Storage)`（err → `return nil, fmt.Errorf("解析 storage 授权失败: %w", err)`），然后 `for _, g := range grants { if err := applyStorageGrant(exec, id, g); err != nil { return nil, err } }`；其余错误返回改 `nil, ...`；成功 `return grants, nil`。
  - `handleInstallConfirm`：`grants, err := provisionApp(...)`，成功路径的 UPDATE 改为 `UPDATE installed SET secret=?, status=?, storage_grants_json=?, updated_at=? WHERE id=?`（第 4 参 `encodeStorageGrants(grants)`）。
  - `upgradeApp(exec Executor, id string, old installedApp, newPkg *AppPackage) ([]storageGrant, error)`：在 `rollback` 闭包定义前声明 `var grants []storageGrant` 与旧 acl 集合（来自 `decodeStorageGrants(old.StorageGrants)` 中 mode==acl 的 path）；`rollback` 内先 best-effort 撤销「`grants` 中 mode==acl 且不在旧 acl 集合」的 path（`exec.RevokeStorageACL(id, p)`，忽略错误），再做既有回滚；所有 `return rollback(...)` 改 `return nil, rollback(...)`；storage 段与 `provisionApp` 相同（resolve→apply）；成功 `return grants, nil`。
  - `handleUpgrade`：`newGrants, err := upgradeApp(...)`；成功路径在 `updateInstalledAppVersion(...)` 之后：对旧 grants（`decodeStorageGrants(a.StorageGrants)`）中 mode==acl 且 path 不在 newGrants 的 path 集合者调 `exec.RevokeStorageACL(id, path)`（出错 `common.LogAuditRequest(r, auditCategory, "升级应用", fmt.Sprintf("%s: 撤销 storage ACL 失败: %v", id, err), "失败")` 后继续）；然后 `updateInstalledAppStorageGrants(reg.db, id, encodeStorageGrants(newGrants))`。
  - `handleAppDelete`：在 `exec.RemoveAppDirs(id, req.KeepData)` 之前，对 `decodeStorageGrants(a.StorageGrants)` 中 mode==acl 的每条调 `exec.RevokeStorageACL(id, g.Path)`（出错 `common.LogAuditRequest(r, auditCategory, "卸载应用", fmt.Sprintf("%s: 撤销 storage ACL 失败: %v", id, err), "失败")` 后继续）。pending 分支不变。
  - `installedApp` 加字段 `StorageGrants string`；`openAppsDB` 幂等 `ALTER TABLE installed ADD COLUMN storage_grants_json TEXT NOT NULL DEFAULT ''`；`getInstalledApp`/`listInstalledApps` SELECT 增列并 Scan 到该字段；`insertInstalledApp` 列/值增该列；新增 `func updateInstalledAppStorageGrants(db *sql.DB, id, grantsJSON string) error`（`UPDATE installed SET storage_grants_json = ?, updated_at = ? WHERE id = ?`）。
  - 测试 helper（`lifecycle_storage_acl_test.go`）：`withSharedFolders(t, map[string]bool)` 替换 `lookupSharedFolderFn`（命中返回 `FolderMeta{Path: p}, true, nil`；未命中 `FolderMeta{}, false, nil`）；`appEntriesWithStorage(t, id, version, storagePath)` 基于 `appEntriesWithID` 把 manifest.json 中 `/data/nas1/photos` 替换为给定路径。

- [ ] **Step 1: 写失败测试** `web/modules/apps/lifecycle_storage_acl_test.go`（用 `setupLifecycleTest`、`multipartInstallBody`、`doRequest` 既有 helper），至少 7 个用例：
  1. acl 路径 confirm：`withSharedFolders(t, map[string]bool{"/data/nas9/downloads": true})`；装+confirm 声明该路径的包 → `fe.calls` 含 `nas-app-provision.sh grant-storage-acl <id> /data/nas9/downloads`、不含 `nas-app-provision.sh chown-app <id> /data/nas9/downloads`；`getInstalledApp` 的 `StorageGrants` == `[{"path":"/data/nas9/downloads","mode":"acl"}]`。
  2. chown 路径 confirm：非共享路径 → calls 含 `chown-app`、不含 `grant-storage-acl`；`StorageGrants` 的 mode 为 `chown`。
  3. lookup 失败 fail-closed：`lookupSharedFolderFn` 返回 error → confirm HTTP 500；calls 无 `chown-app` 也无 `grant-storage-acl`；台账状态仍 `pending`。
  4. 升级 diff：旧包 storage 两条（`/data/nas9/downloads` acl + `/data/nas9/media` acl），升级包只保留 downloads → 成功响应后 calls 含 `grant-storage-acl` downloads、含 `revoke-storage-acl` media；`StorageGrants` 只剩 downloads。
  5. 升级回滚撤销新授予：旧 grants 只有 downloads(acl)（DB 预置），升级包声明 downloads + media → 让 healthz 失败（`setUpgradeHealthzTimeoutForTest(t, 10*time.Millisecond)` + `fe.failers["CheckHealthz"]=fmt.Errorf("down")`）→ 升级 500；calls 含 `revoke-storage-acl <id> /data/nas9/media`、不含 `revoke-storage-acl <id> /data/nas9/downloads`；DB `StorageGrants` 仍只有 downloads。
  6. 卸载顺序：acl 授权应用 `DELETE` → calls 中 `revoke-storage-acl` 的下标 < `nas-app-provision.sh remove` 的下标 < `userdel nasapp-<id>` 的下标。
  7. 卸载 chown 模式不 revoke：chown 应用 `DELETE` → calls 不含 `revoke-storage-acl`。
  另需在 registry 相关既有测试（或本文件）断言旧库无该列时 `openAppsDB` 后读写正常。
- [ ] **Step 2: 实现** lifecycle.go 与 registry.go 改动。
- [ ] **Step 3: 静态检查** `cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l modules/apps`
- [ ] **Step 4: 提交** `git add web/modules/apps/lifecycle.go web/modules/apps/registry.go web/modules/apps/lifecycle_storage_acl_test.go && git commit -m "feat(apps): install/upgrade/delete 接入 storage ACL 授权与 installed.storage_grants_json"`

### Task 6: 测试机验收（orchestrator 执行，非 opencode；需用户授权测试机操作）

- [ ] **Step 1:** 同步仓库到测试机，`cd web && GOSUMDB=off go vet ./... && GOSUMDB=off go test ./... -count=1` 全绿（记录完整体检输出）。
- [ ] **Step 2:** 构建二进制并注入两台测试机（stop → cp → chmod 755 → start），`/api/version` 的 `git_commit` 与目标 commit 一致。
- [ ] **Step 3:** 真机 E2E：在测试面板建共享文件夹 `downloads` → 安装声明 `/data/nas<N>/downloads` 的测试应用并 confirm → 断言：目录属主与 `stat -c %a` 权限位与安装前一致；`getfacl` 含 `u:nasapp-<id>:rwx`、`default:user:nasapp-<id>:rwx`、`default:user:<目录属主>:rwx`；应用用户写文件后 `smbclient` 以共享用户读/写成功；SMB 以共享用户写文件后应用用户可读；`chmod 700 <目录>` 后重跑 `grant-storage-acl`（或重装/升级）幂等恢复 ACL；卸载后 `getfacl` 无 `nasapp-<id>` 条目、`nasapp-<id>` 属主文件归还共享属主、共享目录与文件仍在、SMB 访问正常；`journalctl -u nas-panel | grep 'sudo.*DENIED'` 零命中。
- [ ] **Step 4:** NFS 侧（若测试机启用 NFS 导出）：客户端读写经 ACL 授权的文件，记录结果；不生效记入文档「已知限制」。
- [ ] **Step 5:** 结果写入 `docs/plans/2026-12-24-app-storage-acl-grant-record.md`（含命令、输出要点、通过/未通过项）。

### Task 7: 文档收尾（真机通过后）

**Files:**
- Modify: `TODO.md`（#21 剩余缺口「应用用户 ↔ 共享目录权限模型对接」置 `[x]` 并注明真机证据路径；#23 前置说明更新为已落地）
- Modify: `docs/superpowers/specs/2026-12-24-app-storage-acl-grant-design.md`（状态行改「已落地（实现记录见…）」，如实现与设计有偏差在此记录）

- [ ] **Step 1**: 更新 TODO 与设计文档状态。
- [ ] **Step 2**: `git add TODO.md docs/superpowers/specs/2026-12-24-app-storage-acl-grant-design.md && git commit -m "docs(todo): 应用 storage 共享目录 ACL 授权落地（#21 缺口 f，真机验收通过）"`
