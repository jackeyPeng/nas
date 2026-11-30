# Module SDK 与服务托管抽象 —— 架构设计

> 状态：草案，待评审（2026-11-30）
> **2026-11-30 修订**：实施阶段收到两处明确授权覆盖本设计原稿的决策，已在正文对应章节更新，不再以"原地扩展 Module"与"Phase 1 不触碰 main.go"为准：
> 1. **不原地扩展现有 `Module` 接口**。现有 `web/common/module.go` 的 `Module`（仅 `RegisterRoutes` 一个方法）保持字节不变，`mockModule`/`TestModuleInterface` 不受影响。新生命周期语义改为**新增并列接口 `LifecycleModule`**（`Name`/`Init`/`Routes`/`Migrations`/`Health`/`Capabilities`），`WrapLegacy` 返回 `LifecycleModule` 而不是改造后的 `Module`。原稿 §十四·1 "原地扩展"的决策被此修订取代，理由：审慎起见，即便当前零实现者、破坏性代价为零，显式新增接口名也比原地改变一个已发布接口的方法集更安全、更利于未来 diff 审查（"这个类型什么时候多了 5 个方法"比"这个接口名下的类型集合没变但方法变了"更难追踪）。
> 2. **Phase 1 必须接入 `main.go`**，不再是"可选、不要求"。示例模块必须在 `main.go` 里真实注册（import + 建 registry + `InitAll`/`RoutesAll` 接线）并新增一个打到真实 handler 链路的 API 烂测试（smoke test），验证新抽象在真实二进制里跑得通，而不是只在 `web/common/*_test.go` 和 `web/modules/examplemodule/*_test.go` 里自证。原稿 §4.4、§十三 Phase 1 行"不做"列的"改动 main.go"表述被此修订取代。
> 范围：**内置模块**（`web/modules/*`，编译进 nas-panel 二进制的功能模块）的 SDK 化，与**面板对基座/托管服务的托管边界**抽象。
> 不在本设计范围：`docs/APP-SPEC.md` 规定的外部 tar.gz 托管应用平台（apps 模块、市场、manifest、SSO 票据）。两者概念上相邻但解决不同问题——本设计的 `Module`/`ManagedService` 是面板**内部**代码组织与服务托管契约；APP-SPEC 是面板对外的**第三方应用**分发契约。二者未来可能共享"服务托管"心智模型，但本阶段不做强行统一，避免把两套本来独立演进的东西焊在一起。

## 一、现状

- `web/common/module.go` 定义了 `Module` 接口，但只有一个方法：

  ```go
  type Module interface {
      RegisterRoutes(mux *http.ServeMux)
  }
  ```

  仓库里**没有任何模块实际实现这个接口**（`grep common.Module` 零命中）。23 个模块（`web/modules/*`）全部走"裸函数"模式：每个模块包导出一个包级 `RegisterRoutes(mux *http.ServeMux)` 函数，`main.go` 顺序调用 23 次；部分模块（apps/base/tasks/notifications/triggers/vault）额外有包级 `InitXxx(dataDir string) error`，`main.go` 在 `RegisterRoutes` 之前手工调用、手工检查错误、手工打印警告。
- `main.go` 本身承担了模块生命周期的全部编排：初始化顺序（谁先谁后，例如 `apps.InitApps` 必须在 `base.InitBase` 之前以满足某些隐含依赖）、错误处理策略（全部是"打警告继续跑"，没有一个 `Init` 失败会导致面板拒绝启动）、启用守卫（`ai.IsEnabled` 作为 guard 注入 tasks/notifications/triggers，三处手工重复同一接线）。这一切都是硬编码在 `main.go` 里的顺序语句，没有任何注册表或声明式依赖图。
- `web/modules/base` 是离本设计目标最近的现有实现：它把 PostgreSQL/Valkey/Mosquitto 三个"基座服务"建模成 `Component`（字符串枚举）+ `Executor` 接口（apt 安装/systemctl 操作/应用层 ready 探测的全部副作用，生产走 `common.SudoExec` 调用收口脚本 `nas-base-ops.sh`，测试注入 fake）+ SQLite 台账（`base.db`）记录 installed/enabled 状态 + 60s 健康轮询（`health.go`）。这套模式证明可行，但目前是 `base` 包的私有实现，没有抽成任何其它模块可以复用的通用接口——下一个要托管的服务（例如本设计要求覆盖到位、未来可能的 ntfy/S3 网关）只能照抄一遍 `Executor`/台账/轮询器三件套。
- 安全约束的落地方式已经有定论，不是本设计要重新发明的：特权操作一律通过**固定形状的收口脚本**（`nas-base-ops.sh`、`nas-app-provision.sh`、`set-user-pass.sh`）进 sudoers 白名单，脚本内部对标识符做正则校验（`^[a-z0-9-]{2,24}$` 等）后才拼接固定模板的命令；面板 Go 代码永不自己拼 `sudo systemctl <任意字符串>` 或任意 shell。这一安全模式是本设计的硬约束来源，不是本设计发明的。

## 二、目标

