# 模块/功能注册表（Module Registry 自描述扩展）—— 设计

> 2026-12-18。前置设计：`docs/superpowers/specs/2026-11-30-module-sdk-service-hosting-design.md`
> 与 `docs/MODULE-SDK.md`（Phase 1：`common.Registry` + `LifecycleModule`，仅 `examplemodule`
> 接入）。本文是后续增量演进的第 1 步，不是推翻 Phase 1。

## 一、为什么现在做

功能模块已有 25 个（`web/modules/*`），每加一个功能要同步改 5-6 处：
`main.go` 手工 `InitXxx`/`RegisterRoutes` 与顺序、`frontend/index.html` 侧栏硬编码、
`app.js` 路由/权限、`modules/system/system_registry.go` 的 41 项静态检查表、
`edition` 条件（纯NAS版 `nas` / 家庭数字中心版 `hub`）、i18n。改动点多，容易漏
（纯NAS版必须从后端不注册 apps/base 路由，而不是前端隐藏）。

已有的两套"注册表"各管一段，互不连通：
- `common.Registry` + `common.LifecycleModule`（`web/common/module.go`、`registry.go`）：
  有 Name/Init/Routes/Migrations/Health/Capabilities，但只有 `examplemodule` 在用，
  其余模块仍是裸函数 `RegisterRoutes(mux)`，`main.go` 手工接线 20+ 行。
- `modules/system` 的健康注册表：41 项静态目录（`allRegistryItems()`，固定 ID 1..46，
  含空号）+ `appHealthItems`/`baseHealthItems` 动态行快照。只描述"检查项"，不描述
  功能、导航、服务、权限、档位。
- 另有 `modules/apps/platform` 的 provider/runtime 注册表（应用级，不是模块级）。

## 二、目标

1. 把 `LifecycleModule` 变成"自描述"的：模块自己声明导航元数据、所属档位、页面 id、
   托管服务（复用 `Capabilities().ManagedServices`）等，`main.go` 只负责组装。
2. 后端提供只读聚合接口 `GET /api/modules`（鉴权），前端导航改由它驱动（迁移中的
   模块），两档的可见性由服务端按当前档位过滤。
3. 先迁移 4 个最简单的真实模块（`version`、`hardware`、`health`、`vault`）做样板，
   加 `examplemodule` 补元数据；其余模块保持原样，以后改到哪个迁哪个。
4. 不改变产品行为：路由路径/鉴权/JSON 不变；两档注册表项数与判定不变（nas 41 /
   hub 44）；应用平台 `provider/runtime` 注册表不动。

## 三、非目标

- 不一次性迁移全部 23 个裸函数模块。
- 不把 `system_registry` 的 41 项检查函数搬进模块（只定义可选接口与 ID 分配约定，
  实际搬迁留到后续阶段）。
- 不改 `modules/apps/platform` 的 provider/runtime 注册表，不把它和模块注册表合并。
- 不做插件市场/第三方动态加载（TODO #21/#23/#24），不引入 Go plugin 或 sidecar。
- 不改前端视觉/布局，只换导航数据来源。
- 不引入新的持久化 DB 表；元数据是编译期静态声明。

## 四、方案取舍

- A（采用）：扩展现有 `LifecycleModule`/`common.Registry`，加**可选接口**与聚合 API，
  选中几个简单模块先迁。代价最小、与既有 Phase 1 设计和 `MODULE-SDK.md` 兼容；风险是
  过渡期"静态导航 + 动态导航"并存需要清晰的切换边界。
- B（不采用）：引入 `features.yaml` 清单驱动导航/服务/检查项。见效快但与代码实现是
  两份真相，需要启动期一致性校验，长期仍要收敛到 A。
- C（暂缓）：面向外部插件的运行时注册。属于 #21 插件系统范围，规模更大，等 A/B 稳定
  后单独立项。

## 五、设计

### 5.1 接口（全部新增、可选，不改既有方法签名）

放在 `web/common`：

