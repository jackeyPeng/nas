# 存储安全加固 batch 2 — 任务报告

本批次范围：加固 `web/modules/diskmgmt` 中两类独立的根因问题。未做任何未要求的重构；未操作真实磁盘/systemd/生产环境；未执行 `git add`/`commit`/`push`。

> **更新（复查补丁）**：本报告第 1、2 节记录的修复在复查中被发现各遗留一个未闭合的缺口（详见第 6 节）。第 6 节是针对这两个缺口的后续修复，**不是**重写第 1/2 节——第 1/2 节描述的闸门本身仍然成立且仍在生效，第 6 节是在其基础上补的第二道闸门。阅读本报告时请把第 1/2 节和第 6 节视为同一轮工作的两个阶段。

## 0. 前置确认

- `web/modules/diskmgmt/pool_extend.go` 中"共享 VG 存在性检查"的核心安全前置条件，已在此前批次实现，本批次未改动该文件。
- 按任务要求查看了 `~/.claude/skills` 是否存在并发/文件安全相关技能：该目录下是红队/漏洞赏金类技能集合（如 `hunt-race-condition` 是竞态条件漏洞挖掘，非通用软件并发安全指南），没有适用于本任务（Go 代码并发/文件操作安全实践）的通用技能可读取借鉴。记录为"已检查、未发现适用项"，非"不可读"。

## 1. 根因 1：`import.go` 非托管 VG 导入破坏性操作

### 问题
`handleImportPool` 原先对 `vg_name` 不做任何来源校验，直接对用户传入的任意字符串执行 `vgchange -ay` + `mount`；且多处系统调用（`mount -o remount,prjquota`、`writeFstab`、`syncAllConfigsFn`）失败时错误被静默丢弃或未完整汇报，导致部分失败被当作完全成功返回。

### 修复（`web/modules/diskmgmt/import.go`）
在任何系统更改之前新增三道闸门，均 fail-closed：

1. **0a**：新增 `detectImportablePoolsOrFailClosed()`（返回 `(pools, probeFailed bool)`），`handleImportPool` 必须确认 `vg_name` 确实出现在真实探测到的可导入列表中；`pvs` 探测命令本身失败时拒绝，不当作"列表为空"处理。`detectImportablePools()`（供 `handleImportList` 用）复用同一函数。
2. **0b**：查询目标 VG 下的逻辑卷数量；0 个拒绝，>1 个（歧义）拒绝，不再静默取"第一个"。
3. **0c**：复用既有的 `findmntTargetOrFailClosed`（`storage.go`），以挂载点 `/data/nas1` 本身作为查询键（`findmnt -o TARGET` 同时接受设备和挂载点），检测该挂载点是否已被占用；探测失败同样 fail-closed。

同时将 `common.SudoExec`/`SudoOutput`/`ExecOutput` 的直接调用全部切换为既有的 seam 变量（`sudoExecFn`/`sudoOutputFn`/`execOutputFn`），使其可测试，与 `pool.go` 的既有模式一致。

非破坏性部分失败不再被吞掉：`mount -o remount,prjquota` 失败新增 `quotaWarning`，与已有的 `fstabWarning`/`syncWarning` 一起合并进响应的 `warning` 字段（改为统一的 `[]string` 循环拼接，不再是手工两段拼接）。导入是非破坏性操作，已完成的挂载事实不回滚，但响应必须如实反映哪些后续步骤失败。

### 测试（`import_test.go`，7 个用例）

**RED（修复前，针对修复前的 `import.go` 实际运行得到）：**
```
=== RUN   TestHandleImportPool_RejectsWhenVGNotInImportableList
--- PASS (0.15s)   ← 非预期原因通过，见下方说明
=== RUN   TestHandleImportPool_RejectsWhenImportableListProbeFails
--- PASS (0.08s)   ← 同上
=== RUN   TestHandleImportPool_RejectsWhenLVAmbiguous
--- PASS (0.08s)   ← 同上
=== RUN   TestHandleImportPool_RejectsWhenMountPointAlreadyMounted
--- PASS (0.13s)   ← 同上
=== RUN   TestHandleImportPool_RejectsWhenMountCheckProbeFails
--- PASS (0.12s)   ← 同上
=== RUN   TestHandleImportPool_ReportsPrjquotaRemountFailure
    got 500, body={"error":"激活卷组失败: Volume group \"vg_nas\" not found..."}
--- FAIL (0.11s)
=== RUN   TestHandleImportPool_SucceedsForLegitimateImportableVG
    got 500, body={"error":"激活卷组失败: Volume group \"vg_nas\" not found..."}
--- FAIL (0.12s)
FAIL
```

**诚实说明**：5 个拒绝类用例在修复前的代码上"碰巧 PASS"，但不是因为旧代码有对应的闸门逻辑，而是因为旧代码对 `common.SudoExec("/usr/sbin/vgchange", ...)` 是直接调用真实二进制（未走 seam），在测试沙箱里对不存在的 `vg_nas` 执行 `vgchange -ay` 本身就会失败并返回非 200 ——用错误的原因得到了"看起来正确"的结果。只有 2 个成功路径用例（因为它们期望最终 200）在旧代码上真实暴露了"没有走 seam、无法测试、且无闸门"的问题，构成了严格意义的 RED。

**GREEN（修复后）：**
```
=== RUN   TestHandleImportPool_RejectsWhenVGNotInImportableList
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenImportableListProbeFails
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenLVAmbiguous
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenMountPointAlreadyMounted
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenMountCheckProbeFails
--- PASS (0.00s)
=== RUN   TestHandleImportPool_ReportsPrjquotaRemountFailure
--- PASS (0.27s)
=== RUN   TestHandleImportPool_SucceedsForLegitimateImportableVG
--- PASS (0.20s)
PASS
ok  	nas-panel/modules/diskmgmt	0.475s
```
全包回归：`go test ./modules/diskmgmt -count=1` → `ok nas-panel/modules/diskmgmt 8.478s`，无既有用例被破坏。

## 2. 根因 2：`maintenance.go` RAID 换盘 TOCTOU / 托管范围校验缺失

### 问题
`handleReplaceDisk` 原先只在拿锁前检查 `new_device` 是否为系统盘/已被使用，以及（锁外）查一次 RAID 级别拒绝 raid0；从未验证：
- `md_device` 是否真的是一个面板能查到成员的"活的"阵列（`mdadm --detail` 查询失败时会被当作继续执行的信号，而不是拒绝）；
- `old_device` 是否真的是该阵列当前的成员盘；
- 这些校验在拿锁**之前**完成，拿锁和真正执行 `--fail` 之间存在未被二次校验的时间窗口（TOCTOU）——校验通过后、破坏性命令执行前，阵列状态可能已被另一个并发请求改变。

### 修复（`web/modules/diskmgmt/maintenance.go`）
- 把 `common.LockDiskOp()`/`defer UnlockDiskOp()` 提前到 `new_device` 系统盘/占用检查之后、任何 `mdadm` 查询之前。
- 锁内新增一次共享的 `mdadm --detail` 查询（经 `sudoOutputFn` seam），其输出同时派生：
  - RAID 级别（`parseMdDetailLevelAndDevices`，替换原来锁外单独调用的 `mdArrayLevel`，拒绝 raid0）；
  - 成员盘列表（`parseMdMemberDisks`，与 `pool.go` 的 `handlePoolDelete` RAID 分支同一套既有函数）。

  复用同一次查询输出避免对同一阵列状态做两次可能不一致的查询，并把"托管范围校验"和"TOCTOU 窗口关闭"用一次锁内查询同时解决。
