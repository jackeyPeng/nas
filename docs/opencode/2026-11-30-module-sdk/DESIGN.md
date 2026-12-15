# 任务报告：Module SDK 与服务托管抽象设计

日期：2026-11-30
分支：`feat/module-sdk-service-hosting`（worktree `/home/jacky/soft/nas-module-sdk`）
任务性质：**纯设计/文档产出，不含代码改动**

## 交付物

1. `docs/superpowers/specs/2026-11-30-module-sdk-service-hosting-design.md`
   架构设计文档，14 节：现状、目标、非目标、内置模块 Registry 兼容策略、
   Module 接口与生命周期、能力分级、服务托管边界、ManagedService 接口、
   PG/Valkey/Mosquitto 适配策略（参照性记录，非本阶段实施）、安全约束、
   失败策略、测试与真机验收、分阶段迁移计划、未决问题。

2. `docs/superpowers/plans/2026-11-30-module-sdk-service-hosting.md`
   可执行的 Phase 1 实施计划：真实文件路径清单、完整接口/实现代码草稿、
   具体测试文件与测试函数清单、验收命令、示例模块技术选型及理由。

## 范围边界

- **覆盖**：内置模块（`web/modules/*`，编译进二进制的功能模块）SDK 化
  的接口设计；面板对"托管一个后台服务进程"这件事的通用抽象
  （`ManagedService`）；两者的能力分级与安全约束；失败处置策略；分阶段
  迁移路线图。
- **明确排除**：`docs/APP-SPEC.md` 规定的外部 tar.gz 托管应用平台
  （apps 模块、应用市场、manifest 校验、SSO 票据反代）。这是面板对
  **第三方应用**的分发契约，与本设计面板**内部**模块组织/服务托管契约
  是两个不同问题，概念相邻但本阶段不强行统一。
- **本次设计不改动任何源码**：没有创建/修改任何 `.go`/`.js`/前端文件；
  没有执行 `make build`/`make test`；没有执行任何真机操作；没有
  `git add` 或提交任何改动。

## 关键设计决策

1. **原地扩展 `Module` 接口，不新建 `ModuleV2`**——复核确认
   `grep -rn "common.Module"` 全仓库零实现者（只有接口定义自身和
   `module_test.go` 的 `mockModule`），扩展接口的破坏性代价为零，没有
   理由引入并行的新接口名增加后来者的认知负担。

2. **Legacy adapter（`WrapLegacy`）保证现有 23 个模块零改动**——新接口
   是纯增量能力，旧模块继续以裸函数 `RegisterRoutes(mux)` 形态运行，
   `main.go` 现有 23 行调用一行不改。这是遵守 COLLAB.md"不越界重构"
   红线与 AGENTS.md 任务边界的直接结果，不是技术上的权宜之计。

3. **`Registry`（模块）与 `ServiceRegistry`（托管服务）是两个独立注册
   表，不合并**——模块与服务是多对多关系（`base` 一个模块托管三个
   服务；未来可能多个模块共用同一服务），合并会把这种关系错误建模成
   一对一。

4. **能力分级（4 级：`CapNone`/`CapReadSystem`/`CapManageOwnService`/
   `CapManageSystem`）是自报声明，不做运行期强制**——Go 没有进程内细
   粒度权限隔离机制，运行期强制需要重量级沙箱方案，与现有"单二进制、
   模块间零隔离成本"的设计哲学冲突（`docs/plans/2026-11-20-app-platform
   -design.md` 已把应用容器化沙箱列为 YAGNI）。声明的价值在审计与
   code review，不是运行期熔断器。

5. **`ManagedService` 接口刻意排除凭证供给方法**（`PgCreateDB`/
   `MqttSetPassword` 等继续留在各服务专属层）——这类操作参数形状因
   服务种类差异太大，硬塞进通用接口只会得到方法爆炸的上帝接口。

6. **安全约束逐条对照现有收口脚本模式复用，不放宽**：unit 名/配置路径
   必须编译期常量、不接受任意 systemctl/shell、服务数据禁止落
   `/data/*`（延伸 `docs/APP-SPEC.md` §0 的目录分层不变式到内置托管
   服务场景）、凭证不进 argv/日志。

7. **Phase 1 范围严格收窄**：只新增接口定义、两个注册表、一个全新的
   示例模块（`web/modules/examplemodule/`，托管选型为 chrony/NTP 时间
   同步服务——Debian 自带、单一 unit、无凭证供给、无用户数据，干净地
   验证接口边界而不引入额外风险）。不触碰 `base`/`apps` 包代码，不改
   `main.go`，不迁移任何现有模块。迁移现有模块（候选 Phase 2：
   `dashboard`，`CapNone` 级别风险最低）与 `base` 包三个组件适配
   `ManagedService`（Phase 3）都是后续独立评审的范围，本设计只给出
   参照形状，不代为拍板时间表。

## 执行过程中的核验

- 确认 `web/common/module.go` 当前只有 1 个方法的 `Module` 接口，仓库内
  零实现者。
- 确认 `web/common/module_test.go` 已存在 `TestModuleInterface`，计划
  中要求追加测试而非覆盖，并在验收清单中标注需要核对 `mockModule` 是否
  需要补全新方法或改用 `WrapLegacy`。
- 确认 `web/common/services.go`（复数）已存在但用途不同（systemctl
  白名单 `AllowedManagedServices()`），本设计新增文件改用单数
  `service.go` 避免混淆，两者不合并、不互相调用。
- 定位到真实的架构边界测试文件 `web/arch_boundary_test.go`（设计阶段
  标记为待确认项），核实其扫描逻辑只覆盖 `web/modules/<X>/*.go` 的跨
  模块 import，新增的 `web/common/*.go` 与零跨模块依赖的
  `web/modules/examplemodule/` 不会触发该测试的白名单变更，计划中已
  给出验证命令 `go test . -run TestArchBoundaries -v -count=1`。

## 未决问题（留给评审/实施阶段拍板）

1. `module.init_failed` 事件的具体字段命名需对齐 `common.eventbus.go`
   现有 `Event` 结构（`ID`/`Timestamp`/`Source`/`Type`/`Code`/
   `Params`/`Detail`），实施阶段需要照此格式构造，设计阶段不预先固定。
2. chrony 在目标 Debian 13 机器上的真实包名/unit 名（`chrony` vs
   `chronyd`）需要在真机核验后确认，计划中已标注此为实施第一步。
3. Phase 2 迁移候选是否确定为 `dashboard`、迁移的时间表——本设计不代为
   决定，留给后续独立评审。

## 本次任务未做的事（按要求的范围边界）

- 未编写、未修改任何 Go/JS 源码。
- 未运行 `make build`/`make test`/`make lint` 等验证命令（无代码可验证）。
- 未执行任何真机操作。
- 未修改 `AGENTS.md`、`docs/APP-SPEC.md`、`docs/plans/2026-11-20-app-
  platform-design.md` 或任何其它既有文档。
- 未执行 `git add`，未提交任何改动。
