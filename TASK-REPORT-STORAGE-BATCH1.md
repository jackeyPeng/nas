# 存储/共享安全修复 批次1 — 任务报告

本报告记录批次1共7个预评审问题项，以及后续追加的三个问题项（A/B/C）的修复过程与验证结果。所有改动均在 `web/modules/diskmgmt/` 内，遵循 TDD（先写回归测试并确认 RED，再实现修复并确认 GREEN）。未改动前端、`scripts/`、`configs/`、`docs/`（除本报告外）。未在生产机执行任何磁盘/服务/防火墙操作，未提交、未 push，所有改动均为工作区未暂存状态。

## 总览

| 项 | 主题 | 文件（实现） | 文件（测试） | 结论 |
|---|---|---|---|---|
| 1 | 存储池创建：系统盘/占用盘预检查顺序 | `storage.go`, `pool.go` | `storage_test.go`, `pool_create_test.go` | 修复，RED→GREEN |
| 2 | `isSystemDisk`/`isDiskInUse` 探测出错时 fail-open | `storage.go` | `storage_test.go` | 修复，RED→GREEN |
| 3 | RAID 换盘 `wipefs` 失败未被处理 | `maintenance.go` | `maintenance_test.go` | 修复，RED→GREEN |
| 4 | 删除文件夹：入队失败仍返回成功 | `folders.go` | `folders_delete_test.go` | 修复，RED→GREEN |
| 5 | 删除文件夹未清理 XFS 项目配额 | `pending_ops.go` | `folder_delete_quota_test.go` | 修复，RED→GREEN |
| 6 | `ApplyPendingOps` 并发 TOCTOU 竞态 | `pending_ops.go` | `pending_ops_concurrency_test.go` | 修复，RED→GREEN |
| 7 | Samba 回收站共享覆盖全局 `vfs objects`，破坏 macOS fruit 兼容 | `config_sync.go` | `config_sync_recycle_vfs_test.go` | 修复，RED→GREEN |
| A | 设置文件夹配额成功后未同步 `folders.db` 元数据 | `quota.go`, `seams.go` | `quota_metadata_sync_test.go` | 修复，RED→GREEN |
| B | `isSystemDisk` 把"设备未挂载/分区不存在"误判为探测失败 | `storage.go` | `storage_test.go` | 修复，RED→GREEN |
| B-fix2 | `findmntTargetOrFailClosed` 仅按错误类型放行，权限/参数错误被误判为"未挂载" | `storage.go` | `storage_test.go` | 修正，RED→GREEN |
| C | `handlePoolExtend`/`handlePoolExtendStream` 扩容前未核实 vg_name 真实存在 | `pool.go`, `pool_extend.go`, `seams.go` | `pool_extend_vg_check_test.go`, `pool_extend_test.go` | 修复，RED→GREEN |

**注意**：A 是本轮新增问题，与项5（删除文件夹时清理配额，批次1已完成）是两个不同的问题——项5 解决的是"删除时配额映射残留"，A 解决的是"设置配额成功后 `folders.db` 里的权威元数据未同步更新"。两者相互独立，均已各自完成并验证。

---

## 项 1：存储池创建的系统盘/占用盘预检查顺序

**问题**：`handlePoolCreate` 在逐个处理设备时才做 `isSystemDisk`/`isDiskInUse` 检查，一旦某个设备在检查前就已对更早的设备执行了 `pvcreate`，发现后面设备不安全时会留下部分执行的破坏性操作（已对前几块盘执行了 `pvcreate`，却在中途因后面某块盘不安全而中止）。

**修复**：
- `storage.go`：`isSystemDisk`、`isDiskInUse` 改为通过 `execOutputFn`/`sudoOutputFn` 探测 seam 调用底层命令（为后续 fail-closed 改造打基础，见项2）。
- `pool.go`：`handlePoolCreate` 新增一次完整的预检查遍历——在对**任意**设备执行 `pvcreate` 之前，先对全部待用设备跑一遍 `isSystemDisk` + `isDiskInUse`，任一设备不安全则整体拒绝，不执行任何破坏性操作。
- `handlePoolExtend` 同步补充了 `isDiskInUse` 检查，并将其 `pvcreate`/`vgextend`/`lvextend` 调用统一切到 `sudoExecFn` seam。

**测试**：`pool_create_test.go` 新增用例验证"多盘中有一块是系统盘/占用盘时，整体拒绝且不对任何盘执行 pvcreate"。`storage_test.go` 补充探测 seam 路由的用例。

**RED→GREEN**：确认。

---