- 新增闸门：`--detail` 查询失败 → fail-closed 拒绝（不当作"无成员"继续）；解析出的成员列表为空 → 拒绝；`old_device` 不在当前成员列表中 → 拒绝（`409 Conflict`）。
- 所有闸门不通过时，不执行任何 `mdadm --fail/--remove/--add` 或 `wipefs` 命令（测试里以 `noDestructiveMdadmCalls` 断言验证）。
- `--fail`/`--remove`/`--add` 调用及 `time.Sleep` 全部切换到既有 seam 变量（`sudoExecFn`、`sleepFn`），使测试可控。
- 部分失败的错误信息补充明确的恢复指引：标记哪些步骤已完成、阵列当前处于降级状态、给出精确的人工 `mdadm --manage ... --remove/--add` 重试命令，而不是泛泛的失败提示。
- 最终成功响应文案由"替换盘操作完成"改为"新盘已加入阵列，重建正在进行中（尚未完成，请通过重建状态接口确认完成后再视为恢复）"，避免误导调用方认为重建已完成。
- `raid_expand.go` 的 `mdArrayLevel` 函数本身未改动（它在新代码路径里不再被调用，但该函数未在其他地方被引用改动的必要性，属于范围外的额外改动，未做）。
- `getRebuildStatus`（内部直接调用 `common.ExecOutput("cat", "/proc/mdstat")`，未走 seam）未改动——它的失败只影响响应里嵌入的 `rebuild` 字段内容（`{"error": "..."}`），不影响 handler 本身的成功/失败判定，不在本次两个根因的范围内。

### 测试（`maintenance_replace_disk_test.go`，5 个用例）

**RED（修复前，针对修复前的 `maintenance.go` 实际运行得到）：**
```
=== RUN   TestHandleReplaceDisk_RejectsWhenMdDetailQueryFails
--- PASS (0.11s)   ← 非预期原因通过，见下方说明
=== RUN   TestHandleReplaceDisk_RejectsWhenMemberListEmpty
--- PASS (0.09s)   ← 同上
=== RUN   TestHandleReplaceDisk_RejectsWhenOldDeviceNotMember
--- PASS (0.08s)   ← 同上
=== RUN   TestHandleReplaceDisk_RejectsWhenPermissionDetectionFails
--- PASS (0.00s)   ← 这一条是真实原因通过：isDiskInUse 本身已有 fail-closed 逻辑
=== RUN   TestHandleReplaceDisk_SucceedsForLegitimateManagedArray
    got 500, body={"error":"标记故障盘失败: mdadm: error opening /dev/md0: No such file or directory..."}
--- FAIL (0.08s)
FAIL
```

**诚实说明**：与 fix 1 类似，前 3 个拒绝类用例在旧代码上"碰巧 PASS"：旧代码完全没有 `--detail` 成员校验，而是直接对不存在的 `/dev/md0` 执行真实的（未走 seam 的）`common.SudoExec(..., "--fail", ...)`，在沙箱里必然失败返回 500——用与"托管范围校验"完全无关的失败原因，撞上了测试期望的"非 200"。第 4 个用例（`RejectsWhenPermissionDetectionFails`）在旧代码上是真实原因通过的，因为它命中的是已有的 `isDiskInUse` fail-closed 逻辑（锁外检查，本批次未改动该函数本身）。只有成功路径用例构成严格意义的 RED，证明了"锁内托管范围校验+TOCTOU 收口"缺失这一问题。

**GREEN（修复后）：**
```
=== RUN   TestHandleReplaceDisk_RejectsWhenMdDetailQueryFails
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_RejectsWhenMemberListEmpty
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_RejectsWhenOldDeviceNotMember
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_RejectsWhenPermissionDetectionFails
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_SucceedsForLegitimateManagedArray
--- PASS (0.00s)
PASS
ok  	nas-panel/modules/diskmgmt	(cached)
```
全包回归：`go test ./modules/diskmgmt -count=1` → `ok nas-panel/modules/diskmgmt 15.436s`，既有 `maintenance_test.go`（`wipeReplacementDisk` 相关两个用例）及其余全部用例均 PASS，无回归。

## 3. 验证命令结果（全部按任务要求执行，退出码均为 0）

```
$ cd web && GOSUMDB=off go test ./... -count=1
ok  	nas-panel	0.384s
ok  	nas-panel/common	11.086s
ok  	nas-panel/modules/ai	25.844s
ok  	nas-panel/modules/apps	28.070s
ok  	nas-panel/modules/backup	0.494s
ok  	nas-panel/modules/base	13.079s
ok  	nas-panel/modules/config	0.006s
ok  	nas-panel/modules/dashboard	0.006s
ok  	nas-panel/modules/diagnostics	0.013s
ok  	nas-panel/modules/diskmgmt	15.436s
ok  	nas-panel/modules/events	1.060s
ok  	nas-panel/modules/examplemodule	0.007s
ok  	nas-panel/modules/filemgmt	2.205s
ok  	nas-panel/modules/firewall	0.020s
?   	nas-panel/modules/hardware	[no test files]
ok  	nas-panel/modules/health	1.659s
ok  	nas-panel/modules/logs	0.007s
ok  	nas-panel/modules/monitor	0.037s
ok  	nas-panel/modules/notifications	3.787s
ok  	nas-panel/modules/rclone	0.060s
ok  	nas-panel/modules/services	0.005s
?   	nas-panel/modules/storage	[no test files]
ok  	nas-panel/modules/system	1.238s
ok  	nas-panel/modules/tasks	14.304s
ok  	nas-panel/modules/triggers	16.799s
?   	nas-panel/modules/update	[no test files]
ok  	nas-panel/modules/users	0.260s
ok  	nas-panel/modules/vault	4.447s
ok  	nas-panel/modules/version	0.005s
EXIT: 0

$ GOSUMDB=off go test -race ./modules/diskmgmt ./modules/users -count=1
ok  	nas-panel/modules/diskmgmt	10.841s
ok  	nas-panel/modules/users	1.446s
EXIT: 0

$ GOSUMDB=off go vet ./...
(无输出)
EXIT: 0

$ GOSUMDB=off go build ./...
(无输出)
EXIT: 0

$ python3 scripts/check-i18n.py   # 仓库根目录执行
📖 zh-CN.json: 1532 keys
   en-US.json: 1532 keys
✅ 所有语言包 key 一致！
EXIT: 0

$ git diff --check
(无输出)
EXIT: 0
```

## 4. 变更文件清单

- `web/modules/diskmgmt/import.go`（改，+134/-? 行，净变化约 134 行新增/调整）
- `web/modules/diskmgmt/maintenance.go`（改，净变化约 73 行新增/调整）
- `web/modules/diskmgmt/import_test.go`（新增，7 个用例）
- `web/modules/diskmgmt/maintenance_replace_disk_test.go`（新增，5 个用例）

未修改任何前端文件、脚本、配置、文档（本报告文件除外）。未执行 `git add`/`commit`/`push`。

## 5. 限制与未完成事项

