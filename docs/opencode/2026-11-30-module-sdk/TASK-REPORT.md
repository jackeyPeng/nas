# Task Report — Module SDK / Service Hosting, Phase 1 实现

> 分支：`feat/module-sdk-service-hosting`（worktree `/home/jacky/soft/nas-module-sdk`）
> 对应设计/计划文档：`docs/superpowers/specs/2026-11-30-module-sdk-service-hosting-design.md`、`docs/superpowers/plans/2026-11-30-module-sdk-service-hosting.md`（均已按本次三项 override 修订，修订说明见文档内 "2026-11-30 修订" 段落）。
> 本报告只记录**实现阶段**的产出；设计阶段的讨论见 `TASK-REPORT-DESIGN.md`。

## 三项 Override（相对原计划文档的偏差，均已写入设计/计划文档）

1. **不扩展 `common.Module`**：原计划曾打算直接在 `Module` 接口上加方法。本次严格保持 `Module`（仅 `RegisterRoutes`）字节级不变，新增独立的 `LifecycleModule` 接口承载生命周期能力，通过 `WrapLegacy` 做适配桥接。
2. **必须接入 `main.go` 并有真实 smoke test**：原计划 Phase 1 "不动 main.go"。本次要求示例模块必须通过 `common.Registry` 真实挂载到生产 `main()` 的 `mux` 上，并有一个基于 `httptest` 的集成测试覆盖这条接线路径。
3. **示例服务不用 chrony，只用 fake executor**：Phase 1 不执行任何真实 `systemctl`/`apt` 命令，`examplemodule` 的"受管服务"完全建立在注入的 `ServiceExecutor` 接口之上；`serviceUnitName = "nas-examplemodule-demo"` 是一个虚构常量，仅用于测试断言，从未传给真实系统命令。验收不再要求 Debian 实机 chrony 验证，只要求 build/test/vet/i18n 全绿。

## 开发方式

严格 TDD：每个文件先写失败测试，再写最小实现使其通过，逐步推进（`module_test.go` → `module.go` → `registry_test.go` → `registry.go` → `service_test.go` → `service.go` → `examplemodule/service_test.go` → `examplemodule/service.go` → `examplemodule_test.go` → `examplemodule.go` → `noop_executor.go` → `main_test.go` → `main.go`）。所有系统交互均通过注入的 fake/executor，没有一次真实 shell/systemctl 调用。

## 文件清单

### 新增

| 文件 | 行数 | 说明 |
|---|---|---|
| `web/common/registry.go` | 100 | `Registry`：模块注册、`InitAll`/`RoutesAll`/`RunMigrationsAll`/`HealthSnapshot`/`Capabilities`，重名 `Register` panic |
| `web/common/registry_test.go` | 179 | 对应测试（含 `fakeLifecycleModule` 测试替身） |
| `web/common/service.go` | 62 | `ManagedService` 接口 + `ServiceRegistry`，重名 panic、`Get`/`List`/`HealthSnapshot` |
| `web/common/service_test.go` | 74 | 对应测试（含 `fakeManagedService` 测试替身） |
| `web/modules/examplemodule/examplemodule.go` | 68 | `Module` 结构体，实现 `common.LifecycleModule`；注册 `/api/examplemodule/status` 只读接口 |
| `web/modules/examplemodule/examplemodule_test.go` | 126 | 对应测试，含 httptest 对 `handleStatus` 的 JSON 响应断言 |
| `web/modules/examplemodule/service.go` | 66 | `serviceUnitName` 常量 + `ServiceExecutor` 接口 + `exampleService`（实现 `common.ManagedService`） |
| `web/modules/examplemodule/service_test.go` | 158 | 对应测试（含 `fakeExecutor` 测试替身，表驱动覆盖 ready/health/uninstall 等分支） |
| `web/modules/examplemodule/noop_executor.go` | 20 | `NewNoopExecutor()`：零副作用的确定性假执行器，`main.go` 生产接线唯一使用的实现 |
| `docs/MODULE-SDK.md` | 187 | 中英双语：`Module` vs `LifecycleModule` 两套接口模型、`WrapLegacy`、如何写新 `LifecycleModule`、`Registry` 语义、Phase 1 接线现状 |
| `docs/SERVICE-HOSTING.md` | 159 | 中英双语：`ManagedService` 的能力边界、两条安全约束（`UnitName()`/`ConfigPaths()` 必须是编译期常量）、`ServiceRegistry` 与模块 `Registry` 的区别、fake executor 模式说明 |

