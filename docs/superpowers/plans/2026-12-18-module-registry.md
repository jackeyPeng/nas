# 模块注册表自描述扩展 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `common.LifecycleModule` 自描述导航/档位元数据并经 `GET /api/modules` 聚合输出，首批迁移 `version`/`hardware`/`health`/`vault` 四个模块，侧栏 `health`/`vault` 两项改由接口驱动。

**Architecture:** 在 `web/common` 新增可选元数据接口与 `Registry.ModuleInfos(edition)`（不修改 `LifecycleModule`/`WrapLegacy` 既有方法）；`main.go` 把首批 4 模块 + `examplemodule` 注册进同一 `common.Registry`，统一 migrate→init→routes，并注册鉴权后的 `/api/modules`；前端 `app.js` 启动时拉取模块列表，`index.html` 把 `health`（overview 组）与 `vault`（toolbox 组）两个静态 `<li>` 换成 `x-for` 渲染。

**Tech Stack:** Go 1.27 (net/http, encoding/json, httptest)、Alpine.js 单文件前端（`web/frontend/index.html` + `app.js`）。

**Spec:** `docs/superpowers/specs/2026-12-18-module-registry-design.md`

## Global Constraints

- 本机（jacky-pc）禁止 `go test`、禁止 sudo/脚本执行；单测由 orchestrator 在测试机（.48/.57）跑。开发阶段只允许 `cd web && go build ./... && go vet ./... && gofmt -l ...`。
- 仅改本计划列出的文件；不得动 `modules/system/system_registry.go`、`modules/apps/platform*`、`registerHubRoutes` 的 apps/base 裁剪逻辑。
- 既有路由路径/鉴权中间件/响应 JSON 逐字不变；`common.LifecycleModule`、`common.Module`、`WrapLegacy` 既有方法签名一字不改。
- 健康注册表项数不变（纯NAS版 41 / 家庭数字中心版 44）；本阶段没有模块实现 `HealthItemProvider`。
- 档位过滤 fail-closed：`ModuleMeta.Editions` 为 nil/空 = 两档可见；未知/非法档位按 `nas` 处理。
- 前端导航渲染结果与现状逐项一致（文案 `nav.health`/`nav.vault`、图标 ❤️/🔐、顺序：overview = dashboard, monitor, health；toolbox = apps, base, vault, pwgen, ai）。
- 新增测试不得调用真实命令/写宿主（沿用 `common` testguard）。

## Review Focus

- 未带/错误 Authorization 访问 `/api/modules` 必须 401，不得 200 泄露模块清单。
- `ModuleInfos` 在 `Editions` 为 nil/空、只含当前档位、只含另一档位、未知档位四种输入下的过滤结果（未知按 nas）。
- 任一模块 `Init` 失败只影响该模块自己的路由注册，其余模块仍注册（不能整批作废）。
- `/api/modules` 在纯NAS版也不得暴露 apps/base 任何信息；响应 JSON 字段名 snake_case（`label_key`/`managed_services`）。
- 前端 `/api/modules` 请求失败（401/网络错）时导航仍可用（静态项照常，无 JS 异常）。
- 注册进 Registry 的模块 `Meta().Page` 缺省时等于 `Name()`；前端只渲染 `label_key` 非空的模块，避免 examplemodule/version/hardware 冒出空导航项。

---

### Task 1: common 元数据类型 + Registry 聚合 + 可选健康项接口

**Files:**
- Create: `web/common/module_meta.go`
- Modify: `web/common/registry.go`（`Registry` 结构加 `metas map[string]ModuleMeta`，`NewRegistry` 初始化，`Register` 时若 `m` 实现 `MetaProvider` 则记录）
- Modify: `web/common/module.go`（仅给 `Capabilities` 字段加 json tag：`Level CapabilityLevel \`json:"level"\``、`ManagedServices []string \`json:"managed_services"\``——不改字段/方法）
- Test: `web/common/module_meta_test.go`

**Interfaces:**
- Produces:
  - `type ModuleMeta struct { Page string; LabelKey string; Icon string; Group string; Order int; Editions []string }`
  - `type MetaProvider interface { Meta() ModuleMeta }`
  - `type ModuleInfo struct { Name string \`json:"name"\`; Page string \`json:"page"\`; LabelKey string \`json:"label_key"\`; Icon string \`json:"icon"\`; Group string \`json:"group"\`; Order int \`json:"order"\`; Capabilities Capabilities \`json:"capabilities"\`; Health HealthStatus \`json:"health"\` }`
  - `func WrapLegacyWithMeta(name string, fn LegacyRegisterFunc, caps Capabilities, meta ModuleMeta) LifecycleModule`（返回的模块 `Meta()` 返回 meta）
  - `func (r *Registry) ModuleInfos(edition string) []ModuleInfo`：按当前档位过滤（`Editions` 空=全档；大小写不敏感；`home`→`nas`、`server`→`hub` 复用 edition 归一化规则；未知→`nas`）；`Page` 空则用 `Name()`；`Group` 空则 `"main"`；按 `Group` 升序、`Order` 升序、`Name` 升序排序；`Health()` 取模块返回值（legacy 为 unknown）。
  - `type HealthItem struct { ID int; Category string; Name string; Description string; Check func() (status, detail string) }` 与 `type HealthItemProvider interface { HealthItems() []HealthItem }`（仅类型定义，无实现者）。

