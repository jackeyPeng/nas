# Task 6c 完成报告：InitApps 接线（注册 managed-package + native-systemd 并 Allow）

对应计划：`docs/plans/2026-12-15-apps-platform-task4-5-plan.md` —
「Task 6c: InitApps 接线（注册 managed-package + native-systemd 并 Allow，2026-12-16 追加）」一节。

## 1. 创建/修改的文件清单

| 文件 | 操作 |
|---|---|
| `web/modules/apps/lifecycle.go` | 修改（仅三处，见下） |
| `web/modules/apps/platform_registry.go` | 新建 |
| `web/modules/apps/platform_registry_test.go` | 新建 |

未改动任何其它文件：`platform/*.go`、`managed_package_provider.go`、`native_systemd_runtime.go`、
它们各自的测试文件、`go.mod`/`go.sum` 全部零改动（已用 `git status`/`git diff --stat` 核实，见第 2 节）。

## 2. git diff --stat

```
$ git status --porcelain
 M web/modules/apps/lifecycle.go
?? web/modules/apps/platform_registry.go
?? web/modules/apps/platform_registry_test.go

$ git diff --stat -- web/modules/apps/lifecycle.go
 web/modules/apps/lifecycle.go | 13 ++++++++++---
 1 file changed, 10 insertions(+), 3 deletions(-)

$ git diff --stat -- web/modules/apps/platform web/modules/apps/managed_package_provider.go \
    web/modules/apps/native_systemd_runtime.go web/go.mod web/go.sum go.mod go.sum
(无输出 —— 以上路径零改动)
```

### lifecycle.go 完整 diff（确认只有三处）

```diff
@@ -14,6 +14,7 @@ import (
 	"time"

 	"nas-panel/common"
+	"nas-panel/modules/apps/platform"
 	"nas-panel/modules/base"
 	"nas-panel/modules/version"
 )
@@ -39,9 +40,10 @@ func stagedTarballPath(dataDir, id string) string {
 // registry 聚合 apps 模块的运行时状态：db 连接、数据目录、执行器。
 // main.go 调 InitApps(dataDir) 后得到的单例，供全部 handler 共用。
 type registry struct {
-	db       *sql.DB
-	dataDir  string
-	executor Executor
+	db          *sql.DB
+	dataDir     string
+	executor    Executor
+	platformReg *platform.Registry

 	// installMu 序列化"分配端口+落 pending 台账"这段关键区——两个并发
 	// install 请求必须不能分配到同一端口（allocatePort 的 bind 探测 +
@@ -64,6 +66,11 @@ func InitApps(dataDir string) error {
 		dataDir:  dataDir,
 		executor: NewDefaultExecutor(),
 	}
+	platformReg, err := newPlatformRegistry(reg.dataDir, reg.executor, reg.db)
+	if err != nil {
+		return fmt.Errorf("初始化 apps platform 注册表失败: %w", err)
+	}
+	reg.platformReg = platformReg
 	return nil
 }
```

三处对应：
1. import 增加 `nas-panel/modules/apps/platform`
2. `registry` 结构体增加 `platformReg *platform.Registry` 字段（gofmt 自动重新对齐了 struct tag 列，其余字段名/类型未变）
3. `InitApps` 在构造 `reg` 之后调用 `newPlatformRegistry(reg.dataDir, reg.executor, reg.db)`，失败包成
   `fmt.Errorf("初始化 apps platform 注册表失败: %w", err)`，成功写 `reg.platformReg`

handler、其它 helper、注释均未改动一行。

## 3. 语义实现要点

`web/modules/apps/platform_registry.go`：

- `newPlatformRegistry(dataDir string, exec Executor, db *sql.DB) (*platform.Registry, error)`：
  - `dataDir == "" || exec == nil || db == nil` → 返回 error（不 panic）
  - 依次 `RegisterProvider(NewManagedPackageProvider(newStagedPackageLoader(dataDir)))` →
    `RegisterRuntime(NewNativeSystemdRuntime(exec, newStagedTarballLoader(dataDir), installedSecretFor(db)))` →
    `Allow(platform.ProviderManagedPackage, platform.RuntimeNativeSystemd)`
  - 任一步失败原样返回该 error（未额外包装；由调用方 `InitApps` 统一包成中文错误）
  - 未注册 `external-service`、未调用任何其它 `RegisterProvider`/`RegisterRuntime`/`Allow`
- `stagedSignaturePath(dataDir, id string) string` → `filepath.Join(appsTmpDir(dataDir), id+".sig")`
- `newStagedPackageLoader(dataDir string) func(reference string) (tarball, sig []byte, err error)`：
  先 `idPattern.MatchString(reference)` 校验，不匹配直接返回 error、不触盘；随后分别
  `os.ReadFile(stagedTarballPath(...))` 与 `os.ReadFile(stagedSignaturePath(...))`，任一失败返回 error
