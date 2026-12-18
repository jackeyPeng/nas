package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nas-panel/common"
)

func TestParseVersionFlag(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"long flag", []string{"nas-panel", "--version"}, true},
		{"short flag", []string{"nas-panel", "-v"}, true},
		{"no args", []string{"nas-panel"}, false},
		{"other subcommand", []string{"nas-panel", "serve"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := parseVersionFlag(c.args); got != c.want {
				t.Errorf("parseVersionFlag(%v) = %v, want %v", c.args, got, c.want)
			}
		})
	}
}

// TestRegisterExampleModuleSDK_RealWiringServesStatus 是 Module SDK
// 接入 main.go 的烟雾测试：经真实的 registerExampleModuleSDK（main()
// 实际调用的同一个函数）构建出的 mux，携带有效 Bearer token 命中
// /api/examplemodule/status 必须返回 200 与预期 JSON 形状。这是
// "必须接入 main.go" 要求的真实证据，不是只在 examplemodule 包内自测。
func TestRegisterExampleModuleSDK_RealWiringServesStatus(t *testing.T) {
	common.InitAuth("test-secret-main-wiring")
	token, err := common.CreateToken("tester")
	if err != nil {
		t.Fatalf("CreateToken() error = %v", err)
	}

	mux := http.NewServeMux()
	if err := registerExampleModuleSDK(mux, t.TempDir()); err != nil {
		t.Fatalf("registerExampleModuleSDK() error = %v, want nil", err)
	}

	req := httptest.NewRequest("GET", "/api/examplemodule/status", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/examplemodule/status via real main.go wiring = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var body struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response body is not valid JSON: %v (body=%s)", err, rec.Body.String())
	}
	if body.Name != "examplemodule-demo" {
		t.Errorf("body.Name = %q, want examplemodule-demo", body.Name)
	}
}

// TestRegisterExampleModuleSDK_RequiresAuth 验证经真实 main.go 接线路径
// 装出的 /api/examplemodule/status 挂了鉴权：不带 token 必须 401。
func TestRegisterExampleModuleSDK_RequiresAuth(t *testing.T) {
	common.InitAuth("test-secret-main-wiring")

	mux := http.NewServeMux()
	if err := registerExampleModuleSDK(mux, t.TempDir()); err != nil {
		t.Fatalf("registerExampleModuleSDK() error = %v, want nil", err)
	}

	req := httptest.NewRequest("GET", "/api/examplemodule/status", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/examplemodule/status without token via real main.go wiring = %d, want 401", rec.Code)
	}
}

// failingLifecycleModule 是测试专用的 common.LifecycleModule 假实现，
// Init 恒定失败，用于证明 initAndRouteModuleSDK 在模块 Init 失败时绝不
// 注册该模块的路由——不是伪造的"看起来可用"状态。
type failingLifecycleModule struct {
	name    string
	routed  bool
	initErr error
}

func (m *failingLifecycleModule) Name() string                   { return m.name }
func (m *failingLifecycleModule) Init(common.InitContext) error  { return m.initErr }
func (m *failingLifecycleModule) Routes(mux *http.ServeMux)      { m.routed = true }
func (m *failingLifecycleModule) Migrations() []common.Migration { return nil }
func (m *failingLifecycleModule) Health() common.HealthStatus {
	return common.HealthStatus{Status: common.HealthUnknown}
}
func (m *failingLifecycleModule) Capabilities() common.Capabilities { return common.Capabilities{} }

// TestInitAndRouteModuleSDK_InitFailureBlocksRoutes 是 Fix 2 的核心
// 回归测试：模块 Init 失败时，initAndRouteModuleSDK 必须返回非 nil
// error，且绝不能调用该模块的 Routes（不能假装一个初始化失败的模块
// 可用）。
func TestInitAndRouteModuleSDK_InitFailureBlocksRoutes(t *testing.T) {
	reg := common.NewRegistry()
	failing := &failingLifecycleModule{name: "examplemodule", initErr: errors.New("boom")}
	reg.Register(failing)

	mux := http.NewServeMux()
	err := initAndRouteModuleSDK(reg, mux, t.TempDir())

	if err == nil {
		t.Fatal("initAndRouteModuleSDK() error = nil, want non-nil when Init fails")
	}
	if failing.routed {
		t.Error("Routes() was called despite Init failure; routes must not be registered")
	}

	req := httptest.NewRequest("GET", "/api/examplemodule/status", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /api/examplemodule/status after Init failure = %d, want 404 (no route registered)", rec.Code)
	}
}