### 修改

| 文件 | diff | 说明 |
|---|---|---|
| `web/common/module.go` | +90 行 | `Module` 接口原样保留；追加 `LifecycleModule`、`InitContext`、`HealthStatus`（+ 4 个常量）、`Migration`、`CapabilityLevel`（+ 4 个常量）、`Capabilities`、`LegacyRegisterFunc`、`legacyModule`、`WrapLegacy` |
| `web/common/module_test.go` | +74 行 | 原有 `mockModule`/`TestModuleInterface` 未改动；追加 `TestWrapLegacy_RoutesDelegates`、`TestWrapLegacy_HealthUnknown`、`TestWrapLegacy_CapabilitiesPassthrough`、`TestWrapLegacy_SatisfiesLifecycleModule` |
| `web/main.go` | +23 行（含 1 处 gofmt 自动重排的 import 顺序，无功能变化） | 新增 `examplemodule` import；新增 `registerExampleModuleSDK(mux *http.ServeMux, dataDir string)` 辅助函数；在 `main()` 现有 23 个裸函数 `RegisterRoutes` 调用之后、"Serve frontend" 之前调用该函数 |
| `web/main_test.go` | +38 行 | 新增 `TestRegisterExampleModuleSDK_RealWiringServesStatus`：构造真实 mux，走 `registerExampleModuleSDK`，httptest 请求 `/api/examplemodule/status`，断言 200 + JSON 字段 `name == "examplemodule-demo"` |

未改动：现有 23 个业务模块、`base`、`apps`、前端、sudoers、`web/common/services.go`（复数，既有的 systemctl 白名单文件，与新建的单数 `service.go` 无关、无合并）。

## 验证结果（全部在本次会话中重新执行，非历史记录）

### 1. `cd web && GOSUMDB=off go build ./...`
```
(no output — exit 0)
```

### 2. `cd web && GOSUMDB=off go test ./... -count=1`
```
ok  	nas-panel	0.237s
ok  	nas-panel/common	10.388s
ok  	nas-panel/modules/ai	28.554s
ok  	nas-panel/modules/apps	27.459s
ok  	nas-panel/modules/backup	0.454s
ok  	nas-panel/modules/base	13.727s
ok  	nas-panel/modules/config	0.005s
ok  	nas-panel/modules/dashboard	0.005s
ok  	nas-panel/modules/diagnostics	0.006s
ok  	nas-panel/modules/diskmgmt	15.945s
ok  	nas-panel/modules/events	1.141s
ok  	nas-panel/modules/examplemodule	0.013s
ok  	nas-panel/modules/filemgmt	2.102s
ok  	nas-panel/modules/firewall	0.046s
?   	nas-panel/modules/hardware	[no test files]
ok  	nas-panel/modules/health	2.158s
ok  	nas-panel/modules/logs	0.054s
ok  	nas-panel/modules/monitor	0.037s
ok  	nas-panel/modules/notifications	3.777s
ok  	nas-panel/modules/rclone	0.072s
ok  	nas-panel/modules/services	0.005s
?   	nas-panel/modules/storage	[no test files]
ok  	nas-panel/modules/system	1.103s
ok  	nas-panel/modules/tasks	12.302s
ok  	nas-panel/modules/triggers	14.545s
?   	nas-panel/modules/update	[no test files]
ok  	nas-panel/modules/users	0.674s
ok  	nas-panel/modules/vault	4.246s
ok  	nas-panel/modules/version	0.005s
```
全部通过，包括新增的 `nas-panel/modules/examplemodule`。

