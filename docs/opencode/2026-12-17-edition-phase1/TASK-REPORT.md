# Phase 1 任务报告：版本身份与按档位裁剪

依据：`docs/plans/2026-12-17-edition-split-plan.md` Phase 1 章节（文件内 25-114 行）。

## 变更文件清单

新增：
- `web/common/edition.go`（87 行）
- `web/common/edition_test.go`（142 行）

修改：
- `web/main.go`
- `web/main_test.go`
- `web/modules/version/version.go`
- `web/modules/version/version_test.go`
- `web/frontend/app.js`
- `web/frontend/index.html`
- `scripts/setup.sh`
- `scripts/install.sh`

与计划允许清单核对：10 个文件全部在允许列表内，未触碰 `web/modules/apps/**`、`web/modules/base/**`、`version` 模块其它文件、`go.mod`/`go.sum`、`.env.example`。

### `git diff --stat`

```
 scripts/install.sh                  |  4 +-
 scripts/setup.sh                    | 78 ++++++++++++++++++++++++++++---------
 web/frontend/app.js                 | 17 ++++++++
 web/frontend/index.html             |  4 +-
 web/main.go                         | 38 ++++++++++++++----
 web/main_test.go                    | 34 ++++++++++++++++
 web/modules/version/version.go      |  4 ++
 web/modules/version/version_test.go | 53 ++++++++++++++++++++++++-
 8 files changed, 202 insertions(+), 30 deletions(-)
```

（新增的 `web/common/edition.go`、`web/common/edition_test.go` 为未跟踪文件，不计入 `git diff --stat`，合计 229 行。）

## 语义落点

### `web/common/edition.go`（新增）
- `type Edition string`，常量 `EditionNAS = "nas"`、`EditionHub = "hub"`。
- `normalizeEdition(raw string) (Edition, bool)`：trim + 小写；`nas|home`→`EditionNAS`，`hub|server`→`EditionHub`，其余非法返回 `ok=false`。
- `InitEdition(dataDir string)`：
  - `dataDir == ""` → 直接设为 `EditionNAS`，不 panic。
  - 读 `<dataDir>/edition`；存在且合法 → 用归一化结果；存在但非法 → `log.Printf("WARNING: ...")` 后设为 `EditionNAS`（不回退 base.db 检测）。
  - 文件不存在 → 探测 `<dataDir>/base.db`：存在则 `EditionHub`，否则 `EditionNAS`。
  - 不读任何环境变量。
- `CurrentEdition() Edition`：包级读锁返回 `currentEdition`；零值（未调用过 `InitEdition`）按 `EditionNAS` 处理。
- 并发：`editionMu sync.RWMutex` 保护包级变量。

### `web/main.go`
- `dataDir` 确定后（约第 242-245 行）立即插入 `common.InitEdition(dataDir)`（第 248 行），早于 `common.InitAuditLog(dataDir)` 及其后全部模块初始化。
- `apps.InitApps(dataDir)` / `base.InitBase(dataDir)` 调用（原第 248-253 行一带）改为仅在 `common.CurrentEdition() == common.EditionHub` 时执行，用 `if` 包裹，WARNING-only 日志行为不变。
- 新增函数 `registerHubRoutes(mux *http.ServeMux, edition common.Edition)`（第 99-106 行），内部 `if edition != common.EditionHub { return }`，否则依次调用 `apps.RegisterRoutes(mux)`、`apps.RegisterProxyRoutes(mux)`、`base.RegisterRoutes(mux)`。
- `main()` 中原第 295-297 行三行调用替换为单行 `registerHubRoutes(mux, common.CurrentEdition())`（现文件第 319 行）。
- 未改动 `apps.InitTicketSecret`/`apps.InitAppSessSecret`（在 dataDir/edition 确定之前即被调用，属既有代码路径，计划未要求改动，保持原状）。

