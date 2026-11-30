# 服务托管抽象使用指南 / Service Hosting Guide

> 面向需要让面板托管一个后台服务进程（装/启/停/健康检查）的开发者。描述
> Phase 1 落地的 `common.ManagedService` 接口与 `common.ServiceRegistry`。
>
> Audience: developers who need the panel to manage a background service
> process (install/enable/disable/health-check). Describes the Phase 1
> `common.ManagedService` interface and `common.ServiceRegistry`.
>
> 对应设计文档：`docs/superpowers/specs/2026-11-30-module-sdk-service-hosting-design.md`
> 对应实施计划：`docs/superpowers/plans/2026-11-30-module-sdk-service-hosting.md`

---

## 1. `ManagedService` 覆盖什么、不覆盖什么 / Scope

`common.ManagedService`（`web/common/service.go`）只覆盖服务生命周期：

```go
type ManagedService interface {
    Name() string
    UnitName() string
    Installed() bool
    Install() error
    Uninstall() error
    Enable() error
    Disable() error
    Ready() bool
    HealthCheck() HealthStatus
    ConfigPaths() []string
}
```

`ManagedService` only covers lifecycle (install/start/stop/health/config
paths). It does **not** cover credential provisioning — if your service
needs a generated password or API key, that is a separate concern handled
outside this interface (see `web/modules/base/` for the pattern used by
PostgreSQL/Valkey/Mosquitto's existing credential handling, which this
interface does not replace).

## 2. 两条安全约束，接口签名本身就是实现手段 / Two safety constraints baked into the signatures

1. **`UnitName()` 必须返回编译期常量或从固定枚举派生，不得拼接运行期输入。**
   不要写 `return "svc-" + userInput`。这条约束是为了避免服务实现成为
   "任意字符串传给 systemctl" 的入口。
2. **`ConfigPaths()` 返回值必须是编译期常量列表**，同样的理由。

1. **`UnitName()` must return a compile-time constant or a value derived
   from a fixed enum — never runtime input concatenation.** Don't write
   `return "svc-" + userInput`. This constraint exists specifically to keep
   a `ManagedService` implementation from becoming an "arbitrary string into
   systemctl" entry point.
2. **`ConfigPaths()` must return a compile-time constant list**, for the
   same reason.

这两条是接口使用者（实现 `ManagedService` 的开发者）必须遵守的约定，
Phase 1 没有编译期或运行期强制检查代码——违反约定不会报错，但会违背这个
接口存在的安全前提。

These are conventions the implementer must follow; Phase 1 has no compiler
or runtime check that enforces them. Violating them won't produce an error,
but it defeats the safety premise the interface exists for.

## 3. `ServiceRegistry` 与 `Registry`（模块注册表）是两个概念 / Two different registries

`common.ServiceRegistry`（服务注册表）和 `common.Registry`（`LifecycleModule`
编排表，见 `docs/MODULE-SDK.md`）是**两个独立概念**，模块与服务是多对多
关系，不合并：

- 一个模块可以不托管任何服务（现有 23 个模块都是这样）。
- 一个模块可以托管一个服务（示例模块 `examplemodule` 就是这样，见下）。
- 理论上一个服务也可以被多个模块引用（Phase 1 没有这个场景，但接口不
  禁止）。

`ServiceRegistry` (service registry) and `Registry` (the `LifecycleModule`
orchestration registry, see `docs/MODULE-SDK.md`) are two separate concepts.
Modules and services have a many-to-many relationship and are not merged: a
module can host zero services (all 23 existing modules), one service (the
`examplemodule` reference), or in principle be referenced by more than one
module (not exercised in Phase 1, but not prohibited by the interface).

```go
services := common.NewServiceRegistry()
services.Register(myService)

svc, ok := services.Get("my-service")
all := services.List()
snapshot := services.HealthSnapshot() // map[string]HealthStatus
```

重复 `Name()` 调 `Register` 会 panic，与 `common.Registry` 的行为一致
（启动期编程错误，不是运行期用户输入）。

A duplicate `Name()` registration panics, consistent with `common.Registry`
— a startup-time programming error, not runtime user input.

`ServiceRegistry` 不接受任意字符串作为"系统 unit"：它只按 `Name()` 建
索引，服务实现自身的 `UnitName()` 才是单一可信来源；注册表不解释、不
校验 unit 名是否合法，那是具体 `ManagedService` 实现的职责。

`ServiceRegistry` does not accept an arbitrary string as "the system unit":
it only indexes by `Name()`. The implementation's own `UnitName()` is the
single source of truth; the registry does not interpret or validate unit
name legality — that is the implementation's responsibility.

### 3.1 服务名允许连字符，与模块名的校验规则不同 / service names allow hyphens, unlike module names

`ServiceRegistry.Register` 和 `common.Registry.Register`（`docs/MODULE-SDK.md`
里的模块注册表）用的是两条**不同**的命名正则：模块名
`^[a-z][a-z0-9_]{1,31}$`（不允许连字符），服务名
`^[a-z][a-z0-9_-]{1,31}$`（允许连字符）。这是因为真实的服务命名习惯
（例如 `rclone-s3`、本 SDK 示例里的 `examplemodule-demo`）本来就常用连
字符分隔——如果 `ServiceRegistry` 继续套用模块名那条更严格的正则，任何
名字里带连字符的真实服务在 `Register` 时都会直接 panic。写一个新
`ManagedService` 时用连字符分隔是允许的，写一个新 `LifecycleModule` 时
`Name()` 不能用连字符。