- [ ] **Step 1: 写失败测试** `web/common/module_meta_test.go`：用匿名 `LifecycleModule` 构造 `metaModule`（带 Meta），注册 3 个模块（A: Editions nil；B: Editions `["hub"]`；C: Editions `["nas"]`），断言 `ModuleInfos("nas")` 返回 A、C 且顺序按 Group/Order/Name、`Page` 缺省为 Name；`ModuleInfos("hub")` 返回 A、B；`ModuleInfos("unknown")` 同 nas；`WrapLegacyWithMeta` 的 `Health()` 为 `HealthUnknown` 且 `Meta()` 等于传入值。
- [ ] **Step 2: 实现并本地静态检查**：`cd web && go build ./... && go vet ./... && gofmt -l common`
- [ ] **Step 3: 提交** `git add web/common/module_meta.go web/common/registry.go web/common/module.go web/common/module_meta_test.go && git commit -m "feat(common): 模块元数据注册表聚合（ModuleMeta/ModuleInfos/WrapLegacyWithMeta）"`

### Task 2: 首批 4 模块 + examplemodule 迁到 LifecycleModule

**Files:**
- Modify: `web/modules/version/version.go`、`web/modules/hardware/hardware.go`、`web/modules/health/health.go`、`web/modules/vault/vault.go`、`web/modules/examplemodule/examplemodule.go`
- Test: 每个模块包新增/追加 `meta_test.go`（`version/meta_test.go` 等）断言 `New()` 的 `Name/Meta/Health` 与 `Routes` 经 `common.NewRegistry()` 注册后 httptest 命中既有端点返回非 404（auth 中间件下 401 也算命中，不要求登录）。

**Interfaces:**
- Consumes: `common.LifecycleModule`、`common.ModuleMeta`、`common.InitContext`、`common.HealthStatus`、`common.Capabilities`（Task 1）。
- Produces（每模块同构）: `type Module struct{}`、`func New() *Module`，方法 `Name() string`、`Init(common.InitContext) error`（返回 nil）、`Routes(mux *http.ServeMux)`（委托既有 `RegisterRoutes(mux)`）、`Migrations() []common.Migration`（nil）、`Health() common.HealthStatus`（`Status: common.HealthUnknown`，`CheckedAt: time.Now()`）、`Capabilities() common.Capabilities`（`Level: common.CapReadSystem`）、`Meta() common.ModuleMeta`。
- 精确 Meta 值：
  - `version`: `Name()="version"`, `Meta{Page:"version"}`（无 LabelKey/Icon/Group，缺省 main）
  - `hardware`: `Name()="hardware"`, `Meta{Page:"hardware"}`
  - `health`: `Name()="health"`, `Meta{Page:"health", LabelKey:"nav.health", Icon:"❤️", Group:"overview", Order:30}`
  - `vault`: `Name()="vault"`, `Meta{Page:"vault", LabelKey:"nav.vault", Icon:"🔐", Group:"toolbox", Order:30}`
  - `examplemodule`: `Name()="examplemodule"`，补 `Meta() common.ModuleMeta { return common.ModuleMeta{Page:"examplemodule"} }`
- 既有包级 `RegisterRoutes` 保留且实现不变（外部调用/测试不受影响）。

- [ ] **Step 1: 逐模块加 `Module` 包装 + 测试**（4 个真实模块 + examplemodule 的 Meta 方法）。
- [ ] **Step 2: 静态检查** `cd web && go build ./... && go vet ./... && gofmt -l modules/version modules/hardware modules/health modules/vault modules/examplemodule`
- [ ] **Step 3: 提交** `git add web/modules/version web/modules/hardware web/modules/health web/modules/vault web/modules/examplemodule && git commit -m "feat(modules): version/hardware/health/vault 接入 LifecycleModule + Meta"`

### Task 3: main.go 接线 + `/api/modules` + 按模块隔离的 Init/Routes

**Files:**
- Create: `web/modules_api.go`（package main）
- Modify: `web/main.go`
- Test: `web/modules_api_test.go`、`web/main_test.go`（追加）

**Interfaces:**
- Consumes: Task 1 `Registry.ModuleInfos(edition string) []ModuleInfo`；Task 2 的 `version.New()` 等。
- Produces:
  - `func buildModuleRegistry() *common.Registry`（注册 `version.New()`、`hardware.New()`、`health.New()`、`vault.New()`、`examplemodule.New(examplemodule.NewNoopExecutor())`）。
  - `func handleModulesAPI(reg *common.Registry) http.HandlerFunc`：GET 返回 `{"edition": common.CurrentEdition(), "modules": reg.ModuleInfos(common.CurrentEdition())}`（`Content-Type: application/json`）；非 GET 返回 405。
  - `initAndRouteModuleSDK` 改为按模块隔离：迁移失败或 Init 失败的模块不注册自己的路由；其余模块的 Init 与 Routes 正常执行；返回聚合 error 仅包含失败模块名。既有 `registerExampleModuleSDK`/相关测试同步适配。
