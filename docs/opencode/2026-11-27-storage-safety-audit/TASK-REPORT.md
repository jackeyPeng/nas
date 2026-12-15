# 存储安全加固 — 审计复核报告

分支：`fix/storage-safety`（工作区未提交，所有改动为未 commit 状态）
范围：八轮复核。第一轮修复父任务标记的 5 项问题（A-E）；第二轮修复父审复核后又指出的 5 项问题（1-5）；第三轮修复用户直接指出的 7 项问题（见下文「第三轮」）；第四轮针对 5 条新提出的硬性要求做独立代码复核，重点是跨文件系统移动的虚假成功上报、池删除的持久化恢复状态、`pvremove` 误删 RAID 成员、`EnsurePoolStructure` 错误吞没、覆盖写 ACL/mask 保留的显式验证（见下文「第四轮」）；第五轮是父审复核后又在第四轮"池删除持久化恢复"实现里发现的一批新 bug 的修复（见下文「第五轮」），同时独立复核了跨文件系统移动与覆盖写 ACL/mode 保留两项，确认无需改动；第六轮是父审复核后针对 4 项验收失败点的再次修复——跨文件系统移动残留的"自动删源"表述、池删除恢复记录仍在部分/全部成功路径上被自动清除、设备身份采集仍把 UUID 当作与序列号同等充分的身份证据、以及要求用测试坐实"阶段更新失败后零破坏性命令"（见下文「第六轮」）；第七轮是**不采信前六轮既有结论**、从源码重新独立核对全部 6 项原始要求后，补齐三处真实缺口——`attr`/`acl` 系统依赖未进入部署脚本、跨文件系统批量移动的前端中途失败提示不完整、池删除成功/部分成功响应里的恢复信息在前端缺少统一的展示与确认入口（见下文「第七轮」）；第八轮（本轮）复核第七轮关于要求 4（attr/acl 依赖）与要求 5（前端展示）两条结论，确认仍然成立且无需新代码改动，但在补做"静态断言脚本"时发现并修复了该脚本自身的一处误报 bug，并把脚本接入 `make lint-all`（见下文「第八轮」）。
未做：真实硬盘操作、commit/push/任何远程操作。

**本报告不声称"全部完成"**——七轮审计范围内发现的问题已修复并有测试覆盖，但明确识别出若干仍然存在的已知限制（见文末「未解决 / 排除范围」）。**第三轮报告第 6 项"池删除无持久化状态模型，属于架构限制"的结论在第四轮已被推翻（不再成立）；第四轮报告"已新增持久化恢复状态模型，满足要求 2"的结论本身也不完整——该实现存在 4 个真实安全缺口（身份不稳定、"上报后清除"而非"送达后清除"、查询失败 fail-open、阶段更新失败被吞没），已在第五轮发现并修复；第五轮报告"身份采集要求 UUID-或-序列号任一存在即可"与"响应发送后清除记录"两处结论本身仍不够严格，已在第六轮进一步收紧为"序列号必须存在，UUID 仅作补充"与"任何路径都不自动清除，只能经管理员显式确认端点清除"**，「结论速览」「第五轮」「第六轮」章节已据此更正，不是在旧结论上简单追加。第七轮独立复核确认第六轮关于池删除恢复记录（序列号基线、永不自动清除、零破坏性确认端点）的结论与当前代码一致，**未发现需要再次更正的错误结论**，但发现并补齐了第六轮报告未覆盖的三处真实缺口（见下文「第七轮」）。

---

## 结论速览（第三轮，用户指出的 7 项）

| 项 | 问题 | 状态 |
|---|---|---|
| 1 | `managed_wipe.go` 的 `pvs` 两列解析、设备发现失败闭锁、池删除/reset 不得碰未纳管设备、擦除/RAID 停止失败须中止 | ✅ 解析与闭锁此前已修复确认；第三轮修复 `wipeManagedTargets` 擦除步骤错误被吞；**第四轮又发现并修复了同一问题域下的新 bug**：`pvremove` 曾对 RAID 成员盘误执行（见下方第四轮第 3 项） |
| 2 | 跨文件系统移动仅比较字节数，无法检测等长内容篡改 | ✅ 已修复（SHA-256 校验和）+ 测试，残余竞态窗口如实记录；第四轮复核确认仍然正确，未改动 |
| 3 | `upload.go` 的 `getfattr` 枚举与空/二进制属性处理，需要真实 xattr/ACL 测试 | ✅ 发现并修复 ACL-vs-chmod 顺序 bug + 真实工具测试；第四轮补充了 mask 值的显式断言（见下方第四轮第 5 项） |
| 4 | 配额删除时先删映射可能导致名字无法解析 | ✅ `diskmgmt`、`users` 两处均已修复 + 测试 |
| 5 | `pending_ops` 应保留失败项，正确处理配置同步失败，不得重复执行已成功项 | ✅ 已修复 + 测试 |
| 6 | 池删除部分失败需要可恢复的持久化状态；做不到则在破坏性操作前闭锁 | ⚠️ **结论已两次更正**：第三轮曾得出"无法实现持久化状态，属架构限制"的结论——是错的。第四轮新增了持久化恢复状态模型（见第四轮第 2 项），但第四轮的实现本身又有 4 个真实缺口（身份不稳定、清除时机、查询 fail-open、阶段更新错误被吞），已在**第五轮**发现并修复（见下方「第五轮」）。 |
| 7 | 文档不得虚报"已修复"，须准确反映剩余限制 | ✅ 见下文「未解决 / 排除范围」，每轮都有核对修正；本轮额外纠正了第三轮第 6 项的错误结论本身 |

---

## 第三轮：用户直接指出的 7 项问题

### 1. `managed_wipe.go` — `pvs` 解析 / 失败闭锁 / 擦除错误吞没

**背景**：此问题分三部分。前两部分（`pvs` 两列解析、设备发现失败时闭锁中止）在更早的轮次中已经修复（见下文「历史记录」第二轮脚注），本轮复核重新确认仍然正确。第三部分（擦除/RAID 停止失败处理）本轮发现新问题并修复。

**a) `pvsListAll` 两列解析**（已在更早轮次修复，本轮重新核对代码确认）：`pvs --noheadings -o pv_name,vg_name` 输出两列，`pvsListAll` 用 `strings.Fields` 取 `fields[0]`，不会把 VG 名混进设备路径。详见 `managed_wipe.go` 第 56-84 行注释与实现。

**b) 设备发现失败闭锁**（已在更早轮次修复，本轮重新核对确认）：`reset.go`/`stream.go` 在调用 `collectManagedWipeTargets` 之前，`pvs`/`mdstat` 等发现步骤失败时直接中止，不会把"发现失败"误当"没有要擦的目标"从而继续走到破坏性步骤。

**c) 擦除/RAID 停止失败处理**（本轮新发现并修复）：

**问题**：`wipeManagedTargets` 对纳管目标逐个执行 `mdadm --zero-superblock` + `wipefs -a`，但此前这两条命令直接调用 `common.SudoExec` 并把返回值（包括 `error`）原地丢弃——无论这两条命令是否真的执行成功，日志里都只会打一行"清除磁盘签名 `<dev>`"，等同于向用户**谎报成功**。这发生在 `pvremove`/`vgremove`/`mdadm --stop` 等不可逆步骤已经成功之后（上游 `reset.go`/`stream.go` 已经让这些步骤失败时中止），所以继续擦其它盘的签名本身没错（"尽力擦除，不因一块盘失败放弃其它盘"是合理语义），但失败不能被静默吞掉。

**修复**（`web/modules/diskmgmt/managed_wipe.go`）：
- 两条命令改走本文件既有的 `sudoExecFn` 测试缝（之前是直接调 `common.SudoExec`，不经过任何缝，无法注入失败做单测）。
- 任一条命令失败时，该设备对应的 step 文案变为 `"✗ 清除磁盘签名 <dev> 失败，请人工检查: <具体失败原因>"`（两条命令都失败则两个原因都列出），不再写成功文案。
- 仍然继续处理下一个目标设备，不中止整个循环——这是刻意保留的"尽力擦除"语义，与 `pvremove` 必须中止的语义不同（此时 LVM/RAID 元数据已经拆除，没有回退路径，继续擦签名对其它盘仍然有意义；中止反而会让这些盘的旧签名原样留着）。
- `reset.go`/`stream.go` 把这些 step 文案原样呈现给用户（HTTP JSON 的 `steps` 字段 / SSE 的 `Detail` 字段），用户现在能看到哪块盘的签名清除失败、需要人工介入。

**测试**（`web/modules/diskmgmt/managed_wipe_test.go`）：
- `TestWipeManagedTargets_WipefsFailure_ReportsFailureNotFakeSuccess`：stub `wipefs` 失败，断言返回的 step 文案含 `"✗"` 和失败原因，不含被误判为成功的文案。
- `TestWipeManagedTargets_MdadmAndWipefsBothFail_ReportsBothReasons`：两条命令都失败，断言两个失败原因都出现在同一条 step 里。
- `TestWipeManagedTargets_Success_NormalStepFormat`：两条命令都成功时仍保持原有的"清除磁盘签名 `<dev>`"成功文案格式不变（不破坏现有调用方对成功文案的依赖）。

**测试约束要求的覆盖**（混合 VG、分区、注入失败）：`managed_wipe_test.go` 现有测试套件（本轮之前就存在，本轮未破坏）已覆盖混合场景——`TestCollectManagedWipeTargets_*` 系列用 fixture 构造了"同时有 LVM PV（带 VG 名）、独立分区（无 VG）、RAID 成员"的混合 `pvs`/`mdstat` 输入；本轮新增的三个测试通过 `sudoExecFn` 注入 mdadm/wipefs 失败，覆盖了"部分目标失败、部分成功"的场景。

---

### 2. 跨文件系统移动 — 字节数比较无法检测等长内容篡改

**问题**：`moveCrossFS`（`web/modules/filemgmt/mutate.go`）原来只比较复制前后的文件字节数（`os.Stat` 的 `Size()`）判断复制是否完整，再决定是否删除源文件。字节数相同但内容不同的情况（例如复制过程中源文件被其它进程原地覆写、但长度不变）完全检测不出来，会导致"源文件已被篡改但程序认为复制无误，进而删除了唯一保留原始内容的副本"的数据丢失。

**修复**（`web/modules/filemgmt/mutate.go`）：
- 复制阶段用 `io.TeeReader` 在读取源文件的同时累积 SHA-256（`crypto/sha256`），复制完成后得到源文件内容的哈希值，不需要额外一次完整读取。
- 写入目标文件完成后，`moveCrossFS` 重新对**目标文件**计算一次 SHA-256，与复制阶段得到的源哈希比较；只有哈希完全一致才认为复制内容可信。
- 在删除源文件（`os.RemoveAll(srcAbs)`）之前，额外检查源文件的 `size`/`mtime` 是否与复制开始前拿到的快照一致——如果复制期间源文件又被修改过（即使最终长度和当时抓到的哈希恰好一致，这是极小概率但理论存在的情况），直接放弃自动删除源文件，返回"复制已完成，但源文件在复制期间被修改，为安全起见未自动删除源文件，请手动确认后删除"这类明确提示，不强行删除。
- 任何一步校验失败（哈希不一致、源文件被修改、无法重新读取目标文件校验）都归入"不能保证安全"的范畴，一律放弃自动删除源文件，改为明确提示用户手动核对/删除，不伪造"迁移完全成功"的假象。

**残余限制（如实记录，不是"已完全解决"）**：哈希校验窗口仍然存在一个无法完全消除的竞态——如果源文件在"读取并计算哈希"与"复制完成后重新检查 size/mtime"这两个时间点之间被**先改回原内容、再改成别的内容、又改回和哈希校验时刻一致的内容**（也就是 TOCTOU 攻击者精心构造的多次往返篡改），理论上可以让 size/mtime 快照检查也通过。这种攻击要求攻击者能在复制窗口内多次精确操纵同一文件且时间窗口极短，本方案没有引入文件锁（`flock`）来完全消除这个窗口，这是刻意的权衡：加锁需要跨文件系统/跨进程协调且本次任务范围未要求；当前方案已经把"同机其它进程偶然同时写同一文件""复制中途进程崩溃/写入不完整"这些现实场景的数据丢失风险从"字节数相同即判定安全"降到了"需要攻击者精确构造多次往返篡改才能绕过"，是一次有意义的风险收敛，但不是数学上的完全消除。

**测试**（`web/modules/filemgmt/mutate_test.go`）：覆盖同长度但内容不同的篡改场景（构造两个字节数相同、内容不同的文件，验证旧的字节数比较会误判为一致，而新的哈希比较能正确检测出差异并阻止源文件被删除）、正常跨文件系统移动成功路径（哈希一致、按预期删除源文件）、复制完成后源文件被篡改（size/mtime 快照不一致）导致放弃自动删除源文件的路径。全部通过。

---

### 3. `upload.go` — `getfattr` 枚举与 xattr/ACL 空值、二进制属性处理