### 3. `cd web && GOSUMDB=off go vet ./...`
```
(no output — exit 0)
```

### 4. `python3 scripts/check-i18n.py`（repo 根目录）
```
📖 zh-CN.json: 1532 keys
   en-US.json: 1532 keys

✅ 所有语言包 key 一致！
```

### 5. 本次新增测试逐条运行（`common` 包）
```
=== RUN   TestModuleInterface
--- PASS: TestModuleInterface (0.00s)
=== RUN   TestWrapLegacy_RoutesDelegates
--- PASS: TestWrapLegacy_RoutesDelegates (0.00s)
=== RUN   TestWrapLegacy_HealthUnknown
--- PASS: TestWrapLegacy_HealthUnknown (0.00s)
=== RUN   TestWrapLegacy_CapabilitiesPassthrough
--- PASS: TestWrapLegacy_CapabilitiesPassthrough (0.00s)
=== RUN   TestWrapLegacy_SatisfiesLifecycleModule
--- PASS: TestWrapLegacy_SatisfiesLifecycleModule (0.00s)
=== RUN   TestRegistry_RegisterDuplicatePanics
--- PASS: TestRegistry_RegisterDuplicatePanics (0.00s)
=== RUN   TestRegistry_InitAllOrderAndContinueOnFailure
--- PASS: TestRegistry_InitAllOrderAndContinueOnFailure (0.00s)
=== RUN   TestRegistry_RoutesAll
--- PASS: TestRegistry_RoutesAll (0.00s)
=== RUN   TestRegistry_RunMigrationsAll_ScopedFailure
--- PASS: TestRegistry_RunMigrationsAll_ScopedFailure (0.00s)
=== RUN   TestRegistry_HealthSnapshotAndCapabilities
--- PASS: TestRegistry_HealthSnapshotAndCapabilities (0.00s)
=== RUN   TestServiceRegistry_RegisterDuplicatePanics
--- PASS: TestServiceRegistry_RegisterDuplicatePanics (0.00s)
=== RUN   TestServiceRegistry_GetListHealthSnapshot
--- PASS: TestServiceRegistry_GetListHealthSnapshot (0.00s)
PASS
ok  	nas-panel/common	0.015s
```

### 6. `examplemodule` 包逐条运行
```
=== RUN   TestModule_ImplementsLifecycleModule
--- PASS: TestModule_ImplementsLifecycleModule (0.00s)
=== RUN   TestModule_Name
--- PASS: TestModule_Name (0.00s)
=== RUN   TestModule_Init_NoopSuccess
--- PASS: TestModule_Init_NoopSuccess (0.00s)
=== RUN   TestModule_Capabilities_DeclaresManagedService
--- PASS: TestModule_Capabilities_DeclaresManagedService (0.00s)
=== RUN   TestModule_Migrations_RunsNoop
--- PASS: TestModule_Migrations_RunsNoop (0.00s)
=== RUN   TestModule_Health_DelegatesToService
--- PASS: TestModule_Health_DelegatesToService (0.00s)
=== RUN   TestModule_HandleStatus_ReturnsJSON
--- PASS: TestModule_HandleStatus_ReturnsJSON (0.00s)
=== RUN   TestNewNoopExecutor_IsDeterministicFake
--- PASS: TestNewNoopExecutor_IsDeterministicFake (0.00s)
=== RUN   TestExampleService_UnitNameIsConstant
--- PASS: TestExampleService_UnitNameIsConstant (0.00s)
=== RUN   TestExampleService_Ready_RequiresInstalledEnabledActive
    --- PASS: TestExampleService_Ready_RequiresInstalledEnabledActive/all_ready (0.00s)
    --- PASS: TestExampleService_Ready_RequiresInstalledEnabledActive/not_installed (0.00s)
    --- PASS: TestExampleService_Ready_RequiresInstalledEnabledActive/not_active (0.00s)
    --- PASS: TestExampleService_Ready_RequiresInstalledEnabledActive/not_enabled (0.00s)
--- PASS: TestExampleService_Ready_RequiresInstalledEnabledActive (0.00s)
=== RUN   TestExampleService_HealthCheck_ReflectsActiveState
--- PASS: TestExampleService_HealthCheck_ReflectsActiveState (0.00s)
=== RUN   TestExampleService_Uninstall_DisablesButDoesNotRemove
--- PASS: TestExampleService_Uninstall_DisablesButDoesNotRemove (0.00s)
=== RUN   TestExampleService_InstallEnableDisable_DelegateToExecutorWithFixedUnit
--- PASS: TestExampleService_InstallEnableDisable_DelegateToExecutorWithFixedUnit (0.00s)
=== RUN   TestExampleService_ConfigPathsIsConstant
--- PASS: TestExampleService_ConfigPathsIsConstant (0.00s)
=== RUN   TestExampleService_ImplementsManagedService
--- PASS: TestExampleService_ImplementsManagedService (0.00s)
PASS
ok  	nas-panel/modules/examplemodule	0.013s
```

