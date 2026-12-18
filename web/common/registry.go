package common

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

// moduleIdentifierPattern 是模块名的合法标识符格式：小写字母开头，后接
// 1-31 个小写字母/数字/下划线（总长度 2-32）。模块名还要兼任事件
// Source、路由前缀等下游消费者的输入来源，不允许连字符（见 module.go
// 对 LifecycleModule.Name 的接口注释）。
var moduleIdentifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

// serviceIdentifierPattern 是服务名的合法标识符格式：在模块名格式基础上
// 额外允许连字符出现在首字符之后。真实系统服务的 unit 名习惯用连字符
// 分词（如 rclone-s3.service），示例服务 "examplemodule-demo" 同样如此
// ——服务名不像模块名那样被用作事件 Source/路由前缀，放宽这一约束不会
// 破坏下游消费者（见 service.go 对 ManagedService.Name 的接口注释）。
var serviceIdentifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// validateIdentifier 校验 name 是否满足模块名/服务名的安全标识符格式。
// 非法名字在注册期就该暴露为编程错误：这是 unit 名、事件 Source、路由
// 前缀等下游消费者唯一可信的输入来源，提前在这里挡住比在每个消费点
// 各自做防御校验更可靠。kind 决定采用哪套格式："module" 用
// moduleIdentifierPattern（不允许连字符），"service" 用
// serviceIdentifierPattern（允许连字符）。
func validateIdentifier(kind, name string) {
	pattern := moduleIdentifierPattern
	if kind == "service" {
		pattern = serviceIdentifierPattern
	}
	if !pattern.MatchString(name) {
		panic(fmt.Sprintf("common: invalid %s name %q: must match %s", kind, name, pattern.String()))
	}
}

// Registry 是 LifecycleModule 的生命周期编排层。不是 http.ServeMux 的
// 替代品，只编排 Init/Routes/Migrations/Health 的调用顺序；路由最终仍
// 注册到调用方传入的同一个 mux。
type Registry struct {
	modules []LifecycleModule
	byName  map[string]LifecycleModule
	metas   map[string]ModuleMeta
}

func NewRegistry() *Registry {
	return &Registry{byName: map[string]LifecycleModule{}, metas: map[string]ModuleMeta{}}
}

// Register 追加一个模块。nil 模块、非法 name（不满足
// ^[a-z][a-z0-9_]{1,31}$）、重复 name 均 panic——这些都是启动期就该
// 暴露的编程错误，不是运行期可恢复的状态。
func (r *Registry) Register(m LifecycleModule) {
	if m == nil {
		panic("common.Registry: Register called with nil module")
	}
	name := m.Name()
	validateIdentifier("module", name)
	if _, exists := r.byName[name]; exists {
		panic(fmt.Sprintf("common.Registry: module %q registered twice", name))
	}
	r.byName[name] = m
	r.modules = append(r.modules, m)
	if mp, ok := m.(MetaProvider); ok {
		r.metas[name] = mp.Meta()
	} else {
		r.metas[name] = ModuleMeta{}
	}
}

// ModuleInfos 汇总已注册模块的元数据，按档位过滤后返回 GET /api/modules
// 的输出条目。edition 归一化复用 normalizeEdition 口径：nil/空 Editions
// 视为两档可见；未知/非法档位按 nas 处理（fail-closed，与 edition.go 一致）。
// 排序规则：Group 升序、Order 升序、Name 升序；Page 空则回落 Name()，
// Group 空则回落 "main"；Health/Capabilities 取模块自身返回值（legacy
// 包装为 HealthUnknown）。
func (r *Registry) ModuleInfos(edition string) []ModuleInfo {
	ed, ok := normalizeEdition(edition)
	if !ok {
		ed = EditionNAS
	}

	infos := make([]ModuleInfo, 0, len(r.modules))
	for _, m := range r.modules {
		meta := r.metas[m.Name()]
		if !metaVisibleInEdition(meta, ed) {
			continue
		}
		page := meta.Page
		if page == "" {
			page = m.Name()
		}
		group := meta.Group
		if group == "" {
			group = "main"
		}
		infos = append(infos, ModuleInfo{
			Name:         m.Name(),
			Page:         page,
			LabelKey:     meta.LabelKey,
			Icon:         meta.Icon,
			Group:        group,
			Order:        meta.Order,
			Capabilities: m.Capabilities(),
			Health:       m.Health(),
		})
	}

	sort.Slice(infos, func(i, j int) bool {
		if infos[i].Group != infos[j].Group {
			return infos[i].Group < infos[j].Group
		}
		if infos[i].Order != infos[j].Order {
			return infos[i].Order < infos[j].Order
		}
		return infos[i].Name < infos[j].Name
	})
	return infos
}