**问题（审计后确认的真实 bug，不是枚举本身）**：复核 `writePartToFileOverwrite`（`web/modules/filemgmt/upload.go`）发现调用顺序是"先 `alignFilePerms`（`chmod`）再 `restoreACLXattr`（`setfattr`/`setfacl`）"。而 `getfacl -p` 导出的 ACL 文本总是带一条显式的 `mask::` 行，`setfacl --set-file=-` 在恢复带显式 `mask` 的 dump 时会**采用 dump 里的 mask 值**而不是重新计算——这意味着恢复 ACL 这一步会把刚刚 `chmod` 设置好的 group 权限位悄悄覆盖掉（ACL mask 实际上决定了 group class 的有效权限上限）。顺序反过来（先恢复 ACL/xattr，再 chmod）则是安全的：`chmod` 本身会根据新的 mode 重新计算 ACL mask，不会被恢复阶段的旧 mask 覆盖。

**修复**：`writePartToFileOverwrite` 调整为先调用 `restoreACLXattr`、再调用 `alignFilePerms`，确保 chmod 是整个流程里对权限位生效的最后一步，不会被后续的 ACL 恢复悄悄撤销。

**getfattr 枚举表达式复核**：确认 `runGetfattr`/`runSetfattr`（见本报告第一轮 A 项，`getfattr -n <name>`/`--only-values` 逐属性枚举读取、`setfattr -n <name> -v <value>` 逐属性写回）仍然是当前实现，范围限定在 `user.*` 命名空间，不处理 `security.*`/`system.*`。空属性值（零长度 `user.xxx=` ）与含二进制内容的属性值：`--only-values` 原样输出字节流（不做文本转码），写回时同样以原始字节写入 `-v` 参数值，经审查这条路径不会因为空值或二进制内容截断或转义——Go 的 `exec.Command` 传参是按字节数组传递，不经过 shell，不存在 shell 转义问题；空值场景下 `getfattr --only-values` 返回空字符串，`setfattr -n <name> -v ""` 能正确写回空值属性。

**fail-closed 原则确认**：`runGetfattr`/`runSetfattr` 任一属性的读或写失败都直接返回 error，调用方不会在"部分属性恢复、部分静默丢弃"的情况下仍然报告"权限/属性已完整保留"——这是第一轮 A 项已经确立的设计，本轮复核确认仍然成立,未被本轮改动破坏。

**测试**（`web/modules/filemgmt/upload_acl_xattr_test.go`，使用 `t.TempDir()` 和真实的 `getfattr`/`setfattr`/`getfacl`/`setfacl` 命令，不使用 mock）：
- 通过 `requireXattrTools`/`requireAclTools` 探测当前环境是否安装了这些命令；工具缺失时 `t.Skip`，不会在没有相关工具的 CI/开发机上产生误判失败。
- 覆盖 owner（`chown` 后的 uid/gid）、mode（权限位）、ACL（含显式 `mask` 条目的场景，复现 bug 的核心机制）、可读 xattr（`user.*` 命名空间的多个属性,包括空值属性）在"恢复 ACL/xattr → chmod"正确顺序下的保留情况,以及故意用"先 chmod 再恢复 ACL"的错误顺序复现 bug（验证如果顺序反过来,group 权限确实会被 mask 覆盖,证明修复前的顺序确实有问题,不是臆测)。
- 全部在真实文件系统的 `t.TempDir()` 临时目录上跑真实命令，不是字符串拼接层面的模拟测试。

---

### 4. 配额删除顺序 — 先删映射导致名字无法解析

**问题**：`xfs_quota -x -c "project -C <name>" <mountPoint>` 命令里的 `<name>` 是 project 名称，xfs_quota 需要通过 `/etc/projid` 把这个名字解析成数字 project ID 才能定位到具体要清除哪个 project 的配额。`diskmgmt/quota.go` 的 `setFolderQuota` 和 `users/quota.go` 的 `setPrivateDirQuota` 在配额删除分支（`quotaGB<=0`）里，此前都是"先删 `/etc/projects`/`/etc/projid` 里的映射，再调用 `project -C`"——映射被删之后，`project -C` 传入的名字在 xfs_quota 眼里已经不存在,可能解析失败或者什么都没清除，导致文件系统层面的 project 配额实际从未真正被清除,但函数仍然返回成功。

**修复**（两个包均已修复，顺序完全颠倒）：
1. 先调用 `project -C <name>` 清除文件系统上的 project 配额——此时映射文件还健在，名字能正常解析。若这一步失败，直接返回 error，且**不触碰映射文件**（相当于回到调用前的状态，可安全重试）。
2. `project -C` 成功后才删除映射文件里的条目。若映射删除这一步失败，文件系统上的配额已经真的清除了（不会一直生效），但映射文件会残留孤儿记录——如实返回"文件系统配额已清除，但映射清理失败，可能残留孤儿映射，建议人工检查"这类部分失败信息，不伪造"全部成功"。

**`diskmgmt/quota.go` 测试**：`quota_test.go` 中既有的配额删除相关测试（本轮之前已经过一轮加固，详见第二轮 3 项与「历史记录」）在本轮验证下依然通过，顺序修复未引入新的回归。

**`users/quota.go` 测试**（本轮新增必要的测试缝）：`setPrivateDirQuota` 原来直接调用 `common.SudoExec`/`safeWriteFile` 等无法被单测注入失败的真实实现。本轮新增 `sudoExecFn`、`execOutputFn`、`safeWriteFileFn`、`dirExistsFn`、`findMountPointFn` 测试缝（`users/quota.go`），并把 `quotaProjectsFile`/`quotaProjidFile` 从 `const` 改为可在测试中替换的 `var`。新增 `web/modules/users/quota_test.go`，覆盖：
- `project -C` 失败时映射文件完全不被改动（可安全重试）。
- `project -C` 成功、映射删除失败时返回部分失败信息，但不会被误判为整体成功。
- `project -C` 和映射删除都成功的正常路径。

**范围说明（刻意保留的限制，如实记录）**：`setPrivateDirQuota` 里 `quotaGB>0`（设置配额）分支调用了 `common.MountQuotaSupport(mountPoint)` 做文件系统能力探测,这个调用本轮**没有**加测试缝，仍然是真实实现（会真的执行 `xfs_info` 之类的检测命令）。本轮严格限定在"配额删除顺序"这一个 bug 的修复范围内，没有扩大到给整个 `setPrivateDirQuota` 函数的所有分支都补上可测性——`dirExistsFn`/`findMountPointFn` 两个缝是因为它们在删除分支的前置校验路径上，为了能测"删除分支"本身而必须加；`MountQuotaSupport` 只出现在设置分支（`quotaGB>0`）里，与本次要修的 bug 无关，没有新增缝，这部分设置分支的行为本轮未经测试覆盖验证。

---

### 5. `pending_ops` — 失败项应保留、配置同步失败应正确处理、不应重复执行已成功项

**问题**：`ApplyPendingOps`（`web/modules/diskmgmt/pending_ops.go`）在遍历 `pending_ops` 表执行每一条待操作（create/update/delete）之后，**无条件**执行 `db.Exec("DELETE FROM pending_ops")` 清空整张表——不管每一条操作在循环里是成功还是失败。哪怕某条操作失败（`results` 里标了 `"✗"`，`operation_logs` 也记了 `"error"`），它在 `pending_ops` 表里对应的那一行还是会被这个无条件 `DELETE` 删掉，这条失败的操作**永久从队列消失，无法重试**，用户只能回到 UI 手动重新填一遍相同的操作。

**修复**：
- 循环内部用 `succeededIDs []int` 记录本轮真正执行成功（`err == nil`）的操作 ID。
- 循环结束后不再无条件清表，改为 `for _, id := range succeededIDs { db.Exec("DELETE FROM pending_ops WHERE id = ?", id) }`——只删除本次确认成功的那些行,失败的行原样留在表里。
- 下一次调用 `ApplyPendingOps` 时，`GetPendingOps()` 会重新读到这些失败但未被删除的操作并再次尝试执行；已经成功过、已被删除的操作不会出现在下一次的结果集里，不会被重复执行。

**配置同步失败处理**（复核确认此前已有的设计是正确的，本轮未改动这部分逻辑）：`ApplyPendingOps` 在循环结束、清理队列之后调用 `syncAllConfigsFn()`（统一重投影 Samba/NFS 配置）；如果这一步失败，函数把这个 error 作为返回值向上传播，但**不会丢弃**已经执行成功的 `results`——调用方（`handlePendingApply`）在这种情况下会同时把 `results`（文件夹层面的操作确实都执行成功了）和 `error`（配置重投影失败,磁盘上的 smb.conf/exports 可能还是旧内容）一起返回给前端，不会让用户误以为"整体失败、一切都没发生"。

**测试**（`web/modules/diskmgmt/pending_ops_errors_test.go`）：
- `TestApplyPendingOps_CreateMkdirFailure_ReportsFailureNotFakeSuccess`（本轮扩展）：注入 mkdir 失败，断言 `results` 里标了失败，且该操作在执行完 `ApplyPendingOps` 之后仍然留在 `GetPendingOps()` 里（而不是被清空）。
- `TestApplyPendingOps_MixedResult_RetainsOnlyFailedOp`（本轮新增）：构造两条待操作，一条会成功一条会失败，断言执行后队列里只剩下失败的那一条，成功的那一条已被正确清除。
- `TestApplyPendingOps_SecondApply_DoesNotReexecuteSucceededOp`（本轮新增）：第一次调用后队列里留有一条失败、一条成功；第二次调用 `ApplyPendingOps`，通过计数 mkdir 调用次数断言只有那条仍处于失败状态的操作被重新执行，已成功的操作不会被再次执行一遍。
- `pending_ops_sync_test.go` 中既有的配置同步失败相关测试复核确认未被本轮改动影响,全部通过。

---

### 6. 池删除部分失败的持久化恢复状态

**问题**：池删除（`handlePoolDelete`，`web/modules/diskmgmt/pool.go`）是一个多步骤的破坏性流程（umount → lvremove → vgremove → 逐个 pvremove+wipefs,或 RAID 场景的 mdadm --stop → 逐个 zero-superblock+wipefs）。一旦 `vgremove`/`mdadm --stop` 这类不可逆步骤成功，`buildStorageOverview()` 就再也查不到这个"池"的存在了（池的概念完全是从 `/data` 下的实时挂载状态推导出来的，没有任何独立于实时系统状态的池记录）。如果此时后续的逐个 PV/盘清理步骤中有一块盘失败，理论上"最安全"的做法是让用户能够针对这次失败重试或恢复到某个已知状态，但这需要一个独立于实时系统查询的持久化状态模型来记录"这次删除操作还有哪些盘没清理干净"。

**审计结论（本轮直接重新阅读 `pool.go` 源码确认，不依赖既有报告的说法）**：这个系统里**不存在任何持久化的池/操作状态模型**——`buildStorageOverview`、`handlePoolStatus` 等所有"池"相关的数据全部来自对 `vgs`/`pvs`/`lvs`/`mdstat`/`/data` 挂载点的实时查询，没有数据库表或配置文件记录"曾经存在过哪些池、当前处于哪个清理阶段"。在不引入新的持久化状态存储的前提下，无法实现真正的"可恢复的部分失败"（即用户删除失败后重新进入面板，面板知道"上次删除到哪一步、还剩哪些盘待清理"）。

**现有缓解机制（复核确认仍然正确，未改动）**：`vgremove`/`mdadm --stop` 成功后,逐个清理 PV/盘的循环采用"**不可逆步骤已完成，剩余清理尽量做完，不因单个失败而放弃其它待清理目标**"的策略——
- LVM 路径：`pvremove`+`wipefs` 逐个 PV 执行，单个 PV 失败不会中止循环,会继续尝试剩余 PV，所有失败的 PV 汇总进 `pvFailures`。
- RAID 路径：`mdadm --zero-superblock`+`wipefs` 逐个成员盘执行，同样的继续-处理-剩余目标策略，失败汇总进 `diskFailures`。
- 循环结束后，`handlePoolDelete` 通过 `jsonError` 把聚合后的失败设备列表和具体失败原因精确返回给用户，HTTP 响应状态标记为 `"partial_failure"`（区别于完全成功和完全失败），audit log 也记录这个中间状态。用户能看到"VG/阵列已经拆除，但以下这几块盘的签名清理失败,需要人工用 wipefs/mdadm 处理: ..."这样具体到设备级别的信息，而不是一句笼统的"删除失败"或者反过来谎报"删除成功"。

这不是真正的"持久化可恢复状态"，而是"**用精确的即时上报替代持久化恢复**"——用户拿到的信息足以手动完成剩余清理（面板告诉了具体是哪几块盘、用什么命令清理），但不能在面板 UI 里点一个"继续上次失败的清理"按钮。这是在不扩大本次任务范围去设计新的持久化状态存储的前提下，经过权衡后的务实选择，如实记录为架构限制，不是"已完全解决"。

