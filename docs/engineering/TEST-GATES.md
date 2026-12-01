# 测试门禁矩阵

> 第一期（P0）治理文档，本轮新增。
> 目的：把 `ENGINEERING-GOVERNANCE.md` §6 的变更分级（M0～M3）和 `docs/test-execution-and-feedback.md` 的测试 ID 体系连起来，回答"这一类改动在合入前必须跑哪些门禁、门禁结果怎么判断"。本文档不新增测试 ID，不改变 `docs/test-execution-and-feedback.md` 的任何定义，只做引用和编排。
> 核心规则（反复强调，因为最容易被忽略）：**`BLOCKED` ≠ `PASS`**。`docs/test-execution-and-feedback.md` §1 明确"未运行不得记为通过"；任何门禁表里只要存在 `BLOCKED`/`NOT RUN`，对应变更级别就不满足"已验证"条件，不能合入，也不能在 PR 描述里写"已测试"。`N/A` 必须附适用性依据，不能用来掩盖"没有条件测"。

## 1. 门禁的两层来源

1. **本地基线门禁**（`make` 命令，任何级别变更都要跑）：
   - `make test`（`cd web && go test ./... -v -count=1`）
   - `make lint` / `make lint-all`（Go vet/golangci-lint + shellcheck）
   - `make fmt` 检查（`gofmt` 无差异）
   - 根目录 `python3 scripts/check-i18n.py`（涉及前端文案改动时必跑）
   - `cd web && go test . -run TestArchBoundaries -v -count=1`（涉及 `modules/` 或 `common/` import 关系改动时必跑，见 `SUBSYSTEM-MATRIX.md`）

   这一层只证明"编译通过、单元测试通过、依赖边界没被破坏"，**不能**作为 `docs/test-execution-and-feedback.md` §1 所说的"浏览器或系统效果"证据——`AGENTS.md` 和测试任务书都明确代码存在/单测通过/API 200 不能单独证明实机效果。

2. **功能验收门禁**（`docs/test-execution-and-feedback.md` 测试 ID，按变更涉及的子系统挑选对应 ID，在隔离 Debian 13 环境执行）：按下表 §2 的变更类型→测试 ID 映射选取，必须产出该文档 §6 格式的结果表，每个 ID 都要有可追溯证据。

## 2. 变更类型 → 门禁矩阵

变更级别定义见 `ENGINEERING-GOVERNANCE.md` §6；下表按"改动触达的子系统"列出必须跑的测试 ID，子系统边界见 `SUBSYSTEM-MATRIX.md`。同一个 PR 可能跨多行，取并集。

