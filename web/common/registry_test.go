package common

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// ============================================================
// registry_test.go — Registry（LifecycleModule 生命周期编排）测试
// ============================================================

// fakeLifecycleModule 是测试用的 LifecycleModule 实现，各方法行为均可
// 从外部注入，不依赖任何真实系统命令。
type fakeLifecycleModule struct {
	name       string
	initErr    error
	initCalled bool
	migrations []Migration
	health     HealthStatus
	caps       Capabilities
	routesFn   func(mux *http.ServeMux)
}

func (m *fakeLifecycleModule) Name() string { return m.name }
func (m *fakeLifecycleModule) Init(ctx InitContext) error {
	m.initCalled = true
	return m.initErr
}
func (m *fakeLifecycleModule) Routes(mux *http.ServeMux) {
	if m.routesFn != nil {
		m.routesFn(mux)
	}
}
func (m *fakeLifecycleModule) Migrations() []Migration    { return m.migrations }
func (m *fakeLifecycleModule) Health() HealthStatus       { return m.health }
func (m *fakeLifecycleModule) Capabilities() Capabilities { return m.caps }

func TestRegistry_RegisterDuplicatePanics(t *testing.T) {
	r := NewRegistry()
	r.Register(&fakeLifecycleModule{name: "dup"})

	defer func() {
		if recover() == nil {
			t.Error("Register() with duplicate name did not panic")
		}
	}()
	r.Register(&fakeLifecycleModule{name: "dup"})
}

// TestRegistry_RegisterNilModulePanics 对齐 ServiceRegistry/其它注册表
// 的防御性校验：nil 模块是编程错误，必须在启动期显式 panic，而不是在
// InitAll/RoutesAll 里产生空指针解引用把堆栈甩给调用方。
func TestRegistry_RegisterNilModulePanics(t *testing.T) {
	r := NewRegistry()
	defer func() {
		if recover() == nil {
			t.Error("Register(nil) did not panic")
		}
	}()
	r.Register(nil)
}

// TestRegistry_RegisterInvalidNamePanics 校验 Name() 必须满足文档声明
// 的 ^[a-z][a-z0-9_]{1,31}$（见 common/module.go 对 LifecycleModule.Name
// 的注释），非法名字必须在注册期 panic，而不是静默接受后在别处（路由、
// 日志、事件）产生无法预期的行为。
func TestRegistry_RegisterInvalidNamePanics(t *testing.T) {
	cases := []struct {
		name string
		id   string
	}{
		{"empty", ""},
		{"too short (1 char)", "a"},
		{"uppercase", "Examplemodule"},
		{"starts with digit", "1module"},
		{"starts with underscore", "_module"},
		{"contains hyphen", "example-module"},
		{"contains space", "example module"},
		{"too long (33 chars)", "abcdefghijklmnopqrstuvwxyzabcdefg"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := NewRegistry()
			defer func() {
				if recover() == nil {
					t.Errorf("Register() with name %q did not panic", c.id)
				}
			}()
			r.Register(&fakeLifecycleModule{name: c.id})
		})
	}
}

// TestRegistry_RegisterValidNameBoundaries 验证正则边界本身没有被校验
// 逻辑误伤：最短合法名（2 字符）、最长合法名（32 字符）、含数字与下划线
// 都必须注册成功。
func TestRegistry_RegisterValidNameBoundaries(t *testing.T) {
	cases := []string{
		"ab",                              // 2 字符，最短合法长度
		"a2",                              // 数字不在首位
		"a_b",                             // 下划线
		"abcdefghijklmnopqrstuvwxyzabcd",  // 31 字符
		"abcdefghijklmnopqrstuvwxyzabcde", // 32 字符，最长合法长度
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			r := NewRegistry()
			r.Register(&fakeLifecycleModule{name: name})
			if _, ok := r.byName[name]; !ok {
				t.Errorf("Register() with valid name %q was not registered", name)
			}
		})
	}
}