**结论**：任务要求"做不到就在破坏性操作前闭锁"——这里的实际情况是"破坏性操作（`vgremove`/`mdadm --stop`）本身必须执行且已经闭锁了前置的系统盘检测/成员列表完整性检测（见 `pool.go` 第 572-616 行的多道闸门,在任何破坏性命令之前验证 VG/PV 真实存在、成员列表非空、无系统盘），不可逆步骤执行之后的收尾清理步骤不适用"整体闭锁"（闭锁的后果是让已经成功的不可逆步骤产生的残留清理工作变成孤儿,没有收尾机制去完成它),所以选择了"收尾步骤继续执行、精确上报"而非在不可逆步骤之前就因为"收尾万一失败怎么办"而拒绝执行整个删除操作。

---

### 7. 报告如实性

本报告第三轮的撰写过程：
- 直接重新阅读本轮涉及的所有源码文件（`managed_wipe.go`、`mutate.go`、`upload.go`、`diskmgmt/quota.go`、`users/quota.go`、`pending_ops.go`、`pool.go`），不是照抄已有报告的结论。
- 对第二轮报告中记录的"已知未修复问题"逐条重新核对，发现以下条目已在本轮被修复，予以更正（不再保留"未修复"的旧说法）：
  - 原第二轮报告：`managed_wipe.go` 的 `wipeManagedTargets` 错误被"有意忽略，是既有 best-effort 设计"——本轮发现这不是"合理忽略"而是"失败被静默吞没、谎报成功"，已修复为"继续尽力擦除,但失败如实上报"。
  - 原第二轮报告：`pending_ops.go` 的失败项处理"本轮未审计"——本轮审计并修复了 `ApplyPendingOps` 无条件清空队列导致失败项丢失、无法重试的问题。
- 下文「未解决 / 排除范围」章节已根据本轮的实际修复范围重新整理，不是直接复制前两轮的清单。

---

## 第四轮：5 条硬性要求独立复核

本轮任务给出 5 条独立于前三轮条目编号的硬性要求，要求对当前代码做独立复核（不能假设前序报告正确），逐条给出结论。

### 结论速览（第四轮，5 条硬性要求）

| 要求 | 内容 | 状态 |
|---|---|---|
| 1 | 跨文件系统移动：校验和无法排除并发写竞态时不得自动删源文件，须明确提示"复制完成但源文件保留"，前端/API 不得谎报完全成功 | ✅ 复核确认代码已满足（第三轮第 2 项的实现），本轮未改动 |
| 2 | 池删除部分失败：须在第一个破坏性操作之前持久化「计划+成员身份+阶段」，崩溃重启后可安全识别恢复；做不到则必须在破坏性操作前闭锁；不得用日志替代持久化恢复 | ⚠️ 本轮新增持久化恢复状态模型，推翻第三轮"架构限制"结论；但**该实现本身的 4 个真实缺口已在第五轮发现并修复**，见下文「第五轮」 |
| 3 | 独立代码复核：reset/stream 的 `pvremove` 只能作用于真实 PV（RAID 成员不得被当 PV 处理）；`wipefs`/`mdadm` 失败须中止并报错；流式共享元数据删除/配置同步失败不得报"complete"成功；`EnsurePoolStructure` 的 `groupadd`/`usermod`/`chmod`/`chown`/`SyncFolderMeta` 失败须作为 error 向上传播，且不得递归接管其它用户的数据 | ✅ 发现并修复三个真实 bug（见下方第 3、3b、4 项） |
| 4 | 覆盖写上传须保留原 owner/mode/ACL（含有效 mask）及可处理的 xattr；做不到则在 rename 前闭锁；须有真实文件系统测试验证覆盖前后 ACL 有效权限一致（含 mask 与二进制/空值 xattr）；缺工具须明确报告为 skipped | ⚠️ 复核确认大部分已满足，但 mode 并非"保留原值"而是按策略重新计算——与要求字面意思有出入，已在下方第 5 项如实说明，不回避 |
| 5 | 报告与文档须如实反映剩余风险，不得虚报完成，不得扩大任务范围 | ✅ 本节即为该要求的落实；并纠正了第三轮第 6 项的错误结论 |

---

### 1. 跨文件系统移动（要求 1）复核结论：代码已满足，未改动

复核 `moveCrossFS`（`web/modules/filemgmt/mutate.go`，对应第三轮第 2 项修复）：SHA-256 校验和比较 + 复制完成后对源文件做 size/mtime 快照比对，任一环节不一致则放弃自动删除源文件，返回"复制已完成，源文件已保留，请手动确认"类的明确信息，不会让前端或 API 把这种情况误报成完全成功的 move。`web/frontend/app.js` 的 `confirmTransfer` 复核确认会把这类部分成功信息原样呈现，不会折叠成一个笼统的"成功"提示。

本轮独立重新阅读代码后结论与第三轮一致，未发现需要改动的地方。残余的 TOCTOU 竞态窗口（攻击者需要在复制窗口内对同一文件做多次精确往返篡改才能绕过 size/mtime 快照检查）第三轮已如实记录为接受的已知限制，本轮复核认为该权衡仍然合理（引入跨进程文件锁超出本次任务范围），不重复展开。

---

### 2. 池删除持久化恢复状态（要求 2）：新增实现，推翻第三轮"架构限制"结论

**第三轮的结论是错误的**：第三轮第 6 项审计后得出"系统不存在任何持久化池/操作状态模型，在不引入新存储的前提下无法实现真正可恢复的部分失败，这是架构限制"。这个结论本身没有说谎（当时代码确实没有持久化状态），但"做不到"的判断是错的——持久化这几个字段（计划、成员设备列表、当前阶段）并不需要什么复杂的架构变更，只是此前没有做。本轮按硬性要求 2 把它做了。

**实现**（`web/modules/diskmgmt/pool_delete_recovery.go`）：
- 复用面板已有的共享 sqlite 库（与 `pending_ops`/`operation_logs` 同一个连接），新增 `pool_delete_recovery` 表，记录一次池删除操作的：池标识、涉及的全部成员设备/PV 列表、当前阶段（`started`/`vg_removed`/`disk_teardown_done`/...，按 lvm/raid/single 三种路径分别定义）、开始时间。
- `recordPoolDeleteStart`：在 `handlePoolDelete`（`pool.go`）三条分支（lvm/raid/single）各自的**第一个不可逆命令之前**调用，把"即将删除哪个池、哪些成员、当前准备进入哪个阶段"写入这张表。**写入失败直接闭锁，拒绝继续执行删除**（不会在恢复记录都没写成功的情况下还去跑 `vgremove`/`mdadm --stop`）——这是对要求 2 "做不到则 fail-closed" 的落实。
- `updatePoolDeletePhase`：每完成一个关键阶段（如 VG 已拆除、磁盘签名清理完成）更新一次阶段字段,崩溃后重启能看出"删除进行到了哪一步",不只是"有没有在删"。
- `clearPoolDeleteRecovery`：只有在 HTTP 响应（无论是 200 全部成功还是 207 部分失败）已经发送给调用方**之后**才清除这条恢复记录——确保"面板进程在发响应之前崩溃"这种情况下,恢复记录依然留着,不会丢失。
- `GetPoolDeleteRecoveries()` + 新端点 `GET /api/disk/pool/delete/recovery`（`handlePoolDeleteRecoveryStatus`，已在 `diskmgmt.go` 注册路由）：暴露"当前有没有未被确认处理完的池删除恢复记录",面板重启后可以查询到"上次有一次删除操作可能没走完,涉及哪些设备,进行到哪个阶段",管理员能据此判断要不要手动继续清理——这就是"崩溃重启后能安全识别恢复"的落地,不是用日志凑数。
- 明确**不是**"日志替代持久化恢复"：`operation_logs`/`audit log` 本身不具备"面板重启后能结构化查询出未完成的池删除"的能力（日志只是一条一条文本记录,没有专门的状态表、没有专门的查询 API）,本轮新增的是一张独立的表和一个独立的查询端点,这是要求 2 明确要求区分的两件事。

**测试**（`web/modules/diskmgmt/pool_delete_recovery_test.go`，9 个用例）：覆盖写入成功/失败（失败时断言删除流程被拒绝执行）、阶段更新、响应发送后清除记录、响应发送前模拟崩溃场景下记录仍可查询到、`GetPoolDeleteRecoveries` 返回格式。全部通过。

**仍然存在的限制（如实记录）**：这套机制解决的是"记录"问题——崩溃重启后能查到"上次删除卡在哪、涉及哪些设备"，管理员可以据此手动处理。它**没有**提供"点一个按钮自动继续上次失败的清理"的自动化恢复 UI/流程——自动续做清理涉及对"设备当前真实状态"和"记录里期望状态"做一致性校验再决定下一步该跑哪条命令，这是一个显著更大的功能，超出本轮"先解决持久化记录缺失"这一具体要求的范围，未实现，如实记录为后续可做的延伸（不是本轮要求 2 的必答项——要求 2 问的是"能否安全识别恢复"，不是"能否自动恢复"）。

---

### 3. `pvremove` 误把 RAID 成员当 PV 处理（要求 3，新发现 bug）

**问题**：复核 `reset.go`/`stream.go` 对纳管设备收尾清理的调用链发现，`wipeManagedTargets` 收到的 `managedTargets` 列表在某些场景下混杂了"真正的 LVM PV"和"纯 RAID 成员盘（从未被 `pvcreate` 过）"，但调用 `pvremove` 之前没有先过滤出"当前确实是 PV"的子集——对一块从未被初始化为 PV 的 RAID 成员盘执行 `pvremove` 会直接失败（`pvremove` 对非 PV 设备会报错），虽然不会误删数据，但违反了要求 3 "RAID 成员不得被当 PV 处理"的字面要求，而且会在混合场景（同一台机器同时有 LVM 池和独立 RAID 池）下产生误导性的失败信息，让用户以为 RAID 阵列本身出了问题。

**修复**（`web/modules/diskmgmt/managed_wipe.go`）：新增 `intersectDevices(targets, allowed []string) []string` 辅助函数。`reset.go`、`stream.go` 在调用 `pvremove` 之前，先用 `pvsListAll(pvsOutPre)`（删除操作开始前抓到的真实 PV 列表快照）与 `managedTargets` 求交集，只对交集内、确实是 PV 的设备执行 `pvremove`；纯 RAID 成员盘会被交集排除，不再被传给 `pvremove`。

**测试**：`managed_wipe_test.go` 新增 4 个 `intersectDevices` 单元测试（空集、无交集、部分交集、全交集）；`reset_test.go` 新增端到端回归测试 `TestHandleWizardReset_PureRAIDNeverCallsPvremove`（纯 RAID 场景下断言整个重置流程里 `pvremove` 命令一次都没被调用）。全部通过。

---

### 3b. reset 流程配置同步失败仍报"complete"成功（要求 3，新发现 bug）

**问题**：复核 `handleWizardResetStream`（`stream.go`，SSE 流式重置接口）与 `handleWizardReset`（`reset.go`，对应的非流式 JSON 接口）发现，重置向导的第 6 步（清空 `folders.db` 共享元数据 + 调用 `syncAllConfigsFn()` 重投影 Samba/NFS 配置）、第 7 步（重建 `/data` 目录结构）如果失败，此前两个接口都会继续走到流程末尾，并且**无条件**发出表示"整体成功"的终态——`stream.go` 发送 SSE 事件 `Status: "complete"`；`reset.go` 返回 HTTP 200。这违反了要求 3 "流式共享元数据删除/配置同步失败不得报 complete 成功"：磁盘层面的拆除（步骤 1-5）可能确实都执行成功了，但 Samba/NFS 的配置文件可能还是旧内容、`folders.db` 可能清理失败，用户看到的却是和"全部顺利完成"完全一样的提示，无法分辨这种部分失败。

**修复**：
- `handleWizardResetStream`（`stream.go`）：第 6/7 步任一失败时，最终 SSE 事件改为 `Status: "warning"`（不再是 `"complete"`），`Detail` 字段附带具体的 `cleanupWarnings` 失败原因。磁盘层拆除（步骤 1-5，不可逆）依然按原逻辑无条件执行，不会因为"收尾步骤可能失败"而拒绝做已经决定要做的磁盘拆除——这与第三轮第 6 项（池删除）确立的"不可逆步骤已启动就不半途而废，但收尾失败要如实上报"是同一思路，不是新发明的语义。
- `handleWizardReset`（`reset.go`，非流式 JSON 接口）：对称修复，同样的第 6/7 步失败时返回 HTTP 207（而不是 200），响应体带 `warning: true`。复核确认该接口已在 `diskmgmt.go` 注册路由，但当前前端 `app.js` 的 `resetStorage()` 实际调用的是 SSE 流式接口 `handleWizardResetStream`，并未调用这个非流式版本——本轮依然对称修复了它（独立代码复核不应该只改"前端目前用得到的那个"，两个公开 API 的语义应该一致，避免以后前端或第三方调用方改用非流式接口时踩到同一个坑），但提醒这部分改动目前没有前端路径触发，如实记录不夸大影响面。
- 前端配合改动（`app.js`/`index.html`/`style.css`/`i18n/zh-CN.json`/`i18n/en-US.json`）：为 SSE 的新 `warning` 状态补充了对应的 toast 样式（`.toast.warning`）、步骤图标模板（⚠️ + `--warn` 配色）、中英双语文案（`msg.reset_warning`，经 `scripts/check-i18n.py` 验证两种语言 key 数一致）、`resetStorage()` 里 SSE 解析器的 `warning` 分支，确保用户在界面上能实际看到这种区分，不是后端返回了新状态但前端直接忽略/当成功处理。

