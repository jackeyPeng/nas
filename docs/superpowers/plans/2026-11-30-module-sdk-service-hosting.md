# Module SDK 与服务托管抽象 —— 实施计划（Phase 1）

> 状态：草案，待评审（2026-11-30）
> 对应设计：`docs/superpowers/specs/2026-11-30-module-sdk-service-hosting-design.md`（已于 2026-11-30 同步修订，见该文档文首修订说明）
> 范围：仅 Phase 1（新接口 `LifecycleModule` + legacy adapter + 两个注册表 + 一个示例模块 + 接入 `main.go` + 对应单测）。不改动 `base`/`apps` 包任何代码，不迁移任何现有模块，不触碰前端/sudoers。
>
> **2026-11-30 修订（本计划原稿被两处明确授权覆盖，已重写，不再按原稿执行）：**
> 1. **不原地扩展现有 `Module` 接口**。`web/common/module.go` 的 `Module`（仅 `RegisterRoutes`）保持字节不变，`web/common/module_test.go` 的 `mockModule`/`TestModuleInterface` 不受影响、不需要补方法。新生命周期语义是新增的并列接口 `LifecycleModule`，`WrapLegacy` 返回 `LifecycleModule`。原稿 §2.1、§3.1 里"扩展 Module 接口"、"确认 mockModule 是否需要补全 5 个方法"的内容全部作废。
> 2. **必须接入 `main.go`**，不是"不触碰"。示例模块必须在 `main.go` 里真实注册并路由可达，新增一个经真实 handler 链路的 API 烟雾测试。原稿 §1 文件清单"不触碰 main.go"、§4"不修改 web/main.go"的表述作废。
> 3. **示例服务不得调用真实 chrony/systemctl**。原稿 §2.4 选择 chrony 作为示例服务并给出会调用真实 `apt`/`systemctl` 的生产态 `ServiceExecutor`、§3 验收清单第 5 条的真机 chrony 验收步骤，均作废。Phase 1 的示例 `ManagedService` 只允许用注入的 **fake** `ServiceExecutor`（测试与 `main.go` 接入都用 fake，不提供也不要求生产态真实执行器），对应的 systemd unit 名只是测试用的固定字符串常量，不代表面板会真的管理一个名为该字符串的系统服务。

## 0. 前置核验（实施前必须先做，不可跳过）

1. 复核 `common.Module` 零实现者的结论仍成立（设计阶段已跑过一次，零命中）：
   ```bash
   cd web && grep -rn "common\.Module\b" --include=*.go .
   ```
   预期：只命中 `common/module.go` 自身的定义和 `common/module_test.go` 的 `mockModule`。**本次修订后这个结论不再是决策依据**（即便有历史实现者，新接口也走并列的 `LifecycleModule`，不影响 `Module`），只作为惯例核验保留。

2. 确认架构边界测试的真实位置与规则：
   - 文件：`web/arch_boundary_test.go`（`package main`，跑在 `web` 模块根，不在 `common` 或 `modules` 包内）。
   - 规则 1 只扫描 `web/modules/<X>/*.go`（非 `_test.go`）里 import `nas-panel/modules/<Y>` 的情况，按 `allowedModuleDeps` 白名单校验；规则 3 额外约束 `coreModules` 列表不得反向依赖 `ai/tasks/triggers`。
   - 本计划新增的 `web/modules/examplemodule/` 不 import 任何其它 `nas-panel/modules/*`（只依赖 `nas-panel/common` 和标准库），因此**不需要**修改 `allowedModuleDeps` 或 `coreModules`。新增 `web/common/registry.go`、`web/common/service.go` 不在 `modules/` 目录下，该测试的扫描逻辑不会触碰到它们。
   - 验证命令（实施完成后必须跑绿，作为验收的一部分，不是可选项）：
     ```bash
     cd web && go test . -run TestArchBoundaries -v -count=1
     ```

3. 确认 Go module 路径（供下面所有 import 语句使用）：
   ```bash
   head -1 web/go.mod   # 预期: module nas-panel
   ```

