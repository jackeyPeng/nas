# Module SDK 使用指南 / Module SDK Guide

> 面向往 `web/modules/` 下写新模块的开发者。描述 Phase 1 落地的
> `common.LifecycleModule` 接口、`common.Registry` 编排层，以及它与现有
> 裸函数模块（`common.Module`）的关系。
>
> Audience: developers adding a new module under `web/modules/`. Describes
> the Phase 1 `common.LifecycleModule` interface, the `common.Registry`
> orchestration layer, and how it relates to the existing bare-function
> modules (`common.Module`).
>
> 对应设计文档：`docs/superpowers/specs/2026-11-30-module-sdk-service-hosting-design.md`
> 对应实施计划：`docs/superpowers/plans/2026-11-30-module-sdk-service-hosting.md`

---

## 1. 两个接口，不是一个 / Two interfaces, not one

本仓库现在同时存在两个模块接口，**互不修改对方**：

| 接口 | 文件 | 方法 | 现有实现者 |
|---|---|---|---|
| `common.Module` | `web/common/module.go` | `RegisterRoutes(mux *http.ServeMux)` | 23 个现有业务模块（`dashboard`、`storage`、`users` 等），均以裸函数 `RegisterRoutes` 形态存在，**不是**结构体方法 |
| `common.LifecycleModule` | `web/common/module.go` | `Name()`、`Init(InitContext) error`、`Routes(*http.ServeMux)`、`Migrations() []Migration`、`Health() HealthStatus`、`Capabilities() Capabilities` | `web/modules/examplemodule`（Phase 1 唯一实现） |

The repo now has two module interfaces that **never modify each other**:
`common.Module` (the pre-existing single-method `RegisterRoutes` contract,
implemented by all 23 existing feature modules as bare functions) and the new
`common.LifecycleModule` (full lifecycle semantics: `Name`/`Init`/`Routes`/
`Migrations`/`Health`/`Capabilities`), implemented so far only by the
`examplemodule` reference module.

**为什么不直接扩展 `Module`**：`Module` 只有一个方法，零历史实现者需要同
时实现五个新方法才能继续编译。一次性在原地加方法，diff 审查时很容易漏看
"这个接口悄悄多了语义"；新增一个并列接口，旧代码连 import 都不用动，新
语义只出现在选择接入它的模块里。

Why not extend `Module` in place: a silent addition of five new methods to an
existing single-method interface is easy to miss in review. A parallel
interface makes the new lifecycle semantics opt-in and visible in the diff of
whichever module chooses to adopt it; existing modules need zero changes.

## 2. 现有模块怎么接入新语义：`WrapLegacy` / Adapting existing modules: `WrapLegacy`

现有 23 个模块**不要求**迁移到 `LifecycleModule`。如果某个场景需要把一个
裸函数模块放进 `common.Registry`（例如统一做健康巡检展示），用
`WrapLegacy` 包一层：

```go
lm := common.WrapLegacy("dashboard", dashboard.RegisterRoutes, common.Capabilities{
    Level: common.CapReadSystem,
})
```

`WrapLegacy` 返回 `LifecycleModule`（不是 `Module`）。包装后的
`Init`/`Migrations` 是 no-op 成功；`Health()` 固定返回
`common.HealthUnknown`——legacy 模块没有标准化的健康探测逻辑，这里**不
伪造**一个"健康"状态。

Existing modules are not required to migrate. `WrapLegacy(name, fn, caps)`
wraps a bare `RegisterRoutes` function into a `LifecycleModule` for cases
where you need it inside a `Registry` (e.g. a unified health dashboard).
`Init`/`Migrations` are no-op successes; `Health()` always returns
`HealthUnknown` — legacy modules have no standardized health probe, and this
deliberately does not fabricate a "healthy" status.

`WrapLegacyWithMeta(name, fn, caps, meta)` additionally attaches a static
`ModuleMeta` (see section 4.1), so the wrapped module also satisfies
`MetaProvider`.

## 4. 可选元数据接口与 `/api/modules` / Optional metadata & `/api/modules`

### 4.1 `MetaProvider` / `ModuleMeta`

`LifecycleModule` 的六个必备方法之外，还有一个**可选**接口：