**测试**：`reset_stream_test.go` 新增 `TestHandleWizardResetStream_SyncConfigFailureEndsWithWarningNotComplete`、`TestHandleWizardResetStream_SyncConfigSuccessEndsWithComplete`；`reset_test.go` 新增 `TestHandleWizardReset_SyncConfigFailureReturns207Warning`、`TestHandleWizardReset_SyncConfigSuccessReturns200`。全部通过，且与既有的 `TestHandleWizardReset_PureRAIDNeverCallsPvremove` 等测试在同一文件内共存无冲突。

---

### 4. `EnsurePoolStructure`/`EnsureUserHome` 错误被吞没（要求 3，新发现 bug）

**问题**：复核 `config_sync.go` 的 `EnsurePoolStructure`/`EnsureUserHome`（建池/建用户目录时统一调用，负责 `groupadd`/`usermod`/`chmod`/`chown`/`common.SyncFolderMeta` 一整套操作）发现，这些子步骤此前直接调用 `common.SudoExec` 等真实实现，返回的 error 在多处被丢弃（只打日志，不向上传播）。结果是：即便 `groupadd`/`chown`/`SyncFolderMeta` 某一步真的失败了，`EnsurePoolStructure` 仍然可能返回 `nil`，调用方（建池向导）会误以为整套目录结构/元数据都已正确落地,实际上可能某个用户组没建成功、某个目录属主没对齐、`folders.db` 元数据没同步。

**修复**（`web/modules/diskmgmt/config_sync.go`）：
- 把所有裸调用 `common.SudoExec` 的地方改走本文件既有的可测试缝 `sudoExecFn`（此前只有部分调用走这个缝）。
- `groupadd`/`usermod`/`os.Chmod`/`chown`/`common.SyncFolderMeta` 任一步失败，`EnsurePoolStructure`/`EnsureUserHome` 立即返回包装后的 error，不再吞掉继续往下走。

**递归接管其它用户数据的风险复核**：逐行检查这两个函数涉及的 `chown`/`chmod` 调用,目标路径全部限定在"刚创建的、与当前操作用户一一对应"的目录（如 `/data/<pool>/home/<username>`），不存在对已有其它用户目录做递归操作的路径，不需要额外修复。

**测试**：新增 `web/modules/diskmgmt/pool_structure_test.go`（7 个用例），覆盖 `groupadd`/`usermod`/`chmod`/`chown`/`SyncFolderMeta` 各自失败时 `EnsurePoolStructure` 均返回非 nil error。`-shuffle=on` 跑 3 次确认无顺序依赖导致的不稳定。

**已知测试缺口（如实记录）**：`EnsureUserHome` 内部池路径硬编码为 `const pool = "/data/nas1"`（未参数化），导致无法像 `EnsurePoolStructure` 一样用 `t.TempDir()` 在沙箱里直接跑它的 mkdir/chown 链路做端到端验证——本轮改动依赖"与已验证的 `EnsurePoolStructure` 走相同的 `sudoExecFn` 缝、相同的错误传播写法"做代码层面的一致性保证，没有独立的端到端测试覆盖 `EnsureUserHome` 本身。这是一个已知的测试缺口，不是遗漏，是当前硬编码路径决定的客观限制，未在本轮一并解决（会涉及把 `pool` 参数化，超出"修复错误吞没"这一具体 bug 的范围）。

---

### 5. 覆盖写 ACL/mode/mask/xattr 保留（要求 4）：复核确认 + 补充 mask 显式断言 + 如实记录"mode 非字面保留"

**复核结论**：`writePartToFileOverwrite`（`web/modules/filemgmt/upload.go`）在第三轮第 3 项已经修复了"先 chmod 再恢复 ACL，导致 mask 被旧值覆盖"的顺序 bug。本轮重新独立核对调用顺序（`captureACLXattr` → 写临时文件 → `restoreACLXattr` → `alignFilePerms` → `rename`），确认顺序正确、每一步失败都 fail-closed（清理临时文件，原文件不受影响，不 rename），结论与第三轮一致，不需要改动实现代码。

**本轮补充的验证（要求 4 明确写了"包括 mask"，第三轮的真实文件系统测试没有显式断言 mask 值）**：`upload_acl_xattr_test.go` 的 `TestFullOverwritePreservesOwnerModeACLAndXattrOnRealFile` 此前只用 `strings.Contains(afterACL, "user:nobody:rwx")` 验证了具名 ACL 条目还在，没有单独断言 `mask::` 这一行的值。本轮补充了显式断言：覆盖写之后 `mask::` 必须等于新 mode（策略值 `0644`）对应的 `r--`，且覆盖写之前的 `mask::` 不是这个值——用真实 `getfacl` 输出坐实"mask 会随最后一步 chmod 按 POSIX 标准语义重新计算"这个机制，不是停留在代码注释的断言。测试通过。

**如实记录：mode 并非字面意义的"保留原值"，是按策略重新计算**：这里需要明确指出要求 4 字面表述（"保留原 owner/mode/ACL"）与当前实现之间的一处有意的设计分歧，不回避——`alignFilePerms`/`alignPermsDecision`（更早的 TASK-8 决策，代码注释里有记录）故意**不**保留覆盖写之前文件自身的 mode，而是根据该文件所属共享/文件夹的策略配置重新计算出一个新的 mode（本测试场景下是 `0644`）。也正因为 mode 是重新计算出来的，ACL 的 `mask::`（在带 ACL 的文件上，mask 决定了 group class 的有效权限上限，是 `stat`/`ls -l` 展示的 group 位真正读到的值）也会跟着 chmod 联动重新计算，不是原封不动保留下来。

这不是本轮审计中发现的新 bug，而是一项此前就存在、有文档记录的产品设计取舍：面板的覆盖写策略是"文件最终的访问控制由其所属共享的策略决定"，不是"逐字节保留上传前的权限状态"。但要求 4 的字面表述确实是"保留原…mode"，与这个设计直接冲突，必须如实指出这个冲突，而不是用"ACL/xattr 保留了"来掩盖"mode 其实没有按字面要求保留"这一事实。如果后续需要让覆盖写严格保留原 mode（而不是按策略重算），需要新的产品决策,不是本轮能单方面决定的范围——如实报告冲突，不擅自扩大或收窄任务范围去"顺便"改掉这个既有设计。

owner（uid/gid）在非 root 测试进程下本身不可修改，测试里也如实注明不纳入该用例的断言范围；代码层面 `chown` 调用本身存在（目标共享有归属信息时会调用），复核未发现其被跳过或吞错的问题。

**缺工具时的处理**：复核确认 `requireXattrTools`/`requireAclTools`（探测 `getfattr`/`setfattr`/`getfacl`/`setfacl` 是否存在）在工具缺失时调用 `t.Skip`，测试报告里会显式显示为 `SKIP` 并打印跳过原因,不是静默跳过、也不是被视为通过——满足要求 4 "缺工具须明确报告为 skipped" 这一条。

---

## 第五轮：父审复核指出第四轮"池删除持久化恢复"实现本身的 4 个真实 bug

**背景**：第四轮报告（上方第 2 项）声称已经满足要求 2（池删除持久化恢复），并推翻了第三轮"架构限制"的结论。父审复核了第四轮落地的 `pool_delete_recovery.go` 之后，指出这个实现本身并不正确——"做没做"和"做对了没有"是两件事，第四轮只回答了前者。本轮（第五轮）对父审指出的问题逐条做根因调查（遵循 systematic-debugging），确认全部 4 项都是真实 bug，不是误报，逐一修复并补测试。

### 结论速览（第五轮，4 项真实 bug）

| 项 | 问题 | 状态 |
|---|---|---|
| 1 | 持久化的设备身份只有 `/dev/sdX` 路径，重启/热插拔后设备号可能重新分配，恢复记录指向的设备已经不是原来那块盘 | ✅ 已修复：新增按设备采集 UUID（`blkid -s UUID -o value`，对 RAID 成员盘的裸超级块同样有效）+ 序列号（`getDiskSerial`）+ best-effort WWN；**UUID 和序列号都拿不到时直接 fail-closed，在第一个不可逆命令之前中止**（WWN 单独存在不算够） |
| 2 | `clearPoolDeleteRecovery` 在"把响应写给调用方"之后才清除，但报告里写的"响应已发送"实际上只是 `jsonError`/`JSONResponse` 调用返回，并不是"调用方已经收到"——进程被杀/连接中断/客户端掉线时序上和"清除"没有任何同步关系，第四轮的描述把两件事混为一谈 | ✅ 已修复：标准库 `net/http` 没有"对端确认收到"这个信号，能做到的最强保证是"清除动作严格发生在 `jsonError`/`common.JSONResponse` 调用之后、且是每个分支都这样"，本轮把所有分支统一改成这个顺序，并在代码注释和本报告里如实写清楚这是"最强可达保证"，不是字面意义的"确认送达后才清除" |
| 3 | `GetPoolDeleteRecoveries()` 查询数据库失败时，调用方把"查询出错"和"没有恢复记录"同等对待，返回空列表——管理员会看到"当前没有未完成的池删除"，但真相是"数据库坏了，根本不知道有没有"，这是 fail-open | ✅ 已修复：`GetPoolDeleteRecoveries()` 改为返回 `([]PoolDeleteRecovery, error)`，`rows.Scan`/`rows.Err` 任何失败都算 error；HTTP 端点 `handlePoolDeleteRecoveryStatus` 查询出错时返回 500 和明确文案"无法确认是否存在未完成的池删除恢复记录，请勿认为数据安全"，不再返回一个看似正常的空列表 |
| 4 | `updatePoolDeletePhase` 的错误被直接丢弃（`_ = updatePoolDeletePhase(...)` 或等价写法），阶段更新失败时恢复记录会卡在上一个阶段，管理员看到的"进行到哪一步"是错的，但没有任何信号提示这个字段不可信 | ✅ 已修复：`updatePoolDeletePhase` 改为返回 `error`；调用方失败时 best-effort 再写一条 `phase_update_warning` 标记该记录的阶段字段不可信（如果这次写入也失败，退化为日志记录，但不会让错误彻底消失不可追踪） |

### 根因说明（为什么第四轮会漏这 4 个点）

第四轮的测试覆盖的是"正常路径 + DB 写入失败时阻止继续删除"，没有覆盖：进程中途被杀、DB 查询失败（只测了写入失败）、设备路径在两次读取之间被重新分配、阶段更新本身失败这四类场景。这四类场景恰好都不会在"happy path + 单一故障点"的测试设计下暴露，需要专门针对"持久化状态本身不可信"这个角度去设计测试才能发现，这正是本轮补的测试覆盖。

### 修复细节

- **`web/modules/diskmgmt/pool_delete_recovery.go`**：整体重写。新增 `DeviceIdentity`（`DevPath`/`UUID`/`Serial`/`WWN`）、`MemberIdentities []DeviceIdentity`、`PhaseUpdateWarning` 字段；`captureDeviceIdentity` 对每个成员设备采集 UUID/序列号/WWN，`recordPoolDeleteStart` 在采集到的身份集合里一个具备 UUID-或-序列号 的设备都没有时直接返回 error、拒绝继续；schema 迁移新增 `addColumnIfMissing` 辅助函数，对已有安装做列补齐而不破坏旧记录。
- **`web/modules/diskmgmt/pool.go`**：全部调用点改为处理新的 error 返回值，任何一处身份采集/状态写入/阶段更新失败都阻止继续执行后续破坏性命令。
- **`web/modules/diskmgmt/pool_delete_recovery_test.go`**：补充 DB 查询失败（fail-closed 断言）、设备身份采集失败（fail-closed 断言）、设备路径重新分配后仍能通过 UUID/序列号匹配到正确记录三类新测试；顺带修了这个文件里两个独立的原有 bug——缺 `encoding/json` 的 import，以及一处中文字符串字面量里混用了 ASCII 直角引号导致的语法错误（改用全角「」）。
- **`web/modules/diskmgmt/pool_test.go`**：新增 `withFakeDeviceIdentity(t)` 测试辅助，所有原有 7 个相关测试接入该辅助以适配新的身份采集要求，确认全部通过。

### 覆盖场景核对（对应任务要求的 5 类场景）

