# 应用 storage 共享目录 ACL 授权设计

> 状态：已落地并通过真机验收（2026-12-24；实施与验收记录见 `docs/plans/2026-12-24-app-storage-acl-grant-record.md`）
> 对应：TODO #21 缺口 f「应用用户 ↔ 共享目录权限模型对接」、#23 下载中心前置
> 基线：`8c51a65`

## 背景与目标

应用安装时，manifest `permissions.storage` 声明的 `/data/*` 路径现在由面板侧 `mkdir -p` 后经 `nas-app-provision.sh chown-app` **整个 chown 给 `nasapp-<id>`**。这对「应用专属目录」（如 `/data/nas1/photos`）是合适的。

但 #23 下载中心、#24 媒体库这类应用要写入**用户可见的共享文件夹**（在 folders.db 里，由 diskmgmt 投影到 smb.conf）。这类目录已有属主语义：

- public：`2775` + setgid `nasusers`，SMB 访问 `force user = NAS_USER`
- 私有共享：同名影子用户属主 `0700` + `force user = <文件夹名>`

把它们 chown 给应用用户会立刻打断 `force user` / `valid users` 的访问语义。

**目标**：storage 路径指向 folders.db 已管理的共享文件夹时，不改属主、不改权限位，用 POSIX ACL 授予应用用户读写权限（复用 S1 起 home 管理员 ACL 的同一套模式）；指向非共享目录时保持现有的 mkdir + chown 行为。应用与共享用户**双向可读写**。

## 非目标

- 不改 folders.db 的归属模型（不做「共享目录归属应用」方案 2）
- 不改 SMB/NFS/FTP 配置生成、权限矩阵、回收站语义
- 不做应用配置项 schema、资源限额（#21 其它缺口）
- 不覆盖用户 home（home 已有管理员 ACL 通道，不在 `permissions.storage` 范围）

## 方案选择（2026-12-24 用户拍板）

| 方案 | 取舍 | 结论 |
|---|---|---|
| 1. ACL 授权（沿用 home ACL 模式） | 不动属主/SMB 语义，复用现有 `setfacl` 模式；需处理 mask/默认 ACL 继承 | **选定** |
| 2. 共享目录归属应用（folders.db 加归属列，force user 指向应用用户） | 单属主最干净；改配置生成/矩阵/回收站多处不变式，改动面最大 | 否 |
| 3. 先不接共享（应用专属目录 + 应用自绘入口） | 最小步；违反 #23「下载落入共享目录」诉求 | 否 |

## 现状（已核实，基线 8c51a65）

- `web/modules/apps/manifest.go`：`permissions.storage` 校验仅要求 `/data/` 前缀且不含 `..`
- `web/modules/apps/lifecycle.go` 安装/升级（约 554 行、960 行）：`ensureDirFn(p)` → `exec.ChownApp(id, p)` → 写入 unit `ReadWritePaths`
- `scripts/nas-app-provision.sh`：整脚本进 sudoers 白名单；`chown-app <id> <path>` 允许 `/data/*`；`remove <id> <keepdata>` 删 `/var/lib/nas/apps-data/<id>`
- `scripts/nas-home-acl.sh`：`setfacl -m u:<NAS_USER>:rwx` + `-d -m` + `-R -m ...rwX`，校验路径形状、拒绝符号链接
- `folders.db`：`GetAllFolderMeta()` 是共享文件夹唯一权威源（diskmgmt/config_sync.go），已有导出口 `OverviewData()` 等
- `installed` 表只有 id/name/version/spec/port/unit/secret/status/healthz，**未记录 manifest storage 路径**；卸载目前不触碰 storage 目录
- `arch_boundary_test.go` 的 apps 依赖白名单当前为 `{version, system, base}`，没有 diskmgmt

## 设计

### 1. 判定

安装/升级时对每个 `permissions.storage` 路径做精确判定：

- 经 `folders.db` 权威列表查找，**路径 Clean 后等值**于某条共享文件夹 `Path` → `acl` 模式
- 否则 → `chown` 模式（现状不变）