`ServiceRegistry.Register` and `common.Registry.Register` (the module
registry in `docs/MODULE-SDK.md`) validate names against two **different**
patterns: module names must match `^[a-z][a-z0-9_]{1,31}$` (no hyphens),
service names must match `^[a-z][a-z0-9_-]{1,31}$` (hyphens allowed). Real
service-naming conventions (e.g. `rclone-s3`, or this SDK's own
`examplemodule-demo` example) routinely use hyphens as separators — reusing
the stricter module-name pattern for `ServiceRegistry` would panic on
`Register` for any real service whose name contains a hyphen. Hyphens are
fine in a new `ManagedService`'s name; they are not allowed in a
`LifecycleModule`'s `Name()`.

## 4. 参考实现：`examplemodule` 的 fake 执行器模式 / Reference: the fake-executor pattern

Phase 1 **不提供任何生产态执行器**（会调用真实 `apt`/`systemctl` 的实现）。
`web/modules/examplemodule/service.go` 把所有系统副作用收敛到一个小接口：

```go
type ServiceExecutor interface {
    PackageInstalled(unit string) bool
    Install(unit string) error
    EnableUnit(unit string) error
    DisableUnit(unit string) error
    UnitActiveState(unit string) string
    UnitEnabledState(unit string) string
}
```

`exampleService` 只依赖这个接口，不直接调 `common.SudoExec`/`exec.Command`。
测试和 `main.go` 接入都只用 fake 实现（`web/modules/examplemodule/noop_executor.go`
里的 `NewNoopExecutor()`）——没有真实服务需要托管，提供一个会调用
`apt`/`systemctl` 的生产实现只会制造一个无人使用、无法在 CI 验证的假副
作用入口。

Phase 1 provides **no production executor** (an implementation that calls
real `apt`/`systemctl`). `exampleService` depends only on the small
`ServiceExecutor` interface above, never calling `common.SudoExec` or
`exec.Command` directly. Both tests and the `main.go` wiring use only the
fake (`NewNoopExecutor()`) — there is no real service to manage, and
shipping a production implementation that calls real `apt`/`systemctl` would
only create an unused side-effect entry point that CI cannot verify.

如果未来要托管一个真实服务（例如设计文档 §9 提到的 PostgreSQL/Valkey/
Mosquitto 适配），参照 `web/modules/base/services.go` 里 `Executor` 接口
与 `defaultExecutor` 生产实现的分离模式：生产实现调用真实命令，测试永远
只用 fake，两者实现同一个小接口。这是独立的后续工作，不在本 Phase 范围内。

Hosting a real service in the future (e.g. the PostgreSQL/Valkey/Mosquitto
adaptation sketched in the design doc §9) should follow the split already
used by `web/modules/base/services.go`'s `Executor` interface and
`defaultExecutor`: a production implementation that calls real commands, and
tests that always use a fake — both implementing the same small interface.
That is separate future work, out of scope for this phase.

### 4.1 `NewNoopExecutor()` 对写操作诚实报错，不伪造成功 / honest failure on write operations, no fake success

`NewNoopExecutor()` 的 `Install`/`EnableUnit`/`DisableUnit` **不返回 `nil`
假装成功**——它们都返回同一个导出的哨兵错误 `examplemodule.ErrUnsupported`。
Phase 1 没有生产执行器，如果这三个写操作悄悄返回成功，调用方（以及未来
照抄这个 fake 当起点的人）会观察到"装完了/启用了/停用了"这种假信号，而
系统上什么都没发生。只读方法（`PackageInstalled`/`UnitActiveState`/
`UnitEnabledState`）不受影响，继续返回确定性的 fake 状态值。

`exampleService.Uninstall()` 把 `DisableUnit` 返回的错误原样传给调用方
（不再用 `_ =` 吞掉），理由同上：既然 `DisableUnit` 在 noop 执行器下总是
失败，`Uninstall()` 也必须如实失败，不能对外呈现"卸载成功了"的假象。

`NewNoopExecutor()`'s `Install`/`EnableUnit`/`DisableUnit` **do not return
`nil` to fake success** — all three return the same exported sentinel error,
`examplemodule.ErrUnsupported`. With no production executor in Phase 1,
silently returning success from these three write operations would let a
caller (or a future implementer copying this fake as a starting point)
observe a false "installed/enabled/disabled" signal while nothing happened
on the system. The read-only methods (`PackageInstalled`/`UnitActiveState`/
`UnitEnabledState`) are unaffected and still return deterministic fake
status values.

`exampleService.Uninstall()` now propagates `DisableUnit`'s error to its
caller instead of discarding it with `_ =` — for the same reason: since
`DisableUnit` always fails under the noop executor, `Uninstall()` must fail
honestly too, instead of presenting a false "uninstalled successfully"
outcome.

## 5. `serviceUnitName` 常量的含义，再强调一次 / On the `serviceUnitName` constant, once more

`web/modules/examplemodule/service.go` 里的 `serviceUnitName = "nas-examplemodule-demo"`
只是用来演示"`UnitName()` 必须是编译期常量"这条约束本身，**不代表**面板
会真的管理一个名为该字符串的系统服务。它从未被传给任何真实 `systemctl`
调用——所有调用都经过 `fakeExecutor`（测试）或 `noopExecutor`（`main.go`）。

`serviceUnitName = "nas-examplemodule-demo"` only demonstrates the "must be
a compile-time constant" constraint itself. It does **not** mean the panel
actually manages a system service by that name. It is never passed to a real
`systemctl` call — every call path goes through either `fakeExecutor`
(tests) or `noopExecutor` (`main.go`).