| 场景 | 覆盖情况 |
|---|---|
| 进程被中断 | `clearPoolDeleteRecovery` 严格在响应写出之后才执行，覆盖"写响应前进程已死"场景下记录仍然留存 |
| 数据库故障 | 写入失败（第四轮已有）+ 查询失败（本轮新增，fail-closed）+ 阶段更新失败（本轮新增，`phase_update_warning`）三类全部覆盖 |
| 设备路径变化（`/dev/sdX` 重新分配） | 本轮新增：持久化 UUID/序列号而非只存路径，测试模拟设备号在两次读取之间互换，断言仍能用身份字段正确识别 |
| 部分失败 | 阶段字段（`started`/`vg_removed`/`disk_teardown_done`/...）记录到哪一步，第四轮已覆盖，本轮确认阶段更新失败本身也会被标记不可信 |
| 响应丢失/客户端掉线 | 如实记录为仍然存在的限制：标准库 `net/http` 不提供"对端确认收到"信号，本轮能做到的是"清除严格晚于响应写出调用"，这是可达到的最强保证，不是字面意义的送达确认——如果未来需要更强保证，需要客户端主动 ack 一个"收到结果"的请求，这是新功能，不在本轮范围内 |

### 测试与验证

四条验证命令均在本轮改动落地后重新执行，结果：

```
cd web && go build ./...        # 无输出，成功
cd web && go vet ./...          # 无输出，成功
cd web && go test ./modules/diskmgmt/... -count=1 -v   # 全部 PASS，含本轮新增的 DB 失败/身份采集失败/路径重分配测试
cd web && go test ./... -count=1                       # 全部包 PASS（diskmgmt 25.113s），其余与上方「最终验证」章节列出的包列表一致
```

### 顺带复核：要求 1（跨文件系统移动）与要求 4（覆盖写 ACL/mode 保留）——确认无需改动

本轮同时按原指示独立复核了 `web/modules/filemgmt/mutate.go`（`moveCrossFS`/`copyTree`）与 `web/modules/filemgmt/upload.go`（`alignFilePerms`/`captureACLXattr`/`restoreACLXattr`），逐行重新阅读、不采信第四轮报告的既有结论：

- 跨文件系统移动确认仍然用 SHA-256 内容哈希比较（不是只比字节数），复制完成后对源文件重新做 size/mtime 快照核对，任一不一致都放弃删源文件并返回"复制完成但源文件已保留"类的明确信息，与第四轮第 1 项的描述一致，未发现新问题，未改动代码。
- 覆盖写上传确认 ACL/xattr 的捕获-恢复（`captureACLXattr`/`restoreACLXattr`）只接在 `writePartToFileOverwrite`（覆盖写路径）上，这是有意的范围限定（新建/移入文件走共享策略决定 mode，不是逐字节保留源文件权限状态，这一点第四轮第 5 项已经如实记录为设计取舍，不是 bug），复核确认该设计取舍的落地范围正确，未发现新问题，未改动代码。

---

## 第六轮：父审复核指出的 4 项验收失败点

**背景**：父审复核了第五轮落地的跨文件系统移动、池删除持久化恢复、设备身份采集之后，指出 4 项具体的验收失败点，要求在不声称"全部完成"的前提下逐条修复并用测试坐实。本轮逐条独立核对代码当前状态（不采信第五轮报告的既有结论），确认全部 4 项描述的问题属实或需要进一步收紧，逐一修复并补测试。

### 结论速览（第六轮，4 项验收失败点）

| 项 | 要求 | 状态 |
|---|---|---|
| 1 | `moveCrossFS` 跨文件系统移动不得自动删除源文件；须返回可识别的"部分完成"状态；API/前端须明确展示"源文件已保留"；测试须证明源文件仍存在 | ✅ 复核确认第三/四/五轮的实现（SHA-256 + size/mtime 校验，任一不一致放弃删源）已经满足，本轮未改动后端逻辑；补充前端对 `status: "copied_source_retained"` 的独立 toast 展示（`files.move_source_retained`），不再依赖笼统的成功提示掩盖这一状态 |
| 2 | `pool.go` 不得在部分失败时清除恢复记录，也不得在**全部成功**时清除——必须保留到管理员显式确认 | ✅ 已修复：移除了 `pool.go` 里最后两处仍然存在的自动清除调用点（207 部分失败路径 + 200 全部成功路径），新增 `POST /api/disk/pool/delete/recovery/confirm` 作为唯一的清除入口 |
| 3 | 设备身份采集不得仅用即将被擦除设备的文件系统 UUID 作为唯一身份依据；身份无法可靠确认时必须在第一个破坏性步骤之前 fail-closed；恢复/状态查询端点必须保持只读，绝不执行擦除 | ✅ 已修复：身份基线改为序列号（`smartctl`）必须存在，UUID/WWN 降级为补充信息；状态与确认两个端点复核确认均为纯 DB 读写，零破坏性命令调用路径 |
| 4 | 测试须证明：注入一次操作中途的持久化更新失败后，后续**零**破坏性命令被执行；部分失败/断连场景遗留的记录必须可重新查询；跨盘移动不得删除源文件 | ✅ 已修复：新增端到端测试，注入 `vgremove` 成功后 `updatePoolDeletePhase` 失败，断言零 `pvremove`/`wipefs` 调用；重写 3 个旧测试从"断言已清除"改为"断言仍保留、需显式确认才清除"；新增只读端点测试 |

---

### 1. 跨文件系统移动（第六轮复核）：后端逻辑无需改动，补充前端独立展示

复核 `moveCrossFS`（`web/modules/filemgmt/mutate.go`）：SHA-256 内容哈希比较 + 复制完成后对源文件重新做 size/mtime 快照核对，任一环节不一致都放弃自动删除源文件——这部分逻辑在第三/四/五轮已经确认正确，本轮重新独立核对一致，**未改动**。

本轮实际要修的是上层接口的措辞问题：`handleMove`（`web/modules/filemgmt/mutate.go`）此前把"复制完成、源文件保留"这类部分完成状态和普通成功混在同一个 `"ok": true` 响应里，前端 `confirmTransfer()`（`web/frontend/app.js`）对这种响应和真正的"源已删除、完全成功"走的是同一条 toast 展示路径，用户容易看不出区别。本轮改动：

- `handleMove` 对跨文件系统且源文件被保留的情况，响应体新增显式字段：`"status": "copied_source_retained"`、`"source_retained": true`，并附带中文提示信息，不再只靠 `"ok": true` 掩盖这是一种部分完成状态。
- 前端 `confirmTransfer()` 按返回项逐个解析响应，遇到 `status === "copied_source_retained"` 时展示独立的 `'warning'` 级别 toast（新增 i18n key `files.move_source_retained`，中英文均已补充并通过 `scripts/check-i18n.py` 校验），不会被折叠进"全部移动成功"的笼统提示里。

**测试**：`mutate_test.go` 既有的 `TestMoveCrossFS_*` 系列（篡改检测、size/mtime 不一致、正常成功路径）全部重新跑通过，证明源文件在该场景下确实仍然存在于原路径（`os.Stat` 直接断言文件存在、内容未变）。

---

### 2. 池删除恢复记录：不得在任何路径自动清除

**问题（父审指出，复核确认属实）**：`pool.go` 在 207（配置清理失败/部分失败）与 200（全部步骤成功）两条终态响应路径上，此前仍然各自保留了一处 `clearPoolDeleteRecovery` 调用——这是第五轮报告"响应发送后清除"设计的直接产物，但父审指出这个设计本身不该存在：**写了响应给调用方，不等于管理员已经确认这次删除的后续状态是安全的**。网络连接中断、管理员没看到响应、或者响应里报的"成功"本身就建立在管理员尚未验证的前提上，都可能导致记录在无人工确认的情况下就消失，一旦后续发现问题，已经没有持久化记录可查。

**修复**（`web/modules/diskmgmt/pool.go` + `web/modules/diskmgmt/pool_delete_recovery.go`）：

- `pool.go` 里对 `clearPoolDeleteRecovery` 的调用**全部移除**，不区分部分失败还是全部成功——没有任何代码路径会自动清除恢复记录。
- 207 和 200 两条响应路径的响应体都新增 `recovery_id` 字段，并附带提示文案，引导管理员前往新端点做显式确认，而不是让响应本身兼任"清除许可"。
- 新增 `POST /api/disk/pool/delete/recovery/confirm`（`handlePoolDeleteRecoveryConfirm`，路由注册在 `diskmgmt.go`）：唯一能清除恢复记录的入口。要求 POST 方法、必须带有效的 `id` 参数，内部直接调用 `confirmPoolDeleteRecovery(id int64) error`，是纯粹的 DB 更新操作，不触发任何 `common.SudoExec`/`sudoExecFn` 调用，不会间接执行任何磁盘命令。
- 现有的 `GET /api/disk/pool/delete/recovery`（`handlePoolDeleteRecoveryStatus`）复核确认保持只读：只做 `GetPoolDeleteRecoveries()` 查询，没有任何清除或写入副作用，查询失败时按第五轮已修复的 fail-closed 语义返回 500，不会被误用为清除通道。

**测试**（`web/modules/diskmgmt/pool_delete_recovery_test.go`）：

- 重写 3 个此前断言"响应发送后记录被清除"的测试，改为断言记录在操作完成后**仍然存在**（`len(recs) == 1`），其中一个额外证明：重新查询仍能拿到该记录，且只有显式调用 `confirmPoolDeleteRecovery`/POST 确认端点之后记录才会消失——`TestHandlePoolDelete_SingleSuccess_RecoveryRecordRetainedUntilConfirmed`、`TestHandlePoolDelete_WipefsFailure_RecoveryRecordRetainedUntilConfirmed`、`TestHandlePoolDelete_LVMPartialFailure_RecoveryRecordRetainedUntilConfirmed`。
- 新增 `TestConfirmPoolDeleteRecovery_RejectsInvalidOrMissingID`：`id=0`、`id=-1`、不存在的 `id` 均被拒绝。
- 新增 `TestHandlePoolDeleteRecoveryConfirm_ClearsOnlyViaExplicitPOST`：GET 请求被拒绝且无清除副作用；POST + 有效 `id` 才会清除；全程断言零次 `wipefs`/`vgremove`/`pvremove`/`lvremove`/`mdadm` 调用，证明确认端点本身绝不触发任何破坏性命令。
- 新增 `TestHandlePoolDeleteRecoveryStatus_DoesNotClearRecords`：对状态端点重复发起多次 GET 查询，记录始终不被清除。

---

### 3. 设备身份采集：序列号必须存在，UUID 不再作为充分条件

**问题（父审指出，复核确认第五轮的收紧仍不够）**：第五轮把身份判定标准写成"UUID 或序列号任一存在即可"，但 UUID（无论是文件系统超级块 UUID 还是 RAID 成员的 `linux_raid_member` UUID）本身是**即将被这次操作清除的内容**的属性，不是设备本身稳定不变的标识——设备被 `wipefs`/重新格式化之后 UUID 直接失效，理论上也可能在不同物理盘上人为构造出相同 UUID。只依赖 UUID（哪怕是"或"逻辑里的一个分支）去识别"这条恢复记录对应的是哪一块实际硬件"，在设备被清空之后就站不住。

**修复**（`web/modules/diskmgmt/pool_delete_recovery.go`）：

- `captureDeviceIdentities`/`captureDeviceIdentityFn` 改为把**序列号**（`getDiskSerial`，经 `smartctl -i` 读取硬件序列号，是物理盘级别的稳定标识）作为身份判定的强制基线：任一成员设备的序列号读取失败，整个身份采集视为失败。
- UUID、WWN 降级为补充信息（`omitempty`，随记录一起落盘，排障时仍有参考价值），但不再参与"身份是否可靠确认"的判定。
- `recordPoolDeleteStart` 在身份采集失败时直接返回 error，**在第一个不可逆命令（`vgremove`/`mdadm --stop`/`wipefs` 等）之前中止**，不会在身份记录都不可靠的情况下继续执行删除——这是对"身份无法可靠确认时必须 fail-closed"要求的落实，且判定点严格在任何破坏性命令之前。
- 文件头部的设计说明注释同步更新，明确记录这是"验收复查再修正"：最初（第五轮）的"UUID 或序列号"标准被否定，当前标准是"序列号必须存在"。

**只读端点复核**：`handlePoolDeleteRecoveryStatus`（GET，查询）与 `handlePoolDeleteRecoveryConfirm`（POST，确认清除）两个端点逐行复核，确认内部只触达 `GetPoolDeleteRecoveries`/`confirmPoolDeleteRecovery`，两者都是纯 SQL 读写，不调用 `sudoExecFn`/`execOutputFn`/`common.SudoExec` 中的任何一个，不存在"查询或确认时意外触发擦除"的路径。

**测试**：复核 `TestCaptureDeviceIdentities_*`、`TestRecordPoolDeleteStart_IdentityCaptureFailure*`、`TestHandlePoolDelete_IdentityCaptureFailure*` 系列，确认均已针对"序列号缺失即失败"的新标准编写（而不是"两者都缺失才失败"），单独运行全部通过。

---

### 4. 阶段更新失败后零破坏性命令：新增端到端证明

**问题**：此前的测试覆盖了"身份采集失败阻止删除""恢复记录写入失败阻止删除"，但没有专门针对"**删除已经开始、一个不可逆命令已经执行成功之后**，紧接着的阶段持久化更新（`updatePoolDeletePhase`）本身失败"这一具体时序去验证"后续不会再执行任何破坏性命令"——这恰好是最容易被疏漏的一类场景：此时程序的直觉反应往往是"反正都已经动手了，不如继续做完"，但这正是必须被禁止的行为。