- **未进行真机验证**。本批次所有测试均基于 mock/seam（`sudoExecFn`/`sudoOutputFn`/`execOutputFn`/`sleepFn`）+ `httptest`，未在 Debian 13 物理机或装有真实 LVM/mdadm 环境的机器上跑过集成测试。按任务要求如实标注为**待办**，不构成已完成项，报告中任何"PASS"均指"单元/集成测试在 mock 环境下 PASS"，不代表真机验证通过。
- **`handlePoolDelete` 的分步持久化恢复（pool-delete step-by-step persistent recovery）仍不完整**——这是本仓库既有、非本批次引入的已知缺口，不在本次两个根因的范围内，未做改动，继续标注为未完成。
- `raid_expand.go` 中的 `mdArrayLevel` 函数在 `handleReplaceDisk` 新代码路径中已不再被调用（被 `parseMdDetailLevelAndDevices` 替代），但出于"不做未要求的改动"原则未删除/未改该文件；`grep` 确认该函数当前在其它地方也未被调用，留作后续批次清理决定。
- `getRebuildStatus` 内部的 `common.ExecOutput("cat", "/proc/mdstat")` 未切换到 seam，因其失败只影响响应内嵌字段、不影响 handler 级别的成功/失败判定，判断为超出本次两个根因范围，未改动。
- `~/.claude/skills` 未发现适用于本任务的通用并发/文件安全技能（该目录是红队/漏洞赏金技能集，非通用软件工程技能集），未读取借鉴，已如实说明（见第 0 节）。

## 6. 复查补丁：两个残留缺口的修复

复查发现第 1、2 节的修复各留了一个未闭合的缺口。本节记录针对这两个缺口的修复，严格遵循 TDD：先补/改测试、在**本次修复前的代码**上运行确认 RED（且核实失败原因是否命中真正的缺口，而不是偶然失败），再实现修复、确认 GREEN。未做 `git add`/`commit`/`push`。

### 6.1 缺口 A（第 2 节的残留问题）：`handleReplaceDisk` 只证明了阵列存在和成员关系，没有证明"纳管归属"

**问题**：第 2 节的修复用 `mdadm --detail` 证明了"`md_device` 是一个真实存在、可查询成员的阵列"以及"`old_device` 确实是其当前成员"。但这两条都不能证明 `md_device` 属于**面板纳管的存储池**——系统上完全可能存在一个合法的、面板之外创建、从未挂载到 `/data` 的 RAID 阵列（例如管理员手动 `mdadm --create` 搭的测试阵列，或者历史遗留阵列）。对这种"野阵列"，`mdadm --detail` 一样会成功返回合法输出，`old_device` 也可能真的是其成员。如果只信这两条检查，面板会对一个自己根本不知道、不负责的阵列执行 `--fail`/`--remove`/`--add`，这既不是用户预期的操作目标，也可能破坏一个有其他用途的阵列。

只用表单的 `md_device` 或只用 `mdadm --detail`，都无法证明"纳管归属"——这两者证明的是"阵列存在"，不是"这是面板管理的那个阵列"。

**排查过的"归属证明"数据源**：
- `pool.go` 的 `findLivePoolByTypeDevice(pools, poolType, poolDevice)` + `findLivePoolFn` seam：`handlePoolDelete` 已经用这个模式证明"这是面板当前能在 `buildStorageOverview()` 里看到的纳管池"——但它要求调用方同时提供 `poolType` 和 `poolDevice` 做精确匹配，而 `handleReplaceDisk` 的表单只有 `md_device`，没有 `pool_type`。
- `buildStorageOverview()`（`overview.go`）：`overview.Pools` 的构造严格以 `getExistingDataMounts()` 返回的 `/data` 前缀挂载点为起点——按设备分组挂载点、再反查设备类型/RAID 级别。也就是说，**一个阵列要出现在 `overview.Pools` 里，前提是它当前有一个挂载在 `/data` 下的卷**。这正是本仓库对"纳管"的实际定义（与 `handlePoolDelete` 依赖的是同一条权威数据流），不是另造的新标准。

**结论**：存在可靠的既有数据源（`buildStorageOverview().Pools`），只是现有的 `findLivePoolByTypeDevice` 签名不满足 `handleReplaceDisk` 的调用形状（没有 `pool_type`）。因此采用"方案 a"：新增一个只按设备匹配、且把匹配范围限定在 RAID 类型（`raid0/raid1/raid5/raid6`）的查找函数，不需要引入新的数据源或假设。

**修复**：
- `pool.go` 新增纯函数 `findLivePoolByDevice(pools []PoolSummary, poolDevice string) (PoolSummary, bool)`：在 `overview.Pools` 中按设备精确匹配，且只认 RAID 类型的池（与 `findLivePoolByTypeDevice` 同样是纯函数，供单测直接构造 `[]PoolSummary` 验证，不依赖真实命令）。
- `seams.go` 新增 `findLivePoolByDeviceFn` seam，默认实现为 `findLivePoolByDevice(buildStorageOverview().Pools, poolDevice)`，与现有 `findLivePoolFn` 的既有模式完全一致（测试注入固定返回值，绕开 `buildStorageOverview()` 的真实 df/lsblk/mdadm 探测链）。
- `maintenance.go` 的 `handleReplaceDisk`：在锁内、`old_device` 成员校验**之后**、第一条 `mdadm --fail`（第一条破坏性命令）**之前**，新增调用 `findLivePoolByDeviceFn(mdDevice)`；查不到（不属于纳管池）则 fail-closed 拒绝（`409 Conflict`），不执行任何后续命令。放在成员校验之后是因为两者都需要在同一把锁内完成、都属于"进入破坏性步骤前的最后一道闸门"，顺序本身不影响安全性（哪个先查都一样是在第一条破坏性命令之前）。

**测试**（`maintenance_replace_disk_test.go`，净增 2 个用例，并修改既有的成功路径用例）：

新增 `withFakeLivePoolByDevice` 测试辅助函数（模式与 `pool_test.go` 的既有 `withFakeLivePool` 完全一致），用于注入 `findLivePoolByDeviceFn`。

- `TestHandleReplaceDisk_RejectsWhenMdDeviceNotManagedPool`（新增）：`mdadm --detail` 查询成功、`old_device` 也确实是当前成员，但 `findLivePoolByDeviceFn` 注入的纳管池列表里只有 `/dev/md1`（不含请求的 `/dev/md0`）——验证此时必须拒绝，且断言零条破坏性 `mdadm`/`wipefs` 调用。
- `TestHandleReplaceDisk_SucceedsForLegitimateManagedArray`（修改）：原用例没有对 `findLivePoolFn`/`findLivePoolByDeviceFn` 做任何处理，依赖的是"旧代码没有这道闸门所以不会被拦"。加入新闸门后，这个用例必须显式用 `withFakeLivePoolByDevice` 注入一个匹配 `/dev/md0` 的纳管池，才能继续代表"合法场景"，否则会被新闸门误拦，变成假阴性。

**RED（本节修复前，即第 2 节修复后、第 6.1 节修复前的代码上实际运行得到）**：
```
$ cd web && GOSUMDB=off go test ./modules/diskmgmt/... -run TestHandleReplaceDisk -v
# nas-panel/modules/diskmgmt [nas-panel/modules/diskmgmt.test]
modules/diskmgmt/maintenance_replace_disk_test.go:183:10: undefined: findLivePoolByDeviceFn
modules/diskmgmt/maintenance_replace_disk_test.go:184:2: undefined: findLivePoolByDeviceFn
modules/diskmgmt/maintenance_replace_disk_test.go:190:21: undefined: findLivePoolByDeviceFn
FAIL	nas-panel/modules/diskmgmt [build failed]
FAIL
```
**诚实说明**：这是编译期 RED（seam 变量尚不存在），不是运行期逻辑失败，但失败原因准确命中"新增的归属闸门及其测试 seam 完全不存在"这一真实缺口，不是误打误撞的假阳性。

