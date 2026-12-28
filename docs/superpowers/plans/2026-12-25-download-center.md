# 下载中心应用（aria2）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 新增可选托管应用 `downloader`（示例目录 `examples/downloader/`）：单 Go 二进制内嵌 musl 静态 aria2c 与自绘前端，提供磁力/HTTP/种子下载、任务控制、限速与做种策略，下载目录固定 `/data/nas1/downloads`（共享文件夹走 storage ACL）。

**Architecture:** Go 单二进制（零第三方依赖）监听分配端口，内嵌 aria2c 提取到 `DATA_DIR` 并以 `127.0.0.1` 临时端口 + 随机 `rpc-secret` 监管子进程；浏览器只访问 Go 的 SSO 验签 REST API（`/api/*` 与 `/apps/downloader/api/*` 双前缀）；静态前端 `go:embed`；核心代码零改动。

**Tech Stack:** Go 1.25（仅标准库，module `downloader`）、原生 HTML/JS 单页、bash（fetch 脚本）、systemd unit 模板、mkapp.sh 打包。

**Spec:** `docs/superpowers/specs/2026-12-25-download-center-design.md`

## Global Constraints

- 本机禁止 `go test`、禁止 sudo、禁止仓库外路径读写（`/tmp`、`~/.cache`、`~/go/pkg/mod` 等）。允许：`cd examples/downloader && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l .`；`cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./...`。
- 只改/新增本计划列出的文件；不动 `web/`（核心零改动）、不动 `scripts/`、不动其它 examples、不改 `docs/`、不把 `examples/downloader/assets/aria2c` 加入 git（它是预取的构建资产，`.gitignore` 已要求在 T1 增条目）。
- `assets/aria2c` 已在工作区预取（14MB，来自 `aria2-x86_64-linux-musl_static.zip` sha256 `e0a09b12ef67f35f8a8e4fdddbec851d235b7c31da549d0578bff459032b499a`）；不要再下载，也不要提交它。
- `examples/downloader/` 是独立 Go module（`module downloader`，`go 1.25`），沿 `examples/nas-photos/` 的既有模式（SSO 验签算法、双前缀路由、healthz、genicon、unit.tpl 约束）。
- 注释/文档不得出现内网 IP、内网主机名、口令字面量。

## Review Focus

- SSO 验签与 `examples/nas-photos/auth.go` 完全同算法（缺头/错签/超 ±60s → 401）；healthz 不鉴权；API 不接受任何下载路径参数（目录恒为 `STORAGE_DIR`）。
- `rpc-secret` 只出现在 `DATA_DIR/aria2-secret`、`aria2.conf`（0600）与 Go↔aria2 的 RPC 请求里，绝不进入任何 HTTP 响应、日志、前端资源或错误信息。
- 浏览器永远访问不到 aria2 的 RPC 端口（只 `127.0.0.1`）；Go 只把需要的 JSON-RPC 方法映射为 REST。
- `add` 只接受 `magnet:`/`http:`/`https:`；`gid` 严格 16 位 hex；body 限长（普通 64KB、torrent 4MB）；`upload` 文件名/大小校验。
- 子进程监管：优雅停止先转发 SIGTERM（等 ≤10s 再 Kill）；意外退出 3s 退避重启；healthz 在 RPC 不可达时返回 503。
- 提取 `DATA_DIR/aria2c` 后比对大小+sha256，缺失/不符才重写；文件权限 0700；`settings.json`/`aria2-secret`/`aria2.conf` 均 0600，写文件用同目录临时文件+rename。

---

### Task 1: 应用目录骨架（manifest/unit/go.mod/genicon/fetch/README/.gitignore）

**Files:**
- Modify: `.gitignore`（增 `examples/downloader/assets/aria2c` 与 `examples/downloader/assets/aria2c.zip`）
- Create: `examples/downloader/go.mod`、`manifest.json`、`unit.tpl`、`tools/genicon.go`、`fetch-aria2.sh`、`README.md`
- （`assets/aria2c` 已预取，勿动勿提交）

