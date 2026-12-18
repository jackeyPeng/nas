# Task Report — Module Registry Self-Description Expansion (Tasks 1–5)

- Date: 2026-12-18
- Scope: Tasks 1–5 of `docs/superpowers/plans/2026-12-18-module-registry.md`
- Design: `docs/superpowers/specs/2026-12-18-module-registry-design.md`
- Task 6 (testing-machine acceptance) is owned by the orchestrator and was not attempted here.

## Changed files

| File | Tasks |
|---|---|
| `web/common/module_meta.go` (new) | 1 |
| `web/common/module_meta_test.go` (new) | 1 |
| `web/common/module.go` | 1 |
| `web/common/registry.go` | 1 |
| `web/modules/version/version.go` | 2 |
| `web/modules/hardware/hardware.go` | 2 |
| `web/modules/health/health.go` | 2 |
| `web/modules/vault/vault.go` | 2 |
| `web/modules/examplemodule/examplemodule.go` | 2 |
| `web/modules_api.go` (new) | 3 |
| `web/modules_api_test.go` (new) | 3 |
| `web/main.go` | 3 |
| `web/frontend/app.js` | 4 |
| `web/frontend/index.html` | 4 |
| `docs/MODULE-SDK.md` | 5 |

## Per-task implementation locations

### Task 1 — common metadata types and registry aggregation
- `web/common/module_meta.go`: `ModuleMeta`, `MetaProvider`, `ModuleInfo` (JSON tags `name`, `page`, `label_key`, `icon`, `group`, `order`, nested `capabilities`), `HealthItem`, `HealthItemProvider`, `WrapLegacyWithMeta` + `metaLegacyModule` (embeds the existing `legacyModule`, so `Health()` keeps `HealthUnknown` semantics).
- `web/common/registry.go`: `Registry` gains a `metas` map captured at `Register` time via `MetaProvider` detection; new `ModuleInfos(edition)` (edition normalization via `normalizeEdition`, unknown → nas fail-closed; `home`→nas, `server`→hub reuse; empty Editions = visible in both; case-insensitive membership; Page defaults to Name; Group defaults to `main`; sort Group asc → Order asc → Name asc) and `metaVisibleInEdition` helper.
- `web/common/module.go`: `Capabilities` fields get JSON tags `level` and `managed_services`. No interface methods were added to `LifecycleModule`; `WrapLegacy` is unchanged.
- `web/common/module_meta_test.go`: edition filtering (A/B/C modules plus unknown edition treated as nas), Page default, Group default, sort order, case-insensitive edition, `WrapLegacyWithMeta` meta equality (`reflect.DeepEqual`, needed because `ModuleMeta` contains a slice) and `HealthUnknown`.

### Task 2 — module adapters and metadata
Each of `version`, `hardware`, `health`, `vault` gained a `Module` adapter (`New()`, full `LifecycleModule` methods, `Init` no-op success, `Routes` delegating to the unchanged package-level `RegisterRoutes`, `Health` = `HealthUnknown`, `Capabilities` = `CapReadSystem`) plus `Meta()`:
- version: `Page:"version"`
- hardware: `Page:"hardware"`
- health: `Page:"health", LabelKey:"nav.health", Icon:"❤️", Group:"overview", Order:30`
- vault: `Page:"vault", LabelKey:"nav.vault", Icon:"🔐", Group:"toolbox", Order:30`
- examplemodule: added `Meta()` returning `Page:"examplemodule"`.

Existing package-level `RegisterRoutes` functions and their route/auth behavior are untouched.