```go
// ModuleMeta 是模块的静态展示/路由元数据，全部可缺省（零值 = 不声明）。
type ModuleMeta struct {
    Page       string        // 前端页面 id，缺省 = Name()；导航点击 navigate(Page)
    LabelKey   string        // i18n key（复用现有 nav.* 键）
    Icon       string        // 表情/图标字符，与现侧栏一致
    Group      string        // "main"（默认）| "toolbox"
    Order      int           // 同组内排序，小在前
    Editions   []string      // 可见/可注册的档位；nil/空 = 全部档位
    // ManagedServices 继续从 Capabilities().ManagedServices 读取，不重复定义。
}

// MetaProvider 是可选接口：实现了它，Registry 才能汇总该模块的元数据。
type MetaProvider interface {
    Meta() ModuleMeta
}

// HealthItemProvider / NavProvider 等后续能力同样以可选接口扩展，不进 LifecycleModule
// 主接口，避免破坏 examplemodule / WrapLegacy / 既有测试。

// ModuleInfo 是 GET /api/modules 的单条输出。
type ModuleInfo struct {
    Name        string      `json:"name"`
    Page        string      `json:"page"`
    LabelKey    string      `json:"label_key"`
    Icon        string      `json:"icon"`
    Group       string      `json:"group"`
    Order       int         `json:"order"`
    Capabilities Capabilities `json:"capabilities"` // level + managed_services
    Health      HealthStatus  `json:"health"`       // 已迁移模块真实值；legacy 为 unknown
}
```

- `common.Registry` 新增：`RegisterWithMeta(m LifecycleModule, meta ModuleMeta)`（或在
  `Register` 时检测 `MetaProvider`）；`ModuleInfos(edition string) []ModuleInfo`
  按当前档位过滤（`Editions` 为空视为两档都可见；非法/未知档位按 `nas` 处理，
  fail-closed，与 `common/edition.go` 一致）。
- 既有 `LifecycleModule` 六个方法、`WrapLegacy`、`common.Module` 一字不改。
- `WrapLegacy` 不变；需要给 legacy 模块挂元数据时用新增的
  `WrapLegacyWithMeta(name, fn, caps, meta)`（返回 `LifecycleModule`，
  `Meta() ModuleMeta` 走 `MetaProvider`）。

### 5.2 档位裁剪与路由注册

`main.go` 里 `registerHubRoutes` 的 apps/base 特例本阶段保持原样（它们不在首批迁移
范围内）。对迁移到 Registry 的模块：`Routes` 只在 `meta.Editions` 允许当前档位时
才被注册/调用；首批 4 个模块 `Editions` 为空 = 两档都注册，行为与今天完全一致。
`initAndRouteModuleSDK`（migrate → init → routes 的编排）继续复用；注意其现有
"一个模块 init 失败则整批不注册路由"的语义，在把首批模块合并进去时需改成/确认
按模块隔离（失败模块不注册自己的路由、不影响其它模块），并补测试。

### 5.3 `GET /api/modules`

- 路由注册在 `main.go` 的公共区域（两档都有），走 `common.AuthMiddleware`；未登录 401。
- 响应：`{"edition":"nas|hub","modules":[ModuleInfo...]}`，只含当前档位可见的模块。
- 首批输出仅包含已注册进 `common.Registry` 的模块（`examplemodule` + 首批 4 个），
  未迁移模块不在响应里；前端继续渲染它们的静态导航。

### 5.4 前端导航（渐进切换）

- `app.js` 启动时（与 `loadEdition()` 同阶段）请求 `/api/modules`，失败时回退到空
  列表（保持静态导航可用，不阻塞页面）。
- 首批 4 个模块里，侧栏有独立入口的是 `health`（主导航分组）与 `vault`（工具箱
  分组）：把 `index.html` 中这两项的静态 `<li>` 换成按接口数据渲染（LabelKey 走现有
  `$t('nav.health')` / `$t('nav.vault')`、Icon/Order/Group 与原模板一致），并删除
  对应静态节点避免重复。`version`、`hardware` 没有侧栏入口（前者仅版本信息、后者
  信息内嵌于系统页），只提供 `/api/modules` 元数据，不动前端。