// TestInitAndRouteModuleSDK_InitSuccessRegistersRoutes 对照组：Init
// 成功时必须正常调用 Routes。
func TestInitAndRouteModuleSDK_InitSuccessRegistersRoutes(t *testing.T) {
	reg := common.NewRegistry()
	ok := &failingLifecycleModule{name: "examplemodule", initErr: nil}
	reg.Register(ok)

	mux := http.NewServeMux()
	if err := initAndRouteModuleSDK(reg, mux, t.TempDir()); err != nil {
		t.Fatalf("initAndRouteModuleSDK() error = %v, want nil", err)
	}
	if !ok.routed {
		t.Error("Routes() was not called despite Init success")
	}
}

type isolatedLifecycleModule struct {
	name       string
	path       string
	initErr    error
	initCalled bool
}

func (m *isolatedLifecycleModule) Name() string { return m.name }
func (m *isolatedLifecycleModule) Init(common.InitContext) error {
	m.initCalled = true
	return m.initErr
}
func (m *isolatedLifecycleModule) Routes(mux *http.ServeMux) {
	mux.HandleFunc(m.path, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
}
func (m *isolatedLifecycleModule) Migrations() []common.Migration { return nil }
func (m *isolatedLifecycleModule) Health() common.HealthStatus {
	return common.HealthStatus{Status: common.HealthUnknown}
}
func (m *isolatedLifecycleModule) Capabilities() common.Capabilities { return common.Capabilities{} }

func TestInitAndRouteModuleSDK_IsolatesInitFailurePerModule(t *testing.T) {
	reg := common.NewRegistry()
	failed := &isolatedLifecycleModule{
		name:    "failedmodule",
		path:    "/api/failedmodule/status",
		initErr: errors.New("init failed"),
	}
	succeeded := &isolatedLifecycleModule{
		name: "successmodule",
		path: "/api/successmodule/status",
	}
	reg.Register(failed)
	reg.Register(succeeded)

	mux := http.NewServeMux()
	err := initAndRouteModuleSDK(reg, mux, t.TempDir())
	if err == nil {
		t.Fatal("initAndRouteModuleSDK() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), failed.name) {
		t.Errorf("error = %q, want failed module name %q", err, failed.name)
	}
	if strings.Contains(err.Error(), succeeded.name) {
		t.Errorf("error = %q, must not contain successful module name %q", err, succeeded.name)
	}
	if !failed.initCalled || !succeeded.initCalled {
		t.Errorf("Init calls = failed:%v succeeded:%v, want both true", failed.initCalled, succeeded.initCalled)
	}

	cases := []struct {
		name string
		path string
		want int
	}{
		{name: "failed module", path: failed.path, want: http.StatusNotFound},
		{name: "successful module", path: succeeded.path, want: http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("GET %s = %d, want %d", tc.path, rec.Code, tc.want)
			}
		})
	}
}

// migratingLifecycleModule 是测试专用的 common.LifecycleModule 假实现，
// Migrations()/Init()/Routes() 各自的调用都可观测，用于验证
// migrate → init → routes 的编排顺序与失败阻断语义。
type migratingLifecycleModule struct {
	name         string
	migrations   []common.Migration
	initErr      error
	initCalled   bool
	routesCalled bool
}

func (m *migratingLifecycleModule) Name() string { return m.name }
func (m *migratingLifecycleModule) Init(common.InitContext) error {
	m.initCalled = true
	return m.initErr
}
func (m *migratingLifecycleModule) Routes(mux *http.ServeMux) { m.routesCalled = true }
func (m *migratingLifecycleModule) Migrations() []common.Migration {
	return m.migrations
}
func (m *migratingLifecycleModule) Health() common.HealthStatus {
	return common.HealthStatus{Status: common.HealthUnknown}
}
func (m *migratingLifecycleModule) Capabilities() common.Capabilities { return common.Capabilities{} }

