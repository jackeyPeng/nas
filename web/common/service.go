package common

import (
	"fmt"
	"sort"
)

// ManagedService 是"面板托管一个后台服务进程"的通用契约。只覆盖服务
// 生命周期（装/启/停/健康/配置路径），不覆盖凭证供给。
type ManagedService interface {
	Name() string
	// UnitName 必须返回编译期常量或从固定枚举派生，不得拼接运行期输入。
	UnitName() string
	Installed() bool
	Install() error
	Uninstall() error
	Enable() error
	Disable() error
	Ready() bool
	HealthCheck() HealthStatus
	// ConfigPaths 返回值必须是编译期常量列表。
	ConfigPaths() []string
}

// ServiceRegistry 是 ManagedService 的注册表，与 Registry（模块注册表）
// 是两个独立的概念：模块与服务是多对多关系，不合并。这里不接受任意
// 字符串作为服务名下的"系统 unit"——服务实现自身的 UnitName() 才是
// 单一可信来源，Register 只按 Name() 建索引，不解释、不校验 unit 名
// 合法性（那是具体 ManagedService 实现的职责）。
type ServiceRegistry struct {
	services map[string]ManagedService
}

func NewServiceRegistry() *ServiceRegistry {
	return &ServiceRegistry{services: map[string]ManagedService{}}
}

// Register 追加一个服务。nil 服务、非法 name（不满足
// ^[a-z][a-z0-9_-]{1,31}$——与 Registry.Register 共用 validateIdentifier，
// 但服务名额外允许连字符，兼容 "examplemodule-demo" 这类真实服务命名
// 习惯）、重复 name 均 panic——这是启动期就该暴露的编程错误。
func (r *ServiceRegistry) Register(s ManagedService) {
	if s == nil {
		panic("common.ServiceRegistry: Register called with nil service")
	}
	name := s.Name()
	validateIdentifier("service", name)
	if _, exists := r.services[name]; exists {
		panic(fmt.Sprintf("common.ServiceRegistry: service %q registered twice", name))
	}
	r.services[name] = s
}

func (r *ServiceRegistry) Get(name string) (ManagedService, bool) {
	s, ok := r.services[name]
	return s, ok
}

// List 返回全部已注册服务，按 Name() 升序排列。map 遍历顺序不保证
// 稳定，这里显式排序以保证调用方（健康汇总、未来的管理页面）拿到
// 确定性的、可重复的顺序。
func (r *ServiceRegistry) List() []ManagedService {
	all := make([]ManagedService, 0, len(r.services))
	for _, s := range r.services {
		all = append(all, s)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name() < all[j].Name() })
	return all
}

func (r *ServiceRegistry) HealthSnapshot() map[string]HealthStatus {
	snap := make(map[string]HealthStatus, len(r.services))
	for name, s := range r.services {
		snap[name] = s.HealthCheck()
	}
	return snap
}
