# NAS 应用 Provider/Runtime 架构设计

> 状态：待用户审核
> 日期：2026-12-11
> 范围：应用接入底座重构；不包含 wrapper runtime 的具体实现和第三方应用适配
> 依据：`docs/APP-SPEC.md` v0.1、`docs/plans/2026-11-20-app-platform-design.md`

## 1. 背景与目标

当前 `web/modules/apps` 已具备托管应用、外部应用、市场、反代、SSO、健康检查和基座资源接入能力，但生命周期逻辑仍直接绑定于两种应用实现。继续接入成熟第三方服务时，会重复编写安装、配置、systemd、健康、升级和资源处理逻辑。

本设计把应用平台重构为：

```text
Provider（来源/验证） -> Core Orchestrator（统一编排） <- Runtime（运行方式）
                                      |
                              Resource Manager
                                      |
                         systemd / 基座服务 / 文件系统
```

目标：

1. Provider 与 Runtime 多对多组合，不让市场来源绑定某一种运行方式。
2. Core 统一处理权限确认、资源申请、状态、事件、审计和生命周期状态机。
3. 保持现有 API 和已安装应用兼容，采用迁移适配而非一次性破坏接口。
4. 先实现 `managed+native`、`external+external` 两条现有链路的 Provider/Runtime 适配；定义但不实现 `wrapper`。
5. 为后续第三方 wrapper、市场索引签名、依赖编排和 secret 轮换留下稳定边界。

非目标：

- 本阶段不实现 OCI/容器 Runtime。
- 不实现 Jellyfin、Syncthing 等具体适配器。
- 不改变 NAS 存储目录模型和现有协议服务模型。
- 不把外部应用转换成托管应用；外部应用仍由其自身负责登录、数据和升级。

## 2. 核心概念

### 2.1 Provider

Provider 负责应用“从哪里来”和“如何证明来源可信”，不负责启动服务或直接操作 systemd。

首批 Provider：

- `managed-package`：本地 tar.gz + detached signature，解析 manifest、包布局和签名。
- `market`：从已验证市场索引解析版本，下载 tarball/signature，再委托 `managed-package` 完成同一验证链。
- `external-registry`：接收管理员登记的已有服务，不下载、不解包、不接管文件。

Provider 输出规范化的 `ApplicationSpec`，其中不包含未经校验的原始请求对象。

### 2.2 Runtime

Runtime 负责“如何运行应用”，只接收已验证、已授权的 `ApplicationSpec` 和 `EffectiveGrant`。

首批 Runtime：

- `native-systemd`：当前托管应用模式，自带程序、unit 模板、专用用户和目录。
- `external-service`：不接管程序、文件和服务；可选调用允许的 unit 生命周期操作，或只做健康检查。
- `wrapper-systemd`：本阶段只定义接口和契约，不接入生产注册表，不执行上游安装。

后续可增加 `oci`，但不在本阶段注册或调用。

### 2.3 Core Orchestrator

Core 只处理跨 Provider/Runtime 的共同流程：

- 来源解析和验证调用。
- 权限请求、用户确认和最终授权快照。
- 资源申领/撤销。
- Runtime 生命周期调用。
- 健康门禁、状态转换、回滚和事件。
- API、审计和注册表。

Core 不包含 Jellyfin、Syncthing 等具体应用逻辑，也不根据 Provider 类型写分支式业务流程。

## 3. 稳定接口

接口使用 Go `context.Context`，所有副作用操作返回结构化结果和错误。接口定义放在 apps 内部稳定子包，Provider/Runtime 实现不得反向依赖 HTTP handler。

示意接口：

```go
type Provider interface {
    Kind() string
    Resolve(ctx context.Context, req ResolveRequest) (ResolvedApplication, error)
    Verify(ctx context.Context, app ResolvedApplication) error
}

type Runtime interface {
    Kind() string
    Prepare(ctx context.Context, app AuthorizedApplication) (PreparedRuntime, error)
    Start(ctx context.Context, app PreparedRuntime) (OperationResult, error)
    Stop(ctx context.Context, app PreparedRuntime) (OperationResult, error)
    Restart(ctx context.Context, app PreparedRuntime) (OperationResult, error)
    Upgrade(ctx context.Context, current PreparedRuntime, next AuthorizedApplication) (UpgradeResult, error)
    Remove(ctx context.Context, app PreparedRuntime, opts RemoveOptions) (OperationResult, error)
    Health(ctx context.Context, app PreparedRuntime) (HealthResult, error)
}
```

