# NAS 复杂工程治理纲要

> 状态：第一期（P0）治理文档，草案待评审。
> 适用范围：`web/`（Go 面板）、`scripts/`（部署运维）、`configs/`（systemd 模板）、`third_party/`、`docs/`。
> 本文档不改变任何代码/配置行为，只把已经散落在 `AGENTS.md`、`docs/COLLAB.md`、`DEVELOPMENT.md`、`RELEASE.md`、`docs/release-system.md`、`docs/APP-SPEC.md`、`docs/MODULE-SDK.md`、`docs/SERVICE-HOSTING.md`、`docs/test-execution-and-feedback.md` 中的规则，收口成一份可执行的治理总纲，并标注哪些是本轮新引入的治理层文档。
> 与现有文档冲突时：`docs/COLLAB.md` 的红线优先于本文档；本文档优先于零散口头约定。

## 0. 本轮新增 vs 已有事实

本文档本身、以及 `docs/engineering/` 目录下的其余 6 份文档（`SUBSYSTEM-MATRIX.md`、`ADR-0001-complex-engineering.md`、`RISK-REGISTER.md`、`TEST-GATES.md`、`KB-SYNC.md`、`IMPLEMENTATION-PLAN.md`）都是**本轮新增**，此前仓库没有统一的治理层文档。

本文档引用并整理的**已有事实**（未改动，只是集中引用）：

- 项目结构、模块模式、sudo 规则：`AGENTS.md`。
- 协作流程、issue/PR/红线：`docs/COLLAB.md`。
- 分支命名、版本号、提交规范、模块依赖规则：`DEVELOPMENT.md`。
- 发布流程、sudoers 收口标准、安全红线：`RELEASE.md`、`docs/release-system.md`。
- 数据目录不变式、签名信任锚、应用平台规范：`docs/APP-SPEC.md`。
- 模块生命周期 SDK、服务托管抽象：`docs/MODULE-SDK.md`、`docs/SERVICE-HOSTING.md`。
- 功能测试任务书、测试 ID 体系、§5 专项风险复核清单：`docs/test-execution-and-feedback.md`。
- 架构边界的机器强制：`web/arch_boundary_test.go`（`TestArchBoundaries`，已存在，非本轮新增）。

本文档**新增**的是：把以上事实组织成一套跨阶段（需求→规范→计划→实现→测试→发布→知识库）的治理顺序，并显式定义变更分级、ADR 流程、分层质量门禁的编排方式、人类/AI agent 反馈契约、完成的定义（DoD）与禁止动作清单。这些编排和清单本身在此之前没有单独的文档承载。

## 1. 治理原则（优先级从高到低）

1. **安全优先**：任何改动不得扩大 root/特权面、不得弱化签名验证、不得让破坏性操作在无授权情况下可达。对应 `docs/COLLAB.md` 红线、`docs/release-system.md` 的 root-equivalence 审查标准。
2. **正确性优先于速度**：没有真实证据的"看起来对"不算完成（见 §8 完成的定义）。对应 `docs/test-execution-and-feedback.md` §1 "PASS 必须有实际执行证据"。
3. **可回滚优先于激进**：任何会触达生产数据目录、磁盘、防火墙、服务状态的变更，必须先确认回滚路径，再执行。对应 `AGENTS.md` 生产环境警示、`docs/release-system.md` 的回滚机制。
4. **一致性优先于局部最优**：遵循现有模式（模块目录结构、`common/sudo.go`、i18n、Conventional Commits）胜过引入新风格。对应 `AGENTS.md` 硬性约定。

当以上原则互相冲突时，按此顺序取舍，并在 ADR 或 PR 描述中写明取舍理由，不允许默认"效率优先"。

## 2. 系统分层与子系统边界

NAS 项目由以下几层构成（详细子系统职责见 `SUBSYSTEM-MATRIX.md`）：

```
scripts/ (部署运维)          ← 操作 systemd/磁盘/网络的唯一受信入口之一
   │
web/main.go (接线层)         ← 注册 Module/LifecycleModule 到 http.ServeMux
   │
web/common/ (横切能力)       ← auth/sudo/logger/eventbus/registry/service/totp/validate ...
   │
web/modules/<name>/ (业务域) ← storage/diskmgmt/users/firewall/backup/apps/base/ai/tasks/... (28 个目录)
   │
系统资源                     ← 磁盘、systemd 服务、防火墙规则、文件系统
```