## 项 2：探测出错时的 fail-open 行为

**问题**：`isSystemDisk`/`isDiskInUse` 在底层探测命令（`lsblk`/`pvs` 等）执行失败（如权限、命令不存在、超时）时，旧逻辑将错误当作"探测结果为否"处理，即 **fail-open**——探测异常时反而认为"不是系统盘/未被占用"，从而允许继续执行破坏性操作。这是反直觉且危险的默认值。

**修复**：`storage.go` 中两个函数改为 fail-closed：探测命令返回 error 时，函数返回"是系统盘/已被占用"（即保守拒绝），而不是放行。

**测试**：`storage_test.go` 新增用例，通过 stub `execOutputFn`/`sudoOutputFn` 返回错误，断言函数返回值为"危险/占用"而非"安全/空闲"。

**RED→GREEN**：确认（旧代码在探测返回 error 时断言失败，返回了"安全"）。

---

## 项 3：RAID 换盘时 `wipefs` 失败未被处理

**问题**：`handleReplaceDisk` 流程中对新盘执行 `wipefs` 清除残留签名，但该调用此前未走统一的 sudo 执行 seam，且其返回的 error 未被妥善传播——`wipefs` 失败（例如盘被占用、设备节点错误）时，流程可能继续往下走，把一个清除失败的新盘加入 RAID 阵列。

**修复**：在 `maintenance.go` 中提取一个小函数 `wipeReplacementDisk(newDevice string) error`，内部通过 `sudoExecFn` seam 执行 `wipefs`；`handleReplaceDisk` 调用该函数并在出错时中止流程，返回 `"清除新盘签名失败: %s"` 错误信息给前端，不再继续后续的阵列操作。阵列其余的 `mdadm`/`smartctl` 调用仍走原有的 `common.SudoExec` 直接调用，未纳入本次 seam 改造范围（按约定仅改动本项所需的最小路径）。

**测试**：`maintenance_test.go` 新增用例，stub `sudoExecFn` 让 `wipefs` 调用返回错误，断言 `handleReplaceDisk` 返回错误响应且未继续执行后续阵列操作。

**RED→GREEN**：确认。

---

## 项 4：删除文件夹接口在入队失败时仍返回"成功"

**问题**：`handleDeleteFolder` 原逻辑是先返回成功 JSON 响应，再调用 `AddPendingOp` 把删除操作加入待应用队列；若 `AddPendingOp` 本身失败（如数据库写入出错），用户收到的是"已成功"提示，但删除操作实际从未被记录入队，等同于静默丢失操作。

**修复**：调整 `folders.go` 中 `handleDeleteFolder` 的顺序——先调用 `AddPendingOp`，检查其返回的 error；若失败，返回 `{"error": "加入待应用队列失败: ..."}`，不再发出成功响应；仅在入队成功后才返回成功 JSON。

**测试**：`folders_delete_test.go` 新增用例，stub 待应用队列写入失败场景，断言响应体包含 error 字段而不是成功字段。

**RED→GREEN**：确认。

---

## 项 5：删除文件夹时未清理 XFS 项目配额映射

**问题**：`TODO.md` 中声称"✅ 删除文件夹时自动清理配额"，但实际代码里 `executeDeleteFolder`（`pending_ops.go`）在删除一个设置过 `QuotaGB > 0` 的文件夹时，从未清理对应的 XFS 项目配额映射（project quota mapping）。这会导致：配额 ID 与路径的映射残留，后续同名或同编号文件夹可能继承错误的配额限制，属于文档与代码不符的真实缺口，不是文档已经修复的问题。

**修复**：在 `pending_ops.go` 的 `executeDeleteFolder` 中（注释前缀"批次5-item5 修复"），在执行 `rm -rf` 之前：
1. 通过 `findFolderMeta(path, op.FolderName)` 查找该文件夹现有的元数据；
2. 若存在且 `QuotaGB > 0`，调用 `setFolderQuota(existing.Pool, path, filepath.Base(existing.Pool), op.FolderName, 0)` 将配额清零，解除项目配额映射；
3. 若清理失败，返回 `"配额清理失败: %v"` 错误并**保留元数据**（不执行实际删除），避免配额清理失败后仍删除文件夹造成状态不一致。

**测试**：`folder_delete_quota_test.go` 包含两个用例：
- `TestExecuteDeleteFolder_WithQuota_CleansUpProjectQuota`：验证有配额的文件夹删除时会调用配额清零逻辑。
- `TestExecuteDeleteFolder_QuotaCleanupFailure_ReturnsErrorNotFakeSuccess`：验证配额清理失败时返回真实错误，而不是在清理失败的情况下仍报告删除成功。