约束：

- Provider 不调用 Runtime。
- Runtime 不读取 tarball、HTTP 请求或市场索引。
- Runtime 不自行决定权限；所有路径、端口、unit、资源和 secret 由授权对象提供。
- Handler 只负责鉴权、解析请求、调用 Orchestrator 和序列化响应。
- `external-service` 的 `Remove` 只能删除注册记录，不能删除外部服务文件或数据。

## 4. 统一数据模型

### 4.1 ApplicationSpec

规范化模型包含：

```text
id, name, version, specVersion
providerKind, runtimeKind
entry, healthz, requestedPort
unitTemplate/unitName（仅对应 Runtime 使用）
requestedResources
requestedPermissions
upgradePolicy
sourceDigest/sourceReference
```

原始 tarball、签名、外部 URL 和 HTTP 表单不进入运行时对象；需要审计的来源摘要单独保存。

### 4.2 权限三态

所有托管应用资源使用三态记录：

```text
requested  Provider 声明的权限
approved   管理员确认的权限
 effective  Core 实际申领并注入 Runtime 的权限
```

`approved` 和 `effective` 必须持久化，不能只在内存中保存。

升级规则：

- 权限不变或减少：按现有授权继续。
- 新增 storage、pgsql、Valkey、MQTT、S3、notification 等权限：进入 `permission_pending`，必须重新确认。
- 升级包不得覆盖旧的 effective grant。
- 资源申领成功后才写入新的 effective grant；部分失败必须保留旧快照并记录恢复状态。

### 4.3 Provider 与 Runtime 组合

组合键为 `(provider_kind, runtime_kind)`，不是固定一对一映射：

```text
managed-package + native-systemd
market + native-systemd
market + wrapper-systemd
external-registry + external-service
```

组合必须通过注册表显式注册。未知组合返回可诊断错误，不允许根据字符串猜测默认 Runtime。

## 5. 生命周期状态机

统一状态：

```text
resolved -> permission_pending -> prepared -> starting -> healthy
                                      |          |
                                      |          +-> failed
                                      +-> failed
healthy -> stopped -> starting
healthy -> upgrading -> healthy
upgrading -> rollback -> healthy|failed
healthy/stopped -> removing -> removed|remove_failed
```

状态持久化在 apps.db，状态记录包含：

- operation_id
- app id/version
- provider/runtime
- current state
- requested/approved/effective grant digest
- started_at/updated_at
- last error code/message（不得含 secret）
- rollback reference

所有写操作必须有 operation_id，重复请求应返回已有操作状态或明确冲突，不得重复申领资源。

## 6. 资源与 Secret 管理

### 6.1 Resource Manager

资源管理器统一处理：

- storage：路径规范化、用户确认、目录创建和属主。
- PostgreSQL：数据库/角色申领和撤销。
- Valkey：专属 DB 号分配。
- MQTT：账号、密码、ACL 和 reload 验证。
- S3：bucket、访问密钥和撤销。

Provider/Runtime 不直接操作这些基座资源。

### 6.2 Secret

本阶段引入 SecretRef，不在 `ApplicationSpec` 或 API 响应中传递明文：

```text
secretRef -> /etc/nas/apps/<id>/secrets.env
```

规则：

- secret 文件由 root 持有，应用服务以最小必要组读取，权限默认 0640。
- unit 通过受限 EnvironmentFile 或等价注入读取。
- 日志、事件、审计和 API 只保存 secretRef、版本和状态。
- 升级默认保留 secret；删除时按资源策略撤销。
- 轮换必须是独立 operation：生成新 secret、写入、重启、健康确认成功后提交；失败保留旧版本。

## 7. 外部应用边界

`external-registry + external-service` 继续保持“只登记、不接管”。本阶段必须在统一 Provider/Runtime 迁移时同时落实：

1. `healthzUrl` 仅允许 HTTP/HTTPS。
2. DNS 解析后拒绝 loopback、link-local、RFC1918、云元数据和未明确允许的本机地址。
3. 健康探测禁用跨域重定向或对重定向目标重新执行同样校验。
4. 限制连接超时、响应体大小和并发探测数。
5. 外部应用 `unit` 使用格式校验之外的 allowlist/策略，默认拒绝核心服务和任意高风险 unit。
6. 门户 `url` 与服务端 `healthzUrl` 分开校验；浏览器跳转地址不等于服务端可请求地址。

## 8. Wrapper Runtime 契约（本阶段只定义）