1. 给"内置模块"一套**真正有生命周期语义**的 `Module` 接口（`Init`/`Routes`/`Migrations`/`Health`/`Capabilities`），取代目前裸函数 + `main.go` 手工编排的模式，同时**完全不要求现有 23 个模块迁移**——通过 legacy adapter 把现有裸函数包装成新接口的一个实现，新旧并存。
2. 给"面板托管一个后台服务进程"这件事（目前只有 `base` 包里 PG/Valkey/Mosquitto 三个实例）抽出一个通用的 `ManagedService` 接口与注册表，明确**面板管什么、不管什么**的边界，使下一个要托管的服务（无论是基座服务还是其它内置常驻进程）能复用同一套"装/启/停/健康/日志/备份/凭证注入"骨架，而不是每次照抄 `base` 包。
3. 把"能力分级"（哪些模块/服务允许做什么级别的系统副作用）变成可声明、可审计的结构，而不是散落在各模块代码里的隐含约定。
4. 不扩大攻击面：新抽象必须收敛进现有的收口脚本+白名单+固定路径安全模式，不得为了"通用性"而放宽成任意 systemctl/任意路径/任意 shell。

## 三、非目标

- 不重构、不迁移现有 23 个模块到新 `Module` 接口。现有模块通过 legacy adapter 继续以裸函数形态工作；迁移是否发生、何时发生是后续独立决策（本设计只保证迁移路径存在且低成本）。
- 不实现 `docs/APP-SPEC.md` 的外部应用平台能力（manifest 校验、tar.gz 验签、市场索引、`/apps/<id>/` 反代 SSO）。`apps`/`base` 两个现有模块本阶段不改一行代码。
- 不新增基座服务种类（S3 网关、ntfy、本地 AI 运行时等候补能力维持 APP-SPEC 现状"候补不内置"）。本设计只定义抽象，第一阶段的落地验证用一个新建的示例模块，不接管 PG/Valkey/Mosquitto 的现网代码路径。
- 不改变现有的 sudoers 白名单、收口脚本、目录分层不变式（`/opt/nas/data`、`/var/lib/nas/*`、`/data/*` 的职责划分）本身——本设计是在这些既有红线内组织代码，不重新谈判红线。
- 不涉及前端改动。

## 四、内置模块 Registry：兼容策略

### 4.1 为什么必须有 legacy adapter，而不是直接改接口定义强制迁移

23 个现有模块总代码量大、测试覆盖各自成熟（`AGENTS.md` 要求 `make test` 全绿才能合入），强制一次性迁移违反 YAGNI 与"不写业务代码"的任务边界，也违反 COLLAB.md"禁止越出 issue 范围边界改动"的红线——SDK 设计本身不是重构现有模块的授权。因此新接口必须是**纯增量**：旧模块一行不改，新接口通过一层 adapter 包装旧的 `RegisterRoutes(mux)` 函数签名。

### 4.2 Legacy adapter 形状

```go
// web/common/module.go
//
// 现有 Module 接口（仅 RegisterRoutes 一个方法）保持原样不动：
//
//   type Module interface {
//       RegisterRoutes(mux *http.ServeMux)
//   }
//
// 新生命周期语义不原地扩展它，而是新增一个并列接口：

// LifecycleModule 是带完整生命周期语义的新接口，与旧 Module 并存、互不
// 修改对方。
type LifecycleModule interface {
    Name() string
    Init(ctx InitContext) error
    Routes(mux *http.ServeMux)
    Migrations() []Migration
    Health() HealthStatus
    Capabilities() Capabilities
}

// LegacyRegisterFunc 是现有 23 个模块沿用的裸函数签名，一字不改。
type LegacyRegisterFunc func(mux *http.ServeMux)

// WrapLegacy 把一个裸 RegisterRoutes 函数包装成 LifecycleModule 接口的
// 一个实现（注意返回类型是新接口 LifecycleModule，不是旧 Module）。
// Init/Migrations 返回 no-op 成功；Capabilities 返回调用方显式传入的
// 声明（legacy 模块没有自描述能力的机制，必须由接入 registry 的一方
// 手工声明，见 §六能力分级）。
func WrapLegacy(name string, fn LegacyRegisterFunc, caps Capabilities) LifecycleModule {
    return &legacyModule{name: name, fn: fn, caps: caps}
}
```

`legacyModule` 是本设计新增的私有类型，`Init`/`Migrations` 直接返回 `nil`（旧模块的 `InitXxx` 不纳入这层——那些 `InitXxx(dataDir) error` 调用在 Phase 1 继续留在 `main.go` 原地不动，见 §十三迁移计划的边界说明），`Health` 返回 `HealthUnknown`（旧模块没有标准化健康探测，不能伪造一个"看起来健康"的假状态）。

### 4.3 Registry 本身

```go
// web/common/registry.go（新文件）

type Registry struct {
    modules []LifecycleModule
}

func NewRegistry() *Registry
// Register 追加一个模块；重复 name 直接 panic（编译期/启动期就该发现的
// 编程错误，不是运行期要容忍的情况）。
func (r *Registry) Register(m LifecycleModule) 
// InitAll 按注册顺序依次调用每个模块的 Init(ctx)；任一模块返回 error
// 时的处置策略见 §九失败策略（不是无条件 continue，也不是无条件 fatal）。
func (r *Registry) InitAll(ctx InitContext) []InitResult
// RegisterRoutesAll 按注册顺序调用每个模块的 Routes(mux)。
func (r *Registry) RegisterRoutesAll(mux *http.ServeMux)
// RunMigrationsAll 按注册顺序调用每个模块的 Migrations()，见 §5.3。
func (r *Registry) RunMigrationsAll(ctx InitContext) []MigrationResult
// HealthSnapshot 汇总全部模块当前 Health() 结果，供 /api/health 或新的
// /api/modules 聚合展示（本阶段不要求接入现有 health 模块的前端，见非目标）。
func (r *Registry) HealthSnapshot() map[string]HealthStatus
// Capabilities 返回已注册模块按 name 索引的能力声明，供审计/后续权限
// 门禁读取（§六）。
func (r *Registry) Capabilities() map[string]Capabilities
```