// metaVisibleInEdition 判定 meta 在指定档位是否可见：Editions 为 nil/空
// 表示全部档位可见；非空时逐项做大小写不敏感比较。
func metaVisibleInEdition(meta ModuleMeta, ed Edition) bool {
	if len(meta.Editions) == 0 {
		return true
	}
	for _, e := range meta.Editions {
		if strings.EqualFold(e, string(ed)) {
			return true
		}
	}
	return false
}

// InitResult 记录一个模块 Init 调用的结果。
type InitResult struct {
	ModuleName string
	Err        error
}

// InitAll 按注册顺序依次调用每个模块的 Init。遇到失败不中止后续模块的
// Init（面板启动期永不因单个模块失败而卡死）；调用方根据返回的
// []InitResult 自行决定日志级别/是否发事件。
func (r *Registry) InitAll(ctx InitContext) []InitResult {
	results := make([]InitResult, 0, len(r.modules))
	for _, m := range r.modules {
		err := m.Init(ctx)
		results = append(results, InitResult{ModuleName: m.Name(), Err: err})
	}
	return results
}

// RoutesAll 按注册顺序调用每个模块的 Routes。调用方必须保证 InitAll
// 已先完成。
func (r *Registry) RoutesAll(mux *http.ServeMux) {
	for _, m := range r.modules {
		m.Routes(mux)
	}
}

// Modules 按注册顺序返回全部已注册模块。用于调用方需要在 InitAll 之前
// 按某种条件（如迁移结果）筛出一个子集、分别编排 Init/Routes 的场景
// （见 main.go 的 migrate → init → routes 编排），不是提供给模块互相
// 发现对方的服务定位器。
func (r *Registry) Modules() []LifecycleModule {
	out := make([]LifecycleModule, len(r.modules))
	copy(out, r.modules)
	return out
}

// MigrationResult 记录一条迁移的执行结果。
type MigrationResult struct {
	ModuleName  string
	MigrationID string
	Err         error
}

// RunMigrationsAll 按注册顺序、每个模块内按声明顺序执行 Migration.Up。
// 单个模块的某条迁移失败：该模块后续迁移跳过执行，但不影响其它模块
// （失败收敛在模块边界内）。
//
// 未声明 Migration.NoOp == true 的迁移被当作失败处理，且不调用其
// Up——原因见 Migration 类型注释：当前没有持久化的迁移记录表，无法安全
// 地让任意迁移在每次进程启动时都重新执行一遍。这不是"跳过"（跳过意味
// 着静默放行），而是显式失败：调用方（main.go）据此阻止该模块继续
// Init/Routes，同一个模块不会悄悄带着一条从未真正执行、也从未被告警
// 的迁移上线。
func (r *Registry) RunMigrationsAll(ctx InitContext) []MigrationResult {
	results := []MigrationResult{}
	for _, m := range r.modules {
		for _, mig := range m.Migrations() {
			var err error
			if mig.NoOp {
				err = mig.Up(ctx)
			} else {
				err = fmt.Errorf("migration %q does not declare NoOp=true: Phase 1 has no persisted migration-version tracking, refusing to run a migration that is not declared safe to re-run on every boot", mig.ID)
			}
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