- `main.go`：注册 `mux.HandleFunc("/api/modules", common.AuthMiddleware(handleModulesAPI(moduleRegistry)))`；用 `buildModuleRegistry()` 代替 `registerExampleModuleSDK`；删除 `version.RegisterRoutes(mux)`、`hardware.RegisterRoutes(mux)`、`health.RegisterRoutes(mux)`、`vault.RegisterRoutes(mux)` 四行手工注册；其余 `InitXxx`/`RegisterRoutes` 行保持不变。

- [ ] **Step 1: 写失败测试**：`modules_api_test.go`：(a) 无 Authorization 头 → 401；(b) 带有效 token（复用 main 测试已有 token 构造 helper，若没有则用 `common.GenerateTokenForTest`/登录流程既有 helper）→ 200，JSON 含 `edition` 与 `modules`，包含 health/vault 且字段为 `label_key`/`managed_services`；(c) `main_test.go` 追加：两个模块其中一个 Init 返回 error，断言只有失败模块的路由未注册、另一个模块路由仍可用；`buildModuleRegistry().ModuleInfos("nas")` 含 version/hardware/health/vault/examplemodule。
- [ ] **Step 2: 实现上述代码，静态检查** `cd web && go build ./... && go vet ./... && gofmt -l . | head`
- [ ] **Step 3: 提交** `git add web/modules_api.go web/main.go web/modules_api_test.go web/main_test.go && git commit -m "feat(main): /api/modules + 模块注册表接线（首批 4 模块 + examplemodule）"`

### Task 4: 前端导航改由 `/api/modules` 驱动 health / vault

**Files:**
- Modify: `web/frontend/index.html`（overview 组删静态 `health` `<li>`，原位置插入 `x-for="m in navItemsFor('overview')"` 的 `<li>`：`<span style="margin-left:var(--sp-5)" x-text="m.icon"></span> <span x-text="$t(m.label_key)"></span>`，`@click="navigate(m.page)"`，active 判定 `page === m.page`；toolbox 组删静态 `vault` `<li>`，在原位置（apps/base 之后、pwgen 之前）插入同款 `navItemsFor('toolbox')` 模板）
- Modify: `web/frontend/app.js`（Alpine 根状态加 `modules: []`；新增方法 `async loadModules()` GET `/api/modules`（带现有 api/auth 封装），成功赋值 `this.modules = r.modules || []`，任何异常/失败置空数组不抛错；启动时紧跟 `this.loadEdition()` 调用 `this.loadModules()`；新增方法 `navItemsFor(group)` 返回 `this.modules.filter(m => m.label_key && (m.group || 'main') === group)`）
- Test: 无前端单测；由 orchestrator 在测试机部署后用 Chrome 验证两档导航。

- [ ] **Step 1: 改 `index.html` 与 `app.js`**，确认 `node --check` 不适用（HTML 内联，`app.js` 可用 `node --check web/frontend/app.js`）。
- [ ] **Step 2: 静态检查** `cd /home/jacky/soft/nas && node --check web/frontend/app.js && git diff --check`
- [ ] **Step 3: 提交** `git add web/frontend/index.html web/frontend/app.js && git commit -m "feat(ui): 侧栏 health/vault 改由 /api/modules 驱动（其余导航保持静态）"`

### Task 5: 文档更新

**Files:**
- Modify: `docs/MODULE-SDK.md`（新增小节：可选元数据接口 `MetaProvider`/`ModuleMeta`/`WrapLegacyWithMeta`、`Registry.ModuleInfos`、`GET /api/modules` 响应形状、首批迁移模块清单；标注健康项 `HealthItemProvider` 已定义但本阶段无实现者、ID 保持 1..46 不重排）。

- [ ] **Step 1: 写入文档**，`git add docs/MODULE-SDK.md && git commit -m "docs: Module SDK 增补元数据接口与 /api/modules"`

### Task 6: 测试机验收（orchestrator 执行，非 opencode）

- [ ] **Step 1:** 同步到 .57 `~/soft/nas`，`go test ./... -count=1` 全绿；跑测试前后 `/etc/fstab`、`/etc/samba/smb.conf`、`/etc/exports`、`/etc/passwd`、`/etc/group` md5 不变（testguard 生效）。
- [ ] **Step 2:** 构建二进制（`VERSION=$(git describe --tags) bash scripts/build.sh`），替换 .57/.48 的 `/usr/local/bin/nas-panel` 并重启；`/api/modules` 未登录 401；登录后两档响应仅含当前档位可见模块、字段 snake_case、包含 health/vault/version/hardware/examplemodule；无 apps/base 相关泄露。
- [ ] **Step 3:** Chrome 两档验证：导航中 health（overview 组，monitor 之后）与 vault（toolbox 组，base 之后 pwgen 之前）文案/图标/位置/点击跳转与现状一致，无控制台错误、无重复项。
- [ ] **Step 4:** 注册表项数回归：.57 `/api/system/check?action=refresh` total=41 pass=41；.48 等 60s 轮询后 total=44 pass=44。