Registry **不是** `net/http.ServeMux` 的替代品，也不接管路由匹配——它只是模块生命周期的编排层，路由最终还是注册到 `main.go` 传入的同一个 `*http.ServeMux` 上。这样可以让新旧模块（新接口实现 + legacy adapter 包装的旧实现）在同一个 mux 上无感共存，`main.go` 里"新模块走 registry，旧模块保持原样直接调用"两种写法在 Phase 1 允许同时出现。

### 4.4 `main.go` 的变化面（Phase 1，必须实施，见文首修订说明 2）

Phase 1 只要求 registry/adapter/抽象本身存在并有测试，**不要求改 `main.go` 接入现有 23 个模块**（那是迁移，属于非目标，现有 23 行 `xxx.RegisterRoutes(mux)` 调用维持原样）。但示例模块（§十三）**必须**真实接入 `main.go`：新建一个 `common.Registry` 实例，`Register` 示例模块，调用 `InitAll`/`RoutesAll`，使其路由挂在真正启动的 `mux` 上；并新增至少一个命中该真实路由（经 `main.go` 实际构建的 handler 链）的 API 测试，证明闭环不是只存在于 `web/common` 和 `web/modules/examplemodule` 各自的单测里。这是本次修订对原稿"可选接入"的覆盖，不是可以跳过的建议项。

## 五、LifecycleModule 接口与生命周期

> 本章标题与下方代码块中的接口名由原稿"原地扩展 `Module`"修订为新增并列接口
> `LifecycleModule`（见文首修订说明 1）；现有 `Module`（仅 `RegisterRoutes`）
> 不受此章节影响，字节不变。

```go
// web/common/module.go

type LifecycleModule interface {
    // Name 返回模块的唯一标识（如 "storage"、"base"），用于日志、能力
    // 声明索引、重复注册检测。要求匹配 ^[a-z][a-z0-9_]{1,31}$（与现有
    // web/modules/<name> 目录命名习惯一致，不引入新的命名风格）。
    Name() string

    // Init 执行模块启动期的一次性初始化：打开自己的 SQLite 文件、建表、
    // 读取 dataDir 下的配置、启动后台 goroutine 等。ctx 携带
    // dataDir/日志器/其它模块只读访问（§5.1）。
    //
    // Init 不负责注册 HTTP 路由（那是 Routes 的职责）——保持两个方法
    // 职责单一，便于单测只验证初始化副作用而不必起一个真实 mux。
    Init(ctx InitContext) error

    // Routes 把模块的 HTTP handler 挂到 mux 上。约定与现有 23 个模块
    // 的 RegisterRoutes 完全一致的路径前缀习惯（/api/<module>/...），
    // 不引入新的路由风格。
    Routes(mux *http.ServeMux)

    // Migrations 返回模块需要执行的数据库迁移步骤列表（§5.3）。无迁移
    // 需求的模块返回 nil。
    Migrations() []Migration

    // Health 返回模块当前健康状态，供 registry 汇总（§5.4）。模块内部
    // 判定逻辑自理（例如 base 模块会综合 Executor 的探测结果）；本接口
    // 只约定返回值形状，不规定判定算法。
    Health() HealthStatus

    // Capabilities 返回模块声明的能力等级（§六）。声明是静态的（编译期
    // 已确定该模块属于哪一级），不是运行期可变的权限开关。
    Capabilities() Capabilities
}

// InitContext 是 Init 阶段模块可读取的受限上下文，故意不是"访问全局
// 单例"的万能后门——不暴露 *sql.DB 之类的裸资源，模块自己管理自己的
// 存储连接（与现有 23 个模块各自开自己的 .db 文件的习惯一致）。
type InitContext struct {
    DataDir string          // /opt/nas/data（或测试注入的临时目录），与 main.go 现状一致
    Logger  *log.Logger     // 复用 common 现有日志器，不新增日志框架
    // 后续如需模块间受控访问（如 apps 模块读 base 模块的 Ready()），
    // 走显式函数导出（现状已是如此，apps.go 直接 import base 包调用
    // base.Ready()），不经由 InitContext 做隐式服务发现——避免把模块
    // 间耦合藏进一个看不见具体类型的上下文对象里。
}

type HealthStatus struct {
    Status  string // "healthy" | "degraded" | "unhealthy" | "unknown"
    Detail  string // 人话一句话（与 base 模块 ComponentStateDescription 同一粒度）
    CheckedAt time.Time
}

type Migration struct {
    ID   string // 全局唯一，建议 "<module>_<序号>_<简述>"，如 "storage_001_add_quota_column"
    Up   func(ctx InitContext) error
}
```

### 5.1 为什么 `InitContext` 不做"服务定位器"

现有代码里模块间依赖已经是显式 `import` + 导出函数调用（`apps` 包直接 `import "nas-panel/modules/base"` 并调用 `base.Ready(base.ComponentPostgres)`）。这是经过验证的模式——编译期就能发现依赖，`grep` 一下就知道谁依赖谁。如果 `InitContext` 塞进一个"按名字查其它模块"的注册表查询方法，会把这种可静态分析的依赖变成运行期字符串查找，一旦模块初始化顺序变化就可能出现"依赖的模块还没 Init 完"的隐蔽 bug。本设计维持现状：模块间依赖继续走 Go import，`InitContext` 只携带与具体其它模块无关的横切资源（目录、日志）。

### 5.2 Routes 与 Init 的调用顺序

