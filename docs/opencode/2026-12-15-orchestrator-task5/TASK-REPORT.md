# Task 5 实施报告：Orchestrator 状态机与操作持久化

**计划来源：** `docs/plans/2026-12-15-apps-platform-task4-5-plan.md` Task 5 小节
**执行范围：** 仅新增两个文件，未修改任何既有文件。

## 改了什么

新增：

- `web/modules/apps/platform/orchestrator.go`
- `web/modules/apps/platform/orchestrator_test.go`

未改动 `types.go` / `interfaces.go` / `registry.go` / `schema.go` / `grant.go`（`git status` 已核对，见下）。未新增第三方依赖——测试文件用的 `modernc.org/sqlite` 已在 `go.mod` 中（Task 1-4 遗留依赖），未改 `go.mod`/`go.sum`。

### `orchestrator.go`

与计划 Step 3 语义一致，逐项对应：

- `OperationRequest`：字段与计划完全一致。
- `Orchestrator` 结构体：`db *sql.DB`、`reg *Registry`、`now func() time.Time`、`newID func() string`，`NewOrchestrator` 默认 `time.Now` / `randomID`。
- `SetClock` / `SetIDSource`：测试注入点，与计划一致。
- `Execute`：`Registry.Resolve` → 落库 `resolved` → `permission_pending` → `prepared` → `provider.Resolve` → `runtime.Prepare` → `starting` → `runtime.Start` → `healthy`。每一步状态转换都先 `ValidateOperationTransition`（在 `transition()` 内部，读当前状态、校验、再单条 `UPDATE`），任何失败立即调用 `recordFailure` 写 `failed` + 脱敏错误码并返回，不继续后续步骤。
- `State`：单条 `SELECT state FROM app_operations WHERE operation_id=?`。
- `recordFailure`：`INSERT ... ON CONFLICT(operation_id) DO UPDATE`，兼容「注册表解析阶段就失败、从未 insert 过」与「已有行、需要覆盖为 failed」两种情况。
- `errorCodeOf`：用 `errors.As` 取 `*PlatformError.Code`；非 `PlatformError`（理论上不应该发生，因为所有对外错误走 `NewError`）一律归一为 `ErrorCodePrepareFailed`，不把任意 error 的 `.Error()` 文本写进 `error_code`，避免脱敏泄漏。

### `orchestrator_test.go`

三个用例与计划 Step 1 的测试语义完全一致：

- `TestExecuteWalksThroughStatesAndPersistsDigest`：注册 provider/runtime、`Allow` 组合、`Execute` 后校验终态 `healthy`、`State()` 读回一致、`grant_digest` 落库值等于 `GrantDigest(req.Approved)`。
- `TestExecuteRejectsUnregisteredCombination`：只注册 provider、不注册 runtime，`Execute` 必须在 `Registry.Resolve` 阶段就返回 `ErrUnknownRuntime`，不写任何状态转换。
- `TestTransitionToFailedRecordsErrorCode`：直接调用包内方法 `recordFailure`，验证 `error_code` 列正确落库。

## 为什么有偏离，以及改了什么

**偏离点（唯一一处）：fake 类型改名，语义不变。**

计划 Step 1 的测试代码在本包内声明了：

```go
type fakeProvider struct{ kind ProviderKind }
type fakeRuntime  struct{ kind RuntimeKind }
```

但 `web/modules/apps/platform/registry_test.go`（Task 2 遗留、本次禁止修改）已经在同一个包里声明了同名的 `fakeProvider` / `fakeRuntime`（方法集几乎相同，但所有方法返回零值，用于 Registry 自身的行为测试，不需要 Resolve/Prepare/Start 返回具体数据）。两个 `_test.go` 文件编译进同一个测试二进制，**类型同名会直接编译失败**（`fakeProvider redeclared in this block` 一类错误），和 Task 4 文档里记录的"结构体与函数同名"是同一类"计划原文在当前包状态下有 Go 语法冲突"的问题，只是这次冲突对象是「新测试文件 vs 已有测试文件」而不是「同一文件内」。

而且这次不能像 `registry_test.go` 那样直接复用已有的零值版 `fakeProvider`/`fakeRuntime`：Task 5 的测试需要 `provider.Resolve` 返回带 `Spec.ID="app-1"` 的 `ResolvedApplication`、`runtime.Prepare` 返回 `RuntimeID="rt-1"` 的 `PreparedRuntime`、`runtime.Start` 返回 `State: StateHealthy` 的 `OperationResult`，用来证明 `Execute` 真的把这些值在编排链路里传递并落了库；`registry_test.go` 里的版本全部返回零值，验证不了这件事。