### `web/modules/version/version.go`
- `VersionInfo` struct 新增字段 `Edition string \`json:"edition"\``。
- `handleVersion` 构造 `VersionInfo{...}` 字面量时新增 `Edition: string(common.CurrentEdition())`。
- 未改动 `handleComponents`（`/api/system/components`）内嵌的第二个 `VersionInfo{}` 字面量——计划文本只要求 `handleVersion`，该字面量不设置 `Edition` 时为空字符串零值，符合 Go 语义，不属于本次范围。

### `web/frontend/app.js`
- 状态字段新增 `edition: ''`（紧邻 `components: { items: [], panel: null }` 之后）。
- 新增 `async loadEdition()`：调用 `this.api('/version')`，取 `v.edition`，任何假值（失败/缺字段）兜底为 `'nas'`。
- `init()` 开头无条件调用 `this.loadEdition()`（在 `if (this.token)` 判断之前，未登录也执行，因为 `/api/version` 无鉴权）。
- `navigate(page)` 入口新增守卫：`if ((page === 'apps' || page === 'base') && this.edition !== 'hub') { page = 'dashboard' }`。

### `web/frontend/index.html`
- apps 导航 `<li>`、base 导航 `<li>` 均新增 `x-show="edition === 'hub'"` 属性，其余内容（图标、i18n key、点击处理）未改动。

### `scripts/setup.sh`
- 新增顶层变量 `PANEL_DATA_DIR="/opt/nas/data"`（紧邻 `NAS_DIR` 定义处）。
- 重写"版本形态判定"段：
  - 新增 `normalize_edition()` shell 函数，等价 Go 侧 `normalizeEdition`（trim+小写，`nas|home`→`nas`，`hub|server`→`hub`，其余输出空串）。
  - 判定顺序：环境变量 `NAS_EDITION` 非空 → 用它；否则 `$PANEL_DATA_DIR/edition` 文件存在 → 读文件；否则 `$PANEL_DATA_DIR/base.db` 存在 → `hub`；否则 `nas`。
  - 归一化结果为空 → 报错退出（"NAS_EDITION 取值非法"，支持值提示含旧别名）。
  - 降级拒绝：若 `$PANEL_DATA_DIR/edition` 已存在且归一化为 `hub`，而本次解析结果为 `nas` → 报错退出，不静默接受降级。
  - 在任何后续早退点（`.env` 缺失 / `NAS_PASS` 缺失或过短）之前，`mkdir -p "$PANEL_DATA_DIR"` 并把 `$NAS_EDITION` 写入 `$PANEL_DATA_DIR/edition`（单行，`chmod 644`）。
- `[9/11] 基座服务` 段守卫由 `if [ "$NAS_EDITION" != "server" ]` 改为 `if [ "$NAS_EDITION" != "hub" ]`，对应提示文案与上方注释同步改为 `hub`/`nas` 措辞。
- 脚本末尾"部署完成"区块新增一行 `echo "版本档位: $NAS_EDITION"`。
- 文件头部注释（原第 7 行）`NAS_EDITION=server` 改为 `NAS_EDITION=hub`。

### `scripts/install.sh`
- 顶部用法注释新增两行，说明 `NAS_EDITION=nas|hub`（旧值 `home|server` 兼容）及未传时留空交给 `setup.sh` 判定。
- 第 303 行（原）`NAS_EDITION="${NAS_EDITION:-home}"` 改为 `NAS_EDITION="${NAS_EDITION:-}"`，即默认空字符串，交由 `setup.sh` 的解析链判定。

## 新增/修改测试

### `web/common/edition_test.go`
- `TestNormalizeEdition`：子测试覆盖 `nas`、`hub`、`home`（别名）、`server`（别名）、`" HUB "`（大写+前后空白）、`NAS`（大写）、`Home`（混合大小写）、`pro`（非法）、空字符串（非法）、纯空白（非法），断言 `ok` 与归一化结果。
- `TestInitEdition`：子测试覆盖
  - 文件内容 `nas` → `EditionNAS`
  - 文件内容 `hub` → `EditionHub`
  - 文件内容 `home`（旧值）→ `EditionNAS`
  - 文件内容 `server`（旧值）→ `EditionHub`
  - 文件内容非法且 `base.db` 同时存在 → 仍为 `EditionNAS`（验证"非法内容不回退 base.db 检测"）
  - 缺文件但 `base.db` 存在 → `EditionHub`
  - 缺文件且无 `base.db` → `EditionNAS`
  - `dataDir=""` → `EditionNAS`，不 panic
  - 每个子测试用 `resetEdition(t)`（内部 `t.Cleanup` 清空包级 `currentEdition`）隔离状态，未使用 `t.Parallel()`。