**Interfaces:**
- manifest：`{"id":"downloader","name":"下载中心","icon":"icon.png","version":"1.0.0","spec":"1.0","minCoreVersion":"1.5.0","port":18003,"entry":"/apps/downloader/","healthz":"/apps/downloader/healthz","permissions":{"storage":["/data/nas1/downloads"],"db":"none","cache":false,"mqtt":{"sub":[],"pub":[]},"notifications":false,"requires":[]},"dataDir":true,"upgrade":{"minUpgradeFrom":"1.0.0"}}`
- `unit.tpl`：`[Unit] Description=downloader (APP-SPEC 下载中心)` / `After=network.target` / `[Service] ExecStart=/var/lib/nas/apps/downloader/app/downloader` + `Environment=PORT=__PORT__`、`DATA_DIR=__DATA_DIR__`、`NAS_SECRET=__NAS_SECRET__`、`STORAGE_DIR=/data/nas1/downloads` + `Restart=on-failure`、`RestartSec=5` / `[Install] WantedBy=multi-user.target`（参照 `examples/nas-photos/unit.tpl` 写法与注释风格）
- `fetch-aria2.sh`（`chmod +x`，`set -euo pipefail`）：`cd "$(dirname "$0")"`；`curl -fsSL -o assets/aria2c.zip https://github.com/abcfy2/aria2-static-build/releases/download/1.37.0/aria2-x86_64-linux-musl_static.zip`；`echo "e0a09b12ef67f35f8a8e4fdddbec851d235b7c31da549d0578bff459032b499a  assets/aria2c.zip" | sha256sum -c -`；`unzip -p assets/aria2c.zip aria2c > assets/aria2c`；`chmod 0755 assets/aria2c`；`rm -f assets/aria2c.zip`；输出成功行。若 `assets/aria2c` 已存在且 sha256 与 zip 内一致可跳过下载（可简化：直接重下即可）。
- `tools/genicon.go`（照 `examples/nas-photos/tools/genicon.go` 结构）：生成 256×256 PNG，蓝色背景 + 白色向下箭头/下载符号（标准库 image/draw）；`go run tools/genicon.go <out.png>`。
- `README.md`：功能与 v1 范围；**安装前先建共享文件夹 `downloads`（路径 `/data/nas1/downloads`）**，否则下载落应用私有目录 SMB 不可见；使用步骤（应用中心打开 → 添加磁力/HTTP/种子 → 任务控制 → 设置限速/做种）；API 一览；许可与合规段落：aria2 1.37.0 为 GPL-2.0-or-later，源码 `https://github.com/aria2/aria2/releases/tag/release-1.37.0`，静态构建来源 `https://github.com/abcfy2/aria2-static-build/releases/tag/1.37.0`，zip sha256 `e0a09b12…`，本应用以独立可执行文件运行时提取 exec（聚合分发）。

- [ ] 写 `.gitignore` 条目与六个文件；`chmod +x fetch-aria2.sh`
- [ ] 校验：`bash -n examples/downloader/fetch-aria2.sh`；`cd examples/downloader && go run tools/genicon.go icon.png && file icon.png && rm -f icon.png`（确认 PNG 生成）；`python3 -c "import json;json.load(open('examples/downloader/manifest.json'))"`（在仓库根执行）
- [ ] 提交（**不要 add assets/aria2c**）：`git add .gitignore examples/downloader/go.mod examples/downloader/manifest.json examples/downloader/unit.tpl examples/downloader/tools/genicon.go examples/downloader/fetch-aria2.sh examples/downloader/README.md && git commit -m "feat(downloader): 应用骨架（manifest/unit/genicon/fetch-aria2/README）+ gitignore aria2c 资产"`

### Task 2: `settings.go` + `aria2.go`（配置、静态 aria2c 提取、子进程监管、JSON-RPC 客户端）+ 单测

**Files:**
- Create: `examples/downloader/settings.go`、`settings_test.go`、`aria2.go`、`aria2_test.go`

**Interfaces（逐字命名，Task 3 会消费）:**