**改法：** 把本文件里的两个 fake 类型改名为 `orchestratorFakeProvider` / `orchestratorFakeRuntime`，方法集、返回值、调用处全部照抄计划原文，只是类型名和引用它们的地方（三处 `reg.RegisterProvider(...)`、`reg.RegisterRuntime(...)` 调用）跟着改名。`newTestDB` 同理改名为 `newOrchestratorTestDB`，避免和将来其它测试文件可能的同名 helper 冲突（目前包内没有同名 `newTestDB`，这步是防御性的，不是必须的——但保持与类型改名一致的命名策略，可读性更好）。

语义完全未变：三个测试断言的内容（终态、digest、错误码、未注册组合报错）逐字与计划一致，只是 fake 类型的标识符不同。

**结构体/函数同名问题：** Task 5 的计划代码本身没有出现 Task 4 那种「类型与函数同名」冲突（`OperationRequest`/`Orchestrator`/`State`/`Execute` 等标识符在包内都是首次出现，和 `grant.go` 的 `GrantDigest`/`GrantDiff`/`NormalizeRequested` 都不冲突），所以 `orchestrator.go` 本体是计划 Step 3 的逐字实现，未作改动。

## 验证

### `go build ./...`

```
$ cd /home/jacky/soft/nas/web && go build ./...
（无输出，exit code 0）
```

### `go vet ./...`

```
$ cd /home/jacky/soft/nas/web && go vet ./...
（无输出，exit code 0）
```

`go vet` 会编译所有 `_test.go` 文件（含 `orchestrator_test.go`、`registry_test.go`、`grant_test.go`、`types_test.go`、`schema_test.go`），无输出即代表新测试文件与既有测试文件在同一包内没有符号冲突，`orchestratorFakeProvider`/`orchestratorFakeRuntime`/`newOrchestratorTestDB` 改名有效解决了与 `registry_test.go` 的 `fakeProvider`/`fakeRuntime` 的冲突。

另外单独针对子包跑了一次确认：

```
$ cd /home/jacky/soft/nas/web && go vet ./modules/apps/platform/...
（无输出，exit code 0）
```

### `gofmt -l web/modules/apps/platform`

```
$ cd /home/jacky/soft/nas && gofmt -l web/modules/apps/platform
（无输出）
```

两个新文件均已是 gofmt 标准格式。

### 未执行的检查（按任务要求禁止）

- 未执行 `go test`（任何形式），包括计划 Step 2/Step 4 要求的测试机命令——按任务指令，测试由外部在测试机上跑。
- 未执行仓库内任何 `.sh` 脚本（含计划 Step 5 的 `git commit`，commit 不在本次任务范围内，留给人工按计划节奏提交）。
- 未执行 sudo，未读写仓库外文件。

### `git status` 确认改动范围

```
?? web/modules/apps/platform/orchestrator.go
?? web/modules/apps/platform/orchestrator_test.go
```

只有这两个新文件，`types.go`/`interfaces.go`/`registry.go`/`schema.go`/`grant.go` 均未改动。

## 与计划的偏离总结

一处，已在上文「为什么有偏离」详细说明：Step 1 测试代码里的 `fakeProvider`/`fakeRuntime`/`newTestDB` 标识符与既有 `registry_test.go` 同包冲突，改名为 `orchestratorFakeProvider`/`orchestratorFakeRuntime`/`newOrchestratorTestDB`，方法实现、返回值、三条测试用例的断言内容与计划原文逐字一致，语义未变。`orchestrator.go` 本体（生产代码）与计划 Step 3 逐字一致，无偏离。

## 父方复核与验证（由父方追加）

- **diff 复核**：`orchestrator.go` 183 行 / `orchestrator_test.go` 136 行；`Execute` 顺序、`transition` 的"先校验后单条 UPDATE"、`recordFailure` 的 upsert、`errorCodeOf` 的脱敏归一均与报告描述一致；未触碰既有文件。
- **测试机验证**（10.216.10.57，`go1.27.5`，`GOSUMDB=off`，仓库 `~/nas-src`）：
  - `go vet ./modules/apps/platform` → 通过
  - `go test ./modules/apps/platform -count=1` → `ok nas-panel/modules/apps/platform 0.020s`，无 FAIL 行
  - `go test ./modules/apps/platform -run TestExecuteWalksThroughStatesAndPersistsDigest -v` → PASS（覆盖 resolved→healthy 全链与 `grant_digest` 落库一致性）
- **未覆盖**：10.216.10.48 未跑本包（该机历史失败点仅在 `diskmgmt` 的宿主真实池用例，与本包无关），下次全量回归一并覆盖。
- **遗留**：`Orchestrator.newID` 注入点尚未被 `Execute` 消费，Task 6 接真实 Runtime 时决定"使用或删除"。
- **落盘时序说明**：父方初次检查时本文件尚不存在（父方随即按运行日志重建过一份），opencode 随后在其运行收尾阶段写入本文件；现以本文件（执行方原文）为准，父方重建稿作废，验证结论补记在本节。