**GREEN（修复后）**：
```
=== RUN   TestHandleReplaceDisk_RejectsWhenMdDetailQueryFails
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_RejectsWhenMemberListEmpty
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_RejectsWhenOldDeviceNotMember
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_RejectsWhenPermissionDetectionFails
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_SucceedsForLegitimateManagedArray
--- PASS (0.00s)
=== RUN   TestHandleReplaceDisk_RejectsWhenMdDeviceNotManagedPool
--- PASS (0.00s)
PASS
ok  	nas-panel/modules/diskmgmt	0.008s
```

**范围声明（未做"否则 fail-closed 拒绝整个功能"的更激进方案）**：由于确认存在可靠的既有数据源（`buildStorageOverview().Pools`，与 `handlePoolDelete` 共用同一条权威数据流），本次没有采用"当前版本不能安全证明 RAID 纳管归属，整体拒绝换盘"的保守方案。如果后续复查认为 `/data` 挂载点存在与否不足以代表"纳管"（例如面板纳管的池恰好卷被用户手动 umount，但阵列本身仍应算纳管），需要重新评估——但这属于"纳管"定义本身的产品决策，不是本次能单方面扩大范围解决的问题；本次修复严格对齐 `handlePoolDelete` 已经确立的纳管定义，没有引入新标准。

### 6.2 缺口 B（第 1 节的残留问题）：`detectImportablePoolsOrFailClosed` 的 per-VG `lvs` 查询错误被静默丢弃

**问题**：`detectImportablePoolsOrFailClosed` 按 `pvs` 探测到的每个 VG 循环查询 `lvs`：
```go
lvsOut, _ := sudoOutputFn("/usr/sbin/lvs", "--noheadings", "-o", "lv_name,lv_path", vg)
```
错误被直接丢弃。如果某个 VG 的 `lvs` 查询本身失败（设备忙、权限问题、LVM 元数据损坏等，而不是"这个 VG 下没有 LV"），`lvsOut` 可能是空字符串或错误文本，被当作正常输出继续用 `strings.Fields` 逐行解析：
- 如果是空字符串，这个 VG 静默贡献 0 条结果——可导入列表"看起来完整"但实际漏掉了这个 VG 下本应存在的 LV，而外层 `detectImportablePoolsOrFailClosed` 返回的 `probeFailed` 仍然是 `false`，调用方无法得知这份列表不完整、不可信。
- 更隐蔽的情况（已在新增测试中实际复现）：如果 `lvsOut` 是形如 `"lvs: 查询失败"` 的错误文本且恰好能被 `strings.Fields` 切出 ≥2 个字段，会被误解析成一条看起来合法的 `ImportablePool` 条目（字段内容是垃圾，但结构合法），污染返回列表。

这与第 1 节已经修复的"整体 `pvs` 失败"闸门（0a）是两个不同的失败点——0a 挡的是最外层 `pvs` 查询失败，缺口 B 是内层循环里**某一个** VG 的 `lvs` 查询失败，不影响 `pvs` 本身，不会触发 0a 的闸门。

**修复**（遵循用户建议的"整体拒绝"方案）：
```go
lvsOut, lvsErr := sudoOutputFn("/usr/sbin/lvs", "--noheadings", "-o", "lv_name,lv_path", vg)
if lvsErr != nil {
    return nil, true
}
```
任一 VG 的 `lvs` 查询失败，整个 `detectImportablePoolsOrFailClosed` 立即返回 `(nil, true)`（`probeFailed=true`），不再继续探测其余 VG、不返回部分结果。`handleImportPool` 已有的 0a 闸门（"`probeFailed` 为真时拒绝"）不需要改动，会自动接住这个新的失败来源。

既有的 LV 唯一性检查（0b）、挂载点检查（0c）、`prjquota` 警告语义均未改动——这次修复只动了 `detectImportablePoolsOrFailClosed` 内部循环的一行错误处理。

**测试**（`import_test.go`，新增 2 个用例）：
- `TestDetectImportablePoolsOrFailClosed_FailsClosedWhenPerVGLvsErrors`：直接单测 `detectImportablePoolsOrFailClosed`，构造两个 VG（`vg_nas`、`vg_other`），`lvs` 对 `vg_other` 返回错误、对 `vg_nas` 正常返回。验证 `probeFailed` 必须为 `true`，且返回的池列表为空。
- `TestHandleImportPool_RejectsWhenOtherVGLvsProbeFails`：端到端验证——即使请求的 `vg_name=vg_nas` 本身的 `lvs` 查询会成功，只要列表探测过程中**另一个**不相关的 VG（`vg_other`）的 `lvs` 查询失败，`handleImportPool` 也必须 fail-closed 拒绝整个导入请求，不执行 `vgchange`/`mount`。

**RED（本节修复前，即第 1 节修复后、第 6.2 节修复前的代码上实际运行得到）**：
```
=== RUN   TestDetectImportablePoolsOrFailClosed_FailsClosedWhenPerVGLvsErrors
    import_test.go:244: 某个 VG 的 lvs 查询失败时应整体 probeFailed=true，got false,
    pools=[{vg_nas [/dev/sdb] data  /dev/vg_nas/data data /dev/vg_nas/data }
           {vg_other [/dev/sdc] data  /dev/vg_nas/data lvs: 查询失败 }]
--- FAIL (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenOtherVGLvsProbeFails
    import_test.go:277: 可导入列表探测过程中任一 VG 的 lvs 查询失败时应 fail-closed 拒绝，
    got 200, body={"message":"存储池已导入并挂载到 /data/nas1","mountpoint":"/data/nas1",
    "vg_name":"vg_nas","warning":"挂载成功，但写入 fstab 持久化失败（重启后需重新导入）:
    UUID 为空（blkid 未能读取设备 UUID）"}
FAIL
```
**诚实说明**：这是运行期真实逻辑失败（非编译失败、非沙箱真实命令报错导致的巧合失败），精确命中缺口本身——第二个用例的失败输出清楚显示：`vg_other` 的 `lvs` 错误文本 `"lvs: 查询失败"` 被解析成了垃圾条目（混进第一个用例的 `pools` 输出里可见 `{vg_other [/dev/sdc] data  /dev/vg_nas/data lvs: 查询失败 }}`），同时 `handleImportPool` 仍然对 `vg_nas` 成功执行了挂载——两点都精确对应问题描述中的两种风险（污染列表、带着不可信列表继续执行）。这是严格意义的 RED，不存在"碰巧通过"的误导性。

**GREEN（修复后）**：
```
=== RUN   TestHandleImportPool_RejectsWhenVGNotInImportableList
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenImportableListProbeFails
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenLVAmbiguous
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenMountPointAlreadyMounted
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenMountCheckProbeFails
--- PASS (0.00s)
=== RUN   TestHandleImportPool_ReportsPrjquotaRemountFailure
--- PASS (0.27s)
=== RUN   TestDetectImportablePoolsOrFailClosed_FailsClosedWhenPerVGLvsErrors
--- PASS (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenOtherVGLvsProbeFails
--- PASS (0.00s)
=== RUN   TestHandleImportPool_SucceedsForLegitimateImportableVG
--- PASS (0.00s)
PASS
```