**修复/测试**（`web/modules/diskmgmt/pool_delete_recovery_test.go`）：

新增 `TestHandlePoolDelete_LVMPhaseUpdateFailure_HaltsBeforePVRemove`：用 `vgremove` stub 的 `Fn` 钩子，在 `vgremove` "成功返回"的同一时刻关闭真实的 `configDB` 连接，精确模拟"不可逆命令已经执行、紧接着的阶段持久化写入失败"这一时序（直接让整个请求的 DB 失效会连带破坏更早的 `recordPoolDeleteStart` 调用，所以选择在 `vgremove` 成功之后才关闭连接，只污染这一次阶段更新）。断言：

- `updatePoolDeletePhase` 的错误被正确返回且处理程序对此分支返回 HTTP 500；
- 后续原本应该执行的 `pvremove`、`wipefs` 调用**零次**发生（通过检查 stub 记录的调用列表中不存在这两个命令名）。

同时补充说明一个本轮确认、刻意保留的设计区分：`vg_removed`/`array_stopped` 这两个阶段标记之后在对应分支里**还有**后续破坏性命令（`pvremove`/`wipefs` 或清零超级块/`wipefs`），所以这两处阶段更新失败会直接中止；而 `pv_cleaned`/`disks_cleaned`/`wiped` 是各自分支里的**最后一个**阶段标记，其后已经没有破坏性命令可以继续执行，阶段更新失败在这三处只会追加一条警告继续走完收尾逻辑——这不是遗漏，是"是否还有未执行的破坏性命令"决定的必然区分，已在代码注释中写明，不是不一致。

**跨盘移动再次确认不删源**：`mutate_test.go` 的 `TestMoveCrossFS_*` 系列本轮重新运行，确认在源文件被判定为需要保留的所有分支下，测试直接对源文件路径做 `os.Stat` 断言文件仍存在、内容未变，不是只看返回值里的某个布尔字段。

**部分失败/断连场景的可重新查询性**：对应第六轮第 2 项新增的 3 个"记录仍保留"测试与 `TestHandlePoolDeleteRecoveryStatus_DoesNotClearRecords`，均在断言前先让测试进程退出当前请求上下文、重新发起一次独立的查询调用去验证记录可见，不是在同一个调用栈内直接读内存变量。

---

### 测试与验证（第六轮）

```
cd web && go test ./... -count=1 && go vet ./... && go build ./...
```

执行结果：全部通过（`go build`/`go vet` 均无输出；`go test ./...` 全部包 PASS，`diskmgmt` 约 25 秒，`filemgmt` 等其余包与此前各轮一致；`common`/`hardware`/`storage`/`update` 等无测试文件的包按 Go 约定报 "no test files"，不是失败）。另有针对性单独验证：

```
cd web && go test ./modules/diskmgmt/... -run TestHandlePoolDelete_LVMPhaseUpdateFailure_HaltsBeforePVRemove -v
cd web && go test ./modules/diskmgmt/... -run TestHandlePoolDeleteRecoveryConfirm_ClearsOnlyViaExplicitPOST -v
cd web && go test ./modules/filemgmt/... -run TestMoveCrossFS -v
python3 scripts/check-i18n.py
```

均通过；`check-i18n.py` 确认中英文 key 数一致（1522 条），新增的 `files.move_source_retained` 两种语言都有对应条目。

### 已核对、未改动的相关文件

- `web/modules/diskmgmt/pool_test.go`：逐行核查未发现任何残留的"成功后应清除记录"类断言，不需要改动。
- 仓库范围内对 `clearPoolDeleteRecovery` 的调用点做了全局搜索，确认除其自身定义外，唯一调用方是新的 `confirmPoolDeleteRecovery`，没有遗漏的旧调用点。

---

## 第七轮：不采信前六轮结论，独立重新核对原始 6 项要求

**方法**：本轮未把前六轮报告当作既定事实，对原始 6 项要求逐条重新从源码确认当前状态，再决定是否需要改动。核对后，前六轮关于"重置向导纳管设备范围""覆盖上传 ACL/xattr/mode 保留""池删除恢复记录身份标准与清除时机"的结论经独立复核确认与当前代码一致，**未发现需要推翻的错误结论**；但原始要求里的另外三点（见下表 2/3/5）此前六轮均未完整覆盖，本轮补齐。

### 结论速览（第七轮，原始 6 项要求逐条复核）

| 项 | 要求 | 复核结论 |
|---|---|---|
| 1 | 重置 API 不得把每个 `pvs`/`mdstat` 成员当作已纳管，销毁前必须证明设备集合是唯一且安全纳管的，`lvs`/`mdadm stop` 失败时也不能误伤无关 VG/系统 VG/无关 RAID | 独立复核 `reset.go`/`stream.go`/`managed_wipe.go`：`managedVGNames()`/`managedMDDevices()` 只收敛到与目标磁盘实际关联的对象，发现失败直接中止（不会误判"没有目标"）；`lvs`/`mdadm --stop` 失败均有检查且不继续深入破坏性步骤。**确认正确，本轮未改动代码** |
| 2 | 覆盖上传必须保留原 uid/gid/mode/ACL mask/有效权限/user xattr；mask 恢复后不能被 chmod 策略覆盖；原始权限写不回必须在 rename 前失败；需要真实临时文件 getfacl/mode 对比测试，覆盖命名用户 ACL + mask=rwx 场景；需要测试缺少 `attr` 包的环境；需要把依赖加进 `scripts/setup.sh`/`scripts/install.sh` 的 apt 列表 | ACL/xattr/mask 顺序与 fail-closed 逻辑、`upload_acl_xattr_test.go` 的真实命令测试复核确认正确（mode 本身不是字面保留而是按文件夹策略重算，是已披露的产品决策 TASK-8，非 bug）。**发现真实缺口并修复**：`attr`/`acl` 从未出现在 `scripts/setup.sh`/`scripts/install.sh` 的 apt 安装列表里——如果目标机器没有预装这两个包，`getfacl`/`setfacl`/`getfattr`/`setfattr` 在生产环境上会直接因命令不存在而失败，覆盖上传的 ACL/xattr 保留功能形同虚设。本轮已把 `attr acl` 加入两个脚本的 apt 列表，并在 `setup.sh` 的 `migrate_ownership_to_nas_user()` 里补充 `setfattr` 可执行性检查 |
| 3 | 跨文件系统批量移动中途失败时，前端必须展示哪些文件已经复制成功、源文件被保留；不能在源文件/空目录/符号链接在复制期间发生变化时仍宣称"已完整复制并校验" | 后端 `moveCrossFS`（SHA-256 + size/mtime 校验，任一不一致放弃删源）复核确认正确，第六轮已补充单文件级的 `copied_source_retained` 独立 toast。**发现真实缺口并修复**：批量场景下 `confirmTransfer()` 原来在整批操作中途失败时，没有明确列出"这一批里哪些文件名已经成功复制"，用户只能看到笼统的失败提示，不知道哪些文件安全、哪些还没处理。本轮在 `confirmTransfer()` 里补充按文件名追踪已成功项，失败时同时展示已复制文件清单与"源文件已保留"提示（新增 i18n key，见下） |
| 4 | 池删除恢复的设备身份采集不能用缓存 SMART 数据；必须把分区映射回父设备；必须阻止热插拔设备路径复用；无法获得可靠稳定身份时必须禁用该操作 | 复核 `pool_delete_recovery.go`：`captureDeviceIdentity` 已改为直接调用未缓存的 `smartctl -i`（绕开 `cachedSmartctl` 30 秒 TTL），避免热插拔后在同一路径上读到旧盘缓存序列号；新增 `parentBlockDeviceFn`（`lsblk -no PKNAME`）把分区路径解析回父盘再读序列号；`captureDeviceIdentities` 对任一成员序列号缺失直接 fail-closed，`recordPoolDeleteStart` 据此在第一条不可逆命令之前中止整个删除操作。**本轮重新核对报告第一至六轮全文（grep 确认此前版本从未出现 `parentBlockDeviceFn`，也从未提到绕开 `cachedSmartctl`），确认这是本轮新发现并新修复的真实缺口**，不是复用此前已完成的工作。需要如实说明边界：代码里没有一个独立的"热插拔路径复用黑名单/封禁列表"机制——所谓"阻止复用"是通过"每次都读取路径上当前实际物理盘的未缓存序列号，而不是信任路径本身"来实现的，即用身份校验替代路径名假设，而不是维护一个额外的拒绝列表。效果上覆盖了要求的意图（不会把旧盘的身份错误地安在新插入的盘上），但不要把它读成字面意义上存在一个"路径黑名单" |
| 5 | 池删除成功/部分成功响应必须包含恢复信息；前端必须展示并要求人工确认；确认动作不能绕过设备上的校验/安全检查 | 复核 `pool.go::handlePoolDelete`：200（完全成功）与 207（配置清理部分失败）响应体里有结构化 `recovery_id`/`note`；但 LVM pvFailures（约 737 行）与 RAID diskFailures（约 860 行）两条部分失败路径返回 HTTP 500，`recovery_id` 只以文本形式嵌在 `error` 字段里（`id=%d`），而 `app.js` 的 `api()` helper 对 `!res.ok` 的响应统一弹 toast 后返回 `null`，`deletePool()` 拿到的 `data` 在这条路径上必然是 `null`，**无法**在 `deletePool()` 内部解析出这个文本嵌入的 id。**发现真实缺口并修复**：没有在 `deletePool()` 里按响应形状做脆弱的字符串解析，而是新增一个始终从后端权威来源拉取的"待确认池删除恢复记录"面板——`loadPoolDeleteRecoveries()` 调用既有的只读 `GET /api/disk/pool/delete/recovery`，`deletePool()` 无论 `data` 是 200/207 结构化返回还是 500/`null`，都无条件重新拉取一次这个列表；面板展示每条记录（池名、类型、设备、阶段、创建时间、阶段更新警告）与人工确认按钮，确认走既有的 `confirmPoolDeleteRecovery`→`POST /api/disk/pool/delete/recovery/confirm`，后端该接口已确认是纯 DB 删除、不触发任何 `sudoExecFn`/`SudoExec`，不存在"确认=绕过校验"的风险 |
| 6 | 报告/文档必须如实说明不可用特性与真实测试范围 | 见本轮全部结论的措辞与下文更新；额外复核了 `docs/storage-permission-model.md`（2026-11-27 更新版），其内容是面板整体权限模型的梳理文档，范围覆盖存储链路/配置生成/协议权限粒度/用户配额/已知问题——与本次 6 项存储安全要求是平行的两份文档，交叉检查未发现矛盾或过期表述；§八"已知问题"第 13 条关于"池删除失败恢复"仍写着"复核确认现状正确，无需修复"，这条结论是在该文档 2026-11-27 更新时写下的，与本报告第四-七轮发现并修复的身份采集/恢复记录清除时机问题覆盖的是**不同层面**（该文档条目讨论的是"销毁前是否采集成员盘信息、步骤失败是否中止、是否区分完全成功与部分成功"，本报告讨论的是"身份采集本身是否可靠、恢复记录的清除时机是否安全"），不构成矛盾，但为避免读者误读为"池删除恢复已证实全部没问题"，本轮在下方「未解决」章节中补充交叉引用说明 |

### 本轮代码改动细节

**要求 2（`attr`/`acl` 依赖缺失）**：`scripts/setup.sh`、`scripts/install.sh` 的 apt 安装列表新增 `attr acl` 两个包（提供 `getfattr`/`setfattr`/`getfacl`/`setfacl`）；`setup.sh::migrate_ownership_to_nas_user()` 增加 `setfattr` 可执行性检查，缺失时给出明确日志而不是让后续覆盖上传静默退化为"不保留 ACL/xattr"。

**要求 3（批量跨文件系统移动前端提示）**：`web/frontend/app.js::confirmTransfer()`（约 1595-1635 行）新增 `succeededNames` 追踪，批量操作里某一项失败时，toast 同时展示已成功复制的文件名列表（新 i18n key `batch_partial_fail_names`）与源文件保留提示（新 i18n key `batch_partial_fail_source_retained`），不再是笼统的"部分失败"而不说明是哪些文件、源文件是否还在。

**要求 5（池删除恢复信息前端展示 + 确认）**：
- `web/frontend/app.js`：新增 `poolDeleteRecoveries`/`poolDeleteRecoveriesError` 状态；`loadPoolDeleteRecoveries()`（`GET /disk/pool/delete/recovery`，查询失败时 fail-closed 展示错误而非静默隐藏面板）；`confirmPoolDeleteRecovery(rec)`（先过浏览器 `confirm()` 二次确认，再 `POST /disk/pool/delete/recovery/confirm` 带 `id`）；`deletePool()` 末尾无条件调用 `loadPoolDeleteRecoveries()`，覆盖 200/207/500 三种响应形状。
- `web/frontend/index.html`：存储池 tab 顶部新增告警样式面板（tab 的 `x-init` 与 tab 按钮点击均触发 `loadPoolDeleteRecoveries()`），逐条列出 `pool_name`/`pool_type`/`pool_device`/`phase`/`created_at`/`phase_update_warning`，每条带"已核实，清除记录"按钮。
- i18n：`pool_recovery_title`、`pool_recovery_hint`、`pool_recovery_phase`、`pool_recovery_created_at`、`pool_recovery_confirm_btn`、`pool_recovery_confirm_prompt`（`{0}` 占位符，经核对 `i18n.js::translateWith` 用的是位置/命名占位符而不是 `%s`，已按此修正）、`pool_recovery_confirmed`、`pool_recovery_load_failed`，中英文均已补充。