## 1. 文件清单（新增/修改）

| 文件 | 操作 | 说明 |
|---|---|---|
| `web/common/module.go` | 修改（纯追加，不改现有 `Module` 接口定义） | 新增 `LifecycleModule` 接口 + `LegacyRegisterFunc`/`WrapLegacy`/`InitContext`/`HealthStatus`/`Migration`/`CapabilityLevel`/`Capabilities` 类型 |
| `web/common/module_test.go` | 修改（追加测试函数，不删不改现有 `mockModule`/`TestModuleInterface`） | 新增 `TestWrapLegacy*`、`TestCapabilities*` 等测试函数 |
| `web/common/registry.go` | 新增 | `Registry`（`LifecycleModule` 生命周期编排） |
| `web/common/registry_test.go` | 新增 | `Registry` 单测 |
| `web/common/service.go` | 新增 | `ManagedService` 接口 + `ServiceRegistry` |
| `web/common/service_test.go` | 新增 | `ServiceRegistry` 单测（fake `ManagedService`） |
| `web/modules/examplemodule/examplemodule.go` | 新增 | 示例模块：实现 `LifecycleModule` 接口，内部托管一个示例 `ManagedService` |
| `web/modules/examplemodule/service.go` | 新增 | 示例 `ManagedService` 实现；`ServiceExecutor` 接口；生产/测试均只用 fake 执行器，不调用真实 systemctl |
| `web/modules/examplemodule/examplemodule_test.go` | 新增 | 示例模块单测 |
| `web/modules/examplemodule/service_test.go` | 新增 | 示例服务单测（fake executor） |
| `web/main.go` | 修改（新增接线代码，不改现有 23 行 `RegisterRoutes` 调用） | import `examplemodule`，建 `common.Registry`，注册示例模块，调 `InitAll`/`RegisterRoutesAll` |
| `web/main_test.go`（或新文件 `web/examplemodule_wiring_test.go`，视现有 `main_test.go` 结构而定） | 新增测试 | 经真实 `main.go` 构建出的 handler 链路命中 `/api/examplemodule/status`，证明接入闭环 |

**不触碰**：`web/modules/base/*`、`web/modules/apps/*`、`web/arch_boundary_test.go`（只读跑测试，不改白名单）、任何前端文件、sudoers/scripts。

> 命名注意：`web/common/services.go`（复数）已存在且另有用途（`AllowedManagedServices()` systemctl 白名单，供 `system`/`config` 模块校验用户提交的服务名）。本计划新增文件命名为单数 `service.go`，避免与之混淆或冲突；两者概念不同，不合并、不互相调用。

## 2. 实施步骤

### 2.1 新增 `LifecycleModule` 等类型到 `web/common/module.go`（纯追加）

现有内容原样保留：

```go
package common

import (
	"net/http"
)

// Module interface that each feature module implements
type Module interface {
	RegisterRoutes(mux *http.ServeMux)
}
```

在其后追加（不修改上面这段一个字符）：