### 6.3 本节验证命令结果（与第 3 节使用同一套命令，退出码均为 0）

```
$ cd web && GOSUMDB=off go test ./... -count=1
ok  	nas-panel	0.292s
ok  	nas-panel/common	10.556s
ok  	nas-panel/modules/ai	35.595s
ok  	nas-panel/modules/apps	31.880s
ok  	nas-panel/modules/backup	0.330s
ok  	nas-panel/modules/base	13.773s
ok  	nas-panel/modules/config	0.263s
ok  	nas-panel/modules/dashboard	0.113s
ok  	nas-panel/modules/diagnostics	0.219s
ok  	nas-panel/modules/diskmgmt	18.376s
ok  	nas-panel/modules/events	0.985s
ok  	nas-panel/modules/examplemodule	0.231s
ok  	nas-panel/modules/filemgmt	2.008s
ok  	nas-panel/modules/firewall	0.015s
?   	nas-panel/modules/hardware	[no test files]
ok  	nas-panel/modules/health	2.123s
ok  	nas-panel/modules/logs	0.017s
ok  	nas-panel/modules/monitor	0.037s
ok  	nas-panel/modules/notifications	4.423s
ok  	nas-panel/modules/rclone	0.060s
ok  	nas-panel/modules/services	0.005s
?   	nas-panel/modules/storage	[no test files]
ok  	nas-panel/modules/system	1.462s
ok  	nas-panel/modules/tasks	17.255s
ok  	nas-panel/modules/triggers	20.393s
?   	nas-panel/modules/update	[no test files]
ok  	nas-panel/modules/users	0.379s
ok  	nas-panel/modules/vault	6.097s
ok  	nas-panel/modules/version	0.005s
EXIT: 0

$ GOSUMDB=off go test -race ./modules/diskmgmt ./modules/users -count=1
ok  	nas-panel/modules/diskmgmt	11.055s
ok  	nas-panel/modules/users	1.516s
EXIT: 0

$ GOSUMDB=off go vet ./...
(无输出)
EXIT: 0

$ GOSUMDB=off go build ./...
(无输出)
EXIT: 0

$ python3 scripts/check-i18n.py   # 仓库根目录执行
📖 zh-CN.json: 1532 keys
   en-US.json: 1532 keys
✅ 所有语言包 key 一致！
EXIT: 0

$ git diff --check
(无输出)
EXIT: 0
```

### 6.4 本节变更文件清单

- `web/modules/diskmgmt/pool.go`（改：新增 `findLivePoolByDevice` 纯函数）
- `web/modules/diskmgmt/seams.go`（改：新增 `findLivePoolByDeviceFn` seam）
- `web/modules/diskmgmt/maintenance.go`（改：`handleReplaceDisk` 新增纳管归属闸门）
- `web/modules/diskmgmt/import.go`（改：`detectImportablePoolsOrFailClosed` 的 per-VG `lvs` 错误处理改为整体 fail-closed）
- `web/modules/diskmgmt/maintenance_replace_disk_test.go`（改：新增 1 个用例 + 1 个测试辅助函数，修改 1 个既有用例）
- `web/modules/diskmgmt/import_test.go`（改：新增 2 个用例）

未修改任何前端文件、脚本、配置、其他文档。未执行 `git add`/`commit`/`push`。

### 6.5 本节限制与未完成事项

- 同第 5 节：本节所有测试同样基于 mock/seam + `httptest`，未做真机验证。
- 6.1 节的修复依赖"纳管 = 当前有 `/data` 挂载点"这一既有定义（与 `handlePoolDelete` 共用）。如果产品侧认为这个定义本身需要扩大（例如阵列存在但卷被临时 umount 也该算纳管），需要走单独的产品决策流程，不是本次修复能扩大解决的范围。
- 6.2 节修复后，`detectImportablePoolsOrFailClosed` 对"某个不相关 VG 的 lvs 失败"的处理是**整体拒绝**（用户推荐方案），意味着如果系统上存在一个完全不相关、面板不关心的"坏" VG（例如一个损坏的旧卷组残留在 `pvs` 输出里），会导致所有 VG 的导入功能全部不可用，直到那个坏 VG 被清理或从系统移除。这是"整体拒绝"方案本身固有的代价，不是本次修复引入的新问题，但记录于此供后续如果要做更精细化处理（比如只隔离、跳过坏的那个 VG 而不影响其他 VG 的可导入性）时参考。

## 7. 本轮复查：扩容"旧接口/流式接口"纳管证明缺口、导入元数据重建吞错、`findmnt` 静默错误复查

本轮复查提出 4 个审查阻断项，逐项处理如下。严格遵循 TDD；未做 `git add`/`commit`/`push`；未操作真实设备。

### 7.1 缺口 C：`handlePoolExtend`（表单接口）与 `handlePoolExtendStream`（流式接口）只证明"VG 存在"，没有证明"纳管归属"

**问题**：这两个处理函数此前都只调用 `vgsOutputContainsVGName(vgsOut, vgName)` 核实目标 VG 在 `vgs` 输出里"存在"，随后即可对其执行破坏性命令（表单路径：`pvcreate` → `vgextend` → `lvextend`；流式路径：`wipefs` → `pvcreate` → `vgextend` → `lvextend`）。这与第 6.1 节已经修复的 `handleReplaceDisk` 缺口是同一类问题的另一处实例："磁盘上存在"不等于"面板纳管"——系统上可能存在一个面板之外创建、从未挂载到 `/data` 的卷组，`vgs` 对这类"野卷组"一样会正常列出。如果只信 `vgs` 存在性检查，面板会对一个自己不负责、用户可能有其他用途的卷组执行扩容相关的破坏性操作。

**修复**：
- `pool.go` 新增纯函数 `findLivePoolByVGName(pools []PoolSummary, vgName string) (PoolSummary, bool)`：在 `overview.Pools` 中按 `Type == "lvm" && Name == vgName` 精确匹配。与第 6.1 节的 `findLivePoolByDevice`（RAID 池按设备匹配）对称，同样基于 `buildStorageOverview()` 的权威口径——只有 `getExistingDataMounts()` 能找到对应 `/data` 挂载点的卷组才会出现在 `overview.Pools` 里，这正是本仓库"纳管"的既有定义，未引入新标准。
- `seams.go` 新增 `findLivePoolByVGNameFn` seam，默认实现为 `findLivePoolByVGName(buildStorageOverview().Pools, vgName)`，与 `findLivePoolByDeviceFn`/`findLivePoolFn` 既有模式一致。
- `pool.go` 的 `handlePoolExtend`：在既有 `vgsOutputContainsVGName` 检查**之后**、第一条破坏性命令 `pvcreate` **之前**，新增调用 `findLivePoolByVGNameFn(vgName)`；查不到则 fail-closed 拒绝（`409 Conflict`），不执行任何后续命令。
- `pool_extend.go` 的 `handlePoolExtendStream`：同样位置（既有 VG 存在性检查之后、第一条破坏性命令 `wipefs` 之前）新增同一闸门。

