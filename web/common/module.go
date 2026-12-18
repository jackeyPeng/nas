package common

import (
	"log"
	"net/http"
	"time"
)

// Module interface that each feature module implements
type Module interface {
	RegisterRoutes(mux *http.ServeMux)
}

// LifecycleModule 是带完整生命周期语义的新接口，与旧 Module 并存、互不
// 修改对方（docs/MODULE-SDK.md）。现有模块不要求实现它——它们继续以裸
// 函数形态存在，通过 WrapLegacy 包装后才满足这个接口。
type LifecycleModule interface {
	// Name 返回模块唯一标识，匹配 ^[a-z][a-z0-9_]{1,31}$。
	Name() string
	// Init 执行启动期一次性初始化，不负责注册路由。
	Init(ctx InitContext) error
	// Routes 把模块的 HTTP handler 挂到 mux 上。
	Routes(mux *http.ServeMux)
	// Migrations 返回模块需要执行的数据库迁移步骤列表，无需求返回 nil。
	// 每条迁移必须显式声明 Migration.NoOp = true 才会被实际执行——见
	// Migration 类型注释。
	Migrations() []Migration
	// Health 返回模块当前健康状态。
	Health() HealthStatus
	// Capabilities 返回模块声明的静态能力等级。
	Capabilities() Capabilities
}

// InitContext 是 Init 阶段模块可读取的受限上下文（故意不做服务定位器，
// 模块间依赖继续走显式 Go import）。
type InitContext struct {
	DataDir string
	Logger  *log.Logger
}

// HealthStatus 是模块/服务自报的健康状态。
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

// Migration 是模块声明的一条数据库迁移步骤。
//
// Phase 1 没有版本化、持久化的迁移记录表——现有 23 个模块一律用
// `CREATE TABLE IF NOT EXISTS` 这类自然幂等的 DDL，从未需要"迁移是否已
// 执行过"的持久状态（见 docs/superpowers/specs 设计文档）。在没有这层
// 持久化之前，允许任意 Up 函数跑在"每次进程启动都重新执行一遍"的语义
// 下是危险的：一条本意是"只执行一次"的数据迁移（如字段改名后的数据
// 搬迁）如果被反复执行，会在每次重启时造成数据损坏或重复副作用。
//
// 因此 NoOp 是必须显式声明的安全阀：RunMigrationsAll 只执行
// NoOp == true 的迁移（即 Up 本身承诺是幂等的、可在每次启动重复执行而
// 不产生除了"确认一次成功"之外的任何效果，例如占位/自检/一次性日志）。
// NoOp == false 的迁移会被直接判定为失败而不调用 Up——这不是因为该
// 迁移本身有问题，而是因为当前没有持久化层保证它只跑一次。真正需要
// 一次性数据迁移的模块，必须先引入版本化持久记录（Phase 2+），不能
// 绕过这个安全阀。
type Migration struct {
	ID string
	Up func(ctx InitContext) error
	// NoOp 必须显式设为 true 才会被 RunMigrationsAll 执行，见上方类型
	//注释。默认值 false 代表"未声明幂等性"，会被当作不安全迁移拒绝执行。
	NoOp bool
}

// CapabilityLevel 是模块自报的能力等级（自报声明，Phase 1 不做运行期
// 强制）。
type CapabilityLevel int

const (
	CapNone CapabilityLevel = iota
	CapReadSystem
	CapManageOwnService
	CapManageSystem
)

// Capabilities 是模块的静态能力声明。
type Capabilities struct {
	Level           CapabilityLevel `json:"level"`
	ManagedServices []string        `json:"managed_services"`
}

// LegacyRegisterFunc 是现有模块沿用的裸函数签名，一字不改。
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

func (m *legacyModule) Name() string               { return m.name }
func (m *legacyModule) Init(ctx InitContext) error { return nil }
func (m *legacyModule) Routes(mux *http.ServeMux)  { m.fn(mux) }
func (m *legacyModule) Migrations() []Migration    { return nil }
func (m *legacyModule) Health() HealthStatus {
	return HealthStatus{Status: HealthUnknown, CheckedAt: time.Now()}
}
func (m *legacyModule) Capabilities() Capabilities { return m.caps }
