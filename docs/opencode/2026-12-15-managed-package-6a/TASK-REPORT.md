# Task 6a: managed-package Provider 适配器 — 执行报告

**计划来源**：`docs/plans/2026-12-15-apps-platform-task4-5-plan.md` 末尾「Task 6a: managed-package Provider 适配器」一节。
**执行环境**：开发机（本会话），仅做 `go build`/`go vet`/`gofmt -l`，不跑 `go test`（按任务约束，测试在测试机验证）。

## 改了哪些文件

只创建了计划指定的两个文件，未修改任何既有文件：

- 新增 `web/modules/apps/managed_package_provider.go`
- 新增 `web/modules/apps/managed_package_provider_test.go`

`git status --porcelain web/` 确认：

```
?? web/modules/apps/managed_package_provider.go
?? web/modules/apps/managed_package_provider_test.go
```

`lifecycle.go`/`executor.go`/`unit.go`/`manifest.go`/`sign.go`/`package.go` 的 diff 均为空（已逐一用 `git diff --stat` 核实）。

## 命令原样输出

### `cd web && go build ./...`

```
(无输出)
```
Exit code: 0

### `cd web && go vet ./...`

```
(无输出)
```
Exit code: 0

### `gofmt -l web/modules/apps`

```
(无输出)
```
Exit code: 0

### 发布红线 grep（范围限定新增文件）

```bash
grep -rnE "10\.216\.|10\.187\.|192\.168\.213\.|nas123456" web/modules/apps/managed_package_provider.go web/modules/apps/managed_package_provider_test.go
```
无匹配（exit 1）。

## 实现要点对照计划

- `Resolve` 严格按 `load → verify → unpack` 顺序执行，任一步失败都返回 `platform.NewError(platform.ErrorCodePrepareFailed, err)`；`PlatformError.Error()` 本身就只返回裸 `ErrorCode` 字符串（既有 `platform/types.go` 实现），未在本文件内做任何额外的错误文本拼接，不会泄漏底层消息。
- `Verify` 返回 `nil`（验签已在 `Resolve` 内完成，按计划注释说明不重复验）。
- `applicationSpecFromManifest` 里 `UnitTemplate`/`UnitName` 未赋值，保持零值空字符串；`RuntimeKind` 固定 `platform.RuntimeNativeSystemd`。
- `SourceDigest` 为 tarball 的 sha256 十六进制（小写）。
- 权限字符串格式与计划一致：`storage:<path>`、`db:<name>`、`cache`、`mqtt:sub:<topic>`、`mqtt:pub:<topic>`、`notifications`。
- 测试文件包含计划要求的三个用例：
  1. `TestManagedPackageProviderResolveMapsManifest` —— 字段映射（身份字段、kind 字段、运行时字段、SourceDigest/SourceReference、权限集合、Unit 字段留空）。
  2. `TestManagedPackageProviderRejectsUntrustedSignature` —— 验签失败：断言 `errors.Is(err, platform.ErrPrepareFailed)`，且 `err.Error()` 等于 `platform.NewError(platform.ErrorCodePrepareFailed, nil).Error()`（裸 code），验证底层错误消息（含伪造的内网 IP/路径）不会泄漏到 `Error()`。
  3. `TestManagedPackageProviderFailsWhenSourceMissing` —— 源不存在（`load` 对未知 reference 返回 error）时同样归一化为 `ErrPrepareFailed`。

## 与计划的偏离

一处必要修整（未改变语义，记录如下）：

- 计划 Step 3 的示例代码里定义了 `func sha256Hex(b []byte) string`，但该符号在既有文件 `web/modules/apps/market.go:32` 已定义（`func sha256Hex(data []byte) string`，同签名、同语义：sha256 十六进制摘要）。`go build` 报 `sha256Hex redeclared in this block`。按硬约束不得修改 `market.go`，因此从 `managed_package_provider.go` 中删除了重复定义，直接复用包内既有的 `sha256Hex`；`managed_package_provider_test.go` 里对 `sha256Hex` 的调用不变，自动解析到 `market.go` 的既有实现。此调整不影响任何计划描述的行为、接口签名或测试断言。

其余实现与计划 Step 3 给出的代码逐字一致，未发现其它偏离。

## 6a 完成判据核对（对照计划「6a 完成判据」）

1. 测试机 `go test ./modules/apps -count=1` 全绿、新增 3 条用例 PASS —— **未在本机执行**，按任务约束留给测试机验证；本机已确认代码可编译、`go vet` 无问题、测试文件语法与断言逻辑已人工核对与计划一致。
2. `go test ./... -run TestArchBoundaries` —— 同上，留给测试机；静态检查：新文件只 import `context`、`nas-panel/modules/apps/platform`，未引入任何新的跨模块依赖，未修改 go.mod/go.sum。
3. 未修改 `lifecycle.go`/`executor.go`/`unit.go`/`manifest.go`/`sign.go`/`package.go` —— 已核实，`git status` 只有两个新文件。
4. 发布红线 grep 为空 —— 已核实（见上）。