**RED→GREEN**：确认。

---

## 项 6：`ApplyPendingOps` 并发执行的 TOCTOU 竞态

**问题**：`ApplyPendingOps` 的原实现是"读取待应用队列全量快照 → 逐条执行 → 执行完后删除已成功的 ID"。如果有两次并发调用（例如用户双击"应用变更"按钮，或开两个标签页分别点击），两次调用都会读到同一份尚未清空的队列快照，并各自执行一遍相同的操作列表——导致同一个操作被执行两次（例如同一个 `mkdir`/`rm` 被重复触发）。

**修复**：在 `pending_ops.go` 中新增包级别 `applyPendingMu sync.Mutex`（命名与风格对齐已有的 `quotaMu`、`syncAllMu` 先例），将 `ApplyPendingOps` 函数体整体包裹在该锁内，确保任意时刻只有一次调用在执行队列中的操作。

**测试**：`pending_ops_concurrency_test.go` 中的 `TestApplyPendingOps_ConcurrentCalls_EachOpExecutedExactlyOnce`：
- 预先入队 8 个互不相同的"创建文件夹"操作；
- 启动 4 个并发 goroutine 同时调用 `ApplyPendingOps`；
- 通过 stub `sudoExecFn` 记录每个文件夹对应的 `mkdir` 调用次数，断言每个操作精确执行一次。

**RED**：修复前重复运行 5 次，稳定复现每个文件夹的 `mkdir` 被调用 4 次（对应 4 个并发 goroutine 都执行了同一份队列）。
**GREEN**：修复后重复运行 5 次，稳定每个操作精确执行 1 次。
**额外验证**：`go test ./... -race` 全量跑过，确认该锁本身无数据竞争（race detector 无告警）。

---

## 项 7：Samba 回收站共享覆盖全局 `vfs objects`，破坏 macOS fruit 兼容

**问题**：`config_sync.go` 中 `buildSambaManagedBlock` 为启用回收站功能的共享生成 `vfs objects = recycle`。由于 `vfs objects` 是 Samba 的共享级参数，**不会**与 `[global]` 段的同名参数合并，而是整体覆盖。`[global]` 段配置的是 `vfs objects = catia fruit streams_xattr`（用于 macOS Finder/AFP 兼容）。任何启用了回收站的共享会因此丢失 `catia`/`fruit`/`streams_xattr` 模块，导致该共享下 macOS 客户端出现文件名编码错误、资源分支（resource fork）丢失等兼容性问题。

此问题此前已被记录在 `docs/protocol-service-configs.md` §1.5"已知问题"中，并给出了确切的候选修复方案；本次按文档中的方案原样实现。

**修复**：将 `config_sync.go` 中 `buildSambaManagedBlock` 生成的那一行从：
```
vfs objects = recycle
```
改为：
```
vfs objects = catia fruit streams_xattr recycle
```
（注释前缀"批次5-item7 修复"）未启用回收站的共享不受影响，不生成 `vfs objects` 行。

**测试**：`config_sync_recycle_vfs_test.go` 包含两个用例：
- `TestBuildSambaManagedBlock_RecycleShare_PreservesFruitVfsObjects`：验证启用回收站的共享生成的 `vfs objects` 行同时包含 `catia`、`fruit`、`streams_xattr`、`recycle`。
- `TestBuildSambaManagedBlock_NoRecycleShare_NoVfsObjectsLine`：验证未启用回收站的共享不生成该行（不引入回归）。

**RED→GREEN**：确认（修复前输出仅为 `vfs objects = recycle\n`，不含 fruit 相关模块）。

**文档一致性**：本项修复与 `docs/protocol-service-configs.md` §1.5 中记录的候选方案完全一致，该文档的"已知问题"条目因此在代码层面已被解决；按任务范围要求未修改该文档本身。

---

## 项 A：设置文件夹配额成功后未同步 `folders.db` 元数据

**问题**：`handleFolderQuota` 的 POST 分支在调用 `setFolderQuota` 成功（底层 `xfs_quota`/project quota 映射已写入）后，直接向前端返回成功，但从未把新的配额值写回 `folders.db` 里对应文件夹的 `FolderMeta.QuotaGB` 字段。`folders.db` 中的 `FolderMeta` 是前端展示、`SyncAllConfigs` 等后续流程读取的权威数据源；二者不同步意味着：实际生效的 XFS 配额已经改变，但面板展示的配额、以及任何依赖 `FolderMeta.QuotaGB` 的后续逻辑（如项5的"删除时清理配额"）看到的仍是旧值。