`settings.go`:
```go
type Settings struct {
    MaxDownloadKiB int     `json:"maxDownloadKiB"`
    MaxUploadKiB   int     `json:"maxUploadKiB"`
    SeedRatio      float64 `json:"seedRatio"`
    SeedTimeMin    int     `json:"seedTimeMin"`
}
func defaultSettings() Settings                      // 0,0,1.0,0
func (s Settings) validate() error                   // 全部 >=0；SeedRatio 允许 0（=不限制/不下发 seed-ratio）
func loadSettings(path string) (Settings, error)     // 不存在→defaultSettings,nil；坏 JSON/非法值→defaultSettings + 非 nil error（调用方记日志后用默认值继续）
func saveSettings(path string, s Settings) error     // 校验→同目录临时文件 0600→rename
func (s Settings) limitOptions() map[string]string   // {"max-download-limit":"<bytes>" or "0","max-upload-limit":...}；KiB*1024；0→"0"
func (s Settings) taskSeedOptions() map[string]string// SeedRatio>0→"seed-ratio":strconv.FormatFloat(…,'f',-1,64)；SeedTimeMin>0→"seed-time":strconv.Itoa；0 则不含该键
```

`aria2.go`:
```go
//go:embed assets/aria2c
var embeddedAria2c []byte

type aria2Config struct {
    RpcPort    int
    RpcSecret  string
    DataDir    string
    StorageDir string
    Settings   Settings
}
func buildAria2Conf(c aria2Config) string
// 内容（每行 key=value）：enable-rpc=true / rpc-listen-all=false / rpc-listen-port=<port>
// rpc-secret=<secret> / rpc-allow-origin-all=false / dir=<StorageDir> / continue=true
// save-session=<DataDir>/aria2.session / save-session-interval=30
// （仅当 <DataDir>/aria2.session 存在时）input-file=<DataDir>/aria2.session
// max-concurrent-downloads=5 / file-allocation=none / disk-cache=16M
// listen-port=6881-6999 / dht-listen-port=6881-6999 / bt-enable-lpd=false / enable-peer-exchange=true
// seed-ratio=<Settings.SeedRatio>（仅 >0）/ seed-time=<Settings.SeedTimeMin>（仅 >0）
// log=<DataDir>/aria2.log / log-level=notice

func ensureExtracted(dataDir string, bin []byte) (string, error) // 目标 <dataDir>/aria2c；已存在且大小+sha256 一致返回；否则写临时文件 0700→rename→返回路径
func ensureSecret(dataDir string) (string, error)                // <dataDir>/aria2-secret（0600）存在则读（trim）；否则随机 32 hex（crypto/rand）写入
func pickFreePort() (int, error)                                 // net.Listen("127.0.0.1:0") 取端口后关闭

type aria2Client struct { baseURL, secret string; hc *http.Client }
// baseURL = "http://127.0.0.1:<rpcPort>/jsonrpc"；call 发 JSON-RPC 2.0：
// {"jsonrpc":"2.0","id":"downloader","method":m,"params":["token:"+secret, ...params]}
// 解析 {result} / {error:{code,message}}；error→Go error（消息带 aria2 的 message）
func (c *aria2Client) call(ctx context.Context, method string, params ...any) (json.RawMessage, error)
func (c *aria2Client) version(ctx context.Context) (string, error) // aria2.getVersion → result.version

type aria2Process struct { /* conf, bin, client, cmd, … */ }
func startAria2(ctx context.Context, bin, dataDir, storageDir, secret string, s Settings) (*aria2Process, error)
// 做：pickFreePort → 生成 conf 写 <DATA_DIR>/aria2.conf（0600）→ exec.Command(bin, "--conf-path=<conf>")，stdout/stderr 接 DATA_DIR/aria2.log 附加或丢弃（aria2 自己写 log 文件即可）
// 暴露 client()/rpcPort；SIGTERM/SIGINT 转发与 ≤10s 等待后 Kill；子进程退出后 3s 退避重启（受 ctx 取消控制）；提供 Stop(ctx) 优雅停止
```