Registry 保证 `InitAll` 全部完成后才调用 `RegisterRoutesAll`（与现状 `main.go` "先若干 `InitXxx`，再若干 `RegisterRoutes`"的顺序一致，不是本设计引入的新约束，只是把隐含约定显式化到 registry 实现里）。原因：部分模块的 `Routes` handler 内部直接读取 `Init` 建立的包级单例（如 `base.go` 的 `reg *registry`），顺序颠倒会导致 handler 被调用时单例为 `nil`。

### 5.3 Migrations：为什么现在只定义接口形状，不接驳现有模块

现有 23 个模块各自管理自己的 SQLite schema，大部分是"建表用 `CREATE TABLE IF NOT EXISTS`"的幂等建表语句，散落在各模块的 `db.go` 里，没有版本化迁移概念，也没有出过问题（家用 NAS 场景的 schema 变更频率低，幂等建表+手工 `ALTER TABLE` 补丁够用至今）。本设计定义 `Migration` 结构体形状是为了让新接口完整（未来需要有序迁移的模块——例如涉及跨版本数据迁移的场景——有地方挂），但**不要求、也不建议**把现有模块的建表逻辑重写成 `Migration` 列表，那是没有收益的纯重构。Phase 1 的示例模块可以演示一条 `Migration`，证明接口能跑通即可。

### 5.4 Health：与现有 `health`/`monitor` 模块的关系

`LifecycleModule.Health()` 是模块自报健康状态的标准接口，**不替代**现有 `web/modules/health`（系统级健康中心，监控磁盘/内存/服务等）或 `web/modules/monitor`。两者关系：`LifecycleModule.Health()` 是模块自己对自己的"我还活着吗"判定；`health`/`monitor` 模块是面向用户的系统健康仪表盘，数据来源可以是任意模块的 `Health()`、也可以是磁盘 SMART 之类与"模块"概念无关的系统指标。Phase 1 不要求把 `LifecycleModule.Health()` 接进 `health`/`monitor` 的展示层（那属于迁移/集成工作，非目标）。

### 5.5 Capabilities：接口里的角色

`LifecycleModule.Capabilities()` 返回模块的静态能力声明（§六）。Registry 收集全部模块的声明后可用于：（a）启动时打印一张"本次启动的模块能力清单"审计日志；（b）未来给 legacy adapter 包装的模块做能力核验（例如某模块声明只需 `CapNone` 却在代码里调用了 `common.SudoExec`，这种偏差检测属于后续工具链工作，非本阶段范围）。

## 六、能力分级

借鉴现有代码里已经存在的隐含分级（`AGENTS.md` "需要 root 的操作走 common/sudo.go"，COLLAB.md "生产部署动作...只有属主 agent 在 issue 中被明确授权后执行"），显式定义四级，从低到高：

| 级别 | 常量 | 含义 | 现有模块的典型例子 |
|---|---|---|---|
| 0 | `CapNone` | 纯内存/纯计算，不碰文件系统（除读自己的 `InitContext.DataDir` 下私有文件）、不碰网络、不调用任何系统命令 | `dashboard`（聚合展示，不发副作用） |
| 1 | `CapReadSystem` | 只读系统状态：读 `/proc`、跑只读系统命令（`df`、`smartctl -a`、`systemctl is-active`）、读其它模块导出的只读函数 | `monitor`、`diagnostics`、`hardware` |
| 2 | `CapManageOwnService` | 可以管理**自己专属**的一个或多个 systemd 服务（start/stop/enable/disable）与自己专属的数据路径，但不能触碰其它模块的服务或系统级配置（防火墙规则、磁盘分区、用户账号） | `base`（PG/Valkey/Mosquitto 三个专属服务）、`rclone`（挂载的 webdav 服务） |
| 3 | `CapManageSystem` | 可以变更系统级共享状态：磁盘分区/RAID/格式化、防火墙规则、系统用户账号、面板自身 TLS/升级 | `diskmgmt`、`firewall`、`users`、`update`、`system` |

```go
// web/common/module.go
type CapabilityLevel int
const (
    CapNone CapabilityLevel = iota
    CapReadSystem
    CapManageOwnService
    CapManageSystem
)

type Capabilities struct {
    Level CapabilityLevel
    // ManagedServices 列出本模块声明会通过 ManagedService 接口（§七）
    // 托管的服务名；仅 Level>=CapManageOwnService 时非空。用于审计
    // "这个模块声称要管哪些 systemd unit"，与 unitName() 白名单（§七）
    // 做交叉核验（核验逻辑是后续工具链工作，本阶段只保证字段存在）。
    ManagedServices []string
}
```

### 6.1 分级只是声明，不是运行期强制门禁

Phase 1 的 `Capabilities()` 是**自报声明**，registry 不对其做运行期强制（不会因为模块声明 `CapNone` 就真的用某种沙箱拦截它调用 `common.SudoExec`）。理由：Go 没有进程内细粒度权限隔离机制，要做到真强制门禁需要类似 seccomp/独立进程边界的重量级方案，与"面板是单二进制、模块间零信任成本"的现状设计哲学冲突（`docs/plans/2026-11-20-app-platform-design.md` 明确把"应用沙箱容器化"列为 YAGNI）。声明的价值在审计与 code review 时："这个模块声称 `CapReadSystem`，为什么 diff 里出现了 `common.SudoExec` 调用"——是给人和未来静态检查工具用的信号，不是运行期熔断器。

## 七、服务托管边界：面板管什么，不管什么

这是本设计的核心边界声明，直接继承 `base` 模块已经验证过的实践、`docs/APP-SPEC.md` 对托管应用生命周期的措辞（"面板全管"vs"业务自管"），并把它推广成通用规则：