**修复**：
- `seams.go` 新增 `syncFolderMetaFn` 变量，默认指向 `SyncFolderMeta`（全字段 upsert，以 `path` 为键）。`SyncFolderMeta` 依赖真实全局 sqlite 单例连接，无法在单测中从外部直接构造"写入失败"场景，故开此 seam 供单测注入假失败，不改变生产路径。
- `quota.go` 的 `handleFolderQuota` POST 分支（注释前缀"批次2-itemA 修复"）：`setFolderQuota` 成功后，先通过 `GetAllFolderMeta()` 查找该文件夹现有的 `FolderMeta`；
  - 若找不到：返回 HTTP 500，`{"error": "在 folders.db 中找不到文件夹...元数据，同步失败"}`，不汇报配额设置成功；
  - 若找到：只更新该记录的 `QuotaGB` 字段（其余字段如 `Permission`/`ValidUsers`/`WriteUsers`/`SambaShare`/`NFSExport` 原样保留，不丢失），调用 `syncFolderMetaFn(*existing)` 写回；
  - 若 `syncFolderMetaFn` 返回 error：返回 HTTP 500 并携带错误信息，不返回成功响应。

**测试**：新增 `quota_metadata_sync_test.go`，两个用例：
- `TestHandleFolderQuotaPost_SyncsFolderMetaQuotaGB_KeepingOtherFields`：验证配额设置成功后 `FolderMeta.QuotaGB` 被更新，同时 `Permission`/`ValidUsers`/`WriteUsers`/`SambaShare`/`NFSExport` 等其余字段保持不变。
- `TestHandleFolderQuotaPost_MetaSyncFailure_Returns500NotFakeSuccess`：stub `syncFolderMetaFn` 返回错误，断言响应为 HTTP 500 且 body 含 `"error"` 字段、不含 `"message"` 字段（即未假报成功）。

**RED→GREEN**：确认（新增 seam 之前代码无法编译通过新测试的注入路径，实现后两个用例均通过；全量 `go test ./modules/diskmgmt` 无回归）。

---

## 项 B：`isSystemDisk` 把"设备未挂载/分区不存在"误判为探测失败

**问题**：`isSystemDisk` 通过 `execOutputFn`（底层 `findmnt`）探测设备/各分区是否挂载到敏感挂载点（如 `/`、`/boot`）来判定是否为系统盘。`findmnt` 的退出码语义（已通过 `man findmnt` 确认）是：**只要设备未挂载或目标路径不存在，就会以退出码 1 退出**——这是一个正常、预期的状态，不代表命令本身执行失败。但原代码把 `execOutputFn` 返回任意非 nil error（无论是"真的跑不起来命令"还是"命令正常跑完但报告设备未挂载"）一律当作"探测失败"处理。结合项2已经把探测失败改为 fail-closed（保守拒绝）后，这就导致一个新问题：对着一块**完全正常、未挂载的候选磁盘**做检查时，`findmnt` 返回"未挂载"（退出码1，正常情况），却被 fail-closed 逻辑误判为"探测异常"而直接拒绝——造成大量正常磁盘无法被选为存储池成员的误杀（fail-closed 修复过猛，从"危险时拒绝"变成了"几乎总是拒绝"）。

**根因**：Go 的 `exec.Command(...).Output()`（`common.ExecOutput` 的底层实现）对"进程运行但以非零码退出"和"进程根本没能启动（命令不存在/权限不足等）"返回两种不同类型的 error：前者是真正的 `*exec.ExitError`，后者是其他类型（如 `*exec.Error`）。`findmnt` 对"设备未挂载/路径不存在"走的是前一种——进程确实执行了，只是退出码为1，这是可以安全区分的正常状态。

**修复**：`storage.go`（注释前缀"批次2-itemB 修复"）：
- 新增 `"os/exec"` 包导入（此前未被导入）。
- 新增辅助函数 `findmntTargetOrFailClosed(device string) (mount string, trulyFailed bool)`：调用 `execOutputFn` 执行 `findmnt`；若返回 error 且该 error 是真正的 `*exec.ExitError`（进程正常运行、非零退出），判定为"该设备/路径未挂载"这一正常状态，返回空挂载点、`trulyFailed=false`，允许调用方继续往下判断；若返回其他类型的 error（命令不可用/权限问题/其它反常情况，真正的探测器故障），返回 `trulyFailed=true`，调用方应 fail-closed 拒绝。
- `isSystemDisk` 改为对主设备和每个分区都调用该辅助函数，只有在 `trulyFailed=true` 时才判定为"系统盘"（fail-closed 保守拒绝）；若只是"未挂载/不存在"（`trulyFailed=false`），继续正常的挂载点比对逻辑。