**单测（不依赖真实 aria2c/网络/sudo）**：
- `settings_test.go`：默认值；validate 拒绝负数；loadSettings 缺文件/坏 JSON（返回 error 且给默认值）/合法；save→load 往返、文件权限 0600（`os.Stat().Mode().Perm()==0600`）；`limitOptions`（0→"0"，128KiB→"131072"）；`taskSeedOptions`（0 省略、1.5→"seed-ratio":"1.5"、30→"seed-time":"30"）
- `aria2_test.go`：`buildAria2Conf` 含上述必需行且 `input-file` 只在 session 存在时出现（临时目录）；`ensureExtracted` 用假字节（小内容）+ 已有同内容复用 + 内容变更重写 + 权限 0700；`ensureSecret` 生成 64 位 hex 且幂等；`pickFreePort` 返回 1-65535 且可 bind（立即关闭）；`aria2Client.call` 对 `httptest.NewServer` 断言请求 JSON-RPC 方法/首参 `token:<secret>`/返回解析及 error 分支；`version` 解析；`startAria2` 用临时 shell 脚本替身（`#!/bin/sh` 写临时目录，非 /tmp——放 `t.TempDir()`）验证：conf 落盘 0600、子进程被启动、ctx 取消/Stop 后子进程退出。

- [ ] 写失败测试 → 实现两文件 → `cd examples/downloader && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l .`（零输出）
- [ ] 提交：`git add examples/downloader/settings.go examples/downloader/settings_test.go examples/downloader/aria2.go examples/downloader/aria2_test.go && git commit -m "feat(downloader): settings + aria2 提取/配置/子进程/JSON-RPC 客户端（含单测）"`

### Task 3: `api.go` + `ui.go` + `main.go` + 内嵌前端 + 单测

**Files:**
- Create: `examples/downloader/api.go`、`api_test.go`、`ui.go`、`assets/ui/index.html`、`main.go`