```go
import (
	"log"
	"time"
)

// LifecycleModule 是带完整生命周期语义的新接口，与旧 Module 并存、互不
// 修改对方（设计 doc §四/§五）。现有 23 个模块不要求实现它——它们继续
// 以裸函数形态存在，通过 WrapLegacy 包装后才满足这个接口。
type LifecycleModule interface {
	// Name 返回模块唯一标识，匹配 ^[a-z][a-z0-9_]{1,31}$。
	Name() string
	// Init 执行启动期一次性初始化，不负责注册路由。
	Init(ctx InitContext) error
	// Routes 把模块的 HTTP handler 挂到 mux 上。
	Routes(mux *http.ServeMux)
	// Migrations 返回模块需要执行的数据库迁移步骤列表，无需求返回 nil。
	Migrations() []Migration
	// Health 返回模块当前健康状态。
	Health() HealthStatus
	// Capabilities 返回模块声明的静态能力等级。
	Capabilities() Capabilities
}

// InitContext 是 Init 阶段模块可读取的受限上下文（设计 doc §5.1：故意不做
// 服务定位器，模块间依赖继续走显式 Go import）。
type InitContext struct {
	DataDir string
	Logger  *log.Logger
}

// HealthStatus 是模块/服务自报的健康状态（设计 doc §5.4）。
type HealthStatus struct {
	Status    string // "healthy" | "degraded" | "unhealthy" | "unknown"
	Detail    string
	CheckedAt time.Time
}

const (
	HealthHealthy   = "healthy"
	HealthDegraded  = "degraded"
	HealthUnhealthy = "unhealthy"
	HealthUnknown   = "unknown"
)

// Migration 是模块声明的一条数据库迁移步骤（设计 doc §5.3）。
type Migration struct {
	ID string
	Up func(ctx InitContext) error
}

// CapabilityLevel 是模块自报的能力等级（设计 doc §六，自报声明，Phase 1
// 不做运行期强制）。
type CapabilityLevel int

const (
	CapNone CapabilityLevel = iota
	CapReadSystem
	CapManageOwnService
	CapManageSystem
)

// Capabilities 是模块的静态能力声明。
type Capabilities struct {
	Level           CapabilityLevel
	ManagedServices []string
}

// LegacyRegisterFunc 是现有 23 个模块沿用的裸函数签名，一字不改。
type LegacyRegisterFunc func(mux *http.ServeMux)

// legacyModule 把一个裸 RegisterRoutes 函数包装成 LifecycleModule 接口。
type legacyModule struct {
	name string
	fn   LegacyRegisterFunc
	caps Capabilities
}

// WrapLegacy 包装现有裸函数模块，返回 LifecycleModule（不是 Module）。
// Init/Migrations 返回 nil（no-op 成功）；Health 返回 HealthUnknown
// （legacy 模块没有标准化健康探测，不伪造健康状态）。
func WrapLegacy(name string, fn LegacyRegisterFunc, caps Capabilities) LifecycleModule {
	return &legacyModule{name: name, fn: fn, caps: caps}
}

func (m *legacyModule) Name() string             { return m.name }
func (m *legacyModule) Init(ctx InitContext) error { return nil }
func (m *legacyModule) Routes(mux *http.ServeMux)  { m.fn(mux) }
func (m *legacyModule) Migrations() []Migration    { return nil }
func (m *legacyModule) Health() HealthStatus {
	return HealthStatus{Status: HealthUnknown, CheckedAt: time.Now()}
}
func (m *legacyModule) Capabilities() Capabilities { return m.caps }
```

（实际落地时把两个 `import` 块合并成一个，上面分开写只是为了标注"这些是新增的"。）

### 2.2 新增 `web/common/registry.go`