- 两档渲染结果必须与现在逐项一致（文案、图标、分组、顺序、点击后的 page）。

### 5.5 健康注册表（本阶段只定接口与规则，不搬检查项）

- 定义可选接口 `common.HealthItemProvider { HealthItems() []common.HealthItem }` 与中性
  类型 `common.HealthItem`，但本阶段没有模块实现它，`system_registry` 继续用
  `allRegistryItems()` 与动态快照，**总数与判定完全不变**。
- 约定（写进文档，供后续阶段）：静态检查项 ID 保持 1..46 原值不重排；新检查项从
  中央 ID 登记处（`common` 或 system 包常量表）分配，禁止模块自选数字；任何迁移
  必须同时更新验收套件期望（纯NAS版 41 / 家庭数字中心版 44）并附真机验证证据。

### 5.6 首批迁移模块

| 模块 | 现状 | 迁移后 |
|---|---|---|
| `version` | 裸 `RegisterRoutes`，无导航（仅在系统/关于页显示） | `LifecycleModule` + `Meta{Page:"version"缺省, LabelKey:"", Editions:nil}`；路由/JSON 不变 |
| `hardware` | 裸 `RegisterRoutes`，无侧栏入口（信息内嵌系统页） | `LifecycleModule` + Meta（Page="hardware"，无导航项由前端决定不展示） |
| `health` | 裸 `RegisterRoutes` | `LifecycleModule` + Meta（主导航分组，`Page="health"`、`LabelKey="nav.health"`、沿用现有图标/顺序） |
| `vault` | 裸 `RegisterRoutes` | `LifecycleModule` + Meta（工具箱分组，`Page="vault"`、`LabelKey="nav.vault"`、🔐、沿用现有顺序） |
| `examplemodule` | 已在 Registry | 补 `Meta()`：不加入前端导航（或明确 Group="toolbox"、隐藏） |

每个模块 `Init` 返回 nil（均无启动期状态），保持函数内部实现、auth 中间件与响应
结构逐字不变；只把入口包成 `Module` 结构体（可沿用现有包内函数）。

### 5.7 `main.go` 变化

- 新增 `buildModuleRegistry(...)`：注册首批 4 个模块 + `examplemodule`；删除它们在
  `main.go` 里原来的手工 `RegisterRoutes(mux)` 行；用 `initAndRouteModuleSDK` 统一
  migrate/init/routes；`/api/modules` 注册在公共 mux。
- 其余模块的 `InitXxx`/`RegisterRoutes` 行保持不动。

## 六、约束与验收

- 测试只能在测试机（.48/.57）跑，本机禁止 `go test`；沿用 `common` 的 testguard。
- 新增/修改单测：`common`（Meta 聚合、档位过滤、WrapLegacyWithMeta）、各迁移模块
  （路由 smoke）、`main`（`/api/modules` 未登录 401、`examplemodule` 仍在）、注册表
  项数回归（nas 41 / hub 44 不变）。
- 测试机部署两个档位，验证 `/api/modules` 返回、导航渲染与现状一致、`go test ./...`
  全绿，且跑测试前后宿主 `/etc/fstab`、`smb.conf`、`/etc/exports`、`/etc/passwd`
  `/etc/group` 哈希不变。
- 文档：更新 `docs/MODULE-SDK.md`（新可选接口与 `/api/modules` 用法、首批迁移清单）。

## 七、后续阶段（不在本次实施）

1. 其余模块按"新功能必须实现 LifecycleModule+Meta；旧模块改到哪个迁哪个"迁移。
2. `ManagedService` 托管真实服务从 examplemodule 扩到实际服务模块；`services` 模块
   的服务清单改由 registry 汇总。
3. 健康检查项自贡献 + ID 中央登记 + 前端健康页消费。
4. 与 apps 平台（应用级注册表）保持两层边界，不合并；插件系统另立项。
