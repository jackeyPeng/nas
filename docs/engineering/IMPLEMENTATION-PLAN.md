# 复杂工程治理实施计划

> 第一期（P0）治理文档，本轮新增。
> 目的：把 `ENGINEERING-GOVERNANCE.md`、`SUBSYSTEM-MATRIX.md`、`RISK-REGISTER.md`、`TEST-GATES.md`、`KB-SYNC.md` 从"文档"落到"分阶段可执行的工作"，每阶段都给出目标、输入、输出、验收标准，以及涉及的真实文件/命令。本计划本身不执行任何阶段的工作，只定义计划；各阶段的实际执行需要分别走 PR/issue 流程。
> 阶段之间允许部分并行（例如 P1 的模板准备和 P2 的部分风险排查可以同时进行），但 P2 中涉及 M3 级别的修复必须在对应 P1 质量门禁就位后才能合入，避免"先改代码后补门禁"的倒置顺序。

## P0：治理文档与登记册建立（本轮范围）

- **目标**：建立统一的治理纲要、子系统边界说明、风险登记册、测试门禁矩阵、KB 同步规范，作为后续阶段的依据；不改动任何代码/配置。
- **输入**：`AGENTS.md`、`docs/COLLAB.md`、`DEVELOPMENT.md`、`RELEASE.md`、`docs/release-system.md`、`docs/APP-SPEC.md`、`docs/MODULE-SDK.md`、`docs/SERVICE-HOSTING.md`、`docs/test-execution-and-feedback.md`、`web/arch_boundary_test.go`、本轮对部分模块源码的只读核查（`web/modules/system/2fa.go`、`web/modules/services/services.go`、`web/modules/apps/lifecycle.go`、`web/modules/apps/sign.go`、`scripts/release.sh`）。
- **输出**：`docs/engineering/ENGINEERING-GOVERNANCE.md`、`SUBSYSTEM-MATRIX.md`、`ADR-0001-complex-engineering.md`、`RISK-REGISTER.md`、`TEST-GATES.md`、`KB-SYNC.md`、本文档；仓库根 `TASK-REPORT-GOVERNANCE.md`。
- **验收标准**：
  1. 7 份 `docs/engineering/` 文档 + 1 份根目录任务报告全部存在且内容完整（非占位）。
  2. 风险登记册中每条风险都有明确状态标注（不存在无状态标注的条目），不含"全部安全"一类无法验证的结论。
  3. `git status` 显示本轮新增文件均为未跟踪状态，没有修改任何已有的 `.go`/`.js`/`.sh`/配置文件，没有执行 `git add`/`git commit`。
- **真实文件/命令**：`git status --short`（验收用，确认改动范围）；本阶段不涉及 `make` 系列命令（纯文档，不触达编译/测试）。
- **当前状态**：本轮正在交付，完成后进入评审，评审通过前不视为"已采纳"。

## P1：质量门禁与模板落地

- **目标**：把 `TEST-GATES.md` 定义的门禁矩阵和 `ENGINEERING-GOVERNANCE.md` 的变更分级，变成 PR 流程中可实际执行的检查项（例如 PR 模板勾选项、CI 检查项说明），并为 ADR、缺陷报告、风险登记册新条目准备可复用模板。
- **输入**：P0 产出的全部文档；仓库现有 `.gitee`/PR 模板（如存在，需先核查是否已有模板文件，不重复创建）；`make lint-all`/`make fmt-all` 当前的实际检查范围。
- **输出**：
  - PR 描述模板（新增或更新已有模板），要求填写"变更级别（M0～M3）""涉及的测试 ID""是否涉及 `coreModules`/跨模块依赖改动"。
  - ADR 模板文件（从 `ADR-0001-complex-engineering.md` 抽出可复用骨架，供后续 ADR 使用）。
  - 风险登记册新条目模板（从 `RISK-REGISTER.md` 现有条目格式固化成模板小节，置于该文件末尾或单独的模板文件）。
  - 本地基线门禁的一键执行说明（核实 `make lint-all`、`make fmt-all`、`cd web && go test . -run TestArchBoundaries -v -count=1`、`python3 scripts/check-i18n.py` 是否都已在 `Makefile` 中有对应目标；若缺失则作为 P1 的待办之一，在对应 issue 中单独处理，不在本计划文档里直接改 `Makefile`）。
- **验收标准**：
  1. PR 模板中能看到"变更级别"和"测试 ID"两个必填项，且与 `TEST-GATES.md` 的矩阵对应。
  2. 新 ADR 使用模板创建时，字段与 `ADR-0001` 的结构（背景/选项/权衡/决定/后果/复审触发条件）一致。
  3. 核实 `Makefile` 中 `lint-all`/`fmt-all`/`test` 目标的实际命令与 `AGENTS.md`、本计划引用的命令一致，不一致则记录差异并提 issue 而不是在本文档中静默假设一致。
- **真实文件/命令**：`cat Makefile`（核实目标定义）；`make lint-all`、`make fmt-all`、`make test`（验证现状，不修改）。
- **前置条件**：P0 文档评审通过。