分层约束的**机器强制**来源是 `web/arch_boundary_test.go` 的 `TestArchBoundaries`，不是人工记忆：

- **规则 1**：`modules/<X>` 非测试文件 import `modules/<Y>` 必须在 `allowedModuleDeps[X]` 白名单内；新增跨模块依赖 = 必须改白名单 = 必须过 review。
- **规则 2**：`tasks` 不得 import `ai`（任何文件，含测试文件）——任务引擎必须可独立于模型测试。
- **规则 3**：`coreModules`（`diskmgmt/users/firewall/monitor/diagnostics/logs/system/filemgmt/vault/rclone/events/hardware/update/storage/version/dashboard`）不得反向依赖 `ai/tasks/triggers`。
- **规则 4**：`restrictedConsumers` 约束叶子模块（如 `notifications`）只能被白名单内的模块 import。

验证命令：

```bash
cd web && go test . -run TestArchBoundaries -v -count=1
```

**模块/服务托管边界**（详见 `docs/MODULE-SDK.md`、`docs/SERVICE-HOSTING.md`）：

- 现存 23+ 个业务模块以裸函数 `RegisterRoutes(mux)` 形态存在，满足旧 `common.Module` 接口（仅一个方法，`web/common/module.go`，字节不变）。
- 新引入的 `common.LifecycleModule` 接口（`Name/Init/Routes/Migrations/Health/Capabilities`）与旧接口并列，不强制迁移现有模块；`common.WrapLegacy` 把裸函数包装成 `LifecycleModule`。
- `common.Registry`（模块生命周期编排，`web/common/registry.go`）与 `common.ServiceRegistry`（后台服务托管，`web/common/service.go`）是两个独立概念，多对多关系，不合并。
- `web/modules/examplemodule/` 是**非生产示例**：其 `ServiceExecutor` 全程 fake，`serviceUnitName = "nas-examplemodule-demo"` 是测试用编译期常量，不对应真实存在或将被要求存在的 systemd 服务。任何人不得把"接口存在"当成"真实服务已托管"的证据（对应测试 ID `APP-06` 的核验要求）。
- `base` 模块（PG/Valkey/Mosquitto）通过 `Executor` 接口 + `web/modules/base/scripts/nas-base-ops.sh` 托管真实服务，是当前唯一的生产态服务托管实现；Module SDK Phase 1 明确不改动 `base`/`apps` 任何代码。

## 3. 数据目录不变式

依据 `docs/APP-SPEC.md` §0（2026-11-24 决策），系统数据与用户数据必须物理隔离：

| 路径 | 用途 | 禁止事项 |
|---|---|---|
| `/opt/nas/data` | 面板自身数据 | — |
| `/var/lib/nas/apps/<id>` | 应用程序本体 | — |
| `/var/lib/nas/apps-data/<id>` | 应用私有数据 | — |
| `/var/lib/<svc>` | 基座服务数据（PG/Valkey/Mosquitto） | — |
| `/etc/nas`、`/etc/mosquitto` | 配置 | — |
| `/opt/nas/backups` | 面板配置备份 | — |
| `/data/*` | 存储池用户数据 | **只能放用户数据**；唯一例外是应用 manifest 显式声明的 `storage` 路径 |

任何 PR 如果引入新的"系统数据落在 `/data/*` 下"的路径，视为对本不变式的违反，必须在 PR 描述中单独说明理由并等待维护者确认，不能默默合并。

## 4. 全生命周期流程

```
需求/问题 → Gitee issue → 规范(spec) → 计划(plan) → 实现 → 测试 → 发布 → 知识库同步
```