**面板（通过 `ManagedService` 托管）管：**
- 安装状态：对应 apt 包装/卸（幂等，装完默认不自启，与 `base` 模块现状一致的"装完默认停，一键启用"）。
- systemd 生命周期：enable/disable/start/stop/restart，且**只能是本服务自己专属的 unit**，不接受任意 unit 名。
- 监听地址与运行用户：面板负责渡写配置文件把服务绑定到 `127.0.0.1`（或 unix socket），运行用户是该服务的系统账号（如现有 `postgres`/`_valkey`/`mosquitto` 系统账号，或新服务专属的 `nasapp-<id>` 风格账号），面板自身永不以该服务身份运行代码。
- 健康：周期性探测（ping/isready 之类的最小探测，不是深度业务探活），探测失败走事件总线告警，**不自动重启**（与 APP-SPEC §6 的"不自动重启，避免崩溃循环，由用户决策"同一原则）。
- 日志：服务日志走 journald（`journalctl -u <unit>`），面板日志页按服务名聚合展示，面板不解析/不改写服务自身日志内容。
- 备份：服务的配置文件与（如适用）数据快照纳入现有 `scripts/backup-data.sh` 备份范围，面板负责声明"这个服务的哪些路径要备份"，不负责发明新的备份机制。
- 凭证注入：面板为消费该服务的使用者（托管应用、其它内置模块）生成随机凭证（数据库账号密码、MQTT 账号密码等），通过受控渠道注入（现状是 systemd unit 的 `Environment=`，`__DB_URL__` 一类占位符替换），面板自己不长期持有、不展示、不记录这些凭证的明文（现状 `PgSetPassword` 走 stdin 不经 argv/日志，本设计延续同一约束）。

**面板不管：**
- 服务内部的业务数据内容（表结构、消息内容、键值内容）——"只管容器，不管容器里装的东西"。PG 建的库给谁用、Schema 长什么样，面板不感知（APP-SPEC §5.4 已有此措辞，本设计把它上升为服务托管的通用原则，不止适用于 PG）。
- 服务的应用层调优（PostgreSQL 的 `shared_buffers`、Mosquitto 的 QoS 策略等）——面板渡写的配置文件只覆盖"安全最小基线"（绑定地址、认证开关），不做性能调优旋钮。
- 任意 systemctl 目标——`ManagedService` 实现内部的 unit 名必须是编译期常量或从白名单枚举派生，不接受运行期传入的任意字符串拼成 unit 名（见 §八安全约束）。
- 跨服务编排——`ManagedService` 管的是单个服务自己的生命周期，不负责"先启动 PG 再启动依赖它的应用"这类跨服务依赖编排（那是消费方——如 apps 模块安装流程——的职责，`ManagedService` 只回答"我现在 ready 吗"）。

## 八、ManagedService 接口

```go
// web/common/service.go（新文件）

// ManagedService 是"面板托管一个后台服务进程"的通用契约，从 base 模块
// 现有的 Executor 接口中抽取的最小公共子集——保留 base.Executor 本身
// 不变（避免破坏其现有测试与 M2 现网代码路径），ManagedService 是一个
// 更抽象的上层接口，base 包可以（但 Phase 1 不要求）让自己的 Executor
// 适配到这个接口上。
type ManagedService interface {
    // Name 服务标识，如 "pgsql"、"valkey"、"mosquitto"，与 unit 名不要求
    // 相同字符串，但要求一一对应（见 UnitName）。
    Name() string

    // UnitName 返回该服务对应的 systemd unit 名。**必须是编译期常量或
    // 从固定枚举 switch 派生**，不接受把运行期任意字符串拼进返回值——
    // 这是本设计复用 base 模块 unitName() 现有模式的强制要求（见 §八安全约束）。
    UnitName() string

    // Installed 探测服务对应的系统包是否已安装（对齐 base.Executor.PackageInstalled，
    // 无需 root，供运行时对帐）。
    Installed() bool
    // Install 执行安装（对齐 base.Executor.AptInstall），幂等。
    Install() error
    // Uninstall 执行卸载（对齐 base 模块 handleComponentUninstall 的
    // StopUnit+DisableUnit+落库  组合，但卸载 apt 包本身是否发生由
    // ManagedService 实现自行决定——现状 base 模块的 uninstall 并不真的
    // apt purge，只是停用+清台账，Phase 1 延续这一行为，不扩大卸载的
    // 实际副作用范围）。
    Uninstall() error

    // Enable / Disable 对应 systemctl enable/disable + start/stop 的组合
    // （对齐 base 模块"一键启用/停用"语义，不拆成更细的四个独立方法，
    // 因为现有调用方从未需要"enable 但不 start"的中间态）。
    Enable() error
    Disable() error

    // Ready 综合"已安装 && 已启用 && 健康探测通过"判定服务当前是否可
    // 被消费（对齐 base.Ready 的语义与运行时对帐逻辑，见 base/api.go
    // 现有实现，本接口要求复用同一判定口径，不是另起一套）。
    Ready() bool

    // HealthCheck 执行一次最小健康探测（ping/isready 一类），返回结果
    // 供 LifecycleModule.Health() 或独立健康轮询器使用。
    HealthCheck() HealthStatus

    // ConfigPaths 返回该服务面板纳管的配置文件路径列表（固定值，不是
    // 运行期拼接），供 §十备份策略与 §八安全约束的"固定路径"核验引用。
    ConfigPaths() []string
}
```

### 8.1 `ManagedService` 与 `base.Executor` 的关系（不是替代，是上层抽象）

