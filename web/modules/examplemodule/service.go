// Package examplemodule 是 Module SDK（LifecycleModule）的参考实现，
// 演示新接口的完整生命周期如何落地，并内部托管一个示例
// common.ManagedService。不接管任何真实服务，不调用真实
// systemctl/apt——详见下方 ServiceExecutor 的说明。
package examplemodule

import "nas-panel/common"

// serviceUnitName 是示例服务对应的"systemd unit 名"，固定编译期常量
// （common.ManagedService.UnitName 必须返回编译期常量的示例）。这是
// Phase 1 的脚手架常量，不对应系统上真实存在的服务，也不会被任何代码
// 路径传给真实 systemctl。
const serviceUnitName = "nas-examplemodule-demo"

// ServiceExecutor 是 exampleService 依赖的最小副作用接口。Phase 1 只
// 提供 fake 实现（见 *_test.go 与 noop_executor.go），不提供、也不要求
// 生产态真实执行器——没有真实服务需要托管，提供一个会调用
// apt/systemctl 的生产实现只会制造一个无人使用、无法在 CI 验证的假
// 副作用入口。
type ServiceExecutor interface {
	PackageInstalled(unit string) bool
	Install(unit string) error
	EnableUnit(unit string) error
	DisableUnit(unit string) error
	UnitActiveState(unit string) string
	UnitEnabledState(unit string) string
}

// exampleService 是 common.ManagedService 的一个演示实现。
type exampleService struct {
	exec ServiceExecutor
}

func newExampleService(exec ServiceExecutor) *exampleService {
	return &exampleService{exec: exec}
}

func (s *exampleService) Name() string     { return "examplemodule-demo" }
func (s *exampleService) UnitName() string { return serviceUnitName }

func (s *exampleService) Installed() bool { return s.exec.PackageInstalled(serviceUnitName) }
func (s *exampleService) Install() error  { return s.exec.Install(serviceUnitName) }
func (s *exampleService) Uninstall() error {
	// 只 disable，不做包卸载，对齐 base 模块现状行为；但 disable 本身
	// 的失败必须如实传给调用方，不能吞掉——吞掉错误会让调用方以为
	// disable 成功了，这与 noop_executor.go 里"不伪造成功"的原则矛盾。
	return s.exec.DisableUnit(serviceUnitName)
}
func (s *exampleService) Enable() error  { return s.exec.EnableUnit(serviceUnitName) }
func (s *exampleService) Disable() error { return s.exec.DisableUnit(serviceUnitName) }

func (s *exampleService) Ready() bool {
	return s.Installed() &&
		s.exec.UnitEnabledState(serviceUnitName) == "enabled" &&
		s.exec.UnitActiveState(serviceUnitName) == "active"
}

func (s *exampleService) HealthCheck() common.HealthStatus {
	if s.exec.UnitActiveState(serviceUnitName) == "active" {
		return common.HealthStatus{Status: common.HealthHealthy, Detail: "examplemodule-demo active"}
	}
	return common.HealthStatus{Status: common.HealthUnhealthy, Detail: "examplemodule-demo not active"}
}

func (s *exampleService) ConfigPaths() []string {
	// 固定常量，不对应真实文件；演示"返回值必须是常量"这一约束。
	return []string{"/etc/nas-examplemodule-demo/demo.conf"}
}