1. **需求→issue**：任何非 trivial 变更（尤其是涉及 §5 变更分级中 M2/M3 的）必须先有 Gitee issue 记录授权，对应 `docs/COLLAB.md` 红线。
2. **规范（spec）**：架构性变更先写设计文档，落在 `docs/superpowers/specs/YYYY-MM-DD-<topic>-design.md`（参照 `docs/superpowers/specs/2026-11-30-module-sdk-service-hosting-design.md` 的现有范例）。
3. **计划（plan）**：spec 评审通过后写实施计划，落在 `docs/superpowers/plans/YYYY-MM-DD-<topic>.md`（参照 `docs/superpowers/plans/2026-11-30-module-sdk-service-hosting.md`），必须包含文件清单、步骤、单测清单、验收清单、"明确不做的事"。
4. **实现**：按计划做，不在计划外扩大范围；如需扩大范围，先修订计划（必要时回到 spec 评审）。
5. **测试**：按 §6 分层质量门禁执行，测试 ID 参照 `docs/test-execution-and-feedback.md`。
6. **发布**：按 `scripts/release.sh` + `RELEASE.md` 流程，版本号规则见 `DEVELOPMENT.md`。
7. **知识库同步**：按 `KB-SYNC.md` 规则决定是否、以何种形式同步到 KB。

任何阶段可以因为发现新风险退回上一阶段，退回必须记录退回原因（在 issue 或 PR 评论中），不能静默跳过。

## 5. Issue / 分支 / PR / Commit 规则（引用 + 收口）

- **Issue**：生产操作类（服务重启、磁盘操作、防火墙变更）必须有明确授权的 Gitee issue，参照 `docs/COLLAB.md` 红线；issue 应注明变更分级（见 §6）。
- **分支命名**：`feat/<topic>`、`fix/<topic>`、`docs/<topic>` 等，遵循 `DEVELOPMENT.md` 既有约定；本文档所在分支 `docs/nas-engineering-governance` 即此例。
- **PR**：PR 描述需包含——变更分级、触达的数据目录/子系统、对应测试 ID 范围、是否需要 Debian 13 真机验证、回滚方式。跨多个 worktree 并行开发时（当前仓库同时存在 `nas`、`nas-engineering-governance`、`nas-module-sdk`、`nas-storage-safety` 等多个 worktree），PR 描述需注明基于哪个 worktree/commit，避免冲突仲裁时信息缺失。
- **Commit**：遵循 Conventional Commits（`feat/fix/docs/refactor/test/chore`），详见 `DEVELOPMENT.md`。
- **冲突仲裁**：多 agent/多人并行时的冲突处理以 `docs/COLLAB.md` 为准，本文档不重复定义仲裁流程，只强调：治理文档类变更（本系列文档）默认不涉及代码冲突，但如与其他 worktree 的 spec/plan 文档重名或语义冲突，以较早获得评审通过的版本为准。

## 6. 变更分级与审批

| 级别 | 定义 | 审批要求 | 示例 |
|---|---|---|---|
| M0 | 纯文档/注释，不触达代码执行路径 | 无需额外审批，正常 PR review | 本系列治理文档 |
| M1 | 新增代码但不改变现有行为（新模块、新增测试、纯追加） | 常规 PR review + `make test`/`make lint` 绿 | `web/modules/examplemodule/`、新增单测 |
| M2 | 修改现有行为但不涉及特权操作/数据目录/签名 | PR review + 对应测试 ID 的真实执行证据 | UI 文案调整、非特权 API 的业务逻辑调整 |
| M3 | 涉及 root/sudo、磁盘操作、防火墙、签名验证、数据目录、备份/恢复、OTA | 必须先有 Gitee issue 授权 + Debian 13 真机验证 + 维护者确认回滚方案 | RAID 换盘逻辑、签名校验逻辑、`nas-base-ops.sh` 改动 |

分级由提出变更的人/agent 自评估，维护者可以上调级别；不允许自行下调 M3 为更低级别来绕过审批。

## 7. ADR 流程

- 何时写 ADR：引入新的架构性约束、推翻已有架构决策、或像本次"把 NAS 当复杂工程治理"这种影响全项目工作方式的决定。
- 位置与命名：`docs/engineering/ADR-NNNN-<topic>.md`，编号递增，不重用已废弃编号。
- 必须包含：背景、考虑过的选项、权衡、最终决定、后果、复审触发条件（见本轮范例 `ADR-0001-complex-engineering.md`）。
- 状态机：`草案 → 评审中 → 已采纳 / 已否决 → (未来)已废弃`，状态变更记录在文档顶部。