**Interfaces:**
- `main.go`：读 `PORT`（默认 `8093`）、`DATA_DIR`（默认 `./data` 调试值）、`STORAGE_DIR`（默认 `/data/nas1/downloads`）、`NAS_SECRET`；`os.MkdirAll(DATA_DIR,0700)`；loadSettings（坏配置记日志用默认值）；ensureSecret；ensureExtracted；startAria2；`net/http.Server` 监听 `":"+PORT`；SIGTERM/SIGINT → 优雅关 HTTP + Stop 子进程。
- `api.go`：
  - `verifyNASAuth(secret, user, ts, sig string, now int64) bool` 与 `requireAuth`：照抄 `examples/nas-photos/auth.go` 的算法与 header 名（`X-NAS-User`/`X-NAS-Auth`/`X-NAS-Ts`，±60s；以该文件为准）。
  - 定义接口 `type aria2Backend interface { ... }` 供 handler 单测注入 fake；生产实现包 `aria2Client` 的方法：
    - `state(ctx)`：`aria2.getGlobalStat` → `{downloadSpeed,uploadSpeed,numActive,numWaiting,numStopped}`（数值容错：aria2 返回字符串，解析失败按 0）
    - `tasks(ctx, status)`：active→`tellActive`；waiting→`tellWaiting(0,100)`；stopped→`tellStopped(0,100)`（aria2 对空/不存在队列报错时按空列表）；归一化为设计文档字段：`gid,status,totalLength,completedLength,downloadSpeed,uploadSpeed,connections,numSeeders,ratio,eta,dir,fileName,errorMessage`（数值字段解析失败按 0；`ratio` 当 completedLength>0 用 `uploadLength/completedLength` 保留 2 位小数，否则 null；`fileName` = `bittorrent.info.name` 优先，否则 `files[0].path` 或 `path` 的 basename；`eta`=速度>0 时 `(total-completed)/speed` 否则 -1）
    - `addURI(ctx, uri, seedOpts)`：`aria2.addUri` params `[[uri], {seed-ratio?, seed-time?}]` → 返回 gid；另把 `dir` 显式传 `[ [uri], {"dir": storageDir, ...seedOpts} ]`（保险，服务端权威目录）
    - `addTorrent(ctx, base64, seedOpts)`：`aria2.addTorrent` params `[base64, [], {dir, …seedOpts}]`
    - `taskOp(ctx, gid, op)`：pause→`aria2.pause`、resume→`aria2.unpause`、remove→先尝试 `aria2.forceRemove`，失败再 `aria2.removeDownloadResult`（或根据 active/waiting/stopped 判定；实现可自选，但须满足「活动/等待中强删、已停止清记录」）
    - `bulk(ctx, op)`：`pauseAll`→`aria2.pauseAll`、`unpauseAll`→`aria2.unpauseAll`、`clearStopped`→`aria2.purgeDownloadResult`
    - `applyLimits(ctx, s)`：`aria2.changeGlobalOption` params `[{..."max-download-limit":s.limitOptions()["max-download-limit"], "max-upload-limit":...}]`
    - `version(ctx)`、`healthy(ctx)`（version 超时 1s）
  - 路由（**双前缀**：`/api/...` 与 `/apps/downloader/api/...` 都注册；健康检查 `/healthz` 与 `/apps/downloader/healthz`；静态页 `/` 与 `/apps/downloader/` 及 `/apps/downloader/<file>` 用 `//go:embed assets/ui` 提供，带 `Content-Type` 与 no-store 干缓存头）；handler 一律先 `requireAuth`（healthz 除外）。
  - `GET /api/state`→`{version,dir,dirWritable,settings,globalStat}`（`dirWritable`：对 STORAGE_DIR 做一次写探测？——不落文件：用 `unix.Access` 不可用（无 x/sys）；改为 `os.Stat` 目录存在 + 尝试 `os.CreateTemp(STORAGE_DIR, ".dl-probe-*")` 建后立即删，失败 false；不要用 syscall 直接）。
  - `GET /api/tasks?status=`（默认 active；非法值 400）
  - `POST /api/tasks/add`（body `{"uri":...}`，≤8192，scheme 白名单 magnet:/http:/https:，否则 400）
  - `POST /api/tasks/upload`（multipart `torrent`，≤4MB、文件名 `strings.HasSuffix(name, ".torrent")`；读入 base64 → addTorrent；解析失败给 400/502 语义清晰）
  - `POST /api/tasks/op`（`gid` 正则 `^[0-9a-fA-F]{16}$`；op pause/resume/remove）
  - `POST /api/tasks/bulk`（op pauseAll/unpauseAll/clearStopped）
  - `POST /api/settings`（解码 Settings，validate，saveSettings，applyLimits；返回保存后的 settings）
  - 所有 handler：`http.MaxBytesReader`、JSON 错误响应 `{"error":"..."}`、成功沿用 `{"ok":true, ...}` 或直接数据字段（与前端一致即可，但 api_test 要断言）。
- `ui.go`：`//go:embed assets/ui` + `uiFS embed.FS`；`serveUI` 处理 `/`、`/apps/downloader/`、`/apps/downloader/assets` 等静态请求（相对路径取 `assets/ui/index.html`；`/apps/downloader/x.y` → 尝试 `assets/ui/x.y`，不存在时 index 兜底（hash 路由用不到，但保险））。
- `assets/ui/index.html`：单文件（内联 CSS+JS，无第三方 CDN）：顶部状态条（速度/活动数/目录警告 `dirWritable=false`）、添加任务（文本框 + 添加按钮 + `.torrent` 文件选择上传）、任务列表（active/waiting/stopped 切换；行：文件名、进度条%、速度、ETA、连接/做种、比率、按钮暂停/继续/删除）、设置表单（限速 KiB/s、做种比率/时长）+ 保存。API 调用用**相对路径** `./api/...`（从 `/apps/downloader/` 页面发出时即 `/apps/downloader/api/...`；从裸 `/` 调试时即 `/api/...`）；2s 轮询；按钮操作后立即刷新；错误信息显示在顶部条。