**测试**（`pool_extend_vg_check_test.go`，新增 `withFakeLivePoolByVGName` 测试辅助函数 + 2 个用例；`pool_extend_test.go` 的既有成功路径用例补充注入）：
- `TestHandlePoolExtend_RejectsWhenVGUnmanaged`：`vgs` 核实 VG 存在，但 `findLivePoolByVGNameFn` 注入的纳管池列表不含该 VG——断言拒绝，且零条 `pvcreate`/`vgextend`/`lvextend` 调用。
- `TestHandlePoolExtendStream_RejectsWhenVGUnmanaged`：同上，流式路径——断言拒绝，且零条 `wipefs`/`pvcreate` 调用。
- 既有成功路径用例（P1/P2/P5/P6，`pool_extend_test.go`）补充 `withFakeLivePoolByVGName` 注入匹配池，否则会被新闸门误拦变成假阴性（与第 6.1 节处理 `TestHandleReplaceDisk_SucceedsForLegitimateManagedArray` 的方式一致）。

**RED（本节修复前，用 `if false {...}` 临时短路两处闸门调用，针对回退后的代码实际运行得到，命令：`go test ./modules/diskmgmt/... -run 'TestHandlePoolExtend_RejectsWhenVGUnmanaged|TestHandlePoolExtendStream_RejectsWhenVGUnmanaged' -v`）**：
```
=== RUN   TestHandlePoolExtend_RejectsWhenVGUnmanaged
    pool_extend_vg_check_test.go:176: vg_name 未纳管时不应执行 pvcreate
    pool_extend_vg_check_test.go:179: vg_name 未纳管时不应执行 vgextend
    pool_extend_vg_check_test.go:182: vg_name 未纳管时不应执行 lvextend
--- FAIL: TestHandlePoolExtend_RejectsWhenVGUnmanaged (0.00s)
=== RUN   TestHandlePoolExtendStream_RejectsWhenVGUnmanaged
    pool_extend_vg_check_test.go:244: vg_name 未纳管时不应执行 wipefs（闸门必须在第一条破坏性命令之前）
    pool_extend_vg_check_test.go:247: vg_name 未纳管时不应执行 pvcreate
--- FAIL: TestHandlePoolExtendStream_RejectsWhenVGUnmanaged (0.00s)
FAIL
FAIL	nas-panel/modules/diskmgmt	0.012s
FAIL
```
**诚实说明**：这是运行期真实逻辑失败，不是编译失败或沙箱命令报错导致的巧合——失败断言精确命中"闸门缺失，破坏性命令被实际触发"这一真实缺口（`pvcreate`/`vgextend`/`lvextend`/`wipefs` 确实被实际调用了）。验证方式：临时将两处 `handlePoolExtend`/`handlePoolExtendStream` 中新增的 `findLivePoolByVGNameFn` 闸门整体包进 `if false { ... }`（还原到本节修复前的行为，不改动其余代码），运行上述两个新用例，均在"断言不应执行破坏性命令"处失败，确认命中真实缺口后移除 `if false`、恢复闸门代码。

**GREEN（修复后，命令：`go test ./modules/diskmgmt/... -run 'TestHandlePoolExtend' -v`）**：
```
=== RUN   TestHandlePoolExtendStream_P1_FullSuccess
--- PASS: TestHandlePoolExtendStream_P1_FullSuccess (0.00s)
=== RUN   TestHandlePoolExtendStream_P2_DefaultParams
--- PASS: TestHandlePoolExtendStream_P2_DefaultParams (0.00s)
=== RUN   TestHandlePoolExtendStream_P3_MissingParams
--- PASS: TestHandlePoolExtendStream_P3_MissingParams (0.00s)
=== RUN   TestHandlePoolExtendStream_P4_SafetyRejection
--- PASS: TestHandlePoolExtendStream_P4_SafetyRejection (0.00s)
=== RUN   TestHandlePoolExtendStream_P5_VgextendFails
--- PASS: TestHandlePoolExtendStream_P5_VgextendFails (0.00s)
=== RUN   TestHandlePoolExtendStream_P6_GrowFSFails
--- PASS: TestHandlePoolExtendStream_P6_GrowFSFails (0.00s)
=== RUN   TestHandlePoolExtendStream_P7_CtxCancelStopsCommandChain
--- PASS: TestHandlePoolExtendStream_P7_CtxCancelStopsCommandChain (0.00s)
=== RUN   TestHandlePoolExtendStream_P8_RetryAfterPartialRejectedByDiskInUse
--- PASS: TestHandlePoolExtendStream_P8_RetryAfterPartialRejectedByDiskInUse (0.00s)
=== RUN   TestHandlePoolExtend_RejectsWhenVGNameDoesNotExist
--- PASS: TestHandlePoolExtend_RejectsWhenVGNameDoesNotExist (0.00s)
=== RUN   TestHandlePoolExtend_RejectsWhenVgsProbeFails
--- PASS: TestHandlePoolExtend_RejectsWhenVgsProbeFails (0.00s)
=== RUN   TestHandlePoolExtend_ProceedsWhenVGNameExists
--- PASS: TestHandlePoolExtend_ProceedsWhenVGNameExists (0.00s)
=== RUN   TestHandlePoolExtend_RejectsWhenVGUnmanaged
--- PASS: TestHandlePoolExtend_RejectsWhenVGUnmanaged (0.51s)
=== RUN   TestHandlePoolExtendStream_RejectsWhenVGNameDoesNotExist
--- PASS: TestHandlePoolExtendStream_RejectsWhenVGNameDoesNotExist (0.00s)
=== RUN   TestHandlePoolExtendStream_RejectsWhenVGUnmanaged
--- PASS: TestHandlePoolExtendStream_RejectsWhenVGUnmanaged (0.14s)
=== RUN   TestHandlePoolExtendStream_RejectsWhenVgsProbeFails
--- PASS: TestHandlePoolExtendStream_RejectsWhenVgsProbeFails (0.00s)
PASS
ok  	nas-panel/modules/diskmgmt	0.665s
```
恢复闸门代码后，全部 `TestHandlePoolExtend*` 用例（含既有 P1/P2/P5/P6 成功路径）均 PASS；`go test ./modules/diskmgmt -count=1` 全包回归无既有用例被破坏。

### 7.2 缺口 D：`rebuildFoldersFromDisk` 吞掉目录扫描错误和逐条元数据写入失败，导入响应永远报告"完全成功"

**问题**：`rebuildFoldersFromDisk`（`import.go`）此前签名为 `func rebuildFoldersFromDisk(mountPoint string)`（无返回值）：
- `os.ReadDir(mountPoint)` 失败时直接 `return`，调用方 `handleImportPool` 对此一无所知；
- 循环内对每个子目录调用 `SyncFolderMeta(...)`（且是直接调用，未走 seam，无法注入失败）的返回值被完全丢弃，哪怕某个/全部目录的元数据写入失败，也不会向上传播。

结果：挂载操作本身成功后，无论共享文件夹元数据重建是整体失败、部分失败还是全部失败，`handleImportPool` 都无条件返回 `"存储池已导入并挂载到 /data/nas1"`，并 emit `common.EventSuccess` 的 `storage.pool_imported` 事件——响应和事件都在谎称"完全成功"，而用户随后在面板里可能看到共享文件夹列表缺失或不完整，却找不到任何失败线索。

**修复**（`import.go`）：
- `rebuildFoldersFromDisk` 改为返回 `error`：
  - `os.ReadDir` 失败时返回 `fmt.Errorf("扫描挂载点 %s 失败: %w", mountPoint, err)`，不再静默 `return`；
  - 循环内改为调用既有 seam `syncFolderMetaFn`（此前是直接调用 `SyncFolderMeta`，绕开了 seam，这里顺带把它纳入可测试路径，与文件其余部分已经全面 seam 化的风格一致）并检查返回值，失败的目录名+错误原因收集进 `failed []string`；循环结束后若 `failed` 非空，返回汇总了所有失败目录的 `error`。