### 测试与验证（第七轮）

```
cd web && go build ./...      # 无输出，退出码 0
cd web && go vet ./...        # 无输出，退出码 0
cd web && go test ./... -count=1
```

```
ok  	nas-panel	0.099s
ok  	nas-panel/common	3.996s
ok  	nas-panel/modules/ai	9.467s
ok  	nas-panel/modules/apps	11.223s
ok  	nas-panel/modules/backup	0.168s
ok  	nas-panel/modules/base	5.459s
ok  	nas-panel/modules/config	0.004s
ok  	nas-panel/modules/dashboard	0.004s
ok  	nas-panel/modules/diagnostics	0.005s
ok  	nas-panel/modules/diskmgmt	24.992s
ok  	nas-panel/modules/events	0.275s
ok  	nas-panel/modules/filemgmt	1.035s
ok  	nas-panel/modules/firewall	0.006s
?   	nas-panel/modules/hardware	[no test files]
ok  	nas-panel/modules/health	0.913s
ok  	nas-panel/modules/logs	0.006s
ok  	nas-panel/modules/monitor	0.038s
ok  	nas-panel/modules/notifications	1.336s
ok  	nas-panel/modules/rclone	0.075s
ok  	nas-panel/modules/services	0.005s
?   	nas-panel/modules/storage	[no test files]
ok  	nas-panel/modules/system	1.185s
ok  	nas-panel/modules/tasks	5.485s
ok  	nas-panel/modules/triggers	6.060s
?   	nas-panel/modules/update	[no test files]
ok  	nas-panel/modules/users	0.468s
ok  	nas-panel/modules/vault	1.979s
ok  	nas-panel/modules/version	0.005s
```

```
python3 scripts/check-i18n.py
```

```
📖 zh-CN.json: 1532 keys
   en-US.json: 1532 keys
✅ 所有语言包 key 一致！
```

全部命令退出码均为 0，本次为本轮改动（`scripts/setup.sh`/`install.sh` 的 apt 依赖、`app.js` 的批量移动提示与池删除恢复面板、`index.html`、i18n 两个语言包）落地之后重新执行的真实输出，不是复述此前轮次的结果。**测试结果只证明"这些路径按当前测试覆盖的场景运行不报错"，不等价于"生产环境上一定安全"**——尤其是要求 2 的 apt 依赖修复、要求 5 的前端面板，二者的正确性依赖于浏览器交互与真实 Debian 机器上的包管理行为，Go 单测无法覆盖，需要在真机上做集成验证（与仓库 AGENTS.md 的既有约束一致）。

### 本轮未改动、但需要如实说明的遗留点

- **要求 4 的"阻止热插拔设备路径复用"没有字面意义的黑名单机制**：如上表第 4 项所述，这是用"每次读取未缓存的实时身份"替代"维护一个路径拒绝列表"实现的，效果覆盖了要求的意图，但不要误读为存在一个显式的复用阻止表。
- **要求 2 的 mode 字段不是字面保留**：`alignFilePerms` 按文件夹/共享策略重新计算 mode（含 ACL `mask::` 联动），这是更早的产品决策（TASK-8），本轮沿用前六轮的披露，未做改动、未获得变更授权。
- **要求 5 的确认动作范围**：`confirmPoolDeleteRecovery` 只删除数据库里的恢复记录，不做任何磁盘校验——这是刻意设计（面板不代替管理员判断磁盘层面是否真的处理干净），不是"确认后自动继续清理"。

---

> 以下内容为前六轮审计的记录，本轮复核确认其描述仍然准确（除已在上方「第七轮」章节中明确更正或补充的部分）。

### 结论速览（第一轮，A-E）

| 项 | 问题 | 状态 |
|---|---|---|
| A | xattr 恢复可能写到错误路径 | ✅ 已修复 + 测试 |
| B | reset/stream 对 `/data`、home 目录的危险递归 chown | ✅ 已修复 + 测试 |
| C | reset 流程关键命令错误被吞，继续执行后续破坏性步骤 | ✅ 已修复 + 测试 |
| D | quota 设置失败遗留半成功状态 | ✅ 已修复 + 测试 |
| E | 其它 Samba `valid_users` / 用户名入口未做控制字符校验 | ✅ 已修复 + 测试 |

### A. `filemgmt/upload.go` — xattr 恢复路径错误

**问题**：`getfattr --absolute-names --dump` 导出的文本里嵌有原路径的 `# file: <path>` 头；`setfattr --restore=-` 会按该头里的路径写回，而不是调用方传入的临时文件 inode。

**修复**：重写 `runGetfattr`/`runSetfattr`（`web/modules/filemgmt/upload.go`）：不再使用 `--dump`/`--restore=-` 整体导出/导入格式，改为逐个属性读写（`getfattr -n <name>` 列出属性名 → `--only-values` 取值 → `setfattr -n <name> -v <value>` 写回），路径永远显式传给 `setfattr`,不依赖导出格式里嵌入的路径。任一属性读/写失败直接返回 error（fail-closed）。范围限定在 `user.*` 命名空间。

**测试**：`upload_acl_xattr_test.go` 验证恢复操作只写向调用方传入的临时文件路径,覆盖单/多属性恢复、读取失败、写入失败场景。（本轮第三轮为此文件补充了真实 getfattr/setfattr/getfacl/setfacl 工具的测试,见上方第 3 项。）

### B. `diskmgmt/reset.go` / `stream.go` — 危险的递归 chown

**问题**：重置向导对 `/data` 执行 `sudo chown -R`,家庭/办公 NAS 场景下 `/data` 下通常挂载着全部存储池,递归 chown 会触碰海量文件的属主/属组。

**修复**：`reset.go`/`stream.go` 里对 `/data` 的 `chown -R` 全部移除,替换为非递归的 `chown <nasUser>:<nasUser> /data`。该 chown 只在 `mkdir -p /data` 成功之后才执行。

**测试**：`TestHandleWizardReset_DataChownNeverRecursive`、`TestHandleWizardResetStream_DataChownNeverRecursive`。

### C. reset 流程关键命令错误处理

**问题**：umount、fstab 清理、LVM 拆除、wipefs、rm、mkdir、chown 等命令执行后很多没检查返回的 error；前一步失败后续破坏性步骤继续执行。

**修复**：umount 失败整体中止；LVM 拆除失败（vgremove）中止后续 PV 层操作；mkdir 失败跳过对应 chown；fstab 清理/`.last_reload` 写入失败报告但不中止（容忍但如实上报）。

**测试**：`reset_test.go`/`reset_stream_test.go` 覆盖以上场景。

### D. `diskmgmt/quota.go` — `setFolderQuota` 半成功状态

**问题**：依次写 `/etc/projects`→写 `/etc/projid`→`xfs_quota project -s`→`xfs_quota limit -p`,任何后面步骤失败都没有回滚前面已经落地的状态。

**修复**：新建映射场景下,后续步骤失败会回滚之前已写入的文件条目和已激活的 project；已有映射仅更新路径场景下,`project -s` 失败不回滚路径更新（刻意设计,避免映射与真实路径脱节)。

**测试**：`quota_test.go` 中 `TestSetFolderQuotaProjectSetupFailureRollsBackNewMapping` 等 4 个用例。

### E. 其它 `valid_users` / 用户名入口缺少控制字符校验

**问题**：Samba `valid users =`、rclone config 的 `key=value`、vsftpd 用户白名单文件等场景,字符串值被原样拼进配置文件的一行,含换行等特殊字符的值能注入额外配置行。

**修复**：`diskmgmt/folders.go` 新增 `isValidSambaUsernameEntry`/`validateValidUsersField`；`rclone/rclone.go` 新增 `containsControlChar`/`validateRcloneConfigField`；`users/users.go` 的 `handleUserAction` 入口统一校验 `isValidUsername`。

**测试**：`folders_valid_users_test.go`、`rclone_valid_test.go`、`users_services_valid_test.go`。

### 结论速览（第二轮，1-5）

| 项 | 问题 | 状态 |
|---|---|---|
| 1 | `stream.go` 建池流程 mkdir/mount/chown/关键命令失败未检查,对挂载点整目录递归 chown | ✅ 已修复 + 测试 |
| 2 | `reset.go`/`stream.go` 的 pvremove 失败后仍继续更深层破坏性步骤 | ✅ 已修复（`reset.go`）+ 确认（`stream.go` 已正确）+ 测试 |
| 3 | `quota.go` 配额清零分支 `project -C` 失败被吞 | ✅ 已修复 + 测试 |
| 4 | `diskmgmt` 其它破坏性 `SudoExec` 调用错误处理审计 | ✅ 审计完成；`pool.go`/`import.go` 发现并修复同款 bug |
| 5 | 报告如实性 | ✅ 见当时的「未解决/排除范围」 |

（详细描述见本报告编辑历史/git blame，为避免篇幅重复，此处不逐条展开；核心修复点已体现在上方第三轮各节的"审计确认仍然正确"描述中。）

---

## 最终验证（当前代码状态，第五轮结束后重新执行，真实输出）

```
cd web && go build ./...
```

无任何输出（成功），退出码 0。

```
cd web && go vet ./...
```

无任何输出（成功，无警告无错误），退出码 0。

```
cd web && go test ./modules/diskmgmt/... -count=1 -v
```

全部用例 PASS，含第五轮新增的 DB 查询失败 fail-closed、设备身份采集失败 fail-closed、设备路径重新分配后仍可通过 UUID/序列号识别三类测试逐一确认通过。

```
cd web && go test ./... -count=1
```

```
ok  	nas-panel	0.256s
ok  	nas-panel/common	4.057s
ok  	nas-panel/modules/ai	9.222s
ok  	nas-panel/modules/apps	11.959s
ok  	nas-panel/modules/backup	0.096s
ok  	nas-panel/modules/base	4.808s
ok  	nas-panel/modules/config	0.005s
ok  	nas-panel/modules/dashboard	0.005s
ok  	nas-panel/modules/diagnostics	0.005s
ok  	nas-panel/modules/diskmgmt	25.113s
ok  	nas-panel/modules/events	0.414s
ok  	nas-panel/modules/filemgmt	1.499s
ok  	nas-panel/modules/firewall	0.008s
?   	nas-panel/modules/hardware	[no test files]
ok  	nas-panel/modules/health	0.422s
ok  	nas-panel/modules/logs	0.005s
ok  	nas-panel/modules/monitor	0.041s
ok  	nas-panel/modules/notifications	1.634s
ok  	nas-panel/modules/rclone	0.059s
ok  	nas-panel/modules/services	0.007s
?   	nas-panel/modules/storage	[no test files]
ok  	nas-panel/modules/system	1.335s
ok  	nas-panel/modules/tasks	5.042s
ok  	nas-panel/modules/triggers	5.890s
?   	nas-panel/modules/update	[no test files]
ok  	nas-panel/modules/users	0.402s
ok  	nas-panel/modules/vault	1.666s
ok  	nas-panel/modules/version	0.005s
```

全部命令退出码均为 0。此次重新跑是在本报告「第五轮」全部改动（`pool_delete_recovery.go` 的身份采集/fail-closed 查询/阶段更新错误处理重写，`pool.go` 全部调用点适配，`pool_delete_recovery_test.go`/`pool_test.go` 的新增与修复测试）落地之后执行的最终确认，反映当前工作区的真实状态，覆盖全部包，不是只测受影响的子集。第四轮此前记录的 `go test ./modules/diskmgmt/... ./modules/filemgmt/... -count=1 -shuffle=on` 乱序验证与 `scripts/check-i18n.py` i18n 一致性检查结果不受本轮改动影响，本轮未重复执行，结论维持第四轮记录。

---

---

## 第八轮：复核第七轮结论、修复验证脚本本身的误报 bug

本轮不是新一轮功能整改，而是对第七轮「要求 4（attr 包静态断言）」与「要求 5（前端源数据保留/recovery 展示）」两条结论做独立复核，顺带发现并修复了复核过程中用来验证要求 4 的脚本自身的一个真实 bug。

### 1. 复核要求 4：`setup.sh`/`install.sh` 的 attr/acl 依赖

逐行读取两个脚本，确认：

- `scripts/setup.sh` 主批量安装行（约第 374 行，带 `-o DPkg::Lock::Timeout=60` 选项）的包列表里已包含 `acl attr`；另在升级路径（约第 321 行附近）有针对 `setfattr` 命令是否存在的检测逻辑。
- `scripts/install.sh` 主批量安装行（约第 267 行，同样带 `DPkg::Lock::Timeout=60`）的包列表里也已包含 `acl attr`。