**单测 `api_test.go`（fake backend，不启真实 aria2）**：
- SSO：无头→401、错签名→401、ts 偏差>60→401、正确签名→200（签名算法按 nas-photos）
- `GET /api/state`：返回 settings+globalStat+dirWritable 布尔
- `GET /api/tasks?status=bad`→400；三个合法 status 调 fake 并原样返回归一化字段
- `POST /api/tasks/add`：合法 magnet/http → 200 且 fake 记录到 addURI(uri, seedOpts)；非法 scheme（`ftp://`、`file://`）→400；超长→400；空→400
- `POST /api/tasks/upload`：`.torrent` 小文件→200 且 fake 收到 base64；非 `.torrent` 名→400；超限→413/400
- `POST /api/tasks/op`：gid 非法→400；合法 pause/resume/remove 各调 fake 对应 op
- `POST /api/tasks/bulk`：三个 op 映射正确、非法→400
- `POST /api/settings`：负数→400；合法→ 写文件成功（临时路径）+ 调 applyLimits + 返回 settings
- 双前缀：`/apps/downloader/api/state` 与 `/api/state` 都 200；`/apps/downloader/` 与 `/` 返回含 `<html` 的 200；healthz 在 fake healthy=true→200、false→503

- [ ] 写测试 → 实现 → 检查：`cd examples/downloader && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l .`；`cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./...`（核心未动，确认无影响）
- [ ] 提交：`git add examples/downloader/main.go examples/downloader/api.go examples/downloader/api_test.go examples/downloader/ui.go examples/downloader/assets/ui/index.html && git commit -m "feat(downloader): SSO 验签 REST API + 内嵌前端 + main 装配（含单测）"`

### Task 4: 测试机打包与真机验收（orchestrator 执行，非 opencode；测试机操作已获用户授权）

- [ ] 同步仓库到测试机（edition=hub 那台），`cd examples/downloader && GOSUMDB=off go vet ./...`；`cd web && GOSUMDB=off go test ./... -count=1`（全量回归）；构建面板二进制（如需含 app 信任锚的 e2e 构建，按上轮做法）。
- [ ] `bash examples/downloader/fetch-aria2.sh`（在测试机验证脚本下载/校验通过，或直接复用同步来的 assets/aria2c——两种都记）；`bash scripts/mkapp.sh examples/downloader <出包路径>/downloader-1.0.0.tar.gz --dev-key` 打包成功（包大小记录）。
- [ ] 存储页建共享文件夹 `downloads`（`/data/nas1/downloads`）→ 安装 downloader → confirm；断言：健康通过、`getfacl` 见 `nasapp-downloader` 条目、目录属主/权限位不变、`DATA_DIR` 出现 aria2c/aria2.conf/aria2-secret/aria2.session/aria2.log/settings.json（权限 0600/0700 抽查）、`journalctl -u nas-panel | grep -ci DENIED` = 0。
- [ ] 经 `/apps/downloader/` 打开页面（curl 200 + 若可则真实浏览器验证相对路径/交互；否则记录 curl 断言）：`/apps/downloader/api/state` 带 SSO 头（经面板会话）返回 state；添加 HTTP 直链（测试机本地起临时 python http.server 供一个小文件）→ 文件落 `/data/nas1/downloads`、SMB 可读；暂停/继续/删除；设置限速后 `getGlobalStat`/tasks 反映；`.torrent` 上传任务产生（磁力真实下载视外网环境，如实记录）。
- [ ] 重启应用（`systemctl restart nas-app-downloader` 或面板启停）→ 健康恢复、已有任务/设置保留（session 续传）；卸载（keepData true/false 各验一次，重装复用）→ ACL 撤销、下载文件保留。
- [ ] 结果写 `docs/plans/2026-12-25-download-center-record.md`；更新 `TODO.md` #23 各待办（勾选/注明真实证据与未验证项：磁力真实下载等）；`git add` 提交（含 record 与 TODO），并回报是否 push。