```go
package common

import (
	"fmt"
	"net/http"
)

// Registry 是 LifecycleModule 的生命周期编排层（设计 doc §四）。不是
// http.ServeMux 的替代品，只编排 Init/Routes/Migrations/Health 的调用
// 顺序；路由最终仍注册到调用方传入的同一个 mux。
type Registry struct {
	modules []LifecycleModule
	byName  map[string]LifecycleModule
}

func NewRegistry() *Registry {
	return &Registry{byName: map[string]LifecycleModule{}}
}

// Register 追加一个模块。重复 name panic——这是启动期就该暴露的编程错误。
func (r *Registry) Register(m LifecycleModule) {
	name := m.Name()
	if _, exists := r.byName[name]; exists {
		panic(fmt.Sprintf("common.Registry: module %q registered twice", name))
	}
	r.byName[name] = m
	r.modules = append(r.modules, m)
}

// InitResult 记录一个模块 Init 调用的结果。
type InitResult struct {
	ModuleName string
	Err        error
}

// InitAll 按注册顺序依次调用每个模块的 Init。遇到失败不中止后续模块的
// Init（面板启动期永不因单个模块失败而卡死，设计 doc §十一）；调用方
// 根据返回的 []InitResult 自行决定日志级别/是否发事件。
func (r *Registry) InitAll(ctx InitContext) []InitResult {
	results := make([]InitResult, 0, len(r.modules))
	for _, m := range r.modules {
		err := m.Init(ctx)
		results = append(results, InitResult{ModuleName: m.Name(), Err: err})
	}
	return results
}

// RoutesAll 按注册顺序调用每个模块的 Routes。调用方必须保证 InitAll
// 已先完成（设计 doc §5.2）。
func (r *Registry) RoutesAll(mux *http.ServeMux) {
	for _, m := range r.modules {
		m.Routes(mux)
	}
}

// MigrationResult 记录一条迁移的执行结果。
type MigrationResult struct {
	ModuleName  string
	MigrationID string
	Err         error
}

// RunMigrationsAll 按注册顺序、每个模块内按声明顺序执行 Migration.Up。
// 单个模块的某条迁移失败：该模块后续迁移跳过执行，但不影响其它模块
// （设计 doc §十一，失败收敛在模块边界内）。
func (r *Registry) RunMigrationsAll(ctx InitContext) []MigrationResult {
	results := []MigrationResult{}
	for _, m := range r.modules {
		for _, mig := range m.Migrations() {
			err := mig.Up(ctx)
			results = append(results, MigrationResult{
				ModuleName:  m.Name(),
				MigrationID: mig.ID,
				Err:         err,
			})
			if err != nil {
				break // 该模块后续迁移跳过，其它模块继续（外层循环的下一次迭代）
			}
		}
	}
	return results
}

// HealthSnapshot 汇总全部已注册模块当前的 Health() 结果。
func (r *Registry) HealthSnapshot() map[string]HealthStatus {
	snap := make(map[string]HealthStatus, len(r.modules))
	for _, m := range r.modules {
		snap[m.Name()] = m.Health()
	}
	return snap
}

// Capabilities 返回已注册模块按 name 索引的能力声明。
func (r *Registry) Capabilities() map[string]Capabilities {
	caps := make(map[string]Capabilities, len(r.modules))
	for _, m := range r.modules {
		caps[m.Name()] = m.Capabilities()
	}
	return caps
}
```

### 2.3 新增 `web/common/service.go`

```go
package common

import "fmt"

// ManagedService 是"面板托管一个后台服务进程"的通用契约（设计 doc §八）。
// 只覆盖服务生命周期（装/启/停/健康/配置路径），不覆盖凭证供给。
type ManagedService interface {
	Name() string
	// UnitName 必须返回编译期常量或从固定枚举派生，不得拼接运行期输入
	// （设计 doc §十安全约束 1）。
	UnitName() string
	Installed() bool
	Install() error
	Uninstall() error
	Enable() error
	Disable() error
	Ready() bool
	HealthCheck() HealthStatus
	// ConfigPaths 返回值必须是编译期常量列表（设计 doc §十安全约束 3）。
	ConfigPaths() []string
}

// ServiceRegistry 是 ManagedService 的注册表，与 Registry（模块注册表）
// 是两个独立的概念（设计 doc §8.2：模块与服务是多对多关系，不合并）。
// 这里不接受任意字符串作为服务名下的"系统 unit"——服务实现自身的
// UnitName() 才是单一可信来源，Register 只按 Name() 建索引，不解释、
// 不校验 unit 名合法性（那是具体 ManagedService 实现的职责）。
type ServiceRegistry struct {
	services map[string]ManagedService
}

func NewServiceRegistry() *ServiceRegistry {
	return &ServiceRegistry{services: map[string]ManagedService{}}
}

func (r *ServiceRegistry) Register(s ManagedService) {
	name := s.Name()
	if _, exists := r.services[name]; exists {
		panic(fmt.Sprintf("common.ServiceRegistry: service %q registered twice", name))
	}
	r.services[name] = s
}

func (r *ServiceRegistry) Get(name string) (ManagedService, bool) {
	s, ok := r.services[name]
	return s, ok
}

func (r *ServiceRegistry) List() []ManagedService {
	all := make([]ManagedService, 0, len(r.services))
	for _, s := range r.services {
		all = append(all, s)
	}
	return all
}

func (r *ServiceRegistry) HealthSnapshot() map[string]HealthStatus {
	snap := make(map[string]HealthStatus, len(r.services))
	for name, s := range r.services {
		snap[name] = s.HealthCheck()
	}
	return snap
}
```

