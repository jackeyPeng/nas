# TASK-REPORT — Task 5（Orchestrator 状态机与操作持久化）

> opencode 完成后未自行落盘本报告（报告目录不存在），此文件由父方依据 opencode 运行日志与自行验证重建，结论未替其润色。

## 交付

- 新增 `web/modules/apps/platform/orchestrator.go`（183 行）
- 新增 `web/modules/apps/platform/orchestrator_test.go`（136 行）
- 未修改任何既有文件（`git status` 只有这两个 untracked 文件）

## 实现要点（与计划一致）

- `OperationRequest{OperationID, AppID, Kind, ProviderKind, RuntimeKind, Approved}`
- `Orchestrator{db, reg, now, newID}`；`NewOrchestrator` / `SetClock` / `SetIDSource`
- `Execute`：`Registry.Resolve` → 落 `resolved` 行（带 `grant_digest = GrantDigest(req.Approved)`）→ `permission_pending` → `prepared` → `provider.Resolve` → `runtime.Prepare` → `starting` → `runtime.Start` → `healthy`
- 每次状态变更先 `ValidateOperationTransition` 再单条 UPDATE；任一步失败 → `recordFailure`（upsert，写 `failed` + `error_code`）→ 立即返回，不再尝试后续状态
- `errorCodeOf`：`*PlatformError` 取 `Code`，其它错误统一映射 `prepare_failed`，不暴露底层细节

## 与计划的偏离（理由）

1. 测试替身命名为 `orchestratorFakeProvider` / `orchestratorFakeRuntime`：同包 `registry_test.go` 已声明 `fakeProvider`/`fakeRuntime`，同名会在同一 test binary 里重复声明。语义不变。
2. `recordFailure` 采用 `INSERT … ON CONFLICT(operation_id) DO UPDATE`：注册表解析失败时可能还没有初始行，普通 UPDATE 会写不进去。语义不变（仍是"终态 failed + 失败码"）。

## 静态检查（opencode 执行，原样）

```
$ cd /home/jacky/soft/nas/web && go build ./...
(no output, exit code 0)
$ go vet ./...
(no output, exit code 0)
$ gofmt -l web/modules/apps/platform
(no output, exit code 0)
```

按约束未执行 `go test`、未跑任何 `.sh`、未 sudo、未 git 提交。

## 测试验证（父方在测试机执行）

机器 10.216.10.57，仓库 `~/nas-src`，`go1.27.5`，`GOSUMDB=off`：

```
go vet ./modules/apps/platform        → 通过
go test ./modules/apps/platform -count=1  → ok nas-panel/modules/apps/platform 0.020s
go test ./modules/apps/platform -run TestExecuteWalksThroughStatesAndPersistsDigest -v
  === RUN   TestExecuteWalksThroughStatesAndPersistsDigest
  --- PASS  (0.00s)
  PASS
```

失败用例检查：无 FAIL 行。机器 10.216.10.48 未重复跑（该机此前仅在 diskmgmt 的宿主真实池用例上失败，与本包无关），下次全量回归时一并覆盖。

## 已知遗留

- `Orchestrator.newID` 注入点目前没有被 `Execute` 消费（operation id 由调用方传入）。Task 6 接真实 Runtime 时要么用它生成 id，要么删除该字段，避免悬空注入点。