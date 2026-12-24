# TASK-REPORT-ACL-R1.md

> 任务轮次：NAS storage ACL 授权第 1 轮（T1-T3）
> 执行日期：2026-12-24
> 基线 HEAD：16ae523
> 完成后 HEAD：3351f2c

---

## Task 1：契约更新（docs/APP-SPEC.md）

**提交：** `86d31bc`  
`docs(spec): storage 共享目录 ACL 授权语义（不改属主，卸载撤销+归还属主）`

### 改动内容

1. **§2 manifest 示例 storage 行注释**  
   旧：`// 池内路径；安装时用户确认，核心建目录+chown 应用用户`  
   新：`// 池内路径；安装时用户确认。非共享目录：核心建目录+chown 应用用户；已是共享文件夹：核心不改属主，以 POSIX ACL 授予应用用户读写（见 §3.1）`

2. **§3.1 storage 路径条目**  
   旧：`- manifest 声明的 storage 路径：核心创建并 chown 应用用户`  
   新：整行替换为完整 fail-closed 语义说明（共享目录 ACL 授权、不可判定时拒绝安装、卸载撤销 + 归还属主，详见文件）

3. **§3.3 DELETE 行**  
   旧：`- DELETE /api/apps/<id>（body 带 keepData: bool）`  
   新：行末追加 `（先撤销 storage ACL 授权再删用户）`

### 检查命令
无 Go 检查（纯文档改动）。

### 与计划的偏离
无。计划 Task 1 Step 2 的 §3.1 替换文本与任务书措辞略有差异（计划写"收紧路径与共享目录不可判定时 fail-closed"，任务书写"共享目录不可判定（folders.db 读取失败）时 fail-closed"）——以任务书为准，采用任务书文本。

---

## Task 2：diskmgmt 导出 LookupSharedFolder + 边界白名单

**提交：** `5f32c36`  
`feat(diskmgmt): 导出 LookupSharedFolder（fail-closed 共享路径精确查找）`

### 改动文件

#### `web/modules/diskmgmt/config_sync.go`
- import 块新增 `"path"` 包（与已有 `"path/filepath"` 并存，无别名冲突——两个都是标准库，前者用于 `path.Clean`，后者用于文件路径操作）。
- `GetAllFolderMeta` 之后新增导出函数 `LookupSharedFolder(p string) (FolderMeta, bool, error)`：
  - 路径先 `path.Clean(strings.TrimSpace(p))` 再精确匹配 `folders.path`
  - 每次调用 `common.OpenSQLite(configDBPath())` 建新鲜连接（不用 `configDBOnce` 单例）
  - `defer db.Close()`，调用 `ensureFoldersSchema(db)`
  - SELECT 列与 `GetAllFolderMeta` 完全一致；bool 列转换口径相同
  - `sql.ErrNoRows` → `(FolderMeta{}, false, nil)`；其它错误 → 非 nil error
  - 注释写明 fail-closed 语义

#### `web/modules/diskmgmt/export_sharedfolder_test.go`（新建）
- `package diskmgmt`
- `TestLookupSharedFolder`：设 `NAS_DATA_DIR=t.TempDir()`，建库→建表→插入一行，断言：
  - (a) 精确路径命中，`meta.Name=="downloads"`，`err==nil`
  - (b) 尾斜杠输入仍命中（`path.Clean` 处理）
  - (c) 不存在路径未命中，`err==nil`
- `TestLookupSharedFolder_DBOpenFailure`：`NAS_DATA_DIR` 指向普通文件下的子路径 → `err!=nil`，`ok=false`

#### `web/arch_boundary_test.go`
- `allowedModuleDeps["apps"]` 列表加 `"diskmgmt"`
- 行尾注释追加：`diskmgmt 是 2026-12-24 新增依赖：manifest storage 路径是否为已管理共享目录的判定（LookupSharedFolder），有意依赖`

### 检查命令及输出

```
cd web && GOSUMDB=off go build ./...
# （无输出，exit 0）

GOSUMDB=off go vet ./...
# （无输出，exit 0）

gofmt -l modules/diskmgmt
# （无输出，exit 0，格式已合规）
```

### 与计划的偏离
无。