`base.Executor` 当前承担了比 `ManagedService` 更多的职责：它既有服务级操作（AptInstall/EnableUnit 等），也有**应用层凭证供给**操作（`PgCreateDB`/`PgSetPassword`/`MqttSetPassword`/`MqttAclAdd` 等——这些是"给某个消费者分配一个账号"的操作，不是"管理服务本身生命周期"的操作）。本设计明确把这两类职责分开：

- 服务生命周期（装/启/停/健康）→ `ManagedService`，三个现有组件（`pgsql`/`valkey`/`mosquitto`）在概念上都能满足这个接口的方法集。
- 凭证供给（建库建账号、设密码、改 ACL）→ 不进 `ManagedService`，继续留在各服务专属的供给层（`base` 包现有的 `PgCreateDB` 一类方法，或未来新服务自己的供给函数），因为这类操作的参数形状因服务种类差异太大（PG 要 dbName+roleName，MQTT 要 username+topicPrefix），硬塞进一个通用接口只会得到一个方法爆炸的上帝接口，不如让 `ManagedService` 保持小而专注，凭证供给各服务各自定义接口（可选，Phase 1 不要求定义）。

Phase 1 **不要求** `base` 包的三个组件真的去实现 `ManagedService` 接口（那属于迁移现有模块，非目标）。Phase 1 只要求接口定义本身存在、有单测验证其方法集的语义，并由一个新建示例模块（§十三）提供一个真实实现跑通全链路。

### 8.2 ManagedService Registry

```go
// web/common/service.go

type ServiceRegistry struct {
    services map[string]ManagedService
}

func NewServiceRegistry() *ServiceRegistry
func (r *ServiceRegistry) Register(s ManagedService) // 重复 Name panic
func (r *ServiceRegistry) Get(name string) (ManagedService, bool)
func (r *ServiceRegistry) All() []ManagedService
func (r *ServiceRegistry) HealthSnapshot() map[string]HealthStatus
```

与 `Registry`（模块注册表，§四）是两个独立的注册表，不合并成一个。理由：模块（`LifecycleModule`）与服务（`ManagedService`）是正交的概念——一个模块可以托管零个、一个或多个服务（`base` 模块托管三个），一个服务不必然对应一个模块（未来可能出现"多个模块共用同一个托管服务"的情况，如多个应用都要用同一个 PG 实例）。合并成一个注册表会把这种多对多关系错误地建模成一对一。

## 九、PostgreSQL / Valkey / Mosquitto 适配策略

Phase 1 **不改 `base` 包一行代码**（非目标已声明）。本节只记录"未来如果要让 `base` 包的三个组件真正实现 `ManagedService`，适配形状应该是什么"，作为后续迁移的参照，不是本阶段的实施任务：

- `pgsql`：`UnitName()` 返回 `"postgresql"`（现有 `unitName(ComponentPostgres)` 的返回值），`Installed`/`Install`/`Enable`/`Disable`/`Ready` 分别薄封装现有 `Executor.PackageInstalled`/`AptInstall`/`EnableUnit`+`StartUnit`/`DisableUnit`+`StopUnit`/`Ready(ComponentPostgres)`。`HealthCheck` 封装 `PgIsReady`。`ConfigPaths` 返回现状面板实际纳管的路径（当前 `base` 包未显式渡写 PG 配置文件，只做包安装+systemd 管理，此处返回空列表或 PGDG 默认路径常量，取决于届时 PG 配置渡写范围是否扩大——这是迁移时才需要拍板的细节，本设计不预先决定）。
- `valkey`：`UnitName()` 返回 `"valkey-server"`。`ConfigPaths` 返回 `[]string{valkeyConfigPath}`（现有常量 `/etc/valkey/valkey.conf`）。`HealthCheck` 封装 `ValkeyPing`。
- `mosquitto`：`UnitName()` 返回 `"mosquitto"`。`ConfigPaths` 返回 `[]string{mosquittoConfigPath}`（现有常量 `/etc/mosquitto/conf.d/nas-panel.conf`，以及 `nas-base-ops.sh` 管理的 `nas-passwd`/`nas-acl.conf`，是否纳入取决于届时备份策略怎么划，同样留给迁移时拍板）。`HealthCheck` 封装 `MqttPing`。

三者的凭证供给方法（`PgCreateDB` 等）**不参与**这次适配，继续留在 `base` 包现状不动（§8.1 已说明理由）。

## 十、安全约束

本设计不新增任何特权操作的执行路径，全部复用现有安全模式，并对 `ManagedService` 实现者显式写下约束，防止后续迁移/新服务接入时悄悄放宽：

