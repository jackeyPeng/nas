package common

// ModuleMeta 是模块的静态展示/路由元数据，全部可缺省（零值 = 不声明）。
type ModuleMeta struct {
	Page     string
	LabelKey string
	Icon     string
	Group    string
	Order    int
	Editions []string
}

// MetaProvider 是可选接口：实现了它，Registry 才能汇总模块元数据。
type MetaProvider interface {
	Meta() ModuleMeta
}

// ModuleInfo 是 GET /api/modules 的单条输出。
type ModuleInfo struct {
	Name         string       `json:"name"`
	Page         string       `json:"page"`
	LabelKey     string       `json:"label_key"`
	Icon         string       `json:"icon"`
	Group        string       `json:"group"`
	Order        int          `json:"order"`
	Capabilities Capabilities `json:"capabilities"`
	Health       HealthStatus `json:"health"`
}

// HealthItem 是可由模块贡献的健康检查项定义。
type HealthItem struct {
	ID          int
	Category    string
	Name        string
	Description string
	Check       func() (status, detail string)
}

// HealthItemProvider 是可选的模块健康检查项贡献接口。
type HealthItemProvider interface {
	HealthItems() []HealthItem
}

// metaLegacyModule keeps legacy route registration compatible while exposing metadata.
type metaLegacyModule struct {
	*legacyModule
	meta ModuleMeta
}

func (m *metaLegacyModule) Meta() ModuleMeta { return m.meta }

// WrapLegacyWithMeta wraps a legacy route function and attaches static metadata.
func WrapLegacyWithMeta(name string, fn LegacyRegisterFunc, caps Capabilities, meta ModuleMeta) LifecycleModule {
	return &metaLegacyModule{
		legacyModule: &legacyModule{name: name, fn: fn, caps: caps},
		meta:         meta,
	}
}

var _ MetaProvider = (*metaLegacyModule)(nil)