判定数据来源走 diskmgmt 导出层新增只读函数（如 `SharedFolderPath(path string) (FolderMeta, bool)`，包一层 `GetAllFolderMeta` 精确匹配，不依赖 HTTP）。`arch_boundary_test.go` 白名单加 `apps → diskmgmt`，注明「有意依赖：应用 storage 共享目录 ACL 授权判定」。

**fail-closed**：folders.db 读取失败（表损坏/打开失败）时 `GetAllFolderMeta` 返回空 slice 的既有语义无法区分失败——导出函数必须显式返回 error；apps 侧拿到 error 时**中止安装/升级**并报错，不得回落 chown 模式（回落 = 把共享目录整目录 chown 给应用用户，破坏 SMB 访问）。

### 2. 授权动作（脚本侧）

`scripts/nas-app-provision.sh` 新增两个子命令（不新增 sudoers 条目——整脚本已在白名单）：

`grant-storage-acl <id> <path>`
- 校验：`id` 合法；`nasapp-<id>` 系统用户存在；路径形状 `^/data/nas[0-9]+/[a-zA-Z][a-zA-Z0-9_-]{0,31}$`（单段，对齐现有共享文件夹命名）；目录存在、`Lstat` 非符号链接（复用 nas-home-acl.sh 的防御口径）
- 取目录属主 `DIR_OWNER=$(stat -c %U "$path")`
- 应用用户访问 ACL：`setfacl -m u:nasapp-<id>:rwx "$path"`
- 双向默认继承：`setfacl -d -m u:nasapp-<id>:rwx "$path"`；若 `DIR_OWNER != nasapp-<id>` 再 `setfacl -d -m u:$DIR_OWNER:rwx "$path"`
  - 含义：共享用户（SMB `force user=$DIR_OWNER`）新建的文件应用可读写；应用新建的文件（属主 `nasapp-<id>`）共享用户可读写
- 存量内容递归：`setfacl -R -m u:nasapp-<id>:rwX "$path"`（大写 X，对齐 home 脚本；只在该子树内）
- 幂等：重复执行结果一致

`revoke-storage-acl <id> <path>`
- 撤销 ACL：`setfacl -x u:nasapp-<id> "$path"`、`setfacl -d -x u:nasapp-<id> "$path"`、`setfacl -R -x u:nasapp-<id> "$path"`（`-R -x` 仅删该条目，不动其他条目）
- 归属归还：`find "$path" -user nasapp-<id> -exec chown "$DIR_OWNER:$DIR_GROUP" {} +`（应用卸载后该用户会被 userdel，留 `nasapp-<id>` 属主的文件会变成孤儿 uid；归还给共享属主，幂等）
- 不删除目录、不删除文件

**mask 提醒**：`chmod` 会把 ACL mask 重置为权限位组段（S1 home ACL 已记录的坑）。授权后再 chmod 会静默失效——授权必须排在最后一次 chmod 之后；本设计不打 chmod，重跑 `grant-storage-acl` 可恢复（幂等）。真机验收含「chmod 后重授予」用例。

### 3. 生命周期接线

- **安装 confirm**：判定为 `acl` 模式 → `ensureDir` 跳过 `mkdir` 之外仍保留（目录缺失时创建，属主先给面板侧，随后 grant 不改属主——共享目录已存在走不到这里）、**不调 `ChownApp`**、调 `exec.GrantStorageACL(id, path)`；`chown` 模式逻辑不变
- **升级**：重跑同一套判定与授权（幂等对齐）；旧版有、新版没有的 storage 路径 → revoke；升级失败回滚时撤销本次新授予、且不在旧授权里的 acl 路径（旧授权保留，与回滚旧 unit 对齐）
- **卸载**：不再先 userdel，顺序为 停止/disable unit → 对 `acl` 模式路径 `revoke-storage-acl` → `remove <id>`（含 userdel）；`chown` 模式路径维持现状（不动）
- Executor 接口新增 `GrantStorageACL(id, path string) error` / `RevokeStorageACL(id, path string) error`，`defaultExecutor` 走 `SudoExec` 调 provision 脚本；fakeExecutor 记录调用（测试断言命令形状与调用/未调用）

