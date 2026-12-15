# Task 4 执行报告：grant 规范化、摘要与权限差异

计划：`docs/plans/2026-12-15-apps-platform-task4-5-plan.md` Task 4

## 改了什么

新增两个文件（仓库内无其它文件被改动）：

- `web/modules/apps/platform/grant.go`
- `web/modules/apps/platform/grant_test.go`

`grant_test.go` 内容与计划 Step 1 给出的代码逐字一致（`TestNormalizeRequestedDedupesAndSorts`、`TestGrantDigestIsOrderIndependent`、`TestGrantDiffFlagsEscalation` 三个用例，断言、数值、字符串全部未改）。

`grant.go` 的函数体、算法、字段、JSON tag 与计划 Step 3 给出的代码逐字一致：

- `NormalizeRequested`：`normalizePaths` 用 `path.Clean(strings.TrimSpace(p))`，丢弃 `""`/`"."`，map 去重，`sort.Strings` 升序；`sortedUnique` 同样的 trim/去重/排序逻辑用于两个 MQTT 主题切片；`Database` 用 `strings.TrimSpace`。
- `GrantDigest`：对 `NormalizeRequested(g.Requested)` 的结果序列化成 `grantCanonical`（6 个字段，JSON tag 与计划一致）再 `sha256.Sum256` + `hex.EncodeToString`，只取申请面，不含 Port/UnitName/SecretRefs 等生效面字段。
- `GrantDiff`：`AddedStorage`/`RemovedStorage` 用 `diffPaths` 对比规范化后的存储路径集合；`DatabaseChanged`/`CacheChanged`/`NotificationsChanged`/`PortChanged` 是直接字段比较；`Escalated` 在新增存储、端口变化、数据库从空变有、或新增发布主题（`diffTopics` 复用 `diffPaths`）任一为真时为 true。

## 为什么有一处必要的改名（唯一的语义外偏离）

计划 Step 3 的代码把类型和函数都写成同一个标识符 `GrantDiff`：

```go
type GrantDiff struct { ... }
func GrantDiff(previous, next EffectiveGrant) GrantDiff { ... }
```

这在 Go 里不合法——同一个包作用域内类型名和函数名不能重名，`go vet`/`go build` 直接报 `GrantDiff redeclared in this block`（见下方原始输出）。

**处理方式**：保留函数名 `GrantDiff`（计划 Interfaces 一节把它列为对外产出的函数签名 `GrantDiff(previous, next EffectiveGrant) GrantDiff`，且 Step 1 测试里 `GrantDiff(prev, next)` 是以函数调用形式出现，从未以类型身份引用），把结构体改名为 `GrantDiffResult`。字段名、字段顺序、`Escalated` 判定逻辑、`AddedStorage`/`RemovedStorage` 的计算方式全部未变——只是类型的名字变了。`grant.go` 里在该类型定义上方写了一段注释说明这个改动和原因。

这不影响 Task 4 自身的测试用例（`grant_test.go` 里没有任何地方显式引用 `GrantDiff` 作为类型名，只是调用函数后访问字段），但会影响 Task 5：Task 5 的测试/实现代码如果照抄计划原文里 `d := GrantDiff(prev, next)` 之后又把 `GrantDiff` 当类型名用（目前 Task 5 的已有计划文本里没有这种用法，只有 Task 4 自己的测试这样用），需要在执行 Task 5 时留意——本次任务未碰 Task 5，只在此报告中记录这个事实供后续执行者参考。

## go build / go vet / gofmt 实际输出

### 改名前（复现计划原文代码，证明是计划本身的缺陷而非我引入的）

```
# nas-panel/modules/apps/platform
modules/apps/platform/grant.go:96:6: GrantDiff redeclared in this block
	modules/apps/platform/grant.go:84:6: other declaration of GrantDiff
# nas-panel/modules/apps/platform
# [nas-panel/modules/apps/platform]
vet: modules/apps/platform/grant.go:96:6: GrantDiff redeclared in this block
EXIT:1
```
（`go build ./...` 和 `go vet ./...` 两个命令的输出一致，均 EXIT 1）

```
$ gofmt -l web/modules/apps/platform
EXIT:0
```
（gofmt 在改名前就已经无输出，因为语法本身是合法 Go 语法，只是重名；`go build`/`go vet` 才会抓到重名）

### 改名后（最终交付状态）

```
$ cd web && go build ./...
BUILD_EXIT:0
```

```
$ cd web && go vet ./...
VET_EXIT:0
```

```
$ gofmt -l web/modules/apps/platform
GOFMT_EXIT:0
```

三者均无输出、退出码 0。

## 未执行的命令（按任务要求）

- 未运行 `go test`（任何形式），测试留给测试机跑。
- 未运行仓库内任何 `.sh` 脚本。
- 未使用 sudo。
- 未创建 git worktree / 新分支，未 `git commit`（任务只要求产出文件与报告，提交交给外部流程）。
- 未修改 `types.go`、`interfaces.go`、`registry.go`、`schema.go` 或任何其它既有文件；`git status --short` 确认仓库内只多出 `grant.go`、`grant_test.go` 两个未跟踪文件。
- 未引入任何第三方依赖，`grant.go` 的 import 只有标准库：`crypto/sha256`、`encoding/hex`、`encoding/json`、`path`、`sort`、`strings`。

## 对计划的偏离

有一处，已在上面"为什么有一处必要的改名"一节完整说明：`GrantDiff` 结构体改名为 `GrantDiffResult`，函数名 `GrantDiff` 保留。原因是计划原文代码本身不满足 Go 语法（类型与函数同名重复声明），`go build`/`go vet` 实测报错证实。字段、语义、判定逻辑未作任何改动。除此之外无其它偏离。