**测试**：`storage_test.go` 新增 `realExitError(t)` 辅助函数（构造一个真正的 `*exec.ExitError`，用于区分两类 error）及两个用例：
- `TestIsSystemDiskAllowsProceedingWhenFindmntExitsNonZeroForUnmounted`：验证主设备未挂载、分区不存在（`findmnt` 返回真正的 `*exec.ExitError`）时，`isSystemDisk` 不应因此误判为系统盘，应允许继续走后续的挂载点比对（即正常放行到用量检查阶段）。
- `TestIsSystemDiskFailsClosedWhenFindmntTrulyUnavailable`：验证 `findmnt` 命令本身不可用/报错（非 `*exec.ExitError` 的其它错误类型）时，`isSystemDisk` 仍必须 fail-closed 拒绝。

另：`isDiskInUse` 中 `pvs`/`mdstat`/`lsblk` 的探测错误处理（项2既有 fail-closed 逻辑）本次未改动，运行既有 `TestIsDiskInUse*` 系列用例确认依然保持拒绝行为，无回归。

**RED→GREEN**：确认。`go test ./modules/diskmgmt -run 'TestIsSystemDisk|TestIsDiskInUse' -v -count=1`：2 个新用例 + 5 个既有用例共 7 个全部 PASS；全量 `go test ./modules/diskmgmt -count=1` 无回归（7.576s）。

---

## 项 B 追加修正（批次2-itemB-fix2）：`findmntTargetOrFailClosed` 仅按错误类型放行、安全边界不够

**问题**：项 B 的修复把 `findmntTargetOrFailClosed` 对 `*exec.ExitError` 一律视为"设备未挂载/分区不存在"的正常状态而放行继续判断，只区分了"是不是 `*exec.ExitError`"这一种错误类型，没有再看该错误的具体内容。但 `findmnt` 在权限拒绝（例如无法读取 `/proc/self/mountinfo`）、参数错误（未识别的选项）等真实故障场景下，同样是进程正常启动、以非 0 状态退出，返回的也是真正的 `*exec.ExitError`——这类错误和"设备确实未挂载"是同一种 Go error 类型，无法仅凭类型区分。修复过宽会把权限/参数异常误判为"未挂载"而放行继续判断，削弱了项 2/项 B 本来要建立的 fail-closed 边界。

**根因调查**：在本机实测 `findmnt -n -o TARGET <device>`（见本次会话调查记录）确认：
- 设备不存在/未挂载：静默以退出码 1 退出，**stderr 为空**（`man findmnt` 的 EXIT STATUS 一节："exit value is ... 1 on any error"——措辞上不区分"正常未挂载"与"真实错误"，但实际行为上 findmnt 只在真正出错时才向 stderr 写诊断文本）。
- 参数错误（如未识别选项）：退出码 1，**stderr 非空**（`findmnt: 未识别的选项 "..."`）。
- 这与 `config_sync.go` 中 `isCatFileNotExist` 按 `*exec.ExitError.Stderr` 内容做分类判断的既有风格一致：区分"合法场景"与"真实故障"不能只看错误类型/退出码，必须看 stderr 内容。

**修正**（注释前缀"批次2-itemB-fix2 修复"）：`storage.go` 的 `findmntTargetOrFailClosed` 收紧为三层判断：
1. `err == nil`：正常拿到挂载点，照常返回。
2. `err` 是 `*exec.ExitError` **且** `Stderr` 为空（去除首尾空白后为空）：视为"真实未挂载/路径不存在"，返回 `trulyFailed=false`，放行继续判断。
3. 其余情况——`*exec.ExitError` 但 `Stderr` 非空（权限拒绝、参数错误、其他诊断文本），或者根本不是 `*exec.ExitError`（命令起不来等）——统一 `trulyFailed=true`，fail-closed 拒绝。不再把"任意非零退出码的 `*exec.ExitError`"当作放行条件。

