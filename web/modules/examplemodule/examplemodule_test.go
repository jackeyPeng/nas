package examplemodule

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"nas-panel/common"
)

// TestModule_ImplementsLifecycleModule 是编译期检查：Module 必须实现
// common.LifecycleModule（不是旧的 common.Module）。
func TestModule_ImplementsLifecycleModule(t *testing.T) {
	var _ common.LifecycleModule = New(&fakeExecutor{})
}

func TestModule_Name(t *testing.T) {
	m := New(&fakeExecutor{})
	if m.Name() != "examplemodule" {
		t.Errorf("Name() = %q, want %q", m.Name(), "examplemodule")
	}
}

func TestModule_Meta(t *testing.T) {
	m := New(&fakeExecutor{})
	if got := m.Meta().Page; got != "examplemodule" {
		t.Errorf("Meta().Page = %q, want %q", got, "examplemodule")
	}
}

func TestModule_Init_NoopSuccess(t *testing.T) {
	m := New(&fakeExecutor{})
	if err := m.Init(common.InitContext{}); err != nil {
		t.Errorf("Init() = %v, want nil", err)
	}
}

func TestModule_Capabilities_DeclaresManagedService(t *testing.T) {
	m := New(&fakeExecutor{})
	caps := m.Capabilities()
	if caps.Level != common.CapManageOwnService {
		t.Errorf("Capabilities().Level = %v, want %v", caps.Level, common.CapManageOwnService)
	}
	if len(caps.ManagedServices) != 1 || caps.ManagedServices[0] != "examplemodule-demo" {
		t.Errorf("Capabilities().ManagedServices = %v, want [examplemodule-demo]", caps.ManagedServices)
	}
}

func TestModule_Migrations_RunsNoop(t *testing.T) {
	m := New(&fakeExecutor{})
	migs := m.Migrations()
	if len(migs) == 0 {
		t.Fatal("Migrations() returned none, want at least one no-op migration")
	}
	for _, mig := range migs {
		if err := mig.Up(common.InitContext{}); err != nil {
			t.Errorf("Migration %q.Up() = %v, want nil", mig.ID, err)
		}
	}
}

func TestModule_Health_DelegatesToService(t *testing.T) {
	m := New(&fakeExecutor{activeState: "active"})
	h := m.Health()
	if h.Status != common.HealthHealthy {
		t.Errorf("Health().Status = %q, want %q", h.Status, common.HealthHealthy)
	}
}

// TestModule_HandleStatus_ReturnsJSON 直接构造 Module，携带有效 Bearer
// token 命中 /api/examplemodule/status，断言 200 与 JSON 形状。
func TestModule_HandleStatus_ReturnsJSON(t *testing.T) {
	common.InitAuth("test-secret-examplemodule")
	token, err := common.CreateToken("tester")
	if err != nil {
		t.Fatalf("CreateToken() error = %v", err)
	}

	m := New(&fakeExecutor{installed: true, activeState: "active", enabledState: "enabled"})
	mux := http.NewServeMux()
	m.Routes(mux)

	req := httptest.NewRequest("GET", "/api/examplemodule/status", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/examplemodule/status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var body struct {
		Name   string `json:"name"`
		Ready  bool   `json:"ready"`
		Health struct {
			Status string `json:"status"`
		} `json:"health"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response body is not valid JSON: %v (body=%s)", err, rec.Body.String())
	}
	if body.Name != "examplemodule-demo" {
		t.Errorf("body.Name = %q, want examplemodule-demo", body.Name)
	}
	if !body.Ready {
		t.Error("body.Ready = false, want true (executor reports installed+active+enabled)")
	}
	if body.Health.Status != common.HealthHealthy {
		t.Errorf("body.Health.Status = %q, want %q", body.Health.Status, common.HealthHealthy)
	}
}

// TestModule_HandleStatus_RequiresAuth 验证 /api/examplemodule/status
// 挂了 common.AuthMiddleware：不带/带无效 token 必须 401，不能把这个只读
// 状态接口暴露给未登录的调用方。
func TestModule_HandleStatus_RequiresAuth(t *testing.T) {
	common.InitAuth("test-secret-examplemodule")

	m := New(&fakeExecutor{installed: true, activeState: "active", enabledState: "enabled"})
	mux := http.NewServeMux()
	m.Routes(mux)

	cases := []struct {
		name   string
		header string
	}{
		{"no header", ""},
		{"invalid token", "Bearer not-a-real-token"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/api/examplemodule/status", nil)
			if c.header != "" {
				req.Header.Set("Authorization", c.header)
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("GET /api/examplemodule/status (%s) = %d, want 401", c.name, rec.Code)
			}
		})
	}
}

// TestNewNoopExecutor_IsDeterministicFake 验证 main.go 接入用的导出 fake
// 的只读方法不依赖任何系统状态，返回值恒定；会改变系统状态的方法
// 诚实地报告"不支持"，而不是伪造成功。
func TestNewNoopExecutor_IsDeterministicFake(t *testing.T) {
	exec := NewNoopExecutor()
	if exec.PackageInstalled(serviceUnitName) {
		t.Error("NewNoopExecutor().PackageInstalled() = true, want false (demo service is never actually installed)")
	}
	if got := exec.UnitActiveState(serviceUnitName); got != "inactive" {
		t.Errorf("NewNoopExecutor().UnitActiveState() = %q, want %q", got, "inactive")
	}
	if got := exec.UnitEnabledState(serviceUnitName); got != "disabled" {
		t.Errorf("NewNoopExecutor().UnitEnabledState() = %q, want %q", got, "disabled")
	}
	// Install/EnableUnit/DisableUnit 没有生产态实现：诚实返回
	// ErrUnsupported，不能假装系统调用已经成功执行。
	if err := exec.Install(serviceUnitName); err != ErrUnsupported {
		t.Errorf("NewNoopExecutor().Install() = %v, want ErrUnsupported", err)
	}
	if err := exec.EnableUnit(serviceUnitName); err != ErrUnsupported {
		t.Errorf("NewNoopExecutor().EnableUnit() = %v, want ErrUnsupported", err)
	}
	if err := exec.DisableUnit(serviceUnitName); err != ErrUnsupported {
		t.Errorf("NewNoopExecutor().DisableUnit() = %v, want ErrUnsupported", err)
	}
}
