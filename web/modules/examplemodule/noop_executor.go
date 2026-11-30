package examplemodule

import "errors"

// ErrUnsupported 是 noopExecutor 对 Install/EnableUnit/DisableUnit 的
// 恒定返回值：Phase 1 没有生产态执行器，这三个方法如果诚实地回答
// "我做了什么"，答案是"什么都没做、也不打算做"——返回 nil 会让调用方
// 误以为操作成功执行了，这是一句谎言。返回一个明确的"不支持"错误，
// 才如实反映当前阶段的能力边界。
var ErrUnsupported = errors.New("examplemodule: noop executor does not support install/enable/disable (phase 1 has no production executor)")

// noopExecutor 是 main.go 接入示例模块时使用的唯一 ServiceExecutor
// 实现。它不是生产态执行器——Phase 1 刻意不提供会调用真实
// apt/systemctl 的实现（见 service.go 顶部说明）。只读方法
// （PackageInstalled/UnitActiveState/UnitEnabledState）返回恒定、不
// 依赖任何系统状态的值，让 /api/examplemodule/status 在真实二进制里
// 有确定性的响应；会改变系统状态的方法（Install/EnableUnit/
// DisableUnit）不会假装成功，一律返回 ErrUnsupported。
type noopExecutor struct{}

// NewNoopExecutor 返回一个确定性的、无系统副作用的 ServiceExecutor。
func NewNoopExecutor() ServiceExecutor {
	return &noopExecutor{}
}

func (noopExecutor) PackageInstalled(unit string) bool   { return false }
func (noopExecutor) Install(unit string) error           { return ErrUnsupported }
func (noopExecutor) EnableUnit(unit string) error        { return ErrUnsupported }
func (noopExecutor) DisableUnit(unit string) error       { return ErrUnsupported }
func (noopExecutor) UnitActiveState(unit string) string  { return "inactive" }
func (noopExecutor) UnitEnabledState(unit string) string { return "disabled" }