```go
type ModuleMeta struct {
    Page     string   // 前端路由页标识；空则 Registry 汇总时回落 Name()
    LabelKey string   // i18n key（如 nav.health）；无导航入口的模块可为空
    Icon     string   // 导航图标（emoji）
    Group    string   // 导航分组（overview/toolbox/...）；空则 "main"
    Order    int      // 组内排序
    Editions []string // 可见档位；nil/空 = 全档可见；比较大小写不敏感
}

type MetaProvider interface{ Meta() ModuleMeta }
```

`Registry.Register` 时检测 `MetaProvider`；实现了就把 `Meta()` 存进注册表，
没实现按零值 `ModuleMeta{}` 处理（等价于"全档可见、Group=main、Page=Name"）。

### 4.2 `Registry.ModuleInfos(edition)` 与 `GET /api/modules`

`ModuleInfos(edition string) []ModuleInfo` 汇总注册表元数据：

- 档位过滤：`Editions` nil/空 = 两档可见；非空时逐项大小写不敏感比较；
  `edition` 入参沿用 edition.go 归一化（`home`→`nas`、`server`→`hub`），
  未知/非法值按 `nas` 处理（fail-closed）。
- 缺省：`Page` 空 → `Name()`；`Group` 空 → `"main"`。
- 排序：`Group` 升序 → `Order` 升序 → `Name` 升序。
- `Capabilities`/`Health` 取模块自身返回值（legacy 包装为 `HealthUnknown`）。

`GET /api/modules`（鉴权，GET-only，非 GET 返回 405）返回：

```json
{
  "edition": "nas",
  "modules": [
    {
      "name": "vault",
      "page": "vault",
      "label_key": "nav.vault",
      "icon": "🔐",
      "group": "toolbox",
      "order": 30,
      "capabilities": {"level": 1, "managed_services": ["..."]},
      "health": {"status": "unknown", "detail": "", "checked_at": "0001-01-01T00:00:00Z"}
    }
  ]
}
```

只包含注册进 `common.Registry` 的模块的当前档位可见条目；apps/base
（档位裁剪走 `registerHubRoutes`）不在其中。首批接入注册表的模块：
`version`、`hardware`、`health`、`vault`、`examplemodule`。

### 4.3 健康项贡献接口（预留）

`common.HealthItem`（`ID int` / `Category` / `Name` / `Description` /
`Check func() (status, detail string)`）与 `HealthItemProvider`
（`HealthItems() []HealthItem`）**已定义但当前没有任何实现者**。健康注册表
的条目 ID（1..46）保持现状不重排；等首批真实贡献者落地时再接入聚合。

## 5. 写一个新的 `LifecycleModule` / Writing a new `LifecycleModule`

参照 `web/modules/examplemodule/examplemodule.go`。最小骨架：

```go
package mymodule

type Module struct{ /* 依赖通过构造函数注入 */ }

func New(/* deps */) *Module { return &Module{} }

func (m *Module) Name() string { return "mymodule" } // ^[a-z][a-z0-9_]{1,31}$，不允许连字符

func (m *Module) Init(ctx common.InitContext) error {
    // 启动期一次性初始化，不在这里注册路由
    return nil
}

func (m *Module) Routes(mux *http.ServeMux) {
    mux.HandleFunc("/api/mymodule/status", m.handleStatus)
}

func (m *Module) Migrations() []common.Migration { return nil } // 无需求返回 nil

func (m *Module) Health() common.HealthStatus {
    return common.HealthStatus{Status: common.HealthHealthy}
}

func (m *Module) Capabilities() common.Capabilities {
    return common.Capabilities{Level: common.CapReadSystem}
}
```

See `web/modules/examplemodule/examplemodule.go` for the full reference
implementation.

### 3.1 `Capabilities` 是自报声明，Phase 1 不做运行期强制 / self-declared, not enforced at runtime in Phase 1

`CapabilityLevel`（`CapNone` / `CapReadSystem` / `CapManageOwnService` /
`CapManageSystem`）目前只是模块对自己能力的静态声明，供 `Registry.Capabilities()`
汇总展示；Phase 1 没有任何代码基于这个值做权限拦截。不要依赖它做访问控制。

`CapabilityLevel` is currently a self-declared, informational-only value
aggregated by `Registry.Capabilities()`. Nothing in Phase 1 enforces it at
runtime — do not rely on it for access control.

