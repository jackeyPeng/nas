# 双版本落地计划：纯NAS版 / 家庭数字中心版

> 决策：用户 2026-12-17 拍板「按此方案做」。基线 `cc94162`。
> 背景：`docs/plans/2026-11-20-app-platform-design.md` 曾拍板「两发行版 = basic/master 两分支」，但 `basic` 分支从未建成；`v1.4.0-beta.42` 已是 `master` 祖先（领先 0 / 落后 90），没有需要跨分支 cherry-pick 的内容。

## 总体决策

1. **不建长期分支**：单主干 `master` + `edition` 档位（`nas` | `hub`）。
2. **一条版本线**：从 v1.5.0 起两档共用同一版本号、同一 tar.gz；下载页两个按钮只是安装参数/向导不同。v1.4.x 冻结，只留安全修复窗口并公告升级。
3. **命名统一**：对外「纯NAS版 / 家庭数字中心版」；内部标识 `nas` / `hub`；旧值 `home` / `server` 作为别名兼容。
4. **安全口径**：纯NAS版后端**不注册** `/api/apps*`、`/apps/*`、`/api/base*` 路由、不初始化 apps/base 模块（这些能力涉及 sudo systemctl/useradd/写 unit），不是「API 照常、前端隐藏」。
5. **TODO 重组**：一份 `TODO.md` 加「版本」列，重算过期统计；apps-platform Task 6d-11 归家庭数字中心版。
6. 若将来合规要求纯NAS版二进制里也不能含 apps/base 代码，再加 Go build tag 二级手段，本轮不做。

## 阶段划分

| 阶段 | 内容 | 依赖 |
|---|---|---|
| Phase 1（本轮） | 版本身份 `common/edition.go` + `main.go` 按档位裁剪 + `/api/version` 增 `edition` + 前端隐藏 apps/base 入口 + `setup.sh`/`install.sh` 读写 edition 文件 | 无 |
| Phase 2 | 版本线合一：`release.sh` / 下载页 / 官网 / 文档版本策略（v1.4.x 冻结公告） | Phase 1 |
| Phase 3 | 命名统一替换（i18n 文案、产品手册、base-services-guide、design 文档、现行 CHANGELOG 措辞、官网） | Phase 1 可并行 |
| Phase 4 | `TODO.md` 加「版本」列 + 重算统计 | 无 |
| 之后 | 回 apps-platform Task 6d（家庭数字中心版专属） | 6a-6c 已全绿 |

## Phase 1：版本身份与按档位裁剪

**Files:**
- Create: `web/common/edition.go`、`web/common/edition_test.go`
- Modify: `web/main.go`、`web/main_test.go`
- Modify: `web/modules/version/version.go`、`web/modules/version/version_test.go`
- Modify: `web/frontend/app.js`、`web/frontend/index.html`
- Modify: `scripts/setup.sh`、`scripts/install.sh`
- 不改：`web/modules/apps/**`、`web/modules/base/**`、`web/modules/version` 的其它行为、`platform/*`、`go.mod/go.sum`

**语义：**

### 1. `web/common/edition.go`

```go
type Edition string

const (
    EditionNAS Edition = "nas" // 纯NAS版
    EditionHub Edition = "hub" // 家庭数字中心版
)

// 包级当前档位，零值视为 nas（最小权限）；InitEdition 只在进程启动（或测试）调用一次。
func InitEdition(dataDir string) // 解析顺序：<dataDir>/edition 文件 → 回退检测 <dataDir>/base.db（存在 = hub，否则 nas）
func CurrentEdition() Edition
func normalizeEdition(raw string) (Edition, bool) // 去空白+小写；nas|home→nas；hub|server→hub；其它非法
```

- `edition` 文件内容为单行 `nas` 或 `hub`（允许旧值别名 `home`/`server`，读时归一化）。
- 文件不存在：`<dataDir>/base.db` 存在 → `hub`，否则 `nas`（老机器升级迁移：v1.5 服务器版已有 base.db；纯NAS版无 base.db）。
- 文件存在但内容非法：记 `log.Printf("WARNING: ...")`，按 `nas` 处理（fail-safe 最小权限，不按 base.db 回退）。
- `dataDir == ""` 不 panic，→ `nas`。
- 不读环境变量（档位是部署期产物，由文件承载）。

### 2. `web/main.go`