### 7. `main.go` 真实接线 smoke test
```
=== RUN   TestRegisterExampleModuleSDK_RealWiringServesStatus
--- PASS: TestRegisterExampleModuleSDK_RealWiringServesStatus (0.00s)
PASS
ok  	nas-panel	0.007s
```
该测试调用的是生产代码路径 `registerExampleModuleSDK`（`main()` 内部实际调用的同一个函数），证明示例模块确实通过 `common.Registry` 挂载到了真实 `mux` 上并能响应 HTTP 请求。

### 8. 架构边界测试（确认未触碰白名单）
```
=== RUN   TestArchBoundaries
--- PASS: TestArchBoundaries (0.23s)
PASS
ok  	nas-panel	0.254s
```
`git diff --stat web/arch_boundary_test.go` 为空，未修改该文件或其白名单。

### 9. gofmt 检查（仅对本任务新建/修改的文件）
```bash
$ gofmt -l common/module.go common/module_test.go common/registry.go common/registry_test.go \
    common/service.go common/service_test.go modules/examplemodule/*.go main.go main_test.go
(no output — exit 0)
```
全部符合 gofmt 标准。（仓库里其它历史文件如 `common/sudo.go`、`modules/ai/*` 等存在既有 gofmt 问题，与本任务无关，未触碰、未修复。）

### 10. 工作区状态确认（未 add/commit/push）
```
$ git status --short
 M web/common/module.go
 M web/common/module_test.go
 M web/main.go
 M web/main_test.go
?? TASK-REPORT-DESIGN.md
?? docs/MODULE-SDK.md
?? docs/SERVICE-HOSTING.md
?? docs/superpowers/
?? web/common/registry.go
?? web/common/registry_test.go
?? web/common/service.go
?? web/common/service_test.go
?? web/modules/examplemodule/
```
全部为工作区改动，没有任何文件被 `git add`，没有提交，没有推送。

## 未完成 / 有意不做的事项（均为 Phase 1 范围内的既定边界，非缺陷）

1. **没有生产态 `ServiceExecutor` 实现**：`examplemodule` 在 `main.go` 中永远使用 `NewNoopExecutor()`，不存在任何会执行真实 `systemctl`/`apt` 命令的实现。这是本次 override #3 的直接结果——Phase 1 故意不碰真实系统服务。
2. **现有 23 个业务模块未迁移到 `LifecycleModule`**：`Module` 接口和既有裸函数 `RegisterRoutes` 模式完全未改动，`WrapLegacy` 存在但未在 `main.go` 中实际用于包装任何现有模块（只在 `module_test.go` 里做单元测试）。迁移现有模块超出 Phase 1 范围。
3. **`examplemodule` 没有前端/UI**：只有一个只读 JSON 状态接口 `/api/examplemodule/status`，没有对应的 Alpine.js 页面或导航入口。按要求本任务不改前端。
4. **没有真实数据库迁移逻辑**：`Migrations()` 返回的 `Migration` 在 `examplemodule` 里是 no-op（仅用于验证 `Registry.RunMigrationsAll` 的编排逻辑），没有实际建表/建索引的 SQL。
5. **未在 Debian 13 实机验证**：原计划里 chrony 相关的实机验收清单已在计划文档中删除（override #3），本次验证只覆盖 build/test/vet/i18n-check/arch-boundary，没有在真实 NAS 硬件上跑过。

