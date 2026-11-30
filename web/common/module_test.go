package common

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// ============================================================
// module_test.go — Module 接口和中间件测试
//
// 执行方式：
//   cd web && go test ./common/ -v -run TestModule
// ============================================================

// mockModule 实现 Module 接口，用于测试
type mockModule struct {
	routesRegistered bool
}

func (m *mockModule) RegisterRoutes(mux *http.ServeMux) {
	m.routesRegistered = true
	mux.HandleFunc("/test", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}

// TestModuleInterface 验证 Module 接口使用正确
func TestModuleInterface(t *testing.T) {
	m := &mockModule{}
	mux := http.NewServeMux()

	// 调用接口方法
	m.RegisterRoutes(mux)

	if !m.routesRegistered {
		t.Error("RegisterRoutes() did not set routesRegistered flag")
	}

	// 验证路由确实注册了
	req := httptest.NewRequest("GET", "/test", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("registered handler status = %d, want 200", rec.Code)
	}

	// 编译时检查：mockModule 必须实现 Module 接口
	var _ Module = (*mockModule)(nil)
}

// 注: TestLoggingMiddleware 已移除 — LoggingMiddleware 在 5ae1011 中迁移为
// main.go 的 loggingMiddleware（包内私有），common 包不再有此导出函数。

// ============================================================
// LifecycleModule / WrapLegacy 测试（新增，与上面的 Module/mockModule
// 测试互不影响，不修改任何已有内容）。
// ============================================================

// TestWrapLegacy_RoutesDelegates 验证 Routes() 调用会触发包装前的裸函数，
// 且注册的路由在 mux 上真的可达。
func TestWrapLegacy_RoutesDelegates(t *testing.T) {
	called := false
	fn := func(mux *http.ServeMux) {
		called = true
		mux.HandleFunc("/legacy-test", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
	}

	lm := WrapLegacy("legacytest", fn, Capabilities{})
	mux := http.NewServeMux()
	lm.Routes(mux)

	if !called {
		t.Error("Routes() did not invoke the wrapped legacy function")
	}

	req := httptest.NewRequest("GET", "/legacy-test", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("registered handler status = %d, want 200", rec.Code)
	}
}

// TestWrapLegacy_HealthUnknown 验证 legacy 模块没有标准化健康探测，
// Health() 必须返回 HealthUnknown 而不是伪造一个健康状态。
func TestWrapLegacy_HealthUnknown(t *testing.T) {
	lm := WrapLegacy("legacytest", func(mux *http.ServeMux) {}, Capabilities{})
	h := lm.Health()
	if h.Status != HealthUnknown {
		t.Errorf("Health().Status = %q, want %q", h.Status, HealthUnknown)
	}
}

// TestWrapLegacy_CapabilitiesPassthrough 验证 Capabilities() 原样返回
// 构造时传入的值，不做任何改写。
func TestWrapLegacy_CapabilitiesPassthrough(t *testing.T) {
	caps := Capabilities{Level: CapManageOwnService, ManagedServices: []string{"svc-a"}}
	lm := WrapLegacy("legacytest", func(mux *http.ServeMux) {}, caps)

	got := lm.Capabilities()
	if got.Level != caps.Level {
		t.Errorf("Capabilities().Level = %v, want %v", got.Level, caps.Level)
	}
	if len(got.ManagedServices) != 1 || got.ManagedServices[0] != "svc-a" {
		t.Errorf("Capabilities().ManagedServices = %v, want %v", got.ManagedServices, caps.ManagedServices)
	}
}

// TestWrapLegacy_SatisfiesLifecycleModule 是编译期+运行期双重检查：
// WrapLegacy 的返回值必须实现 LifecycleModule（不是旧 Module）。
func TestWrapLegacy_SatisfiesLifecycleModule(t *testing.T) {
	var lm LifecycleModule = WrapLegacy("legacytest", func(mux *http.ServeMux) {}, Capabilities{})

	if lm.Name() != "legacytest" {
		t.Errorf("Name() = %q, want %q", lm.Name(), "legacytest")
	}
	if err := lm.Init(InitContext{}); err != nil {
		t.Errorf("Init() = %v, want nil", err)
	}
	if migs := lm.Migrations(); migs != nil {
		t.Errorf("Migrations() = %v, want nil", migs)
	}
}