### 3.2 `Init` 失败不会卡死面板启动 / an `Init` failure never blocks panel startup

`Registry.InitAll` 按注册顺序调用每个模块的 `Init`，某个模块失败不会中止
其它模块的 `Init`（返回的 `[]InitResult` 里能看到哪个模块失败、什么错误）。
`RunMigrationsAll` 同理：某个模块某条迁移失败，该模块后续迁移跳过，但不
影响其它模块。

`Registry.InitAll` calls every module's `Init` in registration order; one
failure never aborts the rest (inspect the returned `[]InitResult`).
`RunMigrationsAll` behaves the same way at the migration level: a failure
skips the rest of that module's migrations but other modules still run.

`Registry.InitAll`/`RoutesAll` 本身对调用方传入的 `Registry` 是无条件的
——它们会 Init/注册路由每一个已注册的模块，不管别的模块迁移是否失败。
"迁移失败的模块必须连 `Init` 都不跑"这条规则是调用方（`web/main.go` 的
`initAndRouteModuleSDK`）用 `Registry.Modules()` 过滤出一个子集 `Registry`
来实现的，不是 `InitAll` 自己的职责，见第 5 节。

`Registry.InitAll`/`RoutesAll` are themselves unconditional over whatever
`Registry` you pass them — they Init/route every registered module
regardless of whether some other module's migration failed. The rule that "a
module whose migration failed must not even have `Init` called" is enforced
by the caller (`web/main.go`'s `initAndRouteModuleSDK`), which builds a
filtered subset `Registry` via `Registry.Modules()` — it is not `InitAll`'s
own responsibility. See section 5.

### 3.3 `Migrations()` 的 `NoOp` 要求 / the `NoOp` requirement on `Migrations()`

`common.Migration` 有一个 `NoOp bool` 字段。**Phase 1 没有迁移记录持久化
层**（没有"这条迁移已经在这台机器跑过一次"的记录表），所以 `Registry.
RunMigrationsAll` 每次面板启动都会把所有已注册模块的 `Migrations()` 重新
跑一遍。在没有幂等性保证的前提下，默默允许任意 `Up` 函数在每次启动时重
复执行是不安全的——一个写入型迁移（例如"插入一行默认配置"）跑两次就可能
产生重复数据或报错。

因此 `RunMigrationsAll` 只执行显式声明 `NoOp: true` 的迁移；没有声明
`NoOp: true` 的迁移会被直接判定为失败（该结果的 `Err` 非 nil），**绝不
调用其 `Up`**——这不是"先跑再报错"，是"拒绝跑"。如果你的迁移不是幂等/
无副作用的只读检查，现在还不要往 `Migrations()` 里加它；等后续引入真正
的迁移版本表再做。

`common.Migration` has a `NoOp bool` field. **Phase 1 has no migration
ledger** (no table recording "this migration already ran on this machine"),
so `Registry.RunMigrationsAll` re-runs every registered module's
`Migrations()` on every panel startup. Without an idempotency guarantee,
silently allowing an arbitrary `Up` function to run again on every boot is
unsafe — a migration that writes something (e.g. "insert a default config
row") run twice can duplicate data or error out.

So `RunMigrationsAll` only executes migrations that explicitly declare
`NoOp: true`; one that doesn't is treated as a failure outright (its
`MigrationResult.Err` is non-nil) and its `Up` is **never called** — this is
"refuse to run", not "run then report an error". Don't add a non-idempotent
migration to `Migrations()` until a real versioned migration ledger exists.

## 4. `common.Registry` 是什么、不是什么 / What `Registry` is and isn't

`common.Registry` 只编排 `LifecycleModule` 的 `Init`/`Routes`/`Migrations`/
`Health`/`Capabilities` 调用顺序，**不是** `http.ServeMux` 的替代品——路由
最终仍注册到调用方传入的同一个 `mux`。它和现有 23 个模块的裸函数注册方式
在同一个 `mux` 上共存，互不干扰。

`common.Registry` only orchestrates the call order of a `LifecycleModule`'s
lifecycle methods. It is not a replacement for `http.ServeMux` — routes still
end up on the same `mux` the caller passes in, coexisting with the existing
23 bare-function module registrations without interference.

```go
registry := common.NewRegistry()
registry.Register(mymodule.New(/* deps */))
registry.InitAll(common.InitContext{DataDir: dataDir, Logger: log.Default()})
registry.RoutesAll(mux)
```

重复 `Name()` 调 `Register` 会 panic——这是启动期就该暴露的编程错误，不是
运行期要优雅处理的用户输入。

Registering a duplicate `Name()` panics — this is a startup-time programming
error, not user input to handle gracefully at runtime.

## 5. Phase 1 的接入现状 / Current Phase 1 wiring

`web/main.go` 的 `registerExampleModuleSDK(mux, dataDir)` 是目前唯一一处
真实接入：构建一个 `common.Registry`，注册 `examplemodule.New(examplemodule.NewNoopExecutor())`，
交给 `initAndRouteModuleSDK` 按固定顺序编排：

1. `RunMigrationsAll` —— 迁移失败的模块记入失败集合。
2. 用 `Registry.Modules()` 取出已注册模块、剔除掉迁移失败的，建一个新的
   子集 `Registry`，只对这个子集调 `InitAll`——迁移失败的模块连 `Init`
   都不会跑。
3. 只有当子集里**所有**模块 `Init` 都成功，才对同一个子集调 `RoutesAll`。
   只要有一个模块 `Init` 失败，函数直接返回错误，**整批都不注册路由**
   （这是 Phase 1 现状，不是按模块单独放行；目前只有 `examplemodule` 一
   个模块接入，这条批次级行为还没有被多模块场景触发过）。

现有 23 个模块的裸函数注册调用**没有被改动**，两种接入方式在同一个
`mux` 上并存。

`web/main.go`'s `registerExampleModuleSDK(mux, dataDir)` is currently the
only real wiring point. It builds a `common.Registry`, registers
`examplemodule.New(examplemodule.NewNoopExecutor())`, and hands it to
`initAndRouteModuleSDK`, which orchestrates a fixed order:

1. `RunMigrationsAll` — modules whose migration failed go into a failure set.
2. Build a filtered subset `Registry` via `Registry.Modules()`, excluding
   the migration-failed modules, and call `InitAll` only on that subset — a
   migration-failed module never gets `Init` called.
3. Only if **every** module in that subset's `Init` succeeded does it call
   `RoutesAll` on the same subset. If even one module's `Init` fails, the
   function returns an error and **no routes get registered at all** for
   this batch (current Phase 1 behavior, not a per-module pass/fail; only
   `examplemodule` is wired today, so this batch-level behavior hasn't been
   exercised with more than one module).

The existing 23 bare-function module registrations are untouched; both
registration styles coexist on the same `mux`.

Phase 1 不迁移任何现有模块到 `LifecycleModule`——那是需要独立评审的后续
阶段。本阶段的目的只是证明新接口骨架能跑通一个真实端到端路径（`main.go`
→ `Registry` → 模块 `Routes` → 真实 HTTP 响应），并建立后续模块参照的
模式。

Phase 1 does not migrate any existing module to `LifecycleModule` — that
requires separate review. This phase only proves the new interface skeleton
works end to end (`main.go` → `Registry` → module `Routes` → a real HTTP
response) and establishes the pattern future modules can follow.

## 6. 参考实现 / Reference implementation

`web/modules/examplemodule/`：

- `examplemodule.go` — `Module`（实现 `LifecycleModule`），只读状态端点 `GET /api/examplemodule/status`。
- `service.go` — `exampleService`（实现 `common.ManagedService`，见 `docs/SERVICE-HOSTING.md`）与它依赖的 `ServiceExecutor` 接口。
- `noop_executor.go` — `NewNoopExecutor()`：`main.go` 接入时使用的确定性 fake，不触发任何真实系统调用。
- `*_test.go` — 全部用 fake `ServiceExecutor`，不跑真实 `systemctl`/`apt`。

**这个模块不托管任何真实服务**，它的唯一目的是作为 SDK 骨架的可运行
证明。`serviceUnitName = "nas-examplemodule-demo"` 是固定字符串常量，不
对应系统上存在的任何服务。

**This module does not manage any real service.** Its sole purpose is to be
a runnable proof of the SDK skeleton. `serviceUnitName =
"nas-examplemodule-demo"` is a fixed string constant that does not
correspond to any service that exists on the system.