以上 5 项均在设计/计划文档的 "Phase 1 不做" 范围内，不是遗漏。

---

## 2026-11-30 补充：4 项问题修复（本次会话）

> 承接上面的 Phase 1 实现，本节记录对 code review 发现的 4 个问题的修复。严格 TDD：每个修复均先确认现状/写测试，再改最小实现。未触碰 `base`、`apps`、前端、sudoers；`Module`/`LifecycleModule` 两个接口定义字节级未改动。未执行任何 `git add`/commit/push。

### 问题 1：`Registry.Register` / `ServiceRegistry.Register` 缺少标识符格式校验

**现状**：`web/common/registry.go` 注释里早已声明 name 必须满足 `^[a-z][a-z0-9_]{1,31}$`，但 `Register` 从未真正校验；`ServiceRegistry.Register`（`web/common/service.go`）同样没有校验；`nil` 模块/服务传入也不会显式 panic（会在后续调用 `.Name()` 时产生不清晰的 nil-pointer panic）；`ServiceRegistry.List()` 的返回顺序取决于内部 map 遍历，非确定。

**修复**：
- `web/common/registry.go` 新增 `identifierPattern` 正则 + `validateIdentifier(kind, name string)` 共享校验函数。`Registry.Register`：先判断 `m == nil` 显式 panic，再调用 `validateIdentifier("module", name)`，最后保留原有重名 panic。
- `web/common/service.go` 的 `ServiceRegistry.Register` 复用同一个 `validateIdentifier("service", name)`：同样先判断 nil 显式 panic，再校验格式，再判断重名。`List()` 改为先收集后用 `sort.Slice` 按 `Name()` 升序排序再返回（新增 `sort` 包 import）。
- 修正了两个文件里历史测试 fixture 中恰好不合法的名字（如 `"a"`、`"b"`、`"svc-a"`、`"svc-b"` 改为 `"module_a"`/`"module_b"`/`"svc_a"`/`"svc_b"`），这些 fixture 本身不是在测校验功能，只是误用了现在变成非法的名字。

**新增测试**（`web/common/registry_test.go`）：
- `TestRegistry_RegisterNilModulePanics`
- `TestRegistry_RegisterInvalidNamePanics`（8 个子用例：空、1 字符、大写、数字开头、下划线开头、含连字符、含空格、33 字符超长）
- `TestRegistry_RegisterValidNameBoundaries`（5 个边界合法用例：2 字符最短、数字非首位、含下划线、31 字符、32 字符最长）

**新增测试**（`web/common/service_test.go`）：
- `TestServiceRegistry_RegisterNilServicePanics`
- `TestServiceRegistry_RegisterInvalidNamePanics`（6 个子用例）
- `TestServiceRegistry_List_SortedByName`（+ 辅助函数 `namesOf`）

**已知范围边界**：`examplemodule` 的 `exampleService.Name()` 返回 `"examplemodule-demo"`（含连字符，若真的传进 `common.ServiceRegistry.Register` 会触发新校验 panic）。经 grep 确认全仓库没有任何地方把这个 service 真正注册进 `common.ServiceRegistry`（`main.go` 只用它验证 `LifecycleModule`/`ManagedService` 接口形状，没有创建 `ServiceRegistry` 实例），因此不受影响，未改动 `exampleService.Name()`——这超出本次 4 项修复范围。

