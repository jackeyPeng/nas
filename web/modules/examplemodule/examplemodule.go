package examplemodule

import (
	"encoding/json"
	"net/http"

	"nas-panel/common"
)

// Module 是本示例模块的 common.LifecycleModule 接口实现，演示新接口的
// 完整生命周期如何落地，并内部托管一个 ManagedService（exampleService）。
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
	mux.HandleFunc("/api/examplemodule/status", common.AuthMiddleware(m.handleStatus))
}

// Migrations 返回唯一一条迁移：一个纯粹的、无状态的占位步骤，显式声明
// NoOp: true（见 common.Migration 类型注释）——它本身什么都不做，也不
// 需要持久化的"是否已执行过"记录，可以在每次进程启动时安全地重复执行。
// 这不是偶然留空的占位，而是演示 NoOp 安全阀的用法：任何真正需要
// 一次性数据迁移的模块，都必须先有版本化持久记录（Phase 2+ 的工作），
// 不能照抄这个例子直接把 NoOp 设为 true。
func (m *Module) Migrations() []common.Migration {
	return []common.Migration{
		{ID: "examplemodule_001_noop", NoOp: true, Up: func(ctx common.InitContext) error { return nil }},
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

func (m *Module) Meta() common.ModuleMeta {
	return common.ModuleMeta{Page: "examplemodule"}
}

// statusResponse 是 handleStatus 的 JSON 响应形状。
type statusResponse struct {
	Name   string              `json:"name"`
	Ready  bool                `json:"ready"`
	Health common.HealthStatus `json:"health"`
}

// handleStatus 是只读状态接口：返回示例服务当前的 Ready/Health 判定，
// 不接受任何写操作（无 install/enable/disable 端点——Phase 1 不需要
// 对外暴露可操作的 API，只需要证明 LifecycleModule 能把路由挂到真实
// mux 上并命中）。
func (m *Module) handleStatus(w http.ResponseWriter, r *http.Request) {
	health := m.svc.HealthCheck()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(statusResponse{
		Name:   m.svc.Name(),
		Ready:  m.svc.Ready(),
		Health: health,
	})
}