### 2.4 新增示例模块 `web/modules/examplemodule/`

**不接管任何真实服务，不调用真实 systemctl/apt。** 示例 `ManagedService` 的后端是一个注入的 `ServiceExecutor` 接口，`main.go` 接入时同样只传入 fake 实现——Phase 1 没有生产态执行器，这是刻意的：示例模块的目的是验证 SDK 骨架本身能跑通，不是真的托管一个新服务。`serviceUnitName` 是一个固定字符串常量，只用于测试断言"返回值是编译期常量"这件事本身，不代表系统上存在、或将被要求存在这个 unit。

```go
// web/modules/examplemodule/service.go
package examplemodule

import "nas-panel/common"

// serviceUnitName 是示例服务对应的"systemd unit 名"，固定编译期常量
// （设计 doc §十安全约束 1 的示例）。这是 Phase 1 的脚手架常量，不对应
// 系统上真实存在的服务，也不会被任何代码路径传给真实 systemctl。
const serviceUnitName = "nas-examplemodule-demo"

// ServiceExecutor 是 exampleService 依赖的最小副作用接口。Phase 1 只
// 提供 fake 实现（见 *_test.go 与 main.go 接入），不提供、也不要求生产
// 态真实执行器——没有真实服务需要托管，提供一个会调用 apt/systemctl
// 的生产实现只会制造一个无人使用、无法在 CI 验证的假副作用入口。
type ServiceExecutor interface {
	PackageInstalled(unit string) bool
	Install(unit string) error
	EnableUnit(unit string) error
	DisableUnit(unit string) error
	UnitActiveState(unit string) string
	UnitEnabledState(unit string) string
}

// exampleService 是 common.ManagedService 的一个演示实现。
type exampleService struct {
	exec ServiceExecutor
}

func newExampleService(exec ServiceExecutor) *exampleService {
	return &exampleService{exec: exec}
}

func (s *exampleService) Name() string     { return "examplemodule-demo" }
func (s *exampleService) UnitName() string { return serviceUnitName }

func (s *exampleService) Installed() bool { return s.exec.PackageInstalled(serviceUnitName) }
func (s *exampleService) Install() error  { return s.exec.Install(serviceUnitName) }
func (s *exampleService) Uninstall() error {
	_ = s.exec.DisableUnit(serviceUnitName)
	return nil // 不做包卸载，对齐 base 模块现状行为（设计 doc §八 Uninstall 注释）
}
func (s *exampleService) Enable() error  { return s.exec.EnableUnit(serviceUnitName) }
func (s *exampleService) Disable() error { return s.exec.DisableUnit(serviceUnitName) }

func (s *exampleService) Ready() bool {
	return s.Installed() &&
		s.exec.UnitEnabledState(serviceUnitName) == "enabled" &&
		s.exec.UnitActiveState(serviceUnitName) == "active"
}

func (s *exampleService) HealthCheck() common.HealthStatus {
	if s.exec.UnitActiveState(serviceUnitName) == "active" {
		return common.HealthStatus{Status: common.HealthHealthy, Detail: "examplemodule-demo active"}
	}
	return common.HealthStatus{Status: common.HealthUnhealthy, Detail: "examplemodule-demo not active"}
}

func (s *exampleService) ConfigPaths() []string {
	return []string{"/etc/nas-examplemodule-demo/demo.conf"} // 固定常量，不对应真实文件；演示"返回值必须是常量"这一约束
}
```