- `dataDir` 确定之后立刻 `common.InitEdition(dataDir)`，再执行模块初始化。
- `apps.InitApps(dataDir)` / `base.InitBase(dataDir)` 仅 `common.CurrentEdition() == common.EditionHub` 时调用（纯NAS版不创建 apps.db/base.db）。
- 抽出可测函数 `func registerHubRoutes(mux *http.ServeMux, edition common.Edition)`：仅 hub 档位注册 `apps.RegisterRoutes`、`apps.RegisterProxyRoutes`、`base.RegisterRoutes`；`main()` 调它替代原先这三行。纯NAS版请求 `/api/apps*`、`/apps/*`、`/api/base*` 应得 404（未注册路由）。
- 其他模块（dashboard/services/health 等）不动（已核实仅 `main.go` import apps/base）。

### 3. `web/modules/version/version.go`

- `VersionInfo` 增字段 `Edition string `json:"edition"``；`handleVersion` 填 `string(common.CurrentEdition())`。

### 4. 前端（`app.js` + `index.html`）

- `nasPanel()` store 增状态 `edition: ''`；新增方法 `async loadEdition()`：`const v = await this.api('/version'); this.edition = (v && v.edition) || 'nas'`（失败也回落 `'nas'`）；在 `init()` 中无条件调用一次（`/api/version` 无鉴权，未登录也能拿到）。
- `navigate(page)` 入口加守卫：`(page === 'apps' || page === 'base') && this.edition !== 'hub'` → 改为 `'dashboard'`。
- `index.html` 中应用中心 `li`（`page === 'apps'`）与基座服务 `li`（`page === 'base'`）加 `x-show="edition === 'hub'"`。
- 不改 i18n 文案（Phase 3 做命名统一）。

### 5. `scripts/setup.sh`

- 归一化 `NAS_EDITION`，取值 `nas|hub`（别名 `home→nas`、`server→hub`）；解析顺序：
  1. 环境变量 `NAS_EDITION` 非空 → 用它；
  2. 否则 `<PANEL_DATA_DIR>/edition` 文件存在 → 读文件；
  3. 否则 `<PANEL_DATA_DIR>/base.db` 存在 → `hub`，否则 `nas`。
  非法值报错退出（提示支持 nas, hub；兼容 home, server）。
- 降级拒绝：已有 edition 文件为 `hub` 而本次解析为 `nas` → 报错退出（「不支持从家庭数字中心版降级为纯NAS版」）。
- 基座服务段（原 `[9/11]` 判定 `!= "server"`）改为 `!= "hub"`；文案「纯NAS版跳过」。
- 脚本合适位置（/opt/nas/data 建好或 mkdir -p 后，且必须在任何 `exit` 早退之前）写 `$PANEL_DATA_DIR/edition`（`mkdir -p /opt/nas/data`，内容单行值，chmod 644，fm 可读）；`PANEL_DATA_DIR="/opt/nas/data"` 在脚本顶部定义。
- 末尾输出当前档位名称（纯NAS版 / 家庭数字中心版）。
- 注释里 `NAS_EDITION=home|server` 相关说明同步改为新取值。

### 6. `scripts/install.sh`

- 顶部用法注释补 `env NAS_EDITION=nas|hub bash`（旧 home|server 兼容）。
- 传参行：`NAS_EDITION="${NAS_EDITION:-home}"` → `NAS_EDITION="${NAS_EDITION:-}"`（不传时由 setup.sh 自动解析/迁移检测）。

**测试：**

1. `web/common/edition_test.go`：
   - `TestNormalizeEdition`：`nas/hub/home/server`、大小写/空白（`" HUB "`）、非法值。
   - `TestInitEdition`：文件 `nas`→nas；`hub`→hub；`home`→nas；`server`→hub；非法内容（即使 base.db 存在）→nas；缺文件 + base.db 存在→hub；缺文件 + 无 base.db→nas；空 dataDir→nas 不 panic。每个用例后恢复包级状态下（`t.Cleanup`）。
2. `web/main_test.go` 新增 `TestRegisterHubRoutes`：用 `mux.Handler(req).pattern`（`httptest.NewRequest`）断言：
   - `nas` 档：`/api/apps`、`/api/apps/demo`、`/api/base`、`/apps/demo/` 的 pattern 均为空（未注册）；
   - `hub` 档：上述路径 pattern 非空。