### 顾虑
- `path` 和 `path/filepath` 同时存在于 import 块，Go 编译器对此无异议（两个不同包名），`path.Clean` 对 `/data/nas9/downloads/` 这类路径（无操作系统文件分隔符含义的 URL 风格路径）行为与 `filepath.Clean` 相同，可用于此场景。
- 测试文件中 `ensureFoldersSchema` 在插入行前调用会触发 `seedFromFileSystem`（若 `folders` 表为空且扫 `/data` 失败则静默跳过），但紧接着的 INSERT 会确保表不为空，测试 (a)(b)(c) 仅依赖明确插入的那一行，对宿主环境无依赖。

---

## Task 3：nas-app-provision.sh 新增 grant/revoke-storage-acl

**提交：** `3351f2c`  
`feat(scripts): nas-app-provision.sh 增加 grant/revoke-storage-acl`

### 改动内容

**脚本头注释**：新增 `grant-storage-acl` / `revoke-storage-acl` 两行用法；新增路径不变式说明（`/data/nas<N>/<name>` 段）；新增子命令语义说明（不改属主、卸载撤销、归还属主）。

**usage() 函数**：新增两行：
```
sudo $0 grant-storage-acl <id> <path>
sudo $0 revoke-storage-acl <id> <path>
```

**case 分支 `grant-storage-acl|revoke-storage-acl`**（插入 `remove` 分支之后、`mvapp` 注释之前）：

共用校验序列：
1. `[ $# -eq 2 ] || usage`（参数数量，与 `chown-app` 对齐）
2. `check_id "$ID"`
3. `USERNAME="nasapp-$ID"`；`id -u "$USERNAME"` 存在性检查
4. `TARGET` 匹配 `^/data/nas[0-9]+/[a-zA-Z][a-zA-Z0-9_-]{0,31}$`，不匹配 exit 1
5. `[ ! -d "$TARGET" ]` exit 1；`[ -L "$TARGET" ]` exit 1（符号链接拒绝）
6. `DIR_OWNER=$(stat -c %U "$TARGET")`；`DIR_GROUP=$(stat -c %G "$TARGET")`

grant 执行序列（`set -euo pipefail` 已全局生效）：
1. `setfacl -m "u:${USERNAME}:rwx" "$TARGET"`
2. `setfacl -d -m "u:${USERNAME}:rwx" "$TARGET"`
3. 若 `DIR_OWNER != USERNAME`：`setfacl -d -m "u:${DIR_OWNER}:rwx" "$TARGET"`
4. `setfacl -R -m "u:${USERNAME}:rwX" "$TARGET"`
5. 输出一行成功提示

revoke 执行序列：
1. `setfacl -x "u:${USERNAME}" "$TARGET" 2>/dev/null || true`
2. `setfacl -d -x "u:${USERNAME}" "$TARGET" 2>/dev/null || true`
3. `setfacl -R -x "u:${USERNAME}" "$TARGET" 2>/dev/null || true`
4. 若 `DIR_OWNER != USERNAME`：`find "$TARGET" -xdev -user "$USERNAME" -exec chown "$DIR_OWNER:$DIR_GROUP" {} +`
5. 输出一行成功提示

### 检查命令及输出

```
bash -n scripts/nas-app-provision.sh
# （无输出，exit 0）
```

### 与计划的偏离
无。

### 实现说明
- 两个子命令合并为一个 `case` 分支（`grant-storage-acl|revoke-storage-acl`），用 `if [ "$SUBCOMMAND" = "grant-storage-acl" ]` 在分支内区分执行序列。这比两个独立分支更简洁，共用校验代码不重复，语义不变。
- 参数位：`$1=ID`，`$2=TARGET`（与 `chown-app` 的 `[ $# -eq 2 ]` + `ID="$1"; TARGET="$2"` 完全对齐，但因为脚本顶部已 `shift`，case 内实际取 `$1/$2`，这是脚本现有约定）。

---

## 汇总

| 任务 | 提交 | 文件 | 状态 |
|------|------|------|------|
| T1 契约更新 | 86d31bc | docs/APP-SPEC.md | ✓ |
| T2 LookupSharedFolder + 白名单 | 5f32c36 | config_sync.go、export_sharedfolder_test.go、arch_boundary_test.go | ✓ |
| T3 grant/revoke-storage-acl | 3351f2c | nas-app-provision.sh | ✓ |

所有 Go 静态检查（`go build ./...`、`go vet ./...`、`gofmt -l`）均通过，无输出。Shell 语法检查（`bash -n`）通过。本报告文件未 git add，符合任务书约束。