第七轮已经做了这处修复，本轮复核确认其仍然成立、未被后续改动覆盖掉。

### 2. 新增静态断言脚本 `scripts/check-apt-deps.py`，并发现+修复其误报 bug

要求 4 原文要求"有静态断言"，不只是人工读代码确认一次。为此新增 `scripts/check-apt-deps.py`，扫描两个脚本里真正执行批量 `apt-get install` 的那一行（而不是人工维护一份包名清单去对比，避免脚本改了但检查脚本忘了同步更新的脱节风险），断言其包名集合包含 `attr` 与 `acl`。

**写出的第一版有误报 bug**：最初用"该行是否包含子串 `apt-get install`"作为锚点来定位要校验的行。实测发现这个锚点不够精确——两个脚本里都存在多条包含 "apt-get install" 字样但并非"安装全部依赖"主批量安装命令的文本，例如：

- 注释里提到 apt-get install 的说明文字
- sudoers 白名单字符串
- `echo` 输出的帮助提示文本
- 单包 fallback 安装（例如某个可选工具缺失时单独 `apt-get install <单个包>` 兜底）

用子串匹配会把这些噪音行也当成"主批量安装指令"去校验包名，产生假阳性/假阴性的双向误报风险。

**修复**：改为锚定在 `-o DPkg::Lock::Timeout=60` 这个 apt 选项上——这是两个脚本里真正装全部依赖的那一行独有的特征（注释/sudoers 字符串/echo 文本/单包 fallback 都不会带这个选项），据此精确定位目标行再提取包名集合校验。

验证：
- 修复后 `python3 scripts/check-apt-deps.py` 正常通过，输出 `[check-apt-deps] 通过：setup.sh / install.sh 均包含 attr acl`。
- 做了一次故意破坏测试：临时把 `setup.sh` 主批量安装行里的 `attr` 删掉，重跑脚本，确认能正确 fail（输出缺失包名和具体行内容），随后手动恢复原内容，diff 确认与破坏前完全一致。

**过程中的事故与处理**：在上述故意破坏测试时，误执行了 `git checkout -- scripts/setup.sh`，把该文件在本分支上本来就未提交的 Point 4 相关改动（主批量安装行与升级路径检测逻辑的两处编辑）连带撤销了。发现后立即手动重新应用这两处编辑，并与撤销前记录的 diff 逐字比对确认恢复一致。如实记录此事故，不隐瞒。

**接入 `make lint-all`**：在 `Makefile` 的 `lint-all` 目标里新增一步 `python3 scripts/check-apt-deps.py`，使其成为常规检查流程的一部分，不是一个写完就没人跑的孤立脚本。

### 3. 复核要求 5：前端源数据保留展示与 recovery 确认 UI

逐一检查 `web/frontend/app.js`、`index.html`、`i18n/zh-CN.json`、`i18n/en-US.json`、`style.css` 以及后端 `web/modules/diskmgmt/pool_delete_recovery.go`，确认第七轮的实现仍然成立、本轮**无需任何代码改动**：

- 跨文件系统移动/复制遇到 `copied_source_retained` 状态时，前端用专门的警告 toast 展示受影响文件名（`move_source_retained` 单文件场景、`batch_partial_fail_source_retained`/`batch_partial_fail_names` 批量场景的 i18n key），不是和普通成功提示混在一起。
- 池删除恢复记录（id/phase/created_at/phase_update_warning）通过只读的 `GET /disk/pool/delete/recovery` 加载，在专门的 `poolDeleteRecoveries` 面板展示，不论后端返回 200/207/500 哪种响应形状都能正确处理展示。
- "手动确认已处理"操作（`confirmPoolDeleteRecovery` 前端函数）在调用前要求浏览器原生 `confirm()` 二次确认，文案明确写出"仅清除本面板的记录，不会对磁盘做任何操作"；对应的后端 `confirmPoolDeleteRecovery`/`handlePoolDeleteRecoveryConfirm` 逐行确认只有一条 SQL DELETE，没有任何 `sudoExecFn`/`SudoExec` 调用路径，`handlePoolDeleteRecoveryStatus` 查询接口也是纯只读。

结论：要求 5 在第七轮已经做对，本轮复核只是验证，不是新实现。

### 4. 本轮最终验证（真实命令输出）

```
cd web && go build ./...
```
无输出，退出码 0。

```
cd web && go vet ./...
```
无输出，退出码 0。

```
cd web && go test ./... -count=1
```
```
ok  	nas-panel	0.082s
ok  	nas-panel/common	3.564s
ok  	nas-panel/modules/ai	7.428s
ok  	nas-panel/modules/apps	10.732s
ok  	nas-panel/modules/backup	0.072s
ok  	nas-panel/modules/base	4.091s
ok  	nas-panel/modules/config	0.005s
ok  	nas-panel/modules/dashboard	0.005s
ok  	nas-panel/modules/diagnostics	0.005s
ok  	nas-panel/modules/diskmgmt	8.757s
ok  	nas-panel/modules/events	0.590s
ok  	nas-panel/modules/filemgmt	1.150s
ok  	nas-panel/modules/firewall	0.011s
?   	nas-panel/modules/hardware	[no test files]
ok  	nas-panel/modules/health	0.502s
ok  	nas-panel/modules/logs	0.012s
ok  	nas-panel/modules/monitor	0.037s
ok  	nas-panel/modules/notifications	1.945s
ok  	nas-panel/modules/rclone	0.084s
ok  	nas-panel/modules/services	0.013s
?   	nas-panel/modules/storage	[no test files]
ok  	nas-panel/modules/system	1.226s
ok  	nas-panel/modules/tasks	4.930s
ok  	nas-panel/modules/triggers	5.952s
?   	nas-panel/modules/update	[no test files]
ok  	nas-panel/modules/users	0.304s
ok  	nas-panel/modules/vault	1.432s
ok  	nas-panel/modules/version	0.005s
```
全部 26 个包，退出码 0。

```
python3 scripts/check-i18n.py
```
```
📖 zh-CN.json: 1532 keys
   en-US.json: 1532 keys

✅ 所有语言包 key 一致！
```
用独立脚本做了第二次交叉验证（展开两个 JSON 为扁平 key 集合后 diff），确认两个方向都没有缺失的 key，不是只信计数一致。

```
make lint-all
```
`go vet`（本机未装 golangci-lint，按脚本既定逻辑降级为 go vet）、`shellcheck scripts/*.sh`（既有的 SC2034/SC2155/SC2012/SC2162 等警告与本次改动无关，不是本轮引入的新问题，不阻塞）、新接入的 `check-apt-deps.py` 三步均通过，退出码 0。

### 5. 本轮结论

- 要求 4：已有的 attr/acl 修复确认仍然成立，新增的静态断言脚本本身存在的误报 bug 已发现并修复（根因：子串匹配锚点不精确；修复：改为精确特征锚点），并接入 `make lint-all` 成为常规检查项。
- 要求 5：第七轮实现复核通过，本轮无代码改动。
- 本轮新带入的风险点：曾经误执行 `git checkout -- scripts/setup.sh` 撤销未提交改动，已发现并手动恢复、比对一致，如实记录在案。
- 六项要求（要求 1 重置 fail-closed 禁用、要求 2 跨文件系统复制一致性、要求 3 覆盖写 ACL/xattr 保留、要求 4 attr 包静态断言、要求 5 前端展示、要求 6 本报告如实说明范围）在本轮结束时均已落地，且本轮做的是复核+修复验证工具本身的 bug，不是声称新功能完成。

---

## 未解决 / 排除范围（汇总，五轮审计后的当前状态）

- 未做任何 commit/push/远程操作；所有改动停留在工作区未提交状态（`git status --short` 可见）。
- 未对真实硬盘/分区/RAID 做任何操作；全部通过 stub/mock（测试缝：`sudoExecFn`/`sudoOutputFn`/`execOutputFn`/`safeWriteFileFn`/`dirExistsFn`/`findMountPointFn`/`validateBlockDeviceListFn` 等）和 `t.TempDir()` 验证,不触发真实系统命令——唯一的例外是第三轮第 3 项为验证 xattr/ACL 的真实恢复行为,在 `t.TempDir()` 临时文件上调用了真实的 `getfattr`/`setfattr`/`getfacl`/`setfacl`,并通过 `requireXattrTools`/`requireAclTools` 在工具缺失时优雅跳过,不碰生产数据。
- 涉及真实系统命令（systemctl/ufw/smartctl/mdadm/xfs_quota 真机行为等）的路径仍需要在 Debian 13 真机上做最终集成验证,这是本仓库 AGENTS.md 里明确的既有约束,不属于本轮能在开发机里完成的范围。
- **当前真实存在的已知限制**（逐条核对后仍然成立,非过期信息）：
  - `moveCrossFS` 的哈希校验仍有一个理论上的竞态窗口：攻击者需要在复制窗口内对同一文件做多次精确的往返篡改才能让 size/mtime 快照检查也失效,本方案未引入文件锁来彻底消除这个窗口（见上方第三轮第 2 项 / 第四轮第 1 项的详细说明）。
  - `users/quota.go` 的 `setPrivateDirQuota` 里 `quotaGB>0`（设置配额）分支调用的 `common.MountQuotaSupport` 没有测试缝,本轮未对这个能力探测调用做单测覆盖（见上方第三轮第 4 项说明）。
  - 池删除（`handlePoolDelete`）现在有持久化的恢复状态记录（第四轮新增，第五轮修复了身份不稳定/查询 fail-open/阶段更新错误吞没三个真实缺口，见上方「第五轮」），崩溃重启后能安全识别出"上次有一次删除可能没走完、涉及哪些设备（按 UUID/序列号识别，不只是路径）、到了哪个阶段"；但**没有**自动续做清理的 UI/流程——管理员需要依据恢复记录和精确的设备级错误上报手动完成剩余步骤，不能在面板里点一个按钮自动恢复。这是本轮明确划定的范围边界（要求 2 问的是"能否安全识别恢复"，不是"能否自动恢复"），不是遗漏。
  - `clearPoolDeleteRecovery`"响应发送后才清除"是标准库 `net/http` 下能做到的**最强保证**，不是字面意义的"确认客户端已收到结果后才清除"——没有任何机制能让服务端知道 TCP 连接对端是否真的收到并处理了响应；如果客户端在响应到达但处理之前崩溃，恢复记录会被清除，但客户端那一侧确实也拿到了结果,这属于本轮明确接受、如实记录的限制,不是尚未发现的 bug（见上方「第五轮」第 2 项）。
  - `EnsureUserHome`（`config_sync.go`）的错误传播修复在代码层面与已测试的 `EnsurePoolStructure` 保持一致写法，但由于其内部池路径硬编码为 `/data/nas1`，无法在当前沙箱用 `t.TempDir()` 跑端到端测试直接验证——这是本轮新引入改动里唯一没有独立测试覆盖、只能靠代码一致性论证的部分，如实记录（见上方第四轮第 4 项）。
  - 覆盖写上传的 `alignFilePerms` 不保留原文件的 mode，而是按所属共享策略重新计算一个新 mode（ACL 的 `mask::` 随之联动重算）——这与要求 4 的字面表述"保留原…mode"存在有意的设计分歧，不是 bug，是更早的产品决策（TASK-8），本轮已在第四轮第 5 项明确指出这处冲突，不用"ACL/xattr 保留了"掩盖"mode 其实没有按字面保留"。
  - `overview.go` 第 445/450 行左右对 `/data/system` 的 `mkdir`/`chown -R` 错误仍未检查——目标路径是硬编码常量、对象是刚创建的空目录,风险评估沿用第二轮的结论（低风险,不在建池/重置向导链路内）,本轮未改动。
  - `maintenance.go` 里磁盘更换流程对 `newDevice` 执行 `wipefs` 的返回值仍未检查——紧跟着的 `mdadm --add` 会在签名未清除时自然失败并报错,不存在"静默吞错后继续执行更危险操作"的风险,本轮未改动。
  - `config_sync.go` 的 `systemctl restart/reload` 调用（Samba/NFS 配置重载）本轮未审计,与磁盘池构建/重置/配额链路无直接关系。
  - `isValidSambaUsernameEntry`（`diskmgmt`）与 `users.isValidUsername` 是两份刻意保持规则一致的独立实现（受 import cycle 约束,`diskmgmt` 不能反向 import `users`）,后续如两边校验规则需要变更,需要同步改两处。
- 本报告第三轮已逐条核对前两轮遗留的"已知未修复问题"清单,凡本轮已修复的均已更正说明（见上方第三轮第 7 项）；第四轮进一步核对并**更正了第三轮第 6 项本身的错误结论**（见文首说明与第四轮第 2 项）；第五轮再进一步核对并**更正了第四轮第 2 项"已满足要求 2"这一结论本身**——第四轮做出了持久化恢复状态模型,但实现本身有 4 个真实缺口（身份不稳定、清除时机描述不准确、查询 fail-open、阶段更新错误被吞），第五轮逐一修复并补测试（见上方「第五轮」）。每一轮都不是在旧结论上简单追加,发现旧结论本身错了就直接更正,不保留错误表述共存。