**测试**：`storage_test.go` 新增 `realExitErrorWithStderr(t, stderr)` 辅助函数（在 `realExitError` 基础上覆盖 `Stderr` 字段，构造指定文案的真实 `*exec.ExitError`，与 `config_sync_errors_test.go` 的 `fakeExitErrorWithStderr` 同一思路），以及 4 个新用例：
- `TestIsSystemDiskFailsClosedWhenFindmntPermissionDenied`：stderr 为权限拒绝文案时 fail-closed 拒绝。
- `TestIsSystemDiskFailsClosedWhenFindmntUnrecognizedOption`：stderr 为参数错误文案时 fail-closed 拒绝。
- `TestIsSystemDiskFailsClosedWhenFindmntStderrNonEmptyOtherError`：stderr 为任意其他非空文案时 fail-closed 拒绝（确认不是"排除几个已知坏文案"的黑名单思路，而是默认拒绝、只放行已验证安全的空 stderr 场景）。
- `TestIsSystemDiskAllowsProceedingWhenFindmntExitsNonZeroWithEmptyStderr`：stderr 为空的 `*exec.ExitError`（真实未挂载的典型特征）仍正确放行，确认收紧没有误杀项 B 本来要解决的场景。

已有的 `TestIsSystemDiskAllowsProceedingWhenFindmntExitsNonZeroForUnmounted`（`realExitError` 不设置 Stderr，默认为空）、`TestIsSystemDiskFailsClosedWhenFindmntTrulyUnavailable`（非 `*exec.ExitError`）、`TestIsDiskInUseFailsClosed*`（pvs/mdstat/lsblk 探测异常）均重新运行确认无回归，继续保持 fail-closed。

**RED→GREEN**：确认。`go test ./modules/diskmgmt -run 'TestIsSystemDisk' -v -count=1`（本次修正前）：3 个新增的"真实错误"用例（权限拒绝/参数错误/其他非空 stderr）全部真实失败——`isSystemDisk` 返回 `false`（放行），证明修正前确实把这些场景误判为"未挂载"；1 个新增的"空 stderr 放行"用例在修正前已经 PASS（说明修正前的逻辑本就能放行，只是放行面过宽，连不该放行的也放行了）。修正后重跑：7 个 `TestIsSystemDisk*` 全部 PASS。

---

## 项 C：存储池扩容前未核实 vg_name 真实存在

**问题**：`handlePoolExtend`（表单 POST，`pool.go`）和 `handlePoolExtendStream`（SSE 流式，`pool_extend.go`）都只对请求携带的 `vg_name` 做了语法层面的白名单校验（`common.IsValidLVMName`），从未核实这个名字真的对应一个当前存活、受管理的卷组。只要字符合法，哪怕 `vg_name` 是编造的、系统上根本不存在的名字，`handlePoolExtend` 仍会继续执行 `pvcreate`/`vgextend`/`lvextend`（`pvcreate` 会把目标磁盘初始化为物理卷，这本身就是一个不必要的破坏性副作用，即便后续 `vgextend` 因 VG 不存在而报错）；`handlePoolExtendStream` 更进一步，连 `pvcreate` 之前的 `wipefs`（清除磁盘签名，不可逆）也会先执行。这与 `handlePoolDelete` 现有的 vgs 真实性闸门（`pool.go` ~614-623，`vgsOutputContainsVGName`）不一致——删除路径在任何破坏性命令之前验证了目标 VG 真的存在，扩容路径完全没有对等的检查。

**修复**（注释前缀"批次2-itemC 修复"）：
- `seams.go` 新增 `validateBlockDeviceFn` 变量，默认指向 `common.ValidateBlockDevice`。`handlePoolExtend` 原先直接调用 `common.ValidateBlockDevice`（未走任何 seam），导致单测无法用假设备路径驱动到新的 vgs 闸门代码；加这个 seam 后单测可以跳过真实 `os.Stat` 存在性检查，生产路径行为不变（默认值即真实校验函数）。
- `pool.go` 的 `handlePoolExtend`：在 `isDiskInUse` 检查之后、第一条破坏性命令（`pvcreate`）之前，新增 vgs 真实性闸门——调用 `sudoOutputFn("/usr/sbin/vgs", "--noheadings", "-o", "vg_name")`，复用已有的纯函数 `vgsOutputContainsVGName` 判断 `vg_name` 是否真的在列表中。`vgs` 执行失败：HTTP 500，`"无法确认卷组...是否存在（vgs 执行失败），为安全起见拒绝扩容"`；VG 不在列表中：HTTP 409，`"卷组...不存在，为安全起见拒绝扩容"`。
- `pool_extend.go` 的 `handlePoolExtendStream`：同样的 vgs 闸门，放在 `isDiskInUse` 检查之后、**第一条破坏性命令 `wipefs` 之前**（比 `pvcreate` 更早，因为这个路径里 `wipefs` 先执行）。探测失败或 VG 不存在时发送 `status: "error"` 的 SSE 事件并中止，不执行任何后续命令。

