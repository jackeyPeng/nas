# Provider/Runtime 应用接入底座 Implementation Plan

> **For Hermes:** Use subagent-driven-development skill to implement this plan task-by-task.

**Goal:** 将现有托管应用、市场和外部应用接入显式 Provider/Runtime/Core 编排架构，逐步加入 grant、secret 和 operation 安全台账，保持现有 API 与已安装应用兼容。

**Architecture:** 在 `web/modules/apps` 内新增契约、注册表和 Orchestrator；现有 managed-package、market、external handler 先作为适配入口迁移，不重写业务行为。随后由 Core 接管权限快照、资源分配、secret 引用及生命周期 operation；native-systemd 与 external-service 是首批 runtime，wrapper 只预留接口，暂不启用。

**Tech Stack:** Go、SQLite、systemd、现有 `common.SudoExec` / Executor seams、Go test。

---

## 总体约束

- 设计依据：`docs/superpowers/specs/2026-12-11-app-provider-runtime-design.md`。
- 每个任务小步 TDD，运行 `GOSUMDB=off go test`。
- 不修改既有用户未提交文件；每个任务只 stage 本任务文件。
- 旧 API 响应字段保持兼容，新增字段为可选字段。
- 不把 secret 明文放进日志、API 响应、operation 错误文本或事件。
- Provider 不调用 Runtime；Runtime 不读 HTTP、市场索引、包文件或数据库注册表。
- 不实现 OCI；wrapper 本阶段仅契约，不注册到可执行组合。
- 每个切片先用单测证明失败，再最小实现，最后跑相关包及必要全量测试。

## Task 1: 添加 provider/runtime 纯领域类型

**Objective:** 定义 Provider、Runtime、ApplicationSpec、授权应用、结果和错误类型，不改变运行行为。

**Files:**
- Create: `web/modules/apps/platform/types.go`
- Test: `web/modules/apps/platform/types_test.go`

**Steps:**
1. 为 ProviderKind、RuntimeKind 和 OperationState 定义显式字符串常量；未知字符串不映射默认值。
2. 定义 `ResolvedApplication`、`ApplicationSpec`、`RequestedGrant`、`ApprovedGrant`、`EffectiveGrant`、`PreparedRuntime`、`HealthResult`、`OperationResult`。
3. 定义错误码与包装错误；格式化输出不得包含 secret 字段。
4. 测试未知 provider/runtime、状态转换非法值、错误脱敏。
5. Run: `cd web && GOSUMDB=off go test ./modules/apps/platform -count=1`。
6. Expected: tests pass; `go test ./modules/apps/...` remains green.
7. Commit: `feat(apps): add provider runtime domain contracts`。

## Task 2: 定义 Provider / Runtime 接口并加注册表

**Objective:** 允许显式注册 Provider 与 Runtime，并拒绝未注册或不允许的组合。

**Files:**
- Create: `web/modules/apps/platform/interfaces.go`
- Create: `web/modules/apps/platform/registry.go`
- Test: `web/modules/apps/platform/registry_test.go`

**Steps:**
1. 定义 `Provider`：`Kind`、`Resolve(ctx, request)`、`Verify(ctx, resolved)`。
2. 定义 `Runtime`：`Kind`、`Prepare`、`Start`、`Stop`、`Restart`、`Upgrade`、`Remove`、`Health`。
3. 定义组合注册表，provider 与 runtime 独立注册、组合 allowlist 显式声明。
4. 测试多对多组合、重复注册、未知类型、未授权组合均返回稳定错误。
5. 测试 Runtime 只接收 AuthorizedApplication，不接收 HTTP request/tarball。
6. Run: `cd web && GOSUMDB=off go test ./modules/apps/platform -count=1`。
7. Commit: `feat(apps): register provider runtime combinations`。

## Task 3: 为 operation 和 grant 建立 SQLite schema/migration

**Objective:** 持久化 provider/runtime、operation 状态、grant 快照和 secret 引用元数据。