```go
// web/modules/examplemodule/examplemodule.go
package examplemodule

import (
	"net/http"

	"nas-panel/common"
)

// Module 是本示例模块的 LifecycleModule 接口实现，演示新接口的完整
// 生命周期如何落地，并内部托管一个 ManagedService（exampleService）。
// 这是 Phase 1 唯一允许新增业务代码的地方（设计 doc 非目标：不碰现有
// 23 个模块、不碰 base/apps）。
type Module struct {
	svc *exampleService
}

// New 构造示例模块，exec 由调用方注入（main.go 与测试都传 fake，
// Phase 1 没有生产态真实执行器，见 service.go 顶部说明）。
func New(exec ServiceExecutor) *Module {
	return &Module{svc: newExampleService(exec)}
}

func (m *Module) Name() string { return "examplemodule" }

func (m *Module) Init(ctx common.InitContext) error {
	return nil // 无状态，no-op 成功
}

func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("/api/examplemodule/status", m.handleStatus)
}

func (m *Module) Migrations() []common.Migration {
	return []common.Migration{
		{ID: "examplemodule_001_noop", Up: func(ctx common.InitContext) error { return nil }},
	}
}

func (m *Module) Health() common.HealthStatus {
	return m.svc.HealthCheck()
}

func (m *Module) Capabilities() common.Capabilities {
	return common.Capabilities{
		Level:           common.CapManageOwnService,
		ManagedServices: []string{m.svc.Name()},
	}
}

// handleStatus 是只读状态接口：返回示例服务当前的 Ready/Health 判定，
// 不接受任何写操作（无 install/enable/disable 端点——Phase 1 不需要
// 对外暴露可操作的 API，只需要证明 LifecycleModule 能把路由挂到真实
// mux 上并命中）。
func (m *Module) handleStatus(w http.ResponseWriter, r *http.Request) {
	health := m.svc.HealthCheck()
	w.Header().Set("Content-Type", "application/json")
	writeStatusJSON(w, m.svc.Name(), m.svc.Ready(), health)
}
```

（`writeStatusJSON` 用标准 `encoding/json`，实现时与现有模块的 JSON 响应写法保持一致风格，不引入新的响应框架。）

### 2.5 接入 `web/main.go`（必须，见文首修订说明 2）

在现有 import 块追加：

```go
"nas-panel/modules/examplemodule"
```

在现有模块路由注册段（`dashboard.RegisterRoutes(mux)` 等 23 行）之外、同一函数内，新增一段独立接线，不改动现有 23 行调用本身：

```go
// LifecycleModule SDK 验证：示例模块经 Registry 接入，与现有裸函数
//模块在同一个 mux 上共存（设计 doc §4.3）。Phase 1 不提供生产态
// ServiceExecutor，示例服务永远走 fake（见 examplemodule/service.go）。
moduleRegistry := common.NewRegistry()
moduleRegistry.Register(examplemodule.New(examplemodule.NewNoopExecutor()))
moduleRegistry.InitAll(common.InitContext{DataDir: /* 现有 dataDir 变量 */, Logger: log.Default()})
moduleRegistry.RoutesAll(mux)
```

（`examplemodule.NewNoopExecutor()` 是示例包里导出的一个固定返回值 fake，供 `main.go` 接入时使用——不是"生产执行器"，只是让 `/api/examplemodule/status` 在真实二进制里有确定性的响应，不依赖任何系统状态。具体放置位置：在 `mux := http.NewServeMux()` 之后、`Register module routes` 注释段附近，与现有模块路由注册在视觉上相邻但代码上独立成块，便于日后审查这段是新 SDK 接线而非老模式。）

### 2.6 单测

- `web/common/module_test.go`（追加，不删 `TestModuleInterface`）：
  - `TestWrapLegacy_RoutesDelegates`：`WrapLegacy` 包装一个记录调用的 fake 函数，断言 `Routes` 触发包装函数，mux 收到预期路由。
  - `TestWrapLegacy_HealthUnknown`：断言 `Health()` 返回 `HealthUnknown`。
  - `TestWrapLegacy_CapabilitiesPassthrough`：断言 `Capabilities()` 原样返回构造时传入的值。
  - `TestWrapLegacy_SatisfiesLifecycleModule`：`var _ common.LifecycleModule = WrapLegacy(...)` 编译期检查。