3. `web/modules/version/version_test.go` 新增 `TestHandleVersionEdition`：`common.InitEdition(tmpdir)` 写 `nas` → `httptest` 调 `handleVersion`，JSON `edition == "nas"`；写 `hub` → `"hub"`；`t.Cleanup` 恢复。

**运行命令（开发机）：** `cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l .`；`bash -n scripts/setup.sh scripts/install.sh`（若环境有 shellcheck 则 `shellcheck -S warning scripts/setup.sh scripts/install.sh`）；测试机：`go vet ./... && go test ./common ./modules/version . -count=1 && go test ./... -count=1`。

**Step 提交：** `feat(edition): 版本身份 common/edition + 纯NAS版不注册 apps/base 路由 + /api/version edition + setup 写 edition 文件`（同 commit 含 Phase 1 全部文件）。

## Phase 1 完成判据

1. 按 Files 清单改动，未越界改 apps/base/platform 代码；`go.mod/go.sum` 未动。
2. 开发机 `go build ./...`、`go vet ./...`、`gofmt -l .` 干净；`bash -n` 两脚本通过。
3. 测试机 `go test ./common ./modules/version . -count=1` 全绿 + 新增用例 PASS；全量 `go test ./... -count=1` 27 包 ok / 0 FAIL。
4. 发版红线 grep（内网网段 + 红线口令字面量，定义见 `docs/release-system.md`）对 `scripts docs configs` 为空。


### Phase 1 实现记录（2026-12-17）

- 交付：新增 `web/common/edition.go`（87 行）+ `web/common/edition_test.go`（142 行）；修改 `web/main.go`、`web/main_test.go`、`web/modules/version/version.go`、`version_test.go`、`web/frontend/app.js`、`web/frontend/index.html`、`scripts/setup.sh`、`scripts/install.sh`（opencode claude-sonnet-5 执行 + parent 复核修 2 处，见下）。
- parent 复核修 2 处：
  1. `setup.sh` 的 edition 文件落盘从「版本判定段之后、`.env` 检查之前」移到「`/opt/nas` 软链接确保之后、属主迁移之前」——原位置在手工跑 setup.sh 且 `/opt/nas` 不存在的新装路径上会 `mkdir -p /opt/nas/data` 把 `/opt/nas` 建成真实目录，占掉软链接位；移动后目录落仓库实体 `data/`，随后的 `migrate_ownership_to_nas_user` 会把新建 data 目录归到 NAS_USER。
  2. `app.js` `loadEdition()` 加 try/catch，请求失败回落 `'nas'`（与计划「失败也回落 nas」一致）。
- 其他语义均已按计划落地：`InitEdition` 文件→base.db 回退→nas；非法文件内容 WARNING + nas；`normalizeEdition` nas/home、hub/server、大小写空白；`registerHubRoutes` 仅 hub 注册 `/api/apps*`、`/apps/*`、`/api/base*`；`/api/version` 增 `edition`；前端 `edition==='hub'` 才显示 apps/base 导航且 `navigate` 守卫回 dashboard；`setup.sh` 归一化顺序（env → edition 文件 → base.db）、拒绝 hub→nas 降级、基座服务段判 `!= "hub"`、写 `/opt/nas/data/edition` 0644、末尾打印档位；`install.sh` 不再注入 `home` 默认值。
- 验证：
  - 开发机：`cd web && go build ./... && go vet ./... && gofmt -l .` 干净（exit 0）；`bash -n scripts/setup.sh scripts/install.sh` 0；`shellcheck -S warning` 两脚本 0。
  - 测试机 10.216.10.57（`~/nas-src`）：`go build ./... && go vet ./...` 0；`go test ./common ./modules/version . -count=1 -v -run 'TestNormalizeEdition|TestInitEdition|TestRegisterHubRoutes|TestHandleVersionEdition'` 全部 PASS（含子用例）；`go test ./common ./modules/version . -count=1` 全绿；全量 `go test ./... -count=1` → 27 包 ok / 0 FAIL。
  - 发版红线 grep（scripts docs configs）为空。
- 未做/待后续：未在真机部署新二进制/重跑 setup.sh（属于后续发布验收）；Phase 2（版本线合一）、Phase 3（命名统一）、Phase 4（TODO 版本列）尚未开始。