1. **禁止任意 `systemctl`**：`ManagedService.UnitName()` 的返回值必须是编译期常量字符串或从固定 `switch`/映射表派生（与现有 `base` 包 `unitName(component Component)` 同一模式），不得读取任何运行期输入（HTTP 请求参数、数据库字段、环境变量）拼成 unit 名后传给 `systemctl`。所有 `systemctl <action> <unit>` 调用必须经 `common.SudoExec`（现状已如此），本设计不新增绕过该收口点的调用路径。
2. **禁止任意 shell**：`ManagedService` 实现不得自己拼接 shell 命令字符串交给 `exec.Command("sh", "-c", ...)` 一类接口；需要特权操作的，复用或新增**收口脚本**（固定子命令形状 + 标识符正则校验，与 `nas-base-ops.sh`/`nas-app-provision.sh` 同一模式），脚本整体进 sudoers 白名单，Go 侧只传已校验过形状的参数。
3. **固定路径**：`ManagedService.ConfigPaths()` 返回值必须是编译期常量，不得是运行期拼接的路径（即便拼接输入看起来"安全"）。渡写配置文件走 `common.SafeWriteFile`（现有 `WriteConfigFile` 方法已如此），目标路径本身也必须是常量，不接受参数化路径。
4. **数据不得进 `/data`**：延续 `docs/APP-SPEC.md` §0 的目录分层不变式——任何 `ManagedService` 管理的服务，其系统数据（配置、服务自身的数据文件、PID 文件等）必须落 `/etc/<svc>` 或 `/var/lib/<svc>`，**绝不允许落 `/data/*`**（池路径，用户可见可删的共享目录）。本设计把这一条从 APP-SPEC 的"应用"场景显式扩展到"内置托管服务"场景——两者共享同一条红线，理由相同：`/data/*` 的可见性与可删性语义是面向终端用户的文件共享空间，系统组件数据混入会造成用户误删系统数据或面板误把用户数据当系统数据处理的双向风险。
5. **凭证不进日志/不进 argv**：延续现有 `PgSetPassword`/`MqttSetPassword` 走 stdin 的模式，`ManagedService` 实现若涉及凭证生成/传递，不得通过命令行参数（会进 `ps`）、不得写入 `common.LogAudit`/应用日志（现状已遵守，本设计不新增反例）。
6. **能力声明与实际副作用不得倒挂**：模块声明 `Capabilities().Level < CapManageOwnService` 时，不应在其 `Init`/`Routes` 实现里调用任何 `ManagedService` 或 `common.SudoExec`——这是 code review 时人工核验的约束（§6.1 已说明不做运行期强制），本条在此重复列出是因为它属于"安全约束"而非单纯的"接口设计"，评审时应作为检查项。

## 十一、失败策略

现状（`main.go`）对所有模块 `InitXxx` 失败的处置是统一的"打 warning 继续跑"，没有区分失败的严重程度。本设计认为这个粗放策略对"托管服务"场景不够，但也不应该走向另一个极端（任一失败就拒绝启动面板——面板是否能启动不应该被一个基座服务的安装状态卡死，否则一次 PG 包损坏就能让整个 NAS 面板不可用，后果比"PG 功能暂时不可用"严重得多）。因此按模块声明的能力等级分层处置：

| 场景 | 策略 | 理由 |
|---|---|---|
| `LifecycleModule.Init` 失败，`Capabilities().Level <= CapReadSystem` | 记录 warning，继续启动，该模块的 `Health()` 报告 `unhealthy`，路由仍注册（handler 内部自行对"未初始化"返回 503/明确错误，与现状 `base` 包 `reg == nil` 时 `Ready()` 返回 `false` 的防御性写法一致） | 低风险模块失败不该拖垮整个面板；现状已是这个行为，不倒退 |
| `LifecycleModule.Init` 失败，`Capabilities().Level >= CapManageOwnService` | 记录 error（不是 warning），继续启动面板核心（登录、仪表盘等不依赖该模块的功能可用），但该模块的路由返回统一的"模块未就绪"错误而不是让 handler 在 nil 指针上 panic；事件总线发一条 `module.init_failed` 事件供面板首页可见（复用现有 eventbus，不新增告警通道） | 服务类模块失败通常意味着某个后台服务不可用，用户需要被明确告知，但不构成拒绝整个面板启动的理由——现有 `base.InitBase` 失败现状也是 warning 继续跑，本设计把它从"warning 静默"升级为"error + 事件"，可观测性提升但不改变"面板仍然启动"这一行为 |
| `ManagedService.Install`/`Enable` 失败（运行期，由用户触发的 API 调用，不是启动期） | 返回明确错误给调用方（HTTP 4xx/5xx + 人话错误信息，对齐现有 `base/api.go` 的 `httpError` 模式），不重试，不回滚其它已完成步骤（现状 `base` 包各操作本身是幂等的单步操作，没有多步事务需要回滚） | 与现有 `base/api.go` 行为完全一致，本设计不改变运行期操作失败的处置方式 |
| `Migration.Up` 失败 | 中止**该模块**后续迁移与该模块的 `Init`，该模块标记 `unhealthy`，其它模块不受影响继续初始化（迁移失败的影响域收敛到模块边界内，不级联） | 数据库迁移失败通常意味着数据状态有问题，继续跑该模块的其它初始化步骤風险更高（可能在半成品 schema 上操作），但不该因此拖垮无关模块 |

启动期（`InitAll`）与运行期（API 调用）失败处置的核心区别：启动期永远不 panic、不 `os.Exit`（面板必须尽量跑起来，哪怕只是为了让用户能登录看到"某模块故障"的提示），运行期失败永远有明确的 HTTP 错误响应（不是静默忽略）。

## 十二、测试与真机验收

### 12.1 单元测试（Phase 1 必须覆盖，`make test` 跑通）

- `web/common/module_test.go`：
  - `WrapLegacy` 包装后的 `LifecycleModule` 实现满足接口；`Routes` 调用被包装函数时 mux 收到预期注册（用一个假 handler 断言路径命中）。
  - `Registry.Register` 重复 name panic（`defer recover` 断言）。
  - `Registry.InitAll` 按注册顺序调用（用计数/顺序记录的 fake 模块断言调用序列）；验证 §十一失败策略的分层处置——低能力模块 Init 失败不中止后续模块初始化，高能力模块失败产生 `module.init_failed` 事件（断言 eventbus 收到事件，复用现有 `common.InitEventBusForTest`）。
  - `Registry.HealthSnapshot`/`Capabilities` 返回值与注册模块一致。
- `web/common/service_test.go`：
  - `ServiceRegistry.Register`/`Get`/`All` 基本行为；重复 Name panic。
  - 一个 fake `ManagedService` 实现验证接口方法集可被正常调用（不测试真实 systemctl/apt，那是集成测试范围）。