- `web/common/registry_test.go`（新文件）：
  - `TestRegistry_RegisterDuplicatePanics`
  - `TestRegistry_InitAllOrderAndContinueOnFailure`
  - `TestRegistry_RoutesAll`
  - `TestRegistry_RunMigrationsAll_ScopedFailure`
  - `TestRegistry_HealthSnapshotAndCapabilities`
- `web/common/service_test.go`（新文件）：
  - `TestServiceRegistry_RegisterDuplicatePanics`
  - `TestServiceRegistry_GetListHealthSnapshot`
- `web/modules/examplemodule/service_test.go`（新文件，fake `ServiceExecutor`，不跑真实 systemctl）：
  - `TestExampleService_Ready_RequiresInstalledEnabledActive`
  - `TestExampleService_HealthCheck_ReflectsActiveState`
  - `TestExampleService_Uninstall_DisablesButDoesNotRemove`
  - `TestExampleService_UnitNameIsConstant`
- `web/modules/examplemodule/examplemodule_test.go`（新文件）：
  - `TestModule_ImplementsLifecycleModule`：`var _ common.LifecycleModule = (*Module)(nil)`
  - `TestModule_Capabilities_DeclaresManagedService`
  - `TestModule_Migrations_RunsNoop`
  - `TestModule_HandleStatus_ReturnsJSON`：直接构造 `Module`，用 `httptest` 命中 `/api/examplemodule/status`。
- `web/main_test.go`（或新文件）：
  - 一个真实调用 `main.go` 里组装路由那一段逻辑（如需重构出一个可测试的 `buildMux()` 辅助函数以避免整个跑 `main()`，实施时按现有 `main_test.go` 结构决定）的测试，命中 `/api/examplemodule/status`，断言 200 与 JSON 形状——这是"必须接入 main.go"要求的真实证据，不能只在 `examplemodule` 包内自测。

执行命令：

```bash
cd web && go test ./common/... ./modules/examplemodule/... -v -count=1
cd web && go test . -v -count=1  # 覆盖 main 包新增的烟雾测试
```

## 3. 验收清单（实施完成后逐项核对）

1. ```bash
   cd web && GOSUMDB=off go build ./...
   ```
   全量编译通过。确认：现有 `Module` 接口字节不变，`mockModule`/`TestModuleInterface` 不受影响；现有 23 个模块裸函数不受影响。
2. ```bash
   cd web && GOSUMDB=off go test ./... -count=1
   ```
   全绿（等价 `make test`）。
3. ```bash
   cd web && go test . -run TestArchBoundaries -v -count=1
   ```
   绿，且 `git diff web/arch_boundary_test.go` 为空（没有改动白名单）。
4. ```bash
   GOSUMDB=off go vet ./...
   ```
   无新增告警。
5. ```bash
   python3 scripts/check-i18n.py
   ```
   通过（本计划不新增前端文案，预期无影响，仍需实跑确认）。
6. **不执行任何真机 systemctl/apt 操作**——Phase 1 没有真实服务需要托管，示例服务全程只用 fake 执行器，没有真机验收这一项（与原稿第 5 条真机验收清单不同，本修订版明确去掉它）。

## 4. 本计划明确不做的事

- 不改动 `web/modules/base/*`、`web/modules/apps/*` 任何文件。
- 不迁移 `dashboard` 或任何其它现有模块到 `LifecycleModule` 接口（那是 Phase 2，需要独立评审）。
- 不实现 PG/Valkey/Mosquitto 对 `ManagedService` 的真实适配（设计 doc §九只是参照形状，不是本计划任务）。
- 不提供任何生产态 `ServiceExecutor`（会调用真实 `apt`/`systemctl` 的实现）——示例模块全程 fake，参照本文件首部修订说明 3。
- 不新增任何面向用户的前端页面（`/api/examplemodule/status` 只读、不接入前端导航、不写入面向用户的任何手册）。
- 不修改 sudoers 白名单、不新增收口脚本。
- 不 `git add`、不 commit、不 push 本计划产生的任何代码（由任务要求方在后续独立流程中决定是否提交）。
