# ADR-0001：把 NAS 项目当作复杂工程治理

> 状态：已采纳（2026-11-30）。
> 日期：2026-12-01
> 第一期（P0）治理文档，本轮新增。

## 背景

NAS 面板已经从单一 Go 二进制演进为一个涉及存储池/RAID、用户与协议（SMB/NFS/FTP/WebDAV/S3）、系统配置（SSH/防火墙/证书）、应用平台（签名验证、市场、基座服务）、备份与更新（含 OTA）、AI 助手与任务引擎等 28 个业务模块的系统，直接操作生产物理机的磁盘、服务和网络。现状：

- 治理相关的规则分散在 `AGENTS.md`、`docs/COLLAB.md`、`DEVELOPMENT.md`、`RELEASE.md`、`docs/release-system.md`、`docs/APP-SPEC.md` 等多份文档中，之间没有统一的索引或优先级说明。
- `docs/test-execution-and-feedback.md` §5 已经列出了一批"源码审查发现、待复现"的专项风险点（OTA 签名、2FA 状态文件、服务状态误报等），但没有一个统一的登记册跟踪这些风险的现状和处置进展。
- 架构边界已经有机器强制（`web/arch_boundary_test.go`），但没有文档把这个强制机制和它背后的设计意图系统性地讲清楚。
- 多个 git worktree（`nas`、`nas-engineering-governance`、`nas-module-sdk`、`nas-storage-safety`）可能并行开展工作，缺少一份面向"变更分级/审批/质量门禁"的统一参照，容易出现有的变更该走真机验证却被当成普通 PR 合并。

## 考虑过的选项

### 选项 A：维持现状，不新增治理文档

- 优点：零成本，不增加文档维护负担。
- 缺点：规则持续分散，新贡献者（人类或 AI agent）难以在不读完全部现有文档的情况下判断一个变更该走多重的审批/测试；已发现的风险点没有统一跟踪，容易被遗忘或重复讨论。

### 选项 B：把所有规则合并进单一超长文档

- 优点：单一入口。
- 缺点：职责不清晰（治理原则、风险登记、测试门禁、ADR 记录混在一起），后续更新困难，违背"模块化"的项目一贯风格。

### 选项 C（采纳）：新增 `docs/engineering/` 治理文档集，职责分离

- `ENGINEERING-GOVERNANCE.md`：原则与流程总纲，引用而非重复已有文档。
- `SUBSYSTEM-MATRIX.md`：子系统依赖与风险矩阵，以 `web/arch_boundary_test.go` 的机器强制内容为事实来源。
- `RISK-REGISTER.md`：风险登记册，持续跟踪已知高风险点的现状。
- `TEST-GATES.md`：变更类型到测试门禁的映射，引用 `docs/test-execution-and-feedback.md` 的测试 ID。
- `KB-SYNC.md`：文档/知识库同步规则。
- `IMPLEMENTATION-PLAN.md`：分阶段落地计划。
- 优点：职责单一，各文档可独立演进；不重复已有文档内容，只做编排和登记；符合项目现有的"模块化"风格。
- 缺点：文档数量增加，需要有人维护交叉引用的一致性。

**决定：采纳选项 C。**

## 权衡

- 治理文档本身不改变任何代码行为（M0 级别，见 `ENGINEERING-GOVERNANCE.md` §6），落地成本低，但依赖后续 P1~P3 阶段（见 `IMPLEMENTATION-PLAN.md`）把风险登记册中的条目逐步转化为真实修复和专项测试，否则会退化为"写了但没人跟踪"的文档。
- 选择不把治理文档强制要求所有历史 PR 回溯遵循，只对本 ADR 采纳之后的新变更生效，避免引入对历史工作的追溯式指责。

## 后果

- 新增 `docs/engineering/` 目录及其 7 份文档（本 ADR 为其中之一）。
- 后续涉及 M2/M3 级别变更的 PR，预期在描述中引用 `ENGINEERING-GOVERNANCE.md` 的变更分级与 `TEST-GATES.md` 的门禁要求。
- `RISK-REGISTER.md` 中的条目需要有人定期（建议每次相关子系统发生变更时）复核状态，否则会过期失真。
- 本决定不影响任何现有代码、配置或已发布版本。

## 复审触发条件

以下情况任一发生时，必须重新评审本 ADR 及其衍生文档集：

1. `web/arch_boundary_test.go` 的白名单结构发生重大重构（如引入新的依赖方向规则类型）。
2. `RISK-REGISTER.md` 中 Critical 级别条目被确认为已在生产环境被利用。
3. Module SDK（`common.LifecycleModule`/`common.Registry`/`common.ServiceRegistry`）进入 Phase 2（现有模块迁移），需要同步更新 `SUBSYSTEM-MATRIX.md` 的模块托管边界描述。
4. 项目治理结构发生变化（如引入新的审批角色、新的发布渠道）。
5. 治理文档集本身被发现与实际流程脱节超过一个发布周期。