func TestRegistry_InitAllOrderAndContinueOnFailure(t *testing.T) {
	r := NewRegistry()
	first := &fakeLifecycleModule{name: "first", initErr: errors.New("boom")}
	second := &fakeLifecycleModule{name: "second"}
	r.Register(first)
	r.Register(second)

	results := r.InitAll(InitContext{})

	if !first.initCalled || !second.initCalled {
		t.Fatal("InitAll() did not call Init on all modules")
	}
	if len(results) != 2 {
		t.Fatalf("InitAll() returned %d results, want 2", len(results))
	}
	if results[0].ModuleName != "first" || results[0].Err == nil {
		t.Errorf("results[0] = %+v, want ModuleName=first with error", results[0])
	}
	if results[1].ModuleName != "second" || results[1].Err != nil {
		t.Errorf("results[1] = %+v, want ModuleName=second with nil error", results[1])
	}
}

func TestRegistry_RoutesAll(t *testing.T) {
	r := NewRegistry()
	r.Register(&fakeLifecycleModule{
		name: "module_a",
		routesFn: func(mux *http.ServeMux) {
			mux.HandleFunc("/a-route", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})
		},
	})
	r.Register(&fakeLifecycleModule{
		name: "module_b",
		routesFn: func(mux *http.ServeMux) {
			mux.HandleFunc("/b-route", func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusTeapot)
			})
		},
	})

	mux := http.NewServeMux()
	r.RoutesAll(mux)

	for path, want := range map[string]int{"/a-route": http.StatusOK, "/b-route": http.StatusTeapot} {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("GET %s = %d, want %d", path, rec.Code, want)
		}
	}
}

func TestRegistry_RunMigrationsAll_ScopedFailure(t *testing.T) {
	r := NewRegistry()

	var secondMigRan bool
	failing := &fakeLifecycleModule{
		name: "failing",
		migrations: []Migration{
			{ID: "failing_001", NoOp: true, Up: func(ctx InitContext) error { return errors.New("migration failed") }},
			{ID: "failing_002", NoOp: true, Up: func(ctx InitContext) error { secondMigRan = true; return nil }},
		},
	}
	var otherMigRan bool
	other := &fakeLifecycleModule{
		name: "other",
		migrations: []Migration{
			{ID: "other_001", NoOp: true, Up: func(ctx InitContext) error { otherMigRan = true; return nil }},
		},
	}
	r.Register(failing)
	r.Register(other)

	results := r.RunMigrationsAll(InitContext{})

	if secondMigRan {
		t.Error("RunMigrationsAll() ran a migration after a failure in the same module")
	}
	if !otherMigRan {
		t.Error("RunMigrationsAll() did not run the other module's migration after the first module failed")
	}

	if len(results) != 2 {
		t.Fatalf("RunMigrationsAll() returned %d results, want 2 (1 failing + 1 other)", len(results))
	}
	if results[0].ModuleName != "failing" || results[0].MigrationID != "failing_001" || results[0].Err == nil {
		t.Errorf("results[0] = %+v, want failing/failing_001 with error", results[0])
	}
	if results[1].ModuleName != "other" || results[1].MigrationID != "other_001" || results[1].Err != nil {
		t.Errorf("results[1] = %+v, want other/other_001 with nil error", results[1])
	}
}

// TestRegistry_RunMigrationsAll_RejectsNonNoopWithoutRunningUp 是迁移
// 安全阀的核心回归测试：没有显式声明 NoOp=true 的迁移必须被判定为失败，
// 且 Up 绝不能被调用——没有持久化的迁移记录表时，不能假设任意 Up 函数
// 能安全地在每次启动时重复执行。
func TestRegistry_RunMigrationsAll_RejectsNonNoopWithoutRunningUp(t *testing.T) {
	r := NewRegistry()

	var upCalled bool
	m := &fakeLifecycleModule{
		name: "unsafe",
		migrations: []Migration{
			{ID: "unsafe_001", NoOp: false, Up: func(ctx InitContext) error { upCalled = true; return nil }},
		},
	}
	r.Register(m)

	results := r.RunMigrationsAll(InitContext{})

	if upCalled {
		t.Error("RunMigrationsAll() called Up on a migration that does not declare NoOp=true")
	}
	if len(results) != 1 {
		t.Fatalf("RunMigrationsAll() returned %d results, want 1", len(results))
	}
	if results[0].Err == nil {
		t.Error("RunMigrationsAll() result Err = nil, want non-nil for a non-NoOp migration")
	}
}

