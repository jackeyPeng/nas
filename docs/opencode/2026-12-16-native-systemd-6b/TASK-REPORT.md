# Task 6b 报告：native-systemd Runtime 适配器（2026-12-16）

## 创建的文件清单

1. `web/modules/apps/native_systemd_runtime.go`（新建，约 480 行）
2. `web/modules/apps/native_systemd_runtime_test.go`（新建，约 770 行）
3. `docs/opencode/2026-12-16-native-systemd-6b/TASK-REPORT.md`（本报告）

未修改任何既有文件（`lifecycle.go` / `executor.go` / `unit.go` / `registry.go` / `market.go` / `package.go` / `platform/*.go` / `executor_test.go` 等均零改动），未改 `go.mod`/`go.sum`，未新增依赖。`git status --short` 仅显示两个新增的 `web/modules/apps/` 文件（报告目录为未跟踪文档）。

## 每节语义对应实现位置（函数名 + 行号）

`web/modules/apps/native_systemd_runtime.go`：

| 计划条目 | 实现位置 |
|---|---|
| `type NativeSystemdRuntime`（实例级 `mu` + `handles`，全部可注入字段） | `type NativeSystemdRuntime struct`，第 21–41 行 |
| 未导出 payload | `type nativePreparedPayload struct`，第 44–54 行 |
| `NewNativeSystemdRuntime`（默认 `unpack`/`newSecret`/`baseEnv`/`deprovisionBase`/`mkdirStorage`/`healthTimeout`=30s/`upgradeHealthzTimeout`=包变量/`handles`；`load`/`secretFor` 允许 nil） | 第 62–77 行；`defaultMkdirStorage` 第 80–83 行 |
| `Kind()` → `RuntimeNativeSystemd` | 第 85–87 行 |
| `newNativeRuntimeID()`（crypto/rand 8 字节 hex） | 第 91–98 行 |
| `nativeSystemdTarget`（id/unit/port/healthz 推导与校验） | 第 102–127 行 |
| 错误归一化 `prepare_failed`（`PlatformError` 裸 code） | `prepareFailed`，第 130–133 行 |
| `loadVerifiedPackage`（load→摘要→unpack→manifest 身份复核） | 第 137–159 行 |
| `Prepare`（目标校验→load/摘要/unpack/身份→secret→RuntimeID→锁内登记 handle；零 Executor/零写入/零 base 申领） | 第 162–206 行（依赖 nil 检查 166–169 行） |
| `takeHandle`（锁内取出并删除）/ `dropHandle`（best-effort 删除） | 第 209–219 行 / 第 223–229 行 |
| `prepareStorage`（storage 逐条 `mkdirStorage` → `ChownApp`） | 第 233–246 行 |
| `Start`（入口 `takeHandle`，按 provisionApp 顺序：AddAppUser/LookupUser→ProvisionAppDirs→writeAppFiles→storage→baseEnv→buildAppUnit→WriteUnitFile→markExecutables→DaemonReload→EnableUnit→StartUnit→waitHealthz） | 第 250–318 行 |
| `Stop`（不依赖 handle） | 第 321–333 行 |
| `Restart`（不依赖 handle） | 第 337–350 行 |
| `Health`（CheckHealthz；失败返回 `{Healthy:false, Message:"unhealthy"}`） | 第 354–368 行 |
| `Remove`（best-effort stop/disable/rm unit/daemon-reload → 传播 RemoveAppDirs/DelAppUser 错误 → `!KeepData` 调 deprovisionBase 忽略其错误；不删 storage） | 第 371–401 行 |
| `Upgrade`（loadVerifiedPackage + secretFor → 备份→provision→写文件→LookupUser→storage→baseEnv→unit→reload→restart→healthz；失败回滚 stop/rm/mv/restart；成功删 backup） | 第 404–479 行 |

## 测试用例（`native_systemd_runtime_test.go`，复用 `executor_test.go` 的 `fakeExecutor`/`newFakeExecutor()`，未重定义）

13 组用例全部写出，每个用例均设置 `fs.fsRoot = t.TempDir()`，`AppPackage` 通过 stub `unpack` 注入：

1. `TestNativeSystemdRuntimeKind` — 第 144 行
2. `TestNativeSystemdRuntimePrepareRegistersHandleWithoutSideEffects` — 第 153 行
3. `TestNativeSystemdRuntimePrepareRejectsInvalidInputs` — 第 192 行（摘要/ID/Version/源缺失/端口 0/端口 70000/UnitName 非法，7 个子用例）
4. `TestNativeSystemdRuntimePrepareNilDependencies` — 第 281 行
5. `TestNativeSystemdRuntimeStartProvisionsAndConsumesHandle` — 第 316 行
6. `TestNativeSystemdRuntimeStartConsumesHandleOnFailure` — 第 422 行
7. `TestNativeSystemdRuntimeStartWithoutHandleFails` — 第 448 行（未 Prepare / 别的实例 / 已消费）
8. `TestNativeSystemdRuntimeStopAndRestartDoNotDependOnHandle` — 第 489 行
9. `TestNativeSystemdRuntimeHealth` — 第 520 行
10. `TestNativeSystemdRuntimeRemove` — 第 552 行
11. `TestNativeSystemdRuntimeUpgradeSuccess` — 第 615 行
12. `TestNativeSystemdRuntimeUpgradeRollsBackOnHealthzFailure` — 第 677 行
13. `TestNativeSystemdRuntimeConcurrentPrepareStart` — 第 727 行（8 goroutine）