## 8. 分层质量门禁

详细的"变更类型 → 必须跑哪些门禁 → 对应测试 ID"矩阵见 `TEST-GATES.md`。本节只列门禁层次本身：

1. **静态检查**：`make lint`（golangci-lint，降级 `go vet`）、`make lint-all`（含 shellcheck）、`python3 scripts/check-i18n.py`。
2. **单元测试**：`make test`（`cd web && go test ./... -v -count=1`），覆盖 `common/` 与各 `modules/` 纯逻辑。
3. **架构边界测试**：`cd web && go test . -run TestArchBoundaries -v -count=1`（见 §2）。
4. **集成测试**：跨模块的真实 handler 链路测试（如 Module SDK 计划里要求的"经真实 main.go 构建出的 handler 链路命中 `/api/examplemodule/status`"）。
5. **Debian 13 真机验证**：涉及系统命令（systemctl/ufw/df/smartctl/mdadm 等）的路径只能在真机验证，对应 `AGENTS.md` 的硬性要求。
6. **Chrome 实测**：UI 变更对应 `docs/test-execution-and-feedback.md` 的 `UI-01`，不能只凭代码审查或 API 200 断言 UI 效果。
7. **协议客户端验证**：SMB/NFS/FTP/WebDAV/S3 变更需真实客户端验证，对应 `PROTO-01`，不能只看权限矩阵。
8. **故障注入**：对应 §5 专项风险点（服务停用失败、RAID 换盘失败、删除队列错误等），需在隔离可销毁环境模拟。
9. **安全验证**：签名验证、特权边界、2FA 等对应 `SEC-01~05`、`AUTH-02`、`UPD-02`。
10. **发布验证**：`scripts/release.sh` 产物签名、`RELEASE.md` 流程、Gitee release 上传。

**BLOCKED 不是 PASS**：任何门禁因环境/授权/数据缺失而无法执行，必须记为 `BLOCKED` 并写明阻塞原因，不能视为通过或跳过不提。对应 `docs/test-execution-and-feedback.md` §1。

## 9. 版本、产物、签名、回滚、灾难恢复

- **版本号**：`v1.4.0-beta.N` 开发通道，验证通过后打 `v1.4.0` 正式版，规则见 `DEVELOPMENT.md`。
- **产物**：`scripts/release.sh` 生成，上传 Gitee release（`attach_files`），流程见 `RELEASE.md`、`docs/release-system.md`。
- **签名**：
  - 应用包信任锚 `TrustedPublicKeyB64` 通过 `-ldflags` 在构建期注入（`web/modules/apps/sign.go`），缺失/非法时**fail-closed**。
  - 开发密钥 `web/modules/apps/testdata/devkey/` 是公开已知密钥，**永远不得**作为生产默认值使用。
  - 面板自身 OTA/自升级使用独立的 `OTA_SIGN_KEY` 机制（`scripts/release.sh`），不与应用包信任锚混用。
- **回滚**：
  - 面板升级失败回滚：对应测试 ID `UPD-01`，必须验证升级后版本/服务/数据状态是否跨重启保留。
  - 应用升级失败回滚：对应 `APP-02`，验证应用私有数据是否保留、台账一致。
  - 配置备份恢复：对应 `BAK-01`，必须验证恢复进程跨重启是否真正完成，不能覆盖唯一备份。
- **灾难恢复**：数据备份（`BAK-02`）必须明确记录 `rsync --delete` 对目标的实际影响、是否覆盖 `/data/system` 和应用/基座数据；没有验证过的恢复路径不能写成"已支持"。

## 10. 风险与缺陷严重度分级

沿用 `docs/test-execution-and-feedback.md` §6 的缺陷报告结构（标题/严重程度/影响范围、复现步骤、期望与实际行为、证据、环境影响与剩余风险），并统一严重度定义：