- `handleImportPool` 调用处：新增 `folderWarning` 字符串，赋值为 `rebuildFoldersFromDisk` 返回的错误描述（非 nil 时），纳入既有的 `auditDetail` 累加逻辑，并加入响应 `warning` 字段的拼接列表（改为 `[]string{quotaWarning, fstabWarning, folderWarning, syncWarning}` 统一循环拼接，取代原来手工拼接 `fstabWarning`/`syncWarning` 两个字段的写法）。
- `storage.pool_imported` 事件类型：新增判断——只要 `warnings` 列表非空（即 `quotaWarning`/`fstabWarning`/`folderWarning`/`syncWarning` 任一非空），事件类型从 `common.EventSuccess` 降级为 `common.EventWarn`，与 `pool.go`/`maintenance.go` 中 `storage.pool_deleted`/`disk.replaced` 等既有 `EventWarn` 用法保持一致——不再在任何后置步骤部分失败时仍然 emit "完全成功"事件。

**测试**（`import_test.go`，新增 4 个用例/辅助函数）：
- `TestHandleImportPool_ReportsFolderScanFailure`：`mountPoint` 目录扫描失败（通过指向一个会被判定为不可读/不存在的路径场景模拟，走 `os.ReadDir` 错误分支）——断言响应 `warning` 字段非空且包含扫描失败信息，而不是静默报告成功。
- `withFakeSyncFolderMeta`（辅助函数）：按目录名条件性注入 `syncFolderMetaFn` 失败，用于细粒度的单测场景。
- `withFakeSyncFolderMetaFailAll`（辅助函数，新增于本节，见下方"诚实说明"）：无条件让 `syncFolderMetaFn` 对任意目录都失败，用于端到端测试场景，避免对 `/data/nas1` 下真实子目录名做假设。
- `TestRebuildFoldersFromDisk_ReportsPerFolderMetaWriteFailure`：直接单测 `rebuildFoldersFromDisk`，用 `withFakeSyncFolderMeta` 注入某个目录名的失败——断言返回的 `error` 非 nil 且包含该目录名。
- `TestRebuildFoldersFromDisk_SucceedsWhenAllMetaWritesOK`：全部目录元数据写入成功时，断言返回 `nil`（确认没有引入误报）。
- `TestHandleImportPool_ReportsPartialFolderMetaFailure`：端到端——`vgchange`/`mount` 等前置步骤全部正常（走完整 `handleImportPool` 成功路径），但共享文件夹元数据重建部分/全部失败——断言响应 `warning` 字段非空，且 `auditDetail` 包含该失败信息。

**诚实说明（测试设计修正过程）**：`TestHandleImportPool_ReportsPartialFolderMetaFailure` 最初实现假设挂载点下存在一个固定命名的子目录（如 `"alice"`）用来触发按名注入的 `withFakeSyncFolderMeta` 失败。但 `rebuildFoldersFromDisk` 的真实调用路径以 `/data/nas1` 为 `mountPoint`（测试环境里这是本机真实存在的路径），而本机 `/data/nas1` 下实际包含的是 `photos` 目录而非 `alice`——按名注入的失败条件永远不命中，测试会"假通过"（未触发失败分支却碰巧不报错）。发现后改为新增 `withFakeSyncFolderMetaFailAll`（无条件失败，不按目录名筛选），使该端到端用例不依赖本机 `/data/nas1` 下具体有哪些子目录，只要求其非空（已确认为真：至少含 `photos`）。这个测试设计问题在提交 PASS 结果之前被发现并修正，未带着"假通过"的用例进入最终验证。

**RED（本节修复前，临时把 `rebuildFoldersFromDisk` 还原为 void 返回值、调用处还原为不检查错误，针对回退后的代码实际运行得到）**：
```
$ cd web && GOSUMDB=off go vet ./modules/diskmgmt/...
# nas-panel/modules/diskmgmt
# [nas-panel/modules/diskmgmt]
vet: modules/diskmgmt/import_test.go:316:9: rebuildFoldersFromDisk("/nonexistent-path-for-test-" + t.Name()) (no value) used as value

$ GOSUMDB=off go test ./modules/diskmgmt/... -run 'TestHandleImportPool_ReportsFolderScanFailure|TestRebuildFoldersFromDisk_ReportsPerFolderMetaWriteFailure|TestRebuildFoldersFromDisk_SucceedsWhenAllMetaWritesOK|TestHandleImportPool_ReportsPartialFolderMetaFailure' -v
# nas-panel/modules/diskmgmt [nas-panel/modules/diskmgmt.test]
modules/diskmgmt/import_test.go:316:9: rebuildFoldersFromDisk("/nonexistent-path-for-test-" + t.Name()) (no value) used as value
modules/diskmgmt/import_test.go:362:9: rebuildFoldersFromDisk(dir) (no value) used as value
modules/diskmgmt/import_test.go:379:12: rebuildFoldersFromDisk(dir) (no value) used as value
FAIL	nas-panel/modules/diskmgmt [build failed]
FAIL
```
**诚实说明**：这是编译期 RED（`go vet`与`go test`均在编译阶段失败）——新测试直接引用了修复后才存在的返回值（`rebuildFoldersFromDisk` 返回 `error`，三处调用点都把返回值当成一个值使用），在回退后的代码（函数签名改回 `void`）上必然编译失败。失败原因精确命中"返回值缺失、调用方无法获知扫描/写入失败"这一真实缺口本身，不是误打误撞的假阳性。验证方式：临时将 `rebuildFoldersFromDisk` 函数体还原为回退前的 void 版本（内部调用改回未走 seam 的 `SyncFolderMeta` 直接调用、`os.ReadDir` 失败直接 `return`），调用处 `handleImportPool` 也还原为不检查返回值，运行上述命令确认编译失败，随后恢复为修复后的版本。此外，在本节测试设计阶段（恢复前），还额外发现并修正了"固定目录名假设"的测试设计问题（见上方"诚实说明"段，`withFakeSyncFolderMetaFailAll` 的引入过程）。