// TestInitAndRouteModuleSDK_MigrationFailureBlocksInitAndRoutes 是迁移
// 接线的核心回归测试：模块的迁移失败时，initAndRouteModuleSDK 必须
// 返回非 nil error，且绝不能调用该模块的 Init 或 Routes——迁移失败要
// 挡在 Init 之前，不是只挡路由。
func TestInitAndRouteModuleSDK_MigrationFailureBlocksInitAndRoutes(t *testing.T) {
	reg := common.NewRegistry()
	m := &migratingLifecycleModule{
		name: "examplemodule",
		migrations: []common.Migration{
			{ID: "bad_001", NoOp: false, Up: func(common.InitContext) error { return nil }},
		},
	}
	reg.Register(m)

	mux := http.NewServeMux()
	err := initAndRouteModuleSDK(reg, mux, t.TempDir())

	if err == nil {
		t.Fatal("initAndRouteModuleSDK() error = nil, want non-nil when a migration is rejected")
	}
	if m.initCalled {
		t.Error("Init() was called despite migration failure; migration failure must block Init")
	}
	if m.routesCalled {
		t.Error("Routes() was called despite migration failure; routes must not be registered")
	}
}

// TestInitAndRouteModuleSDK_NoopMigrationRunsThenInitThenRoutes 对照组：
// 声明 NoOp=true 的迁移成功执行后，Init 和 Routes 必须正常跑完整条
// 链路。
func TestInitAndRouteModuleSDK_NoopMigrationRunsThenInitThenRoutes(t *testing.T) {
	reg := common.NewRegistry()
	var migRan bool
	m := &migratingLifecycleModule{
		name: "examplemodule",
		migrations: []common.Migration{
			{ID: "ok_001", NoOp: true, Up: func(common.InitContext) error { migRan = true; return nil }},
		},
	}
	reg.Register(m)

	mux := http.NewServeMux()
	if err := initAndRouteModuleSDK(reg, mux, t.TempDir()); err != nil {
		t.Fatalf("initAndRouteModuleSDK() error = %v, want nil", err)
	}
	if !migRan {
		t.Error("declared NoOp migration did not run")
	}
	if !m.initCalled {
		t.Error("Init() was not called after a successful migration")
	}
	if !m.routesCalled {
		t.Error("Routes() was not called after successful migration+init")
	}
}

// TestRegisterHubRoutes 验证 registerHubRoutes 按档位裁剪 apps/base 路由：
// 纯NAS版（EditionNAS）下 /api/apps*、/apps/*、/api/base* 均未注册
// （mux.Handler 返回的 pattern 为空字符串），家庭数字中心版（EditionHub）
// 下均已注册（pattern 非空）。只断言路由表是否挂上，不实际调用 handler
// （handler 依赖 apps/base 的 db 单例，未 InitApps/InitBase 时调用会
// panic，这里不需要也不应该跑到那一步）。
func TestRegisterHubRoutes(t *testing.T) {
	paths := []string{"/api/apps", "/api/apps/demo", "/api/base", "/apps/demo/"}

	t.Run("nas 档位不注册", func(t *testing.T) {
		mux := http.NewServeMux()
		registerHubRoutes(mux, common.EditionNAS)
		for _, p := range paths {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			_, pattern := mux.Handler(req)
			if pattern != "" {
				t.Errorf("nas 档位下 %s 的 pattern = %q，want 空（未注册）", p, pattern)
			}
		}
	})

	t.Run("hub 档位注册", func(t *testing.T) {
		mux := http.NewServeMux()
		registerHubRoutes(mux, common.EditionHub)
		for _, p := range paths {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			_, pattern := mux.Handler(req)
			if pattern == "" {
				t.Errorf("hub 档位下 %s 的 pattern 为空，want 已注册", p)
			}
		}
	})
}