// TestRegistry_RunMigrationsAll_RunsDeclaredNoop 对照组：显式声明
// NoOp=true 的迁移必须正常执行 Up 且成功返回。
func TestRegistry_RunMigrationsAll_RunsDeclaredNoop(t *testing.T) {
	r := NewRegistry()

	var upCalled bool
	m := &fakeLifecycleModule{
		name: "safe",
		migrations: []Migration{
			{ID: "safe_001", NoOp: true, Up: func(ctx InitContext) error { upCalled = true; return nil }},
		},
	}
	r.Register(m)

	results := r.RunMigrationsAll(InitContext{})

	if !upCalled {
		t.Error("RunMigrationsAll() did not call Up on a migration declared NoOp=true")
	}
	if len(results) != 1 || results[0].Err != nil {
		t.Errorf("RunMigrationsAll() results = %+v, want 1 result with nil error", results)
	}
}

// TestRegistry_RunMigrationsAll_NonNoopFailureScopedToModule 验证
// NoOp 拒绝走的是与其它失败一样的"模块内后续跳过、跨模块不受影响"
// 收敛规则，不是另起一套特例行为。
func TestRegistry_RunMigrationsAll_NonNoopFailureScopedToModule(t *testing.T) {
	r := NewRegistry()

	var secondMigRan bool
	unsafe := &fakeLifecycleModule{
		name: "unsafe",
		migrations: []Migration{
			{ID: "unsafe_001", NoOp: false, Up: func(ctx InitContext) error { return nil }},
			{ID: "unsafe_002", NoOp: true, Up: func(ctx InitContext) error { secondMigRan = true; return nil }},
		},
	}
	var otherMigRan bool
	other := &fakeLifecycleModule{
		name: "other",
		migrations: []Migration{
			{ID: "other_001", NoOp: true, Up: func(ctx InitContext) error { otherMigRan = true; return nil }},
		},
	}
	r.Register(unsafe)
	r.Register(other)

	r.RunMigrationsAll(InitContext{})

	if secondMigRan {
		t.Error("RunMigrationsAll() ran a later migration in the same module after a NoOp-rejection failure")
	}
	if !otherMigRan {
		t.Error("RunMigrationsAll() did not run the other module's migration after the first module's rejection")
	}
}

func TestRegistry_HealthSnapshotAndCapabilities(t *testing.T) {
	r := NewRegistry()
	r.Register(&fakeLifecycleModule{
		name:   "svc_a",
		health: HealthStatus{Status: HealthHealthy},
		caps:   Capabilities{Level: CapManageOwnService, ManagedServices: []string{"svc-a"}},
	})
	r.Register(&fakeLifecycleModule{
		name:   "svc_b",
		health: HealthStatus{Status: HealthDegraded},
		caps:   Capabilities{Level: CapReadSystem},
	})

	snap := r.HealthSnapshot()
	if len(snap) != 2 {
		t.Fatalf("HealthSnapshot() returned %d entries, want 2", len(snap))
	}
	if snap["svc_a"].Status != HealthHealthy {
		t.Errorf("HealthSnapshot()[svc_a].Status = %q, want %q", snap["svc_a"].Status, HealthHealthy)
	}
	if snap["svc_b"].Status != HealthDegraded {
		t.Errorf("HealthSnapshot()[svc_b].Status = %q, want %q", snap["svc_b"].Status, HealthDegraded)
	}

	caps := r.Capabilities()
	if len(caps) != 2 {
		t.Fatalf("Capabilities() returned %d entries, want 2", len(caps))
	}
	if caps["svc_a"].Level != CapManageOwnService {
		t.Errorf("Capabilities()[svc_a].Level = %v, want %v", caps["svc_a"].Level, CapManageOwnService)
	}
}