| 改动触达的子系统/功能 | 对应模块 | 变更级别 | 必须执行的测试 ID | 本地基线门禁 | 说明 |
|---|---|---|---|---|---|
| 安装/首次登录 | `scripts/install.sh`、`web/main.go` 启动逻辑 | M2/M3 | `INS-01`、`INS-02`、`INS-03` | 全部 | `INS-03` 仅在专用可恢复环境执行，见测试任务书 §4 |
| 登录/会话/限流 | `web/common/auth.go` | M2/M3 | `AUTH-01` | 全部 | 涉及会话/限流逻辑变化即视为 M2 起 |
| 2FA | `web/modules/system/2fa.go` | M3（认证边界） | `AUTH-02` | 全部 | 对应 `RISK-001`、`RISK-002`；修复前后都要跑，留对比证据 |
| HTTPS 证书 | `web/modules/system/`（证书相关）、`configs/` | M3 | `SEC-01` | 全部 | 涉及带外访问，需提前确认回滚 |
| SSH/主机名/时区/sysctl | `web/modules/system/`、`web/modules/config/` | M3 | `SEC-02` | 全部 | 对应 `RISK-014`；必须有带外访问 |
| 防火墙 | `web/modules/firewall/` | M3 | `SEC-03` | 全部 | 涉及 ufw 规则增删 |
| 鉴权/审计 | `web/common/auth.go`、`web/common/logger.go` | M2/M3 | `SEC-04` | 全部 | |
| 降权/sudo 边界 | `web/common/sudo.go`、`scripts/*.sh` 中的 sudoers 片段 | M3 | `SEC-05` | 全部 | 对应 `docs/release-system.md` 的 root-equivalence 审查 |
| 磁盘总览/SMART | `web/modules/diskmgmt/`、`web/modules/hardware/` | M2 | `STO-01` | 全部 | |
| 建池/扩容/RAID 维护/删池 | `web/modules/diskmgmt/` | M3 | `STO-02`～`STO-07`（按改动范围取子集） | 全部 | 对应 `RISK-009`、`RISK-010`；仅可销毁阵列环境 |
| 共享目录/权限/配额 | `web/modules/storage/`、`web/modules/filemgmt/` | M2/M3 | `STO-08`、`STO-09` | 全部 | 对应 `RISK-007` |
| 文件浏览/上传/回收站/权限修复 | `web/modules/filemgmt/` | M2 | `FILE-01`～`FILE-04` | 全部 | |
| 协议服务（SMB/NFS/FTP/WebDAV/S3） | `web/modules/services/`、对应协议配置 | M2/M3 | `PROTO-01` | 全部 | |
| 用户/组管理 | `web/modules/users/` | M2/M3 | `USR-01` | 全部 | 对应 `RISK-008`（跨协议密码同步） |
| 服务管理（启停/重启/核心服务保护） | `web/modules/services/` | M3 | `SVC-01` | 全部 | 对应 `RISK-003`（GET 触发状态变更）、`RISK-005`（状态误报） |
| 基座服务（PG/Valkey/Mosquitto） | `web/modules/base/` | M3 | `SVC-02` | 全部 | |
| 仪表盘/监控/健康/硬件档案 | `web/modules/monitor/`、`web/modules/health/`、`web/modules/hardware/` | M2 | `SYS-01` | 全部 | |
| 告警/事件/审计/日志/诊断 | `web/common/logger.go`、`web/modules/diagnostics/` | M2 | `SYS-02` | 全部 | |
| 应用中心（安装/签名/卸载） | `web/modules/apps/` | M3 | `APP-01` | 全部 | 对应 `RISK-004`、`RISK-011`；无测试信任锚不得绕过验签直接标 PASS |
| 应用升级/回滚 | `web/modules/apps/` | M3 | `APP-02` | 全部 | |
| 应用市场 | `web/modules/apps/`（市场索引部分） | M2/M3 | `APP-03` | 全部 | 对应 `RISK-012` |
| 外部应用登记 | `web/modules/apps/`（外部应用部分） | M2 | `APP-04` | 全部 | |
| 基座资源申请/回收 | `web/modules/base/`、`web/modules/apps/` | M3 | `APP-05` | 全部 | |
| 模块 SDK/托管边界 | `web/common/registry.go`、`web/common/service.go`、`web/modules/examplemodule/` | M1/M2 | `APP-06` | 全部 | 不得把"接口存在"当成"真实托管完成" |
| 配置备份/恢复 | `web/modules/backup/`、`scripts/backup-data.sh` | M3 | `BAK-01` | 全部 | 不得覆盖唯一备份 |
| 数据备份（rsync） | `web/modules/backup/`、`scripts/backup-data.sh` | M3 | `BAK-02` | 全部 | 对应 `RISK-006`；只用专用空目标 |
| 应用/基座恢复 | `web/modules/backup/`、`web/modules/apps/`、`web/modules/base/` | M3 | `BAK-03` | 全部 | 对应 `RISK-013`；无支持路径直接标 BLOCKED/FAIL，不得掩盖 |
| 面板/应用升级（OTA） | `scripts/release.sh`、`web/modules/update/` | M3（Critical） | `UPD-01`、`UPD-02` | 全部 | 对应 `RISK-011`；发现可绕过立即停止并上报，不执行任意 root 载荷 |
| rclone 同步 | `web/modules/rclone/` | M2/M3 | `SYNC-01` | 全部 | |
| AI 配置/会话/写操作确认门/任务 | `web/modules/ai/`、`web/modules/tasks/` | M2/M3 | `AI-01`、`AI-02`、`AI-03` | 全部（含 `tasks` 不得 import `ai` 的边界测试） | |
| 前端整体改动（跨模块 UI） | `web/frontend/` | M1/M2 | `UI-01`、`UI-02` | 全部（含 i18n 检查） | |
| 纯文档改动（本系列治理文档属此类） | `docs/` | M0 | 无需功能验收门禁 | 仅 `check-i18n.py`（如涉及前端文案引用） | 本文档自身即 M0 示例 |

## 3. 门禁结果判定规则

1. **本地基线门禁任一项非零退出** → 该 PR 不得合入，不区分变更级别。
2. **功能验收门禁中出现 `FAIL`** → 按 `docs/test-execution-and-feedback.md` §6 的缺陷报告格式记录，修复后必须重新执行同一 ID（不能只验证修复点，要回归整条路径），不能仅凭代码 diff 判断已修复。
3. **功能验收门禁中出现 `BLOCKED`** → 视为"未验证"，等同未跑；M2/M3 级别变更禁止在存在 `BLOCKED` 项的情况下合入或发布。若条件确实不具备（如无测试签名材料、无可销毁 RAID 环境），必须在 PR 描述中列出缺失条件，由维护者决定是否创建专门的环境准备 issue，而不是放行变更。
4. **功能验收门禁中出现 `N/A`** → 必须附适用性依据（例如"本次改动不涉及 SMB，仅涉及 NFS，故 PROTO-01 的 SMB 断言 N/A"），不能笼统写"不适用"。
5. **`NOT RUN`** → 等同未分配/未覆盖，M2/M3 级别的必需 ID 不允许停留在 `NOT RUN` 状态下合入。
6. 任何门禁结果都要能追溯到 `docs/test-execution-and-feedback.md` §6 要求的证据（脱敏截图、请求/响应、日志、文件路径/行号、命令退出码），没有证据的 `PASS` 按"未验证"处理。

## 4. 与风险登记册的关系

`RISK-REGISTER.md` 中标注"源码审查发现，未运行复现"或"待排查"的条目，在对应测试 ID 被实际执行并产出 `PASS`/`FAIL` 结果之前，相关代码路径的任何改动都应按本矩阵的 M3 对待（即使改动本身看起来只是局部调整），直到该风险被验证关闭或修复验证通过。具体对应关系见本文档 §2 表格各行末尾的"对应 `RISK-xxx`"说明。

## 5. 维护规则

- 新增子系统或新增测试 ID 时，必须同步更新本矩阵对应行，不允许只更新 `docs/test-execution-and-feedback.md` 而不回填本文档。
- 本矩阵的变更级别判定与 `ENGINEERING-GOVERNANCE.md` §6 的分级定义如有冲突，以后者为准，本矩阵应随之修订。