### 4. 持久化已授予 storage

`installed` 表新增列 `storage_grants_json TEXT NOT NULL DEFAULT ''`（沿用 `ALTER TABLE ... ADD COLUMN` 忽略 duplicate 的既有迁移写法）：

```json
[{"path":"/data/nas1/downloads","mode":"acl"},{"path":"/data/nas1/photos","mode":"chown"}]
```

写入时机：安装 confirm 成功、升级成功。用途：卸载时知道哪些路径要 revoke（manifest 不在 `installed` 里，包目录也可能已删）；升级时对比新旧路径撤销不再声明的授权。`chown` 模式路径只做记账（卸载仍不动）。

备注：provider/runtime 计划 Task 6d 迁移后统一 grant 记录由 `app_grants` 承载，届时此列随迁移并入，不另立长期双源。

### 5. 契约更新（先行）

先改 `docs/APP-SPEC.md`（提交后才派实现）：
- `permissions.storage` 语义补充：若路径是面板已管理的共享文件夹，安装不改属主、以 ACL 授权；卸载撤销 ACL 并把应用创建的文件归还共享属主；若目录不存在则按普通目录创建（`chown` 模式，保持现状语义）
- 不新增 manifest 字段，`spec` 保持 `1.x`（行为细化，向后兼容）

### 6. 影响文件（预估）

- `docs/APP-SPEC.md`（契约先行）
- `scripts/nas-app-provision.sh`（grant/revoke 子命令）
- `web/modules/apps/lifecycle.go`（confirm/upgrade/delete 接线）、`executor.go`（接口 + defaultExecutor + fake）
- `web/modules/apps/registry.go`（`storage_grants_json` 列 + 读写）
- `web/modules/diskmgmt/export.go`（共享路径精确查找导出，带 error）
- `web/arch_boundary_test.go`（白名单 + 注释）

## 测试与验收

单测（`cd web && GOSUMDB=off go test ./modules/apps/... ./modules/diskmgmt/... -count=1`）：
- 判定函数表驱动：精确命中（含尾斜杠/未 Clean 输入）、非命中、folders.db 读取失败必须报错中止、不得回落 chown
- confirm 接线：fakeExecutor 断言 acl 模式只调 GrantStorageACL **不调 ChownApp**；chown 模式只调 ChownApp 不调 Grant；失败即中止并上报
- 升级：旧新路径 diff（新增授权、移除撤销）、幂等
- 卸载：先 revoke 后 remove 的顺序断言；chown 模式路径不调 revoke
- registry：storage_grants_json 读写、旧库兼容（列缺失 ALTER 成功）

真机（两台测试机，需授权后执行；按 nas-app-platform 「真机验收」纪律）：
- 建私有共享 `downloads`（影子用户属主 0700）→ 装声明该路径的测试应用 → 断言目录属主/模式未变、`getfacl` 含 `u:nasapp-<id>:rwx` + 默认条目
- 双向读写：应用写文件后 `smbclient` 用共享用户读写成功；SMB 写文件后应用读成功
- `chmod 700` 后重跑 grant 幂等恢复；卸载后 ACL 条目消失、`nasapp-<id>` 属主文件归还共享属主、SMB 访问正常、目录与文件仍在
- NFS 客户端对 ACL 后文件的读写（验证 POSIX ACL 经 NFS 生效，不生效则记入已知限制）
- 面板日志无 sudo DENIED

## 风险与待真机确认

- ~~Samba 新建文件对默认 ACL 的继承与 mask 行为~~ → **真机证实并已修**（`fcf9f3d`）：`create mask = 0700` 会把 ACL mask 压成 `---`，必须在托管共享段统一加 `inherit acls = yes`（`buildSambaManagedBlock`，所有托管共享生效；无默认 ACL 的共享无行为变化）
- 存量 `-R` 对大目录耗时长（一次性；仅在共享目录已含大量历史文件时）
- NFS 侧 POSIX ACL 生效性（客户端/服务端语义；本次真机未启用 NFS 导出，未验证）