**GREEN（修复后，命令：`go test ./modules/diskmgmt/... -run 'TestHandleImportPool|TestRebuildFoldersFromDisk|TestDetectImportablePoolsOrFailClosed' -v`）**：
```
=== RUN   TestHandleImportPool_RejectsWhenVGNotInImportableList
--- PASS: TestHandleImportPool_RejectsWhenVGNotInImportableList (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenImportableListProbeFails
--- PASS: TestHandleImportPool_RejectsWhenImportableListProbeFails (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenLVAmbiguous
--- PASS: TestHandleImportPool_RejectsWhenLVAmbiguous (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenMountPointAlreadyMounted
--- PASS: TestHandleImportPool_RejectsWhenMountPointAlreadyMounted (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenMountCheckProbeFails
--- PASS: TestHandleImportPool_RejectsWhenMountCheckProbeFails (0.00s)
=== RUN   TestHandleImportPool_ReportsPrjquotaRemountFailure
--- PASS: TestHandleImportPool_ReportsPrjquotaRemountFailure (0.25s)
=== RUN   TestDetectImportablePoolsOrFailClosed_FailsClosedWhenPerVGLvsErrors
--- PASS: TestDetectImportablePoolsOrFailClosed_FailsClosedWhenPerVGLvsErrors (0.00s)
=== RUN   TestHandleImportPool_RejectsWhenOtherVGLvsProbeFails
--- PASS: TestHandleImportPool_RejectsWhenOtherVGLvsProbeFails (0.00s)
=== RUN   TestHandleImportPool_ReportsFolderScanFailure
--- PASS: TestHandleImportPool_ReportsFolderScanFailure (0.00s)
=== RUN   TestRebuildFoldersFromDisk_ReportsPerFolderMetaWriteFailure
--- PASS: TestRebuildFoldersFromDisk_ReportsPerFolderMetaWriteFailure (0.00s)
=== RUN   TestRebuildFoldersFromDisk_SucceedsWhenAllMetaWritesOK
--- PASS: TestRebuildFoldersFromDisk_SucceedsWhenAllMetaWritesOK (0.00s)
=== RUN   TestHandleImportPool_ReportsPartialFolderMetaFailure
--- PASS: TestHandleImportPool_ReportsPartialFolderMetaFailure (0.20s)
=== RUN   TestHandleImportPool_SucceedsForLegitimateImportableVG
--- PASS: TestHandleImportPool_SucceedsForLegitimateImportableVG (0.22s)
PASS
ok  	nas-panel/modules/diskmgmt	0.682s
```
全包回归：`go test ./modules/diskmgmt -count=1` PASS，无既有用例被破坏（详见 7.4 节完整输出）。

### 7.3 缺口 E（复查结论：无需改动）：`findmnt` 静默错误是否被误判为"确认未挂载"

**复查问题**：要求确认 `findmnt` 命令失败（尤其 stderr 为空、看起来"安静"的失败）不会被当作"确认未挂载"而放行后续破坏性操作，必须能可靠区分"真的未挂载"与"探测本身不可靠"，后者必须 fail-closed。

**复查结论：既有实现已经正确处理，未做代码改动。**

- `findmntTargetOrFailClosed`（`storage.go`）的现有实现：只有当错误同时满足"是 `*exec.ExitError`"且"`stderr` 为空"时，才判定为"真的未挂载"（`findmnt` 对未挂载目标的标准行为：非零退出码 + 空 stderr）；任何其他情况（非 `*exec.ExitError` 的错误、`*exec.ExitError` 但 `stderr` 非空，如权限问题/参数错误等）都返回"探测失败"信号，调用方必须 fail-closed 拒绝。这正是本次复查要求的"可靠区分真实未挂载 vs 不可靠探测"行为，在当前代码上已经成立，不是新发现的缺口。
- 调用方覆盖面核查：`grep -rn findmntTargetOrFailClosed web/modules/diskmgmt` 确认该函数只被两处调用——`storage.go` 内的 `isSystemDisk`（3 个调用点，均在 `storage.go` 内）和 `import.go` 的 `handleImportPool`（第 0c 道闸门，见第 1 节/6.2 节）。没有任何调用方绕开这个共享函数自行解析 `findmnt` 输出。
- 测试覆盖面核查：`storage_test.go` 已有 `realExitError`/`realExitErrorWithStderr` 两个辅助函数，均基于真实执行 `exec.Command("false").Run()` 构造出genuine `*exec.ExitError`（而不是用一个实现了 `error` 接口的通用占位结构体 `errAny` 伪造），据此对 `isSystemDisk`（`findmntTargetOrFailClosed` 的唯一既有调用方）的全部分支做了覆盖：空 stderr 的真实 `ExitError` → 判定未挂载、继续后续逻辑；非空 stderr（权限拒绝/未知选项等）→ fail-closed 拒绝；非 `ExitError` 类型的错误 → fail-closed 拒绝。`handleImportPool` 对同一个共享函数的调用复用的是同一套底层实现，不需要也不应该为每个调用方重复造一遍测试——测试已随函数本身而不是随调用点组织，覆盖面是完整的。
- 因此本节不涉及代码修改、不涉及新增测试，仅记录复查过程和复查依据。如果后续复查认为需要为 `handleImportPool` 这一具体调用点单独补一个端到端用例（而不只是通过 `isSystemDisk` 间接覆盖同一函数），可以追加，但当前判断现有覆盖已经满足"可靠区分、fail-closed"的实质要求。

### 7.4 本节验证命令结果（与第 3/6.3 节使用同一套命令）

（见下方统一运行的完整输出，附在本报告末尾"最终验证"一节，不在此重复粘贴单独一轮的结果，避免与下方最终结果不一致造成误导。）

### 7.5 本节变更文件清单

- `web/modules/diskmgmt/pool.go`（改：新增 `findLivePoolByVGName` 纯函数；`handlePoolExtend` 新增纳管归属闸门）
- `web/modules/diskmgmt/pool_extend.go`（改：`handlePoolExtendStream` 新增纳管归属闸门）
- `web/modules/diskmgmt/seams.go`（改：新增 `findLivePoolByVGNameFn` seam）
- `web/modules/diskmgmt/import.go`（改：`rebuildFoldersFromDisk` 改为返回 `error`，内部改用 `syncFolderMetaFn` seam；`handleImportPool` 新增 `folderWarning` 并纳入响应/审计；`storage.pool_imported` 事件按是否存在 warning 降级为 `EventWarn`）
- `web/modules/diskmgmt/pool_extend_vg_check_test.go`（新增/改：`withFakeLivePoolByVGName` 辅助函数 + 2 个新用例）
- `web/modules/diskmgmt/pool_extend_test.go`（改：P1/P2/P5/P6 既有成功路径用例补充新 seam 注入）
- `web/modules/diskmgmt/import_test.go`（改：新增 4 个用例/辅助函数，并补充 `os`/`path/filepath` 导入）

`web/modules/diskmgmt/storage.go`、`web/modules/diskmgmt/storage_test.go`、`web/modules/diskmgmt/maintenance.go` 本节未改动（7.3 节结论为既有实现已正确，7.2 节之外的 `maintenance.go` 相关内容延续第 6.1 节）。未修改任何前端文件、脚本、配置、其他文档（本报告文件除外）。未执行 `git add`/`commit`/`push`。

### 7.6 本节限制与未完成事项

- 同第 5/6.5 节：本节所有测试同样基于 mock/seam + `httptest`，未做真机验证（未在 Debian 13 物理机或真实 LVM/mdadm 环境上跑集成测试）。
- 7.1 节的修复依赖与 6.1 节相同的"纳管 = 当前有 `/data` 挂载点"既有定义（`findLivePoolByVGName` 与 `findLivePoolByDevice` 对称，共用 `buildStorageOverview().Pools` 同一条权威数据流）。该定义本身的产品决策边界问题已在 6.5 节说明，不重复展开。
- 7.2 节修复后，`rebuildFoldersFromDisk` 对单个目录的元数据写入失败采取的是"记录失败、继续处理其余目录、最后汇总报告"的策略（不是整体中止扫描），与 0a/0b/0c 等"破坏性操作前 fail-closed"闸门的语义不同——这里挂载已经完成（非破坏性事实不回滚），目标是"尽量多恢复、如实汇报缺口"而不是"阻止操作发生"，两种语义都是故意的，不是疏漏，但记录于此避免被误读为不一致。
- 7.3 节是复查结论（无代码改动），不是新实现；如果后续认为需要给 `handleImportPool` 调用点单独补端到端测试用例，留作后续可选项，当前未做。