### 问题 2：`registerExampleModuleSDK` 忽略 `InitAll` 的失败结果

**现状**：`web/main.go` 原来的 `registerExampleModuleSDK` 调用 `moduleRegistry.InitAll(...)` 后完全丢弃返回的 `[]common.InitResult`，不管 `Init` 是否失败都无条件调用 `RoutesAll`——如果模块 Init 失败，它的路由仍然会被注册并对外提供服务，等于假装一个未初始化成功的模块可用。

**修复**：
- `registerExampleModuleSDK(mux *http.ServeMux, dataDir string)` 签名改为返回 `error`。
- 新增 `initAndRouteModuleSDK(moduleRegistry *common.Registry, mux *http.ServeMux, dataDir string) error`：调用 `InitAll`，遍历 `[]common.InitResult`，任何 `Err != nil` 都用 `log.Printf("ERROR: ...")` 清晰记录模块名与错误；只要有一个模块失败，整批都不调用 `RoutesAll`，返回汇总错误；全部成功才调用 `RoutesAll` 并返回 `nil`。`registerExampleModuleSDK` 内部委托给它，便于单测直接注入失败的 `LifecycleModule` 而不依赖 `examplemodule` 本身是否能失败。
- `main()` 调用处改为：
  ```go
  if err := registerExampleModuleSDK(mux, dataDir); err != nil {
      log.Printf("WARNING: module SDK registration failed: %v", err)
  }
  ```
  对齐既有的 `tasks.InitTasks`/`notifications.InitNotifications`/`apps.InitApps` 等启动策略：失败只告警、不 fatal、不阻塞面板启动，也绝不假装模块可用。

**新增测试**（`web/main_test.go`）：
- `failingLifecycleModule`：测试专用 `common.LifecycleModule` 假实现，`Init` 可配置为返回任意 error，`Routes` 被调用时设置 `routed = true` 供断言。
- `TestInitAndRouteModuleSDK_InitFailureBlocksRoutes`：注册一个 `Init` 恒定失败的假模块，断言 `initAndRouteModuleSDK` 返回非 nil error，断言 `Routes` 从未被调用（`routed == false`），并额外用 httptest 命中 `/api/examplemodule/status` 断言 404（确认路由确实没被注册，不是只检查内部标志位）。
- `TestInitAndRouteModuleSDK_InitSuccessRegistersRoutes`：对照组，`Init` 成功时必须正常调用 `Routes`。
- `TestRegisterExampleModuleSDK_RealWiringServesStatus`（既有测试，本次更新）：补充断言 `registerExampleModuleSDK` 返回值为 `nil`（因为签名变了）。

### 问题 3：`/api/examplemodule/status` 未挂鉴权

**现状**：`web/modules/examplemodule/examplemodule.go` 的 `Routes` 直接 `mux.HandleFunc("/api/examplemodule/status", m.handleStatus)`，未经 `common.AuthMiddleware` 包装，任何未登录的请求都能拿到该模块的状态信息。

**修复**：改为 `mux.HandleFunc("/api/examplemodule/status", common.AuthMiddleware(m.handleStatus))`，与 `web/modules/health/health.go`、`web/modules/events/events.go` 等现有模块的鉴权接线方式一致。

**新增/更新测试**：
- `web/modules/examplemodule/examplemodule_test.go` 的 `TestModule_HandleStatus_ReturnsJSON`（既有测试）：更新为先 `common.InitAuth(...)` + `common.CreateToken(...)`，请求带 `Authorization: Bearer <token>`，这是要求的"真实烟雾测试、初始化 common 鉴权并发送 Bearer token"。
- 新增 `TestModule_HandleStatus_RequiresAuth`：两个子用例（不带 `Authorization` 头、带无效 token），均断言 401。
- `web/main_test.go` 新增 `TestRegisterExampleModuleSDK_RequiresAuth`：经真实 `main.go` 接线路径（`registerExampleModuleSDK`），不带 token 请求 `/api/examplemodule/status`，断言 401——证明鉴权在生产接线路径上也生效，不只是在模块内部单测里生效。
- `TestRegisterExampleModuleSDK_RealWiringServesStatus`（既有测试）同步更新为携带有效 Bearer token。