**测试**：新增 `pool_extend_vg_check_test.go`，5 个用例（另加 1 个 `withFakeValidateBlockDevice` 测试辅助函数，复用 `validateBlockDeviceFn` seam 跳过真实设备存在性检查）：
- `TestHandlePoolExtend_RejectsWhenVGNameDoesNotExist`：vgs 真实列表里没有请求携带的 `vg_name` 时拒绝，且 `pvcreate`/`vgextend`/`lvextend` 均未执行。
- `TestHandlePoolExtend_RejectsWhenVgsProbeFails`：`vgs` 命令本身执行失败时 fail-closed 拒绝，`pvcreate` 未执行。
- `TestHandlePoolExtend_ProceedsWhenVGNameExists`：`vg_name` 真实存在时闸门不应误拦正常扩容，`pvcreate`/`vgextend` 正常执行（验证修复不是"fail-always"）。
- `TestHandlePoolExtendStream_RejectsWhenVGNameDoesNotExist`：流式路径下 `vg_name` 不存在时拒绝，且 `wipefs`（比 `pvcreate` 更早的第一条破坏性命令）与 `pvcreate` 均未执行。
- `TestHandlePoolExtendStream_RejectsWhenVgsProbeFails`：流式路径下 `vgs` 探测失败时 fail-closed，`wipefs` 未执行。

同时更新了既有 `pool_extend_test.go` 中的 P1/P2/P5/P6 四个用例（P1 全链路成功、P2 默认参数、P5 vgextend 失败、P6 growFS 失败），为其 `withStubExec` 的命令响应表补充 `"/usr/sbin/vgs": {Out: "  vg_nas\n"}` stub——这四个用例原本会在新增闸门后因缺少 vgs stub 而被新闸门误拦（regression），补充 stub 后恢复原有断言行为。P3/P4/P7/P8 四个用例在新闸门生效前就已经在更早的阶�（参数缺失/系统盘/占用盘检查）被拒绝，不经过 vgs 闸门，无需改动，运行确认依然全部 PASS。

**测试环境相关说明**：`pool_extend_vg_check_test.go` 中 `handlePoolExtend`（表单 POST 路径）的三个用例最初使用假设备路径 `/dev/sdx`，被 `handlePoolExtend` 内 `common.ValidateBlockDevice` 的真实 `os.Stat` 存在性检查拦在闸门代码之前，导致测试失败于与本次修复无关的原因、且另外两个用例（Rejects 系列）疑似"空测"（可能在到达 vgs 闸门之前就已被设备存在性检查拒绝，不能证明闸门本身生效）。按 `pool_create_test.go` 已有的 `withFakeValidateBlockDeviceList` 先例，新增单设备版本的 `validateBlockDeviceFn` seam 解决，三个用例修复后全部确认为真实针对 vgs 闸门的断言（而非被设备检查提前拦截）。

**RED→GREEN**：
- RED（修复前）：`TestHandlePoolExtendStream_RejectsWhenVGNameDoesNotExist`、`TestHandlePoolExtendStream_RejectsWhenVgsProbeFails` 均真实失败——`wipefs`/`pvcreate` 在假 `vg_name`/`vgs` 探测失败的情况下依然被调用，证明修复前流式路径完全没有 vg 存在性检查。
- GREEN（修复后）：`go test ./modules/diskmgmt -run 'TestHandlePoolExtend' -v -count=1`：全部 15 个相关用例（5 个新增 + P1/P2/P3/P4/P5/P6/P7/P8 共 8 个既有 + 2 个子测试展开）PASS。
- 全量 `go test ./modules/diskmgmt -count=1`：PASS，无回归（8.1s 量级）。

---

## 已知差异记录

### 1. 注释标签编号冲突

仓库中 `quota.go`、`pending_ops.go`、`pending_ops_errors_test.go` 等文件里已存在大量以"Item 3/4/5/7"、"问题 5"、"Bug 3"等标签标注的**既有修复**注释，这些属于更早、与本批次无关的另一轮修复，编号恰好与本批次的项目编号重叠但指代不同问题。为避免混淆，本次新增的修复统一使用不同的注释前缀："批次5-item5 修复"、"批次5-item6 修复"、"批次5-item7 修复"，与既有标签区分。本轮追加的 A/B/C 三项继续使用新的前缀系列："批次2-itemA 修复"、"批次2-itemB 修复"、"批次2-itemC 修复"，与"批次5"系列区分，避免与本报告前 7 项的标签混淆。