### Task 3 — main wiring, `/api/modules`, per-module isolation
- `web/modules_api.go` (new): `modulesAPIResponse` (`edition`, `modules`) and `handleModulesAPI(reg)` — GET returns 200 JSON with the current edition and `reg.ModuleInfos(...)`; non-GET returns 405 with `Allow: GET`.
- `web/main.go`:
  - New `buildModuleRegistry()` registering `version.New()`, `hardware.New()`, `health.New()`, `vault.New()`, `examplemodule.New(examplemodule.NewNoopExecutor())`.
  - `main()` now calls `buildModuleRegistry()`, registers `mux.HandleFunc("/api/modules", common.AuthMiddleware(handleModulesAPI(moduleRegistry)))`, and passes the registry to `initAndRouteModuleSDK`. The four manual calls `version/hardware/health/vault.RegisterRoutes(mux)` were deleted (verified: zero remaining matches). All other `InitXxx`/`RegisterRoutes` lines, `registerHubRoutes` edition logic, apps/base init, and auth behavior are unchanged.
  - `initAndRouteModuleSDK` reworked for per-module isolation: migration-failed modules still never reach `Init`; among the remaining modules, each module's `Init` is invoked individually and an init failure skips only that module's `Routes`, while other modules still get `Init` and `Routes`. The returned aggregate error names only the failed modules.
  - `registerExampleModuleSDK` is retained as a compatibility entry (still used by the existing smoke tests) and now documents that production wiring uses `buildModuleRegistry`.
- `web/modules_api_test.go` (new): no `Authorization` → 401 through the real `common.AuthMiddleware` wrapper; valid `common.CreateToken` bearer → 200 with `edition` and `modules` containing `health` (label_key `nav.health`, group `overview`) and `vault` (label_key `nav.vault`, group `toolbox`); POST → 405.

### Task 4 — frontend navigation driven by `/api/modules`
- `web/frontend/app.js`: root state gains `modules: []`; new `loadModules()` follows `loadEdition()`'s style — calls the existing `this.api('/modules')` wrapper (which attaches the bearer token and centralizes 401 handling), assigns `this.modules = data.modules` when it is an array, and on any failure resets to `[]` without throwing; new `navItemsFor(group)` filters entries with a non-empty `label_key` and `(group || 'main') === group`. `init()` calls `this.loadModules()` immediately after `this.loadEdition()`.
- `web/frontend/index.html`: the static `<li>` for `health` (in the overview group block) and the static `<li>` for `vault` (in the toolbox group block) were each replaced with an `x-for` over `navItemsFor('<group>')`, preserving the existing `<li>` structure, `margin-left:var(--sp-5)` icon span, `$t(...)` label rendering, `:class="{active: page === item.page}"` semantics, and `@click="navigate(item.page)"`. All other sidebar entries are unchanged.

### Task 5 — documentation
- `docs/MODULE-SDK.md`: new section covering `MetaProvider`/`ModuleMeta` (field semantics and defaults), `WrapLegacyWithMeta`, `Registry.ModuleInfos(edition)` rules, the `GET /api/modules` response shape (auth, GET-only, 405 otherwise), the first-batch registry module list (version/hardware/health/vault/examplemodule), and the reserved `HealthItem`/`HealthItemProvider` definitions with an explicit note that they currently have no implementers and health registry IDs stay at 1..46 without renumbering. The old Phase 1 batch-level wiring description was superseded by the per-module isolation description.

## Verification (allowed checks only)

Exact commands and results (run from `/home/jacky/soft/nas/web` unless noted):

1. `go build ./...`
   - Output: (empty)
   - Exit code: 0
2. `go vet ./...`
   - Output: (empty)
   - Exit code: 0
3. `gofmt -l` over all changed Go files (`common/module_meta.go common/module_meta_test.go common/registry.go common/module.go modules/version/version.go modules/hardware/hardware.go modules/health/health.go modules/vault/vault.go modules/examplemodule/examplemodule.go modules_api.go modules_api_test.go main.go`)
   - Initial run listed six files needing formatting (`common/module_meta_test.go`, `modules/version/version.go`, `modules/hardware/hardware.go`, `modules/health/health.go`, `modules/vault/vault.go`, `modules_api.go`); they were formatted with `gofmt -w` and the recheck returned empty output.
   - Final exit code: 0, no files listed.
4. `node --check web/frontend/app.js`
   - Output: (empty)
   - Exit code: 0

Checks 1, 2, and 4 were run again after the gofmt pass; all three exited 0.

## Prohibited planned steps not executed