### 问题 4：验证

#### `cd web && GOSUMDB=off go build ./...`
```
(no output — exit 0)
```

#### `cd web && GOSUMDB=off go test ./... -count=1`
```
ok  	nas-panel	0.367s
ok  	nas-panel/common	9.401s
ok  	nas-panel/modules/ai	23.033s
ok  	nas-panel/modules/apps	27.880s
ok  	nas-panel/modules/backup	0.275s
ok  	nas-panel/modules/base	13.743s
ok  	nas-panel/modules/config	0.005s
ok  	nas-panel/modules/dashboard	0.006s
ok  	nas-panel/modules/diagnostics	0.006s
ok  	nas-panel/modules/diskmgmt	12.343s
ok  	nas-panel/modules/events	1.201s
ok  	nas-panel/modules/examplemodule	0.006s
ok  	nas-panel/modules/filemgmt	1.209s
ok  	nas-panel/modules/firewall	0.011s
?   	nas-panel/modules/hardware	[no test files]
ok  	nas-panel/modules/health	1.108s
ok  	nas-panel/modules/logs	0.006s
ok  	nas-panel/modules/monitor	0.039s
ok  	nas-panel/modules/notifications	3.626s
ok  	nas-panel/modules/rclone	0.072s
ok  	nas-panel/modules/services	0.006s
?   	nas-panel/modules/storage	[no test files]
ok  	nas-panel/modules/system	1.052s
ok  	nas-panel/modules/tasks	12.457s
ok  	nas-panel/modules/triggers	14.513s
?   	nas-panel/modules/update	[no test files]
ok  	nas-panel/modules/users	0.334s
ok  	nas-panel/modules/vault	4.414s
ok  	nas-panel/modules/version	0.005s
```
全部通过（repo 全量，不只是改动涉及的包）。

#### `cd web && GOSUMDB=off go vet ./...`
```
(no output — exit 0)
```

#### `python3 scripts/check-i18n.py`（repo 根目录）
```
📖 zh-CN.json: 1532 keys
   en-US.json: 1532 keys

✅ 所有语言包 key 一致！
```
本次会话未新增任何前端文案，该检查仅作回归确认。

#### 本次新增/改动测试逐条运行
```
--- PASS: TestRegisterExampleModuleSDK_RealWiringServesStatus (0.00s)
--- PASS: TestRegisterExampleModuleSDK_RequiresAuth (0.00s)
--- PASS: TestInitAndRouteModuleSDK_InitFailureBlocksRoutes (0.00s)
    (日志: ERROR: module "examplemodule" init failed, its routes will NOT be registered: boom)
--- PASS: TestInitAndRouteModuleSDK_InitSuccessRegistersRoutes (0.00s)
ok  	nas-panel	0.012s

--- PASS: TestRegistry_RegisterDuplicatePanics (0.00s)
--- PASS: TestRegistry_RegisterNilModulePanics (0.00s)
--- PASS: TestRegistry_RegisterInvalidNamePanics (0.00s)  [8 subtests all PASS]
--- PASS: TestRegistry_RegisterValidNameBoundaries (0.00s)  [5 subtests all PASS]
--- PASS: TestServiceRegistry_RegisterDuplicatePanics (0.00s)
--- PASS: TestServiceRegistry_RegisterNilServicePanics (0.00s)
--- PASS: TestServiceRegistry_RegisterInvalidNamePanics (0.00s)  [6 subtests all PASS]
--- PASS: TestServiceRegistry_List_SortedByName (0.00s)
--- PASS: TestServiceRegistry_GetListHealthSnapshot (0.00s)
ok  	nas-panel/common	0.007s

--- PASS: TestModule_HandleStatus_ReturnsJSON (0.00s)
--- PASS: TestModule_HandleStatus_RequiresAuth (0.00s)  [2 subtests: no header, invalid token — both PASS]
ok  	nas-panel/modules/examplemodule	0.010s
```