| 严重度 | 定义 | 示例 |
|---|---|---|
| Critical | 可导致数据丢失、未授权 root 执行、签名验证绕过、认证绕过 | OTA 签名验证被绕过、2FA 状态文件失败开放 |
| High | 功能性破坏或安全边界弱化，但需要特定前置条件 | 服务状态误报导致运维误判、RAID 换盘失败未留恢复现场 |
| Medium | 影响正确性但有明确规避路径或影响范围有限 | 删除队列错误提示不准确 |
| Low | 文案/体验类问题，不影响数据安全与正确性 | i18n 缺失、UI 文案与实际行为不一致 |

严重度分级结果必须附带"源码证据 / 运行复现 / 影响前提"三要素（对应 `test-execution-and-feedback.md` §5 的要求），没有运行复现的只能标注为"源码审查发现、待复现"，不能直接按已利用的严重度上报。

## 11. 人类 / AI Agent 反馈契约

- AI agent 不得根据源码推断冒充实测结果；遇到无授权或无法操作的场景必须标 `BLOCKED`，不能跳过不提或自行推断为 PASS（`docs/test-execution-and-feedback.md` §1）。
- 人类测试人员与 AI agent 使用同一份测试 ID 体系和同一张结果表（见 `TEST-GATES.md` 引用的格式），结果可互相核验。
- 涉及破坏性操作（删盘、RAID 故障模拟、防火墙变更、SSH 变更）时，AI agent 与人类测试人员适用同一套授权要求，不因执行者是 AI 而放宽。
- 发现意外数据丢失、非测试盘被选中、服务对外暴露、权限边界突破时，无论人类还是 AI agent，都必须立即停止相关测试、保全现场，并向任务负责人反馈，不得自行"修复"后继续。

## 12. 源码 / 文档 / 知识库同步规则

详见 `KB-SYNC.md`。本节只强调原则：文档必须随源码行为变化更新，不允许文档描述的行为与真机实际行为永久性脱节；发现脱节（如 `UI-02` 测试 ID 要求核对的"文档与实际行为"）记为缺陷，而不是静默忽略。

## 13. 完成的定义（Definition of Done）

一项变更只有同时满足以下条件才算完成，缺一不可：

1. 代码/文档改动已提交 PR，关联 Gitee issue（M2/M3 级别必需）。
2. 对应分级的质量门禁（§8、`TEST-GATES.md`）全部执行，结果为 PASS 或有明确依据的 N/A；没有 BLOCKED 项被静默当作 PASS。
3. 架构边界测试（`TestArchBoundaries`）绿，且若有新增跨模块依赖，已经过 review 更新白名单。
4. 涉及数据目录的改动符合 §3 不变式，或已记录经批准的例外。
5. 涉及签名/特权/回滚的改动，已有真机验证证据（而非仅代码审查或单元测试）。
6. 文档（含 KB，若适用）已同步更新，不留下"代码变了但文档没变"的已知脱节。
7. 本轮改动的影响范围、剩余风险、未覆盖项已在 PR 描述或任务报告中明确写出，不用"全部正常/全部完成"类不可验证结论替代逐项陈述。

## 14. 禁止动作清单

- 禁止在没有对应 Gitee issue 授权的情况下，对生产 NAS 物理机执行服务重启、磁盘操作（分区/RAID/格式化）、防火墙变更（`AGENTS.md`、`docs/COLLAB.md`）。
- 禁止把开发密钥（如 `web/modules/apps/testdata/devkey/`）当作生产默认值使用。
- 禁止静默修改 `allowedModuleDeps`/`coreModules` 白名单而不经 review（即绕开 `TestArchBoundaries` 的意图）。
- 禁止把系统数据写入 `/data/*` 下非 manifest 声明的路径（违反 §3 数据目录不变式）。
- 禁止 AI agent 根据源码推断冒充实测证据，或把 BLOCKED 项记为 PASS。
- 禁止在测试/演示代码（如 `examplemodule`）中接入真实 systemctl/apt 调用并让其被误认为生产托管已完成。
- 禁止在报告/文档中使用"全部安全""全部完成""已验证无风险"等不可追溯到具体证据的结论性表述；必须逐项列出证据或明确标注未验证。
- 禁止覆盖唯一备份、禁止在非专用可销毁环境执行 `STO-02~07`/`BAK-01~03`/`UPD-01~02` 类破坏性测试。