- `newStagedTarballLoader(dataDir string) func(reference string) ([]byte, error)`：同样先 `idPattern`
  校验，再读 `stagedTarballPath`
- `installedSecretFor(db *sql.DB) func(id string) (string, error)`：`getInstalledApp(db, id)` 失败 →
  error；`nil, nil`（无记录）→ error；`Secret == ""` → error；否则返回 `Secret`

## 4. 测试用例清单

`web/modules/apps/platform_registry_test.go`，6 组用例，复用 `executor_test.go` 的
`newFakeExecutor()`、`registry.go` 的 `openAppsDB`/`insertInstalledApp`，未重定义任何已有符号。

1. **`TestInitAppsWiresPlatformRegistry`**
   - `t.Cleanup` 保存/恢复包级 `reg`（`prevReg := reg` → cleanup 内 `reg = prevReg`）
   - `InitApps(t.TempDir())` 成功，断言 `reg.platformReg != nil`
   - `Resolve(ProviderManagedPackage, RuntimeNativeSystemd)` 成功，返回值类型断言为
     `*ManagedPackageProvider` / `*NativeSystemdRuntime`，且 `Kind()` 分别等于
     `ProviderManagedPackage` / `RuntimeNativeSystemd`
   - `Resolve(ProviderMarket, RuntimeNativeSystemd)` → `errors.Is(err, platform.ErrUnknownProvider)`
   - `Resolve(ProviderManagedPackage, RuntimeExternalService)` → `errors.Is(err, platform.ErrUnknownRuntime)`

2. **`TestNewPlatformRegistryRejectsMissingDependencies`**
   - `dataDir=""`（exec/db 均有效）→ 返回 error
   - `exec=nil`（dataDir/db 均有效）→ 返回 error
   - `db=nil`（dataDir/exec 均有效）→ 返回 error

3. **`TestStagedPackageLoader`**
   - 在 `appsTmpDir(dataDir)` 下写 `<id>.tar.gz` + `<id>.sig` → loader 返回逐字节一致的 tarball/sig
   - 只写 tarball 缺 sig → error
   - 只写 sig 缺 tarball → error
   - 非法 reference（`"../x"`、`"a/b"`、`""`、`"A"`）→ error，且用 `os.Stat` 断言对应
     `<ref>.tar.gz` 路径不存在（证明未触盘）

4. **`TestStagedSignaturePath`**
   - 断言返回值逐字等于 `filepath.Join(appsTmpDir(dataDir), id+".sig")`

5. **`TestStagedTarballLoader`**
   - 写 `<id>.tar.gz` → loader 返回逐字节一致内容
   - 缺文件（未知 id）→ error
   - 非法 reference（同上四种）→ error

6. **`TestInstalledSecretFor`**
   - `openAppsDB` + `insertInstalledApp(..., Secret: "supersecret")` → `secretFor(id)` 返回
     `"supersecret"`
   - 未知 id → error
   - `insertInstalledApp(..., Secret: "")` → `secretFor(id)` 返回 error

注：测试文件中的 `go test` 本身未在本环境执行（按约束第 6 条禁止），以上为静态核对的断言意图；
编译层面已通过 `go build ./...` / `go vet ./...` 验证语法与类型正确，实际用例通过与否留给测试机。

## 5. 命令原样输出与退出码

```
$ cd /home/jacky/soft/nas/web && gofmt -l modules/apps/platform_registry.go modules/apps/platform_registry_test.go modules/apps/lifecycle.go
(无输出)
gofmt exit: 0

$ cd /home/jacky/soft/nas/web && GOFLAGS=-mod=mod GOSUMDB=off GOPROXY=off go build ./...
(无输出)
build exit: 0

$ cd /home/jacky/soft/nas/web && GOFLAGS=-mod=mod GOSUMDB=off GOPROXY=off go vet ./...
(无输出)
vet exit: 0

$ cd /home/jacky/soft/nas/web && gofmt -l modules/apps
(无输出)
gofmt -l modules/apps exit: 0

$ grep -rnE "10\.216\.|10\.187\.|192\.168\.213\.|nas123456" web/modules/apps/platform_registry.go web/modules/apps/platform_registry_test.go web/modules/apps/lifecycle.go
(无匹配)
grep exit: 1
```

`go test` 按约束未在本环境执行，留测试机验证。

## 6. 与计划的偏离

无偏离。`newPlatformRegistry`/`stagedSignaturePath`/`newStagedPackageLoader`/
`newStagedTarballLoader`/`installedSecretFor` 的签名、校验顺序、错误处理与计划原文逐条一致；
`lifecycle.go` 仅做计划允许的三处改动；未注册 `external-service`；未修改
`platform` 包或任何既有生产/测试文件；未新增依赖（`go.mod`/`go.sum` 零改动，
且构建时用 `GOPROXY=off` 验证确无需要联网拉取新模块）。