### 2. `TODO.md` 的不准确描述

`TODO.md` 中声称"✅ 删除文件夹时自动清理配额"已完成，但本次（项5）核查后确认代码中此前并未实现该清理逻辑，是一个真实存在的功能缺口，而非已修复功能的回归。本报告的项5即是对该缺口的首次修复。按任务范围要求未修改 `TODO.md`。

---

## 验证结果（批次1，7项，定稿时执行）

| 命令 | 结果 | 退出码 |
|---|---|---|
| `GOSUMDB=off go test ./modules/diskmgmt/... -count=1`（`web/` 下执行） | `ok nas-panel/modules/diskmgmt 14.557s` | 0 |
| `make test`（全仓库全部 module） | 全部 `ok`，无失败 | 0 |
| `GOSUMDB=off go test ./... -race -count=1`（`web/` 下执行） | 全部 package `ok`（含 `nas-panel/modules/diskmgmt`），race detector 无告警 | 0 |
| `GOSUMDB=off go vet ./...`（`web/` 下执行） | 无输出 | 0 |
| `make build` | 编译成功，`build/nas-panel` 生成 | 0 |
| `python3 scripts/check-i18n.py` | `✅ 所有语言包 key 一致！`（zh-CN/en-US 各 1532 key，符合预期——本次未改动任何前端文件） | 0 |
| `git diff --check` | 无空白字符问题 | 0 |

## 验证结果（A/B/C 追加三项，定稿时重新执行）

以下命令均在本轮 A/B/C 全部实现完成后重新执行，记录真实退出码：

| 命令 | 结果 | 退出码 |
|---|---|---|
| `GOSUMDB=off go test ./modules/diskmgmt ./modules/filemgmt ./modules/users ./modules/services -count=1`（`web/` 下执行） | 4 个 package 全部 `ok`（`diskmgmt` 8.144s / `filemgmt` 1.193s / `users` 0.377s / `services` 0.007s） | 0 |
| `GOSUMDB=off go test -race ./modules/diskmgmt ./modules/users -count=1`（`web/` 下执行） | 两个 package 全部 `ok`（`diskmgmt` 8.907s / `users` 1.377s），race detector 无告警 | 0 |
| `GOSUMDB=off go vet ./...`（`web/` 下执行） | 无输出 | 0 |
| `GOSUMDB=off go build ./...`（`web/` 下执行） | 无输出，编译成功 | 0 |
| `python3 scripts/check-i18n.py`（仓库根目录下执行） | `✅ 所有语言包 key 一致！`（zh-CN/en-US 各 1532 key，本轮未改动任何前端文件） | 0 |
| `git diff --check`（仓库根目录下执行） | 无空白字符问题 | 0 |

**说明**：本轮未执行任何真实硬件/协议级验证（无真实磁盘分区/RAID/LVM 操作，无真实 Samba/NFS 客户端连接测试）——所有验证均为 Go 单元测试（通过 `execOutputFn`/`sudoExecFn`/`sudoOutputFn`/`validateBlockDeviceFn`/`syncFolderMetaFn` 等 seam 完全 stub 掉系统命令调用）。本报告不以单测通过为由声称已完成任何真实硬件/服务验证。

## 改动文件清单（工作区未提交状态，批次1 + A/B/C 累计）

**修改**：
```
web/modules/diskmgmt/config_sync.go
web/modules/diskmgmt/folders.go
web/modules/diskmgmt/maintenance.go
web/modules/diskmgmt/managed_wipe_test.go
web/modules/diskmgmt/pending_ops.go
web/modules/diskmgmt/pool.go
web/modules/diskmgmt/pool_create_test.go
web/modules/diskmgmt/pool_extend.go
web/modules/diskmgmt/pool_extend_test.go
web/modules/diskmgmt/quota.go
web/modules/diskmgmt/seams.go
web/modules/diskmgmt/storage.go
web/modules/diskmgmt/storage_test.go
```

**新增（均为测试文件）**：
```
web/modules/diskmgmt/config_sync_recycle_vfs_test.go
web/modules/diskmgmt/folder_delete_quota_test.go
web/modules/diskmgmt/folders_delete_test.go
web/modules/diskmgmt/maintenance_test.go
web/modules/diskmgmt/pending_ops_concurrency_test.go
web/modules/diskmgmt/pool_extend_vg_check_test.go
web/modules/diskmgmt/quota_metadata_sync_test.go
```

本任务未执行 `git add`/`git commit`/`git push`，所有改动均保留在工作区，由用户决定后续提交方式。