**Files:**
- Create: `web/modules/apps/platform/schema.go`
- Modify: `web/modules/apps/registry.go`
- Test: `web/modules/apps/platform/schema_test.go`

**Steps:**
1. 新增 `app_operations` 表：operation id、app id、kind、provider/runtime、state、safe error code/message、时间字段、grant digest。
2. 新增 `app_grants` 表：app id、requested/approved/effective JSON、digest、revision、更新时间。
3. 新增 `app_secret_refs` 表：app id、secret ref、version、状态、时间戳；不得存 secret 明文。
4. migration 必须幂等并使用事务，任何失败回滚整组 DDL。
5. 旧 `installed` 行只生成 provider=`managed-package`、runtime=`native-systemd` 的兼容视图；external 行使用 provider=`external-registry`、runtime=`external-service`。
6. 测试旧库升级、重复启动迁移、事务失败、数据不丢失。
7. Run: `cd web && GOSUMDB=off go test ./modules/apps/... -count=1`。
8. Commit: `feat(apps): persist app operations and grants`。

## Task 4: 实现 grant 规范化、digest 和权限差异判定

**Objective:** 确保升级新增权限必须重新确认，缩权不隐式扩大资源。

**Files:**
- Create: `web/modules/apps/platform/grants.go`
- Test: `web/modules/apps/platform/grants_test.go`
- Modify: `web/modules/apps/manifest.go`

**Steps:**
1. 把 manifest permissions 映射到稳定排序、规范化的 RequestedGrant。
2. 对 storage 路径做清理、重复项去重；不能把路径规范化到授权边界外。
3. grant digest 对规范化 JSON 使用 SHA-256，不包含 secret 值。
4. 实现 diff：新增任一权限/资源 -> confirmation required；相同 -> unchanged；只有删除/缩小 -> reduction。
5. manifest 验证与运行能力分离：requires 为兼容提示；真实未实现能力如 notifications 仍明确 unsupported，不得悄悄生效。
6. 测试 key 顺序不影响 digest、权限增加/减少、路径穿越和空值语义。
7. Run: `cd web && GOSUMDB=off go test ./modules/apps/... -count=1`。
8. Commit: `feat(apps): snapshot requested and effective grants`。

## Task 5: 建立统一 Orchestrator 与生命周期状态机

**Objective:** 将 common lifecycle 规则从 handlers 拆到可单测编排器。

**Files:**
- Create: `web/modules/apps/platform/orchestrator.go`
- Create: `web/modules/apps/platform/state_machine.go`
- Test: `web/modules/apps/platform/orchestrator_test.go`
- Test: `web/modules/apps/platform/state_machine_test.go`

**Steps:**
1. 定义 orchestration store/resource manager 接口，先提供 SQLite 实现和 fake test 实现。
2. 实现 Resolve -> Verify -> grant pending -> approve -> Prepare -> Start -> Health -> installed 流程。
3. 定义允许状态转换，非法转换返回 `invalid_transition`，所有变更携 operation id。
4. Operation 创建必须幂等；相同 idempotency key 重用结果，不得重复分配端口或资源。
5. 外部 Runtime Remove 只删登记记录，不调用文件删除/应用卸载命令。
6. 测试每个失败阶段的持久状态、补偿动作、重试和并发冲突。
7. Run: `cd web && GOSUMDB=off go test ./modules/apps/platform -count=1`。
8. Commit: `feat(apps): add app lifecycle orchestrator`。

## Task 6: 把现有托管包安装迁到 managed-package + native-systemd

**Objective:** 新旧安装/确认/启停/升级/卸载经过 Provider/Runtime 接口，但外部行为保持不变。

**Files:**
- Create: `web/modules/apps/providers/managed/package.go`
- Create: `web/modules/apps/runtimes/native/systemd.go`
- Modify: `web/modules/apps/lifecycle.go`
- Modify: `web/modules/apps/executor.go`
- Test: existing lifecycle tests plus provider/runtime adapter tests.