## P2：风险排查与专项修复

- **目标**：把 `RISK-REGISTER.md` 中标注"待排查"的条目（`RISK-004` 的 `main.go` 侧核实、`RISK-005`～`RISK-010`、`RISK-012`～`RISK-014`）逐条推进到"已确认存在"或"已排除"，并对已确认的风险（含本轮已有源码证据的 `RISK-001`、`RISK-002`、`RISK-003`、`RISK-011` 签名链路部分）按 `TEST-GATES.md` 对应的测试 ID 在隔离环境实际执行验证，属于 M3 级别的修复必须先有 Gitee issue 授权。
- **输入**：`RISK-REGISTER.md` 全部条目；`docs/test-execution-and-feedback.md` 对应测试 ID 的执行步骤；隔离 Debian 13 测试环境（新建或复用现有测试机，需先按测试任务书 §2 确认授权和可重建性）。
- **输出**：
  - 每条风险的状态更新（附运行证据，不是仅凭审查判断升级状态，与 `RISK-REGISTER.md` 登记册维护规则一致）。
  - 对确认存在且需要代码修复的风险（例如 `RISK-003` 的 GET 触发状态变更、`RISK-001` 的 fail-open），对应的修复 PR，关联 Gitee issue，修复后重新执行对应测试 ID 作为回归证据。
  - 对确认不存在或影响被评估为可接受的风险，在登记册中记录结论和依据，不删除条目（保留审计轨迹）。
- **验收标准**：
  1. `RISK-REGISTER.md` 中不再有停留超过约定周期（由维护者在实际排期时确定）且无任何进展记录的"待排查"条目——每条至少有一次状态推进或明确的阻塞说明。
  2. 每个"已修复"状态的条目都能引用修复 PR/commit 和真机回归验证记录。
  3. M3 级别的修复 PR 均关联 Gitee issue，且 issue 中记录了授权范围和回滚方案。
- **真实文件/命令**：按风险对应的测试 ID 在 `TEST-GATES.md` §2 表格中查找执行命令和环境要求；修复后执行 `make test`、`make lint`，以及该风险对应测试 ID 的实机步骤。
- **前置条件**：P1 的 PR 模板和门禁说明已落地，确保修复 PR 能按新流程提交和审查。

## P3：分支/发布/灾难恢复演练

- **目标**：验证治理纲要中关于分支策略、发布流程、回滚、灾难恢复的规则在真实操作中可执行，而不只是文档描述；产出一次可复用的演练记录。
- **输入**：`DEVELOPMENT.md` 分支/版本规则；`RELEASE.md`、`scripts/release.sh`、`docs/release-system.md` 发布流程；`ENGINEERING-GOVERNANCE.md` §9（版本/发布/回滚/灾难恢复，若该节编号有调整以实际文档为准）。
- **输出**：
  - 一次在隔离环境执行的完整发布演练记录（从 `v1.4.0-beta.N` 打包到正式版 `v1.4.0` 的流程，含签名、上传 Gitee release、`attach_files`）。
  - 一次回滚演练记录（模拟升级失败后的回滚路径，对应 `UPD-01`/`UPD-02` 测试 ID 的实机验证）。
  - 一次数据/配置灾难恢复演练记录（对应 `BAK-01`/`BAK-02`/`BAK-03`，在可销毁 VM 上验证备份确实可恢复，而不是假设备份文件存在即可用）。
  - 演练发现的问题补充进 `RISK-REGISTER.md`（新增条目）或更新已有条目状态。
- **验收标准**：
  1. 三类演练（发布/回滚/灾难恢复）各至少完整执行一次，产出含时间、环境、步骤、结果的记录（格式参考 `docs/test-execution-and-feedback.md` §6）。
  2. 演练中发现的任何"文档描述与实际行为不一致"之处，都记录为具体缺陷或文档修订项，不笼统写"基本符合预期"。
  3. 演练环境在结束后按约定清理，记录清理结果（与测试任务书 §2 的环境清理要求一致）。
- **真实文件/命令**：`scripts/release.sh`（发布）、`scripts/backup-data.sh`（备份/恢复相关）、`docs/test-execution-and-feedback.md` 中 `UPD-01`、`UPD-02`、`BAK-01`、`BAK-02`、`BAK-03` 对应步骤。
- **前置条件**：P2 中与发布/备份直接相关的风险（`RISK-006`、`RISK-011`、`RISK-013`）已排查完成，不在风险状态未知的情况下进行可能造成数据损失的演练。

## 阶段间关系与排期原则

- P0 → P1 → P2 → P3 存在依赖顺序（门禁先于修复，风险排查先于依赖其稳定性的发布演练），但同一阶段内的子项可并行，不要求严格串行执行每一条。
- 任何阶段的产出都遵循 `ENGINEERING-GOVERNANCE.md` 的变更分级和 `TEST-GATES.md` 的门禁矩阵，本计划不单独豁免某个阶段的门禁要求。
- 具体排期（起止时间、负责人）由维护者在评审本计划后另行确定，本文档不代入时间表，避免把计划性文档和承诺性时间表混为一谈。