- The plan's git steps (`git add`/`git commit` per task, any push) were not executed: git commands are prohibited for this task run.
- The plan's test-execution steps (`go test ./...` locally, and the Debian testing-machine acceptance in Task 6) were not executed: `go test` and shell scripts are prohibited for this task run; Task 6 belongs to the orchestrator.

## 补充测试

本次仅新建/修改测试文件，未改任何生产代码。

### 新建文件

| 文件 | 断言覆盖 |
|---|---|
| `web/modules/version/meta_test.go` | `Name()="version"`；`Meta()` 精确等于 `{Page:"version"}`；`Init` 返回 nil；`Health().Status == HealthUnknown`；`Capabilities().Level == CapReadSystem`；`len(Migrations()) == 0` |
| `web/modules/hardware/meta_test.go` | 同上，模块名 "hardware"，`Meta{Page:"hardware"}` |
| `web/modules/health/meta_test.go` | 同上，模块名 "health"，`Meta{Page:"health",LabelKey:"nav.health",Icon:"❤️",Group:"overview",Order:30}` |
| `web/modules/vault/meta_test.go` | 同上，模块名 "vault"，`Meta{Page:"vault",LabelKey:"nav.vault",Icon:"🔐",Group:"toolbox",Order:30}` |

### 修改文件

- `web/modules/examplemodule/examplemodule_test.go`：新增 `TestModule_Meta`，断言 `New(...).Meta().Page == "examplemodule"`。
- `web/main_test.go`：
  - 新增 `isolatedLifecycleModule`（测试专用，`Routes` 注册真实 HTTP 路径，`Init` 可控成败，`initCalled` 可观测）。
  - 新增 `TestInitAndRouteModuleSDK_IsolatesInitFailurePerModule`：两个模块同时注册，一个 Init 返回 error、一个成功；断言 (a) 返回 error 非 nil 且含失败模块名、不含成功模块名；(b) 两个模块的 `Init` 都被调用；(c) 失败路由 httptest 返回 404；(d) 成功路由返回 200。
  - 在 import 中补充 `"strings"` 以支持上述断言。

### 允许的静态检查结果

```
cd web && go vet ./...        → 无输出，退出码 0
gofmt -l <所有改动文件>        → 无输出，退出码 0（已 gofmt -w）
```

`go test`、sudo、脚本和 git 命令均未执行。

## Conflicts / deviations from plan or design

1. Test-first ordering could not be fully observed as written: the plan sequences each task as "write failing test → implement → commit", but test execution (`go test`) is prohibited here, so tests could only be authored alongside implementation and verified by build/vet/gofmt rather than executed. This is a process constraint, not a code conflict.
2. Plan Task 3 says the `/api/modules` test should confirm presence of `managed_services` under capabilities. This is covered structurally: `ModuleInfo.Capabilities` serializes as nested `capabilities` with `level` and `managed_services` keys (tags added in Task 1), and `examplemodule` (present in `buildModuleRegistry()`) contributes a non-empty `managed_services` value. The new test asserts the `label_key`/`group` fields per the plan's named examples (health/vault) rather than duplicating a capabilities-specific assertion.
3. The frontend `loadModules()` runs on every startup alongside `loadEdition()`, exactly as specified; note that when no token is present the request returns 401 and the wrapper returns null, leaving `modules` as `[]` — the same tolerant fallback the plan requires for failures.
4. `registerExampleModuleSDK` was kept (rather than deleted) because existing tests in `web/main_test.go` exercise it as a real-wiring smoke path; the plan said existing tests should be adapted as needed, and retaining this function preserves those tests unchanged while production wiring uses `buildModuleRegistry()`.
5. The design notes `HealthStatus` JSON shape inside `/api/modules` output; `common.HealthStatus` currently has no JSON tags, so fields serialize as Go field names (`Status`, `Detail`, `CheckedAt`) rather than snake_case. The plan only mandated tags for `ModuleInfo` (`label_key`) and `Capabilities` (`managed_services`), so `HealthStatus` was left untagged to avoid changing any other JSON surface; flagging it in case the orchestrator wants snake_case there in a follow-up.