**Steps:**
1. managed provider 包装现有 manifest/package/signature 验证函数，不复制逻辑。
2. native runtime 包装现有 Executor 与 unit/install 逻辑；不允许 handler 直接绕过 runtime 调 systemctl。
3. 在 `installFromTarball` 保持同一验签入口及 pending confirm 响应，只把操作路由到 orchestrator。
4. start/stop/restart/upgrade/uninstall 增加 provider/runtime 视图字段，保留原字段和路径。
5. 测试原 API 旧客户端契约、签名拒绝、确认流程和升级回滚。
6. Run: `cd web && GOSUMDB=off go test ./modules/apps/... -count=1`。
7. Commit: `refactor(apps): route managed lifecycle through native runtime`。

## Task 7: 把市场安装迁到 market provider

**Objective:** 市场只负责解析索引和获取发布物，安装策略由 managed provider + runtime 统一处理。

**Files:**
- Create: `web/modules/apps/providers/market/provider.go`
- Modify: `web/modules/apps/market.go`
- Test: `web/modules/apps/market_test.go`

**Steps:**
1. market provider 解析 app/version，下载 URL 仅允许 HTTPS；下载重定向逐跳限制到 HTTPS，禁止 loopback/private 网络目标。
2. 校验包大小、摘要、签名；市场 Provider 输出 VerifiedPackage 供 managed provider 验证，不创建平行安装流程。
3. 安装时经过同一 Orchestrator permission confirmation 和 grant snapshot。
4. 保持 `/api/apps/market` 和 `/api/apps/market/install` 响应兼容，补错误分类和审计脱敏。
5. 测试 URL scheme、重定向 SSRF、摘要/签名不一致、缓存陈旧回退、pending confirm。
6. Run: `cd web && GOSUMDB=off go test ./modules/apps/... -count=1`。
7. Commit: `refactor(apps): use market provider for package installs`。

## Task 8: 把外部登记迁到 external-registry + external-service

**Objective:** external app 通过 Runtime 接口实现，只登记与健康，不接管其文件。

**Files:**
- Create: `web/modules/apps/providers/external/registry.go`
- Create: `web/modules/apps/runtimes/external/service.go`
- Modify: `web/modules/apps/external.go`
- Modify: `web/modules/apps/health.go`
- Test: `web/modules/apps/external_test.go`, `health_test.go`

**Steps:**
1. Provider 校验 ID、URL、unit、healthz，并产生 normalized external spec。
2. healthz 使用独立受限 HTTP client；DNS 解析后拒绝 loopback、link-local、RFC1918、云 metadata 和禁止地址；跨域重定向禁止或重验；限制 5 秒超时、并发和响应体。
3. unit 正则之外加入明确 allowlist：拒绝 NAS 核心、SSH、防火墙、数据库等受保护 unit。
4. external runtime 的 Prepare/Start/Stop/Restart/Remove 只操作允许的 unit 和登记记录，不管理应用数据。
5. API 旧字段兼容；外部 URL 与 healthz URL 独立校验。
6. 测试 IPv4/IPv6、DNS rebinding 处理（连接前解析并固定目标 IP）、redirect、unit allowlist、注销零文件操作。
7. Run: `cd web && GOSUMDB=off go test ./modules/apps/... -count=1`。
8. Commit: `feat(apps): isolate and harden external service runtime`。

## Task 9: SecretRef 与文件交付器

**Objective:** 从台账与 unit 普通字段迁出应用秘密，提供不可回显的 SecretRef 生命周期。

**Files:**
- Create: `web/modules/apps/platform/secrets.go`
- Create: `web/modules/apps/runtimes/native/secrets_file.go`
- Test: `web/modules/apps/platform/secrets_test.go`
- Modify: `web/modules/apps/registry.go`, `executor.go`, `lifecycle.go`