Wrapper 适配器必须提供：

- 上游来源和版本验证。
- 配置生成与配置校验。
- 程序目录、数据目录、日志目录映射。
- systemd unit 生成和硬化。
- healthz 检查。
- 备份路径和升级前检查。
- 数据迁移结果。
- 卸载时数据保留策略。

Wrapper 不得把上游程序数据写入 `/data/*`，除非 manifest 明确声明并经用户确认；系统数据仍必须落系统盘固定目录。

## 9. API 与兼容迁移

外部 API 路径保持：

- `/api/apps`
- `/api/apps/install`
- `/api/apps/market`
- `/api/apps/market/install`
- `/api/apps/<id>/start|stop|restart|upgrade|health`
- `/api/apps/external...`

响应增加非破坏性字段：`provider`, `runtime`, `operationId`, `grantState`, `healthState`。旧字段继续保留。

迁移策略：

1. 先新增接口和适配器，不删除现有 lifecycle/external/market 函数。
2. 将现有 native 安装链路接入 `managed-package + native-systemd`。
3. 将市场链路接入 `market + native-systemd`，仍复用原验签和 pending confirm。
4. 将 external 链路接入 `external-registry + external-service`。
5. 读取旧 `installed`/`external_apps` 表时生成默认 provider/runtime 和 grant digest。
6. 新建的统一 operation/grant 表与旧表并行迁移；完成双读核对后再考虑删除旧字段。

## 10. 错误、回滚与可观测性

错误必须分层：

- `provider_invalid`：来源、签名、manifest 或 URL 不合法。
- `permission_pending`：需要管理员确认新权限。
- `resource_unavailable`：基座资源不足或未就绪。
- `runtime_prepare_failed`：目录、unit、配置准备失败。
- `runtime_start_failed`：服务启动失败。
- `health_timeout`：服务未在窗口内健康。
- `upgrade_rollback`：程序回滚完成但数据不自动回滚。
- `partial_remove`：部分资源已撤销，需要按 operation 恢复。

每个状态变化写审计和事件；明文凭据、完整 URL 中的用户信息、签名原文不得进入日志。

## 11. 测试门禁

### 单元测试

- Provider 注册、未知组合拒绝、manifest/签名/URL 校验。
- Runtime 不越权：只使用授权对象中的路径、端口和资源。
- grant diff：新增权限必须 pending，减少权限不扩大资源。
- secret 不出现在 API/日志/错误字符串。
- external health SSRF：IPv4/IPv6、DNS 解析、重定向、超时、响应体上限。
- external unit allowlist：核心 unit、高风险 unit、合法业务 unit。
- 状态机幂等、并发 operation 冲突、失败回滚和部分失败恢复。

### 真机测试

- 现有 hello-app：managed-package + native-systemd 全链路。
- 现有 external app：external-registry + external-service 注册、健康翻转、注销不碰文件。
- 升级新增权限必须出现再次确认。
- secret rotate 后服务健康，旧 secret 不再可用。
- 重启后 operation、grant、provider/runtime 台账可恢复。
- 破坏性测试仍遵守现有 Gitee 授权范围和目标盘边界；应用验收不扩大存储授权。

## 12. 分阶段实施

### Phase 1：骨架与迁移适配

- 新增 Provider/Runtime/Orchestrator/Resource/Grant/Operation 接口和注册表。
- 现有 managed、market、external 接入适配器。
- 旧 API 保持兼容。
- 不实现 wrapper 业务逻辑。

### Phase 2：安全底座

- healthz SSRF 防护和 unit allowlist。
- grant 快照和升级权限确认。
- SecretRef、EnvironmentFile、rotate 生命周期。
- API/审计脱敏。

### Phase 3：一致性和恢复

- operation 幂等、持久化状态机、失败恢复、重启重附着。
- 资源申领/撤销事务边界和部分失败恢复。

### Phase 4：Wrapper 验证

- 选择一个成熟服务做 wrapper 适配试点。
- 只有重复问题被真实适配证明后，才扩展 manifest 和 Runtime 能力。

## 13. 架构决策结论

- Provider 与 Runtime 多对多组合：采用。
- 第一阶段不引入容器 Runtime：采用。
- Native 和 External 先迁移，Wrapper 先定义契约：采用。
- Core 统一管理 grant、resource、secret 和 operation：采用。
- 外部服务不纳入市场包安装链：保留。
- 旧 API 兼容迁移，不一次性删除旧表和旧函数：采用。