- 示例模块自己的 `_test.go`（§十三）：验证 `Init`/`Routes`/`Health`/`Capabilities` 行为，以及它内部的示例 `ManagedService` 实现的 `Installed`/`Ready` 在 fake executor 下的判定逻辑（对齐 `base` 包 `base_test.go` 用 fake `Executor` 的现有测试风格，不引入新的测试框架）。

执行命令（与 `AGENTS.md` 现状一致，不新增）：

```bash
cd web && go test ./common/... ./modules/examplemodule/... -v -count=1
# 或全量：
make test
```

### 12.2 架构边界测试

本仓库已有"架构边界测试"概念（`docs/plans/2026-11-20-apps-m1-plan.md` 提到"架构边界测试更新白名单 apps→{system,monitor}"），说明存在某种校验模块间 import 关系的测试机制。Phase 1 新增代码位于 `web/common/`（现有模块已允许依赖的包）与一个新的 `web/modules/examplemodule/`（不被任何现有模块依赖），不应触发既有边界测试的白名单变更。若评审/实施阶段发现确有边界测试文件（需在实施前用 `grep -rl "边界测试\|ArchTest\|import.*白名单" web/` 定位确认），实施计划需要显式包含"运行该测试确认绿色"一步。

### 12.3 真机验收（Debian 13，对齐 `AGENTS.md` "最终集成验证必须在 Debian 13 上做"）

Phase 1 示例模块的 `ManagedService` 实现若涉及真实 systemd/apt 操作（见 §十三示例选择），验收点：

1. `make build` 产出的二进制在 Debian 13 测试机上以 `make dev` 等效方式启动，确认示例模块的 `Init`/`Routes` 不 panic、日志输出符合预期。
2. 示例 `ManagedService` 的 `Install`/`Enable`/`Disable`/`Uninstall` 经对应 API（若 Phase 1 暴露了测试用 API，见实施计划）或直接单测之外的手工脚本调用，核验：
   - 对应 systemd unit 的实际状态（`systemctl is-active`/`is-enabled`）与面板台账一致；
   - 渡写的配置文件内容与 `ConfigPaths()` 声明路径一致，权限正确；
   - 全程无任何操作要求以外的 sudoers 权限被触发（`sudo -l` 核对白名单未扩大超出计划声明的新增条目）。
3. 红线检查：确认示例模块的数据/配置不落入 `/data/*`（`find /data -newer <测试开始时间戳>` 之类的时间窗核验，或人工检查路径）。

真机验收账号/机器的选择与授权仍遵循 `AGENTS.md`"生产环境警示"与 COLLAB.md 红线——本设计阶段不执行任何真机操作，验收步骤留给实施阶段按 issue 授权执行。

## 十三、分阶段迁移计划（概述，详细任务拆分见对应 plan 文档）

| 阶段 | 范围 | 不做 |
|---|---|---|
| **Phase 1**（本设计覆盖） | `web/common/module.go` 新增并列接口 `LifecycleModule`（现有 `Module` 不变）+ `WrapLegacy` adapter（返回 `LifecycleModule`）+ `Registry`；`web/common/service.go` 新增 `ManagedService` 接口 + `ServiceRegistry`；一个新建示例模块（`web/modules/examplemodule/`，不接管现有服务，演示接口如何实现）；**接入 `main.go`**（建 registry、注册示例模块、`InitAll`/`RoutesAll`，新增一条真实路由的 API 测试）；对应单测 | 迁移任意现有 23 个模块；改动 `base`/`apps` 包任何代码；改动 `main.go` 现有 23 行旧式 `RegisterRoutes` 调用（新增一段接线代码，不等于改动既有调用） |
| Phase 2（本设计之外，后续独立评审） | 挑选 1-2 个低风险现有模块（候选：`dashboard`——`CapNone` 级别，风险最低）试点迁移到新 `LifecycleModule` 接口，验证迁移成本与收益 | 大规模迁移；改变模块对外 HTTP 行为 |
| Phase 3（本设计之外） | 视 Phase 2 结果决定是否让 `base` 包三个组件适配 `ManagedService`（§九已给出适配形状参照）；视是否有新服务需求决定是否真的用上这套抽象 | 不预先承诺时间表——YAGNI，没有真实的"第二个要托管的服务"出现之前，不为了抽象而抽象 |
| Phase 4（本设计之外，可能永不发生） | 其余现有模块逐步迁移 | 强制迁移时间表；本设计不假设这一定会发生 |

Phase 1 是唯一本次设计授权实施的范围，详细任务拆分、文件路径、测试命令见 `docs/superpowers/plans/2026-11-30-module-sdk-service-hosting.md`。

## 十四、未决问题（留给评审或实施阶段拍板，本设计不代为决定）

1. ~~`web/common/module.go` 现有 `Module` 接口是否原地扩展方法...~~ **已由实施阶段授权方拍板，见文首修订说明 1**：不原地扩展，新增并列接口 `LifecycleModule`，现有 `Module` 字节不变。本条不再是未决问题，保留划掉的原文仅作决策变更记录。
2. 示例模块的具体业务内容（选什么样的 toy 服务来演示 `ManagedService`）由实施计划阶段决定，设计阶段只要求"存在一个可编译可测试可真机验收的示例"，不预先规定它必须是某个特定真实服务。
3. `事件总线` 的 `module.init_failed` 事件格式（字段命名）需对齐 `common.InitEventBus` 现有事件 schema，实施阶段需读一遍现有事件产生代码（如 `events` 模块或 `base` 包 `bridge.go`）确认字段命名习惯一致，设计阶段不预先固定字段名。