**Steps:**
1. 定义 SecretStore 接口：Create、ResolveForRuntime、Rotate、Revoke；公开对象只有 ref/version/status。
2. 系统文件路径固定 `/etc/nas/apps/<id>/secrets.env`；路径 id 必须通过 app id 校验；创建临时文件后原子 rename。
3. root 管理文件，权限 0640，组仅应用专用组；日志、API、错误严禁返回明文。
4. EnvironmentFile systemd 注入；清除当前持久化在 installed.secret 的旧值，只做一次性迁移后删除列值，迁移日志不含秘密。
5. 安装可重复生成/复用 secret 语义明确；升级默认保留；卸载撤销凭据但按 keepData 决定数据保留。
6. Rotate：生成新版本 -> 写新文件 -> 重启 -> 健康通过提交；失败恢复旧文件和服务。
7. 测试权限、原子写、API 序列化脱敏、轮换失败回滚和旧库迁移。
8. Run: `cd web && GOSUMDB=off go test ./modules/apps/... -count=1`。
9. Commit: `feat(apps): add secret refs and rotation`。

## Task 10: 统一 API 元数据与观测

**Objective:** 暴露兼容的 provider/runtime/operation/grant 状态，并建立可追踪审计。

**Files:**
- Modify: `web/modules/apps/lifecycle.go`, `external.go`, `market.go`, `health.go`
- Modify: `web/frontend/apps.js` (仅显示 provider/runtime/status，不显示 secret)
- Modify: i18n dictionaries
- Test: apps handlers and frontend build checks.

**Steps:**
1. 列表/详情响应新增 `provider`、`runtime`、`operationId`、`grantState`、`healthState`，不删除旧字段。
2. operation 错误只输出稳定错误码和脱敏文案；详细安全上下文只写受控日志且避免 URL 凭据。
3. 每个生命周期状态变化写审计/事件，secret 值和签名原文禁止进入 payload。
4. 前端为新增字段提供兼容回退（老后端缺字段时保持原 UI）。
5. 测试 API JSON golden/兼容字段、日志脱敏、国际化 key 一致。
6. Run: `cd web && GOSUMDB=off go test ./modules/apps/... -count=1 && GOSUMDB=off go vet ./modules/apps/...`。
7. Commit: `feat(apps): expose provider runtime operation status`。

## Task 11: 清理旧路径并进行整体迁移验证

**Objective:** 确认所有 API 写操作都进入 Orchestrator，删除重复生命周期分支并完成兼容/安全回归。

**Files:**
- Modify only redundant code under `web/modules/apps/`
- Modify: `docs/APP-SPEC.md`, design docs, acceptance suite.

**Steps:**
1. 搜索所有 `systemctl`、`SudoExec`、`os.RemoveAll`、资源 Provision/Deprovision 调用；除 Runtime/Resource adapter 外 handler 不得直接执行。
2. 扩展架构边界测试锁定包依赖方向（providers/runtimes -> contracts；contracts 不依赖 handlers）。
3. 加入应用架构真机验收：managed hello install/confirm/start/SSO/upgrade/uninstall；external register/health/action/unregister；market install；grant upgrade-confirm；secret rotate。
4. 在两台测试机完成存量 apps.db migration、重启恢复和 API 兼容测试；先备份 apps.db，任何失败保留原二进制和数据库恢复路径。
5. 更新 APP-SPEC 版本和迁移说明，统一 `requires`/notifications 行为与实现。
6. Run: `cd web && GOSUMDB=off go test ./... -count=1 && GOSUMDB=off go vet ./... && go build ./...`; then i18n and red-line checks.
7. Commit: `test(apps): verify provider runtime platform migration`。

## 完成门禁

- 所有 handler 不直接执行 Provider/Runtime 特有副作用。
- 当前有效组合只有 `managed-package+native-systemd`、`market+native-systemd`、`external-registry+external-service`。
- `market+wrapper-systemd` 虽可注册设计类型，但未实现运行时前必须拒绝启动。
- grants/operations/secret refs 可在重启后恢复；旧 apps.db migration 可回滚。
- 外部健康探测 SSRF 测试全绿、unit allowlist 测试全绿、secret rotation 失败回滚测试全绿。
- 旧 API 的状态码和字段兼容；全量测试/vet/build/i18n/redline 通过。
- 对测试机只部署经授权且保留回滚点的构建；不得在未经用户另行授权时发布正式版。