测试用 `unit.tpl` 内容含 `[Service]` 段、`ExecStart=/var/lib/nas/apps/<id>/app/main` 及 `__PORT__`/`__DATA_DIR__`/`__NAS_SECRET__` 占位符（`nativeTestUnitTemplate`，第 87 行起）。

## 验证命令与输出（未运行 go test）

```
$ cd web && GOSUMDB=off go build ./...
（无输出）
exit=0

$ cd web && GOSUMDB=off go vet ./...
（无输出）
exit=0

$ cd web && gofmt -l modules/apps
（无输出）
exit=0
```

（另执行 `gofmt -w` 仅针对上述两个新建文件；之后 `gofmt -l modules/apps` 无输出。）

## 与计划的偏离 / 说明

- 无设计偏离。三处实现层面的显式说明：
  1. `Prepare` 在步骤开头即检查 `load`/`unpack`/`newSecret`/`secretFor` 非 nil（`native_systemd_runtime.go:166-169`）。计划接口节写的是「`load`/`secretFor` 传 nil：使用时返回 PlatformError」，而测试 4 明确要求「Prepare 在 load 或 secretFor 为 nil 构造的 runtime 上返回 prepare_failed」；由于 `Prepare` 本身不调用 `secretFor`（用 `newSecret`），必须前置校验 `secretFor != nil` 才能满足测试 4。不改变正常路径语义。
  2. `Upgrade` 失败回滚顺序按计划固定执行 `StopUnit → RemoveAll(programDir) → Rename(backupDir, programDir) → RestartUnit(unit)` 四步并忽略各自错误，最终返回 `prepare_failed`（`native_systemd_runtime.go:433-439`）。既有 `upgradeApp`（`lifecycle.go:925-935`）在 `Rename` 回滚失败时会提前返回、跳过 `RestartUnit`；计划「语义」条目把四步列为完整回滚序列且要求「回滚成功或失败都返回 PlatformError」，此处按计划列表顺序全部尝试，测试 12 的成功回滚路径与既有语义一致。
  3. `Upgrade` 成功后的 `RemoveAll(backupDir)` 沿用 `upgradeApp`（`lifecycle.go:987`）的忽略错误写法（`_ = r.exec.RemoveAll(backupDir)`，`native_systemd_runtime.go:477`）。

## 自检：「方案 A 六条约束」逐条落点

1. **handle 表为实例字段、禁包级全局**：`NativeSystemdRuntime` 的 `mu sync.Mutex` + `handles map[string]*nativePreparedPayload` 字段（`native_systemd_runtime.go:38-40`），key 为 `Prepare` 生成的 `RuntimeID`，`Prepare` 锁内登记（第 198–204 行）；包内无包级 handle 表变量。
2. **`Start` 入口一次性取走删除；`Upgrade`/`Stop`/`Restart`/`Remove`/`Health` best-effort 删除**：`Start` 第一行 `r.takeHandle(prepared.RuntimeID)`（第 251 行），`takeHandle` 锁内 `delete`（第 209–219 行），成功/失败均不残留；其余方法入口调用 `r.dropHandle(prepared.RuntimeID)`（第 322、338、355、372、405 行）。
3. **缺 handle 返回 `prepare_failed` 不 panic、不重新解包**：`Start` 第 251–254 行，`!ok || payload == nil` 直接 `prepareFailed`；测试 4/7 覆盖未 Prepare、跨实例、已消费。
4. **`Stop`/`Restart`/`Remove`/`Health` 不依赖 handle**：四方法均只调用 `nativeSystemdTarget(prepared.App)` 推导 id/unit/port/healthz（第 323、339、356、373 行），不读 `handles` 内容；测试 8/9/10/12 用未登记 RuntimeID 直接调用验证。
5. **payload 未导出、不进日志/错误文本；所有错误为 `PlatformError(prepare_failed)`**：`nativePreparedPayload` 全部字段小写（第 44–54 行），不写日志；所有对外错误经 `prepareFailed`（`platform.NewError(platform.ErrorCodePrepareFailed, cause)`，第 130–133 行），`Health` 不健康时返回固定 `Message: "unhealthy"`（第 362–364 行）；测试 3/4/6/7/9/12 断言 `errors.Is(ErrPrepareFailed)` 与裸 code，测试 9 断言敏感错误文本不入 `Message`。
6. **并发无竞态**：`handles` 的所有读写（登记、`takeHandle`、`dropHandle`、测试辅助）全部持 `r.mu`；`Prepare` 锁外只处理局部变量；运行时字段在构造后只读（测试注入均在并发前完成）；测试 13 用 8 goroutine 并发 `Prepare→Start` 验证全部成功且最终 handle 表为空。