#### 架构边界测试（确认未破坏既有白名单约束）
```
=== RUN   TestArchBoundaries
--- PASS: TestArchBoundaries (0.01s)
PASS
ok  	nas-panel	0.014s
```
`web/arch_boundary_test.go` 本次未改动。

#### gofmt 检查（本次会话touch 到的全部文件）
```bash
$ gofmt -l main.go main_test.go common/registry.go common/registry_test.go \
    common/service.go common/service_test.go \
    modules/examplemodule/examplemodule.go modules/examplemodule/examplemodule_test.go \
    modules/examplemodule/service.go modules/examplemodule/service_test.go
```
首次运行 `main_test.go`、`common/registry_test.go` 有格式问题，已用 `gofmt -w` 修正；修正后再次运行上述命令，无输出（exit 0），全部符合标准。

#### 工作区状态确认（未 add/commit/push）
```
$ git status --short
 M web/common/module.go
 M web/common/module_test.go
 M web/main.go
 M web/main_test.go
?? TASK-REPORT-DESIGN.md
?? TASK-REPORT-IMPLEMENTATION.md
?? docs/MODULE-SDK.md
?? docs/SERVICE-HOSTING.md
?? docs/superpowers/
?? web/common/registry.go
?? web/common/registry_test.go
?? web/common/service.go
?? web/common/service_test.go
?? web/modules/examplemodule/
```
`web/common/module.go`/`module_test.go` 的改动是上一阶段（Phase 1 首次实现）遗留的未提交改动，本次会话未再触碰这两个文件。`web/main.go`/`main_test.go` 是本次会话新增的修改。所有改动仍是未暂存（unstaged）的工作区修改，没有 `git add`，没有 commit，没有 push。

### 本次会话改动文件清单

| 文件 | 改动类型 | 说明 |
|---|---|---|
| `web/common/registry.go` | 修改 | 新增 `identifierPattern`、`validateIdentifier`；`Register` 增加 nil/格式校验（问题1） |
| `web/common/registry_test.go` | 修改 | 新增 3 个测试函数（含子测试）；修正 2 处历史 fixture 的非法名字（问题1） |
| `web/common/service.go` | 修改 | `Register` 复用 `validateIdentifier` 增加 nil/格式校验；`List()` 按 name 排序（问题1） |
| `web/common/service_test.go` | 修改 | 新增 3 个测试函数（含子测试、辅助函数 `namesOf`）；修正历史 fixture 的非法名字（问题1） |
| `web/main.go` | 修改 | `registerExampleModuleSDK` 返回 `error`；新增 `initAndRouteModuleSDK` 承载"失败则不注册路由"逻辑；`main()` 调用处改为 `if err := ...; err != nil { log.Printf("WARNING: ...") }`（问题2） |
| `web/main_test.go` | 修改 | 更新既有烟雾测试加 Bearer token 与错误值断言；新增 `failingLifecycleModule` 测试替身、`TestRegisterExampleModuleSDK_RequiresAuth`、`TestInitAndRouteModuleSDK_InitFailureBlocksRoutes`、`TestInitAndRouteModuleSDK_InitSuccessRegistersRoutes`（问题2、问题3） |
| `web/modules/examplemodule/examplemodule.go` | 修改 | `Routes` 里 `/api/examplemodule/status` 挂 `common.AuthMiddleware`（问题3） |
| `web/modules/examplemodule/examplemodule_test.go` | 修改 | 更新 `TestModule_HandleStatus_ReturnsJSON` 加鉴权；新增 `TestModule_HandleStatus_RequiresAuth`（问题3） |

未改动：`base`、`apps`、前端（`web/frontend/`）、sudoers、`Module`/`LifecycleModule` 接口定义本身（`web/common/module.go` 未在本次会话中再次修改）。