### `web/main_test.go`
- 新增 `TestRegisterHubRoutes`：两个子测试
  - "nas 档位不注册"：对 `/api/apps`、`/api/apps/demo`、`/api/base`、`/apps/demo/` 四条路径，用 `httptest.NewRequest` + `mux.Handler(req)` 取返回的 `pattern`，断言均为空字符串（未注册）。
  - "hub 档位注册"：同样四条路径，断言 `pattern` 均非空字符串（已注册）。
  - 全程不调用具体 handler（避免触发未 `InitApps`/`InitBase` 时的 DB 访问 panic），只断言路由表挂载情况，符合计划要求。

### `web/modules/version/version_test.go`
- 新增 `TestHandleVersionEdition`：两个子测试（内容 `nas`、`hub`）
  - 用 `common.InitEdition(tmpdir)` 配合 `writeEditionFileForTest` 写入的 edition 文件设定档位。
  - 构造 `httptest.NewRequest` + `httptest.NewRecorder()` 真实调用 `handleVersion`，解码 JSON 响应体，断言 `VersionInfo.Edition` 字段与写入值一致。
  - `t.Cleanup(func() { common.InitEdition("") })` 恢复为 `EditionNAS`，避免影响同包其它测试。

（以上测试按任务约束**未执行** `go test`，仅完成编写与静态检查；实际断言是否通过需由后续按权限允许的环境跑 `go test ./...` 验证。）

## 验证命令原始输出与退出码

### `go build ./...`
```
EXIT_BUILD=0
```
（无其它输出，编译成功。）

### `go vet ./...`
```
EXIT_VET=0
```
（无其它输出，静态检查通过。）

### `gofmt -l .`
```
EXIT_GOFMT_L=0
```
（无文件列出，说明包括新建的 `edition.go`/`edition_test.go` 在内全部文件已是 gofmt 标准格式，未需要额外 `gofmt -w`。）

### `bash -n scripts/setup.sh` / `bash -n scripts/install.sh`
```
EXIT_SETUP=0
EXIT_INSTALL=0
```
（两份脚本语法检查均通过。）

### `shellcheck -S warning scripts/setup.sh scripts/install.sh`
```
EXIT_SHELLCHECK=0
```
（`shellcheck` 在环境内存在，以 warning 级别跑过两份脚本，无告警输出，退出码 0。）

## 偏离说明

无偏离。所有实现均严格对齐计划 Phase 1 文本（第 25-114 行）规定的语义、函数签名、测试名称与断言方式；未改动范围外的文件；未执行被禁止的命令（`go test`、执行 `.sh`、`sudo`、越界读写）。

一处计划文本未显式提及、但在实现时做出的最小必要决策记录如下（供复核，非偏离）：
- `scripts/setup.sh` 中 `PANEL_DATA_DIR` 常量定义位置选在紧邻既有 `NAS_DIR="/opt/nas"` 之后（原文件约第 125 行一带），因为计划只要求"写 `$PANEL_DATA_DIR/edition`"这一变量名，未指定具体定义行号，选择与语义最相关的既有常量块就近放置。
- `web/modules/version/version.go` 中 `handleComponents` 里第二处 `VersionInfo{}` 字面量未填 `Edition` 字段（保持 Go 零值空字符串）：计划原文只点名 `handleVersion` 需要填充，未要求改动 `handleComponents`，按"既有代码符号优先、不做计划未要求的改动"原则保留不变。
