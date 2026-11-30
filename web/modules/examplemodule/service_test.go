package examplemodule

import (
	"errors"
	"testing"

	"nas-panel/common"
)

// ============================================================
// service_test.go — exampleService 测试，fake ServiceExecutor，不跑
// 任何真实 systemctl/apt 命令。
// ============================================================

// fakeExecutor 是测试/main.go 接入都使用的唯一 ServiceExecutor 实现，
// 所有状态由字段控制，没有任何系统副作用。
type fakeExecutor struct {
	installed    bool
	activeState  string
	enabledState string
	installErr   error
	enableErr    error
	disableErr   error

	installCalled bool
	enableCalled  bool
	disableCalled bool
	lastUnit      string
}

func (f *fakeExecutor) PackageInstalled(unit string) bool { f.lastUnit = unit; return f.installed }
func (f *fakeExecutor) Install(unit string) error {
	f.installCalled = true
	f.lastUnit = unit
	if f.installErr == nil {
		f.installed = true
	}
	return f.installErr
}
func (f *fakeExecutor) EnableUnit(unit string) error {
	f.enableCalled = true
	f.lastUnit = unit
	if f.enableErr == nil {
		f.enabledState = "enabled"
	}
	return f.enableErr
}
func (f *fakeExecutor) DisableUnit(unit string) error {
	f.disableCalled = true
	f.lastUnit = unit
	if f.disableErr == nil {
		f.enabledState = "disabled"
	}
	return f.disableErr
}
func (f *fakeExecutor) UnitActiveState(unit string) string  { return f.activeState }
func (f *fakeExecutor) UnitEnabledState(unit string) string { return f.enabledState }

func TestExampleService_UnitNameIsConstant(t *testing.T) {
	svc := newExampleService(&fakeExecutor{})
	if svc.UnitName() != serviceUnitName {
		t.Errorf("UnitName() = %q, want %q", svc.UnitName(), serviceUnitName)
	}
	if svc.UnitName() != "nas-examplemodule-demo" {
		t.Errorf("UnitName() = %q, want the fixed constant value", svc.UnitName())
	}
}

func TestExampleService_Ready_RequiresInstalledEnabledActive(t *testing.T) {
	cases := []struct {
		name         string
		installed    bool
		activeState  string
		enabledState string
		want         bool
	}{
		{"all ready", true, "active", "enabled", true},
		{"not installed", false, "active", "enabled", false},
		{"not active", true, "inactive", "enabled", false},
		{"not enabled", true, "active", "disabled", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			exec := &fakeExecutor{installed: c.installed, activeState: c.activeState, enabledState: c.enabledState}
			svc := newExampleService(exec)
			if got := svc.Ready(); got != c.want {
				t.Errorf("Ready() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestExampleService_HealthCheck_ReflectsActiveState(t *testing.T) {
	healthy := newExampleService(&fakeExecutor{activeState: "active"})
	h := healthy.HealthCheck()
	if h.Status != common.HealthHealthy {
		t.Errorf("HealthCheck().Status = %q, want %q", h.Status, common.HealthHealthy)
	}

	unhealthy := newExampleService(&fakeExecutor{activeState: "inactive"})
	h2 := unhealthy.HealthCheck()
	if h2.Status != common.HealthUnhealthy {
		t.Errorf("HealthCheck().Status = %q, want %q", h2.Status, common.HealthUnhealthy)
	}
}

func TestExampleService_Uninstall_DisablesButDoesNotRemove(t *testing.T) {
	exec := &fakeExecutor{installed: true, enabledState: "enabled"}
	svc := newExampleService(exec)

	if err := svc.Uninstall(); err != nil {
		t.Fatalf("Uninstall() = %v, want nil", err)
	}
	if !exec.disableCalled {
		t.Error("Uninstall() did not call DisableUnit")
	}
	if !exec.installed {
		t.Error("Uninstall() removed the package; it should only disable, never uninstall the package")
	}
}

// TestExampleService_Uninstall_PropagatesDisableError 是 Fix 3 的核心
// 回归测试：DisableUnit 失败时 Uninstall() 必须把这个错误传给调用方，
// 不能吞掉它、假装 Uninstall 成功了。
func TestExampleService_Uninstall_PropagatesDisableError(t *testing.T) {
	wantErr := errors.New("disable failed")
	exec := &fakeExecutor{installed: true, enabledState: "enabled", disableErr: wantErr}
	svc := newExampleService(exec)

	if err := svc.Uninstall(); err != wantErr {
		t.Errorf("Uninstall() = %v, want %v (DisableUnit's error must propagate)", err, wantErr)
	}
	if !exec.disableCalled {
		t.Error("Uninstall() did not call DisableUnit")
	}
}

func TestExampleService_InstallEnableDisable_DelegateToExecutorWithFixedUnit(t *testing.T) {
	exec := &fakeExecutor{}
	svc := newExampleService(exec)

	if err := svc.Install(); err != nil {
		t.Fatalf("Install() = %v, want nil", err)
	}
	if exec.lastUnit != serviceUnitName {
		t.Errorf("Install() passed unit %q, want %q", exec.lastUnit, serviceUnitName)
	}

	if err := svc.Enable(); err != nil {
		t.Fatalf("Enable() = %v, want nil", err)
	}
	if !exec.enableCalled {
		t.Error("Enable() did not call EnableUnit")
	}

	if err := svc.Disable(); err != nil {
		t.Fatalf("Disable() = %v, want nil", err)
	}
	if !exec.disableCalled {
		t.Error("Disable() did not call DisableUnit")
	}
}

func TestExampleService_ConfigPathsIsConstant(t *testing.T) {
	svc := newExampleService(&fakeExecutor{})
	paths := svc.ConfigPaths()
	if len(paths) != 1 {
		t.Fatalf("ConfigPaths() returned %d entries, want 1", len(paths))
	}
}

// TestExampleService_ImplementsManagedService 编译期检查。
func TestExampleService_ImplementsManagedService(t *testing.T) {
	var _ common.ManagedService = newExampleService(&fakeExecutor{})
}

// TestExampleService_RegistersIntoRealServiceRegistry 是命名校验修复的
// 核心回归测试：把真实的 exampleService（Name() == "examplemodule-demo"，
// 含连字符）注册进一个真实的 common.ServiceRegistry，而不是伪造一个不
// 含连字符的假服务——此前 Register 误用了模块名正则（不允许连字符），
// 会让这个真实服务名在注册期直接 panic。
func TestExampleService_RegistersIntoRealServiceRegistry(t *testing.T) {
	svc := newExampleService(&fakeExecutor{})

	registry := common.NewServiceRegistry()
	registry.Register(svc) // 必须不 panic

	got, ok := registry.Get("examplemodule-demo")
	if !ok {
		t.Fatal("ServiceRegistry.Get(examplemodule-demo) ok = false, want true after Register")
	}
	if got.Name() != "examplemodule-demo" {
		t.Errorf("Get(examplemodule-demo).Name() = %q, want %q", got.Name(), "examplemodule-demo")
	}
}
