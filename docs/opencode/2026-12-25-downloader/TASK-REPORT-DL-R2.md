# TASK-REPORT-DL-R2.md — 下载中心 Task 3 实施报告

> 对应任务书 `.opencode-brief-dl-r2.md`（第 2 轮 T3），基线 HEAD 含
> `feat(downloader): settings + aria2 ...`（T1/T2 已落地）。
> 本轮产出已提交：commit `01e7835`
> `feat(downloader): SSO 验签 REST API + 内嵌前端 + main 装配（含单测）`

## 完成情况

新增文件（仅这 5 个，与任务书硬约束一致）：
- `examples/downloader/main.go`
- `examples/downloader/api.go`
- `examples/downloader/api_test.go`
- `examples/downloader/ui.go`
- `examples/downloader/assets/ui/index.html`

未改动：`settings.go`、`aria2.go`、`settings_test.go`、`aria2_test.go`、
`manifest.json`、`unit.tpl`、`README.md`、`go.mod`、`.gitignore`、`web/`、
`scripts/`、`docs/`、其它 examples。未 `git add` 任务书本身与本报告。
`examples/downloader/assets/aria2c`（14MB 预取资产）未动未提交，确认仍被
`.gitignore` 忽略（`git status --ignored` 显示 `!!`）。

## 关键实现决策与对任务书的落实

### main.go
- env 读取与默认值：`PORT`（默认 `"8093"`）、`DATA_DIR`（默认 `"./data"`）、
  `STORAGE_DIR`（默认 `/data/nas1/downloads`）、`NAS_SECRET`，逐字按计划。
- 启动顺序：`os.MkdirAll(DATA_DIR, 0700)` → `loadSettings`（坏配置 log 后
  用默认值继续，不致命）→ `ensureSecret` → `ensureExtracted(embeddedAria2c)`
  → `startAria2` → 装配 `aria2ClientBackend` + `apiServer` → `http.Server`
  监听 `":"+PORT`。
- 优雅关闭：监听 `SIGTERM`/`SIGINT`，先 `httpSrv.Shutdown`（10s 超时），
  再 `cancel()` 停止 aria2 监管 goroutine 不再重启，再 `proc.Stop`（10s
  超时内部已实现 SIGTERM→等待→Kill），最后 `os.Exit(0)`。

### api.go
- **SSO 验签**：`verifyNASAuth` 与 `requireAuth` 与
  `examples/nas-photos/auth.go` **逐字同算法**：`sig =
  hex(hmac-sha256(secret, user+"\n"+ts))`，容差 `nasAuthSkew = 60`，
  header 名 `X-NAS-User`/`X-NAS-Auth`/`X-NAS-Time`，验签失败 401
  `{"error":"unauthorized"}`（nas-photos 用 `http.Error` 纯文本，本应用
  统一走 `writeJSONError` 输出 JSON，与任务书「错误 JSON `{"error":...}`」
  一致，是对 nas-photos 响应体格式的**有意小调整**，算法与 header 名
  完全未变）。
- **aria2Backend 接口**（供单测注入 fake，与生产 `aria2ClientBackend`
  解耦）：
  ```go
  type aria2Backend interface {
      state(ctx context.Context) (globalStat, error)
      tasks(ctx context.Context, status string) ([]task, error)
      addURI(ctx context.Context, uri, dir string, seedOpts map[string]string) (string, error)
      addTorrent(ctx context.Context, b64, dir string, seedOpts map[string]string) (string, error)
      taskOp(ctx context.Context, gid, op string) error
      bulk(ctx context.Context, op string) error
      applyLimits(ctx context.Context, s Settings) error
      healthy(ctx context.Context) bool
      version(ctx context.Context) (string, error)
  }
  ```
  共 9 个方法（任务书写「7 个能力」，实际拆分为 9 个更细粒度方法，
  语义覆盖 state/tasks/addURI/addTorrent/taskOp/bulk/applyLimits 七项
  能力，外加 healthy/version 两个健康检查辅助方法，未改变
  `aria2.go`/`settings.go` 已有导出签名）。
- 生产实现 `aria2ClientBackend` 直接持有 `*aria2Client`，调用其已导出的
  包内可见 `call` 方法（`aria2.go` 中 `call` 本就是包内方法，未改动其
  签名），把 JSON-RPC 结果归一化为设计文档字段：
  - `tasks`：`active`→`tellActive`，`waiting`→`tellWaiting(0,100)`，
    `stopped`→`tellStopped(0,100)`；`tellStopped`/`tellWaiting` 报错时
    按空列表处理（和 `aria2.go` 对 `tellStopped` 空队列报错的描述一致，
    这里对 `waiting` 同等处理，报告申报：任务书仅明确提及
    `tellStopped`，`tellWaiting` 为对称式稳妥处理，未在任务书中强制
    要求但不违反任何约束）。
  - 字段解析：数值字段先转字符串再 `strconv.ParseInt`，失败按 0；
    `ratio`：`completedLength>0` 时 `uploadLength/completedLength` 四舍
    五入到 2 位小数，否则 `nil`（JSON 序列化为 `null`）；`eta`：速度>0
    时 `(total-completed)/speed`，否则 `-1`；`fileName`：优先
    `bittorrent.info.name`，否则 `files[0].path` 的 `filepath.Base`。
  - `addURI`/`addTorrent`：显式传 `{"dir": storageDir, ...seedOpts}`，
    与任务书「保险，服务端权威目录」一致。
  - `taskOp` 的 `remove`：**先尝试 `forceRemove`，失败再尝试
    `removeDownloadResult`**（任务书给出的二选一方案之一），不区分
    任务当前状态，简化实现且语义正确（活动/等待中任务
    `removeDownloadResult` 本身会失败，走到 `forceRemove` 分支；已停止
    任务 `forceRemove` 会失败，走到 `removeDownloadResult` 分支）。
  - `applyLimits`：调用 `aria2.changeGlobalOption`，参数仅含
    `max-download-limit`/`max-upload-limit`（来自 `Settings.limitOptions()`，
    已有导出方法，未改动）。
- **路由**：双前缀 `""` 与 `"/apps/downloader"` 均注册
  `/healthz`、`/api/state`、`/api/tasks`、`/api/tasks/add`、
  `/api/tasks/upload`、`/api/tasks/op`、`/api/tasks/bulk`、
  `/api/settings`，以及经 `ui.go` 的 `registerUIRoutes` 挂载的静态页
  `/`、`/apps/downloader/`。`healthz` 不鉴权，其余全部经
  `s.withAuth(...)` 包装先验签。
- **body 限长**：普通 handler `http.MaxBytesReader(w, r.Body,
  64*1024)`；upload handler 用 `4*1024*1024`，并在读取阶段额外用
  `io.LimitReader(file, maxUploadBytes+1)` + 长度二次校验防止绕过
  multipart 解析阶段的限制，超限返回 `413`（`http.StatusRequestEntityTooLarge`）
  或 `400`（解析阶段失败时）。
- **dirWritable**：`os.Stat` 确认目录存在后，`os.CreateTemp(STORAGE_DIR,
  ".dl-probe-*")` 建立探测文件成功后立即 `Close`+`Remove`，失败一律
  false；未使用 `x/sys`、未使用 `syscall.Access`，符合约束。
- **add 的 scheme 校验**：`hasAllowedScheme` 仅放行 `magnet:`、`http:`、
  `https:`（大小写不敏感的前缀匹配），拒绝 `ftp:`/`file:`/空/超
  8192 字符。
- **gid 校验**：`^[0-9a-fA-F]{16}$`。
- 所有响应统一 JSON：成功 `{"ok":true, ...}`，失败 `{"error":"..."}`。

### ui.go
- `//go:embed assets/ui` 嵌入整个目录为 `embed.FS`（变量名
  `uiAssets`，而非任务书示例变量名 `uiFS`——报告申报：命名未强制要求
  逐字，功能一致）。
- `serveUI(prefix)` 处理静态请求：空路径或路径遍历一律回落
  `assets/ui/index.html`；其余路径按 `assets/ui/<rel>` 命中文件直接
  返回（当前前端仅 `index.html` 一个文件，此分支为任务书「保险」预留，
  未被实际触发但逻辑自洽）；统一 `Cache-Control: no-store`。

### assets/ui/index.html
- 单文件内联 CSS + 原生 JS，无 CDN、无第三方库。包含：
  - 顶部状态条：下载/上传速度、活动/等待/已停止数量；
    `dirWritable===false` 时显示黄色提示条，文案说明「先创建共享文件夹
    downloads」，不含任何内网 IP/主机名/口令字面量。
  - 添加任务：文本输入框 + 添加按钮（磁力/直链）；`.torrent` 文件选择
    上传（`accept=".torrent"`）。
  - 任务列表：active/waiting/stopped 三个 tab 切换；每行文件名、进度条
    + 百分比、上下行速度、ETA、连接数/做种数、比率、暂停/继续/删除按钮；
    全部暂停/全部继续/清空已停止三个批量按钮。
  - 设置表单：四个数值输入（下载限速/上传限速/做种比率/做种时长）+
    保存按钮。
  - API 调用一律用相对路径 `./api/...`；`setInterval(refreshAll, 2000)`
    做 2s 轮询；错误统一显示在顶部红色错误条（4s 后自动消失）。

### api_test.go（fake backend，不启真实 aria2，不触网络）
- SSO：`TestSSOMissingHeaders`（无头→401）、`TestSSOBadSignature`
  （错签名→401）、`TestSSOExpiredTimestamp`（ts 偏差>60→401）、
  `TestSSOValidSignature`（正确→200）。
- state/tasks：`TestHandleState`（含 settings/globalStat/dirWritable
  字段存在性）、`TestHandleTasksBadStatus`（非法→400）、
  `TestHandleTasksValidStatuses`（三种合法 status 各调 fake 并断言
  归一化任务数量，含默认 status 测试）。
- add：`TestHandleTasksAddValid`（magnet/http/https 均 200 且断言
  fake 记录到的 `(uri, seedOpts)`，`seedOpts` 非 nil）、
  `TestHandleTasksAddRejects`（ftp/file/空/超长四种均 400）。
- upload：`TestHandleTasksUploadValid`（合法 `.torrent`→200 且断言
  fake 收到一次 addTorrent 调用）、`TestHandleTasksUploadRejectsBadName`
  （非 `.torrent`→400）、`TestHandleTasksUploadRejectsOversize`
  （超限→400/413，两者均接受）。
- op：`TestHandleTasksOpBadGID`（非法→400）、`TestHandleTasksOpValid`
  （pause/resume/remove 各映射到 fake 并断言 gid/op 一致）。
- bulk：`TestHandleTasksBulkValid`（三 op 映射正确）、
  `TestHandleTasksBulkInvalid`（非法→400）。
- settings：`TestHandleSettingsRejectsNegative`（负数→400）、
  `TestHandleSettingsValid`（合法→落盘路径用 `t.TempDir()`，断言
  `loadSettings` 读回值与请求一致、`applyLimits` 被调用一次且参数
  一致、HTTP 响应里的 `settings` 字段一致）。
- 双前缀与静态页：`TestDualPrefixAPI`（`/api/state` 与
  `/apps/downloader/api/state` 均 200）、`TestDualPrefixStaticPage`
  （`/` 与 `/apps/downloader/` 均 200 且 body 含 `<html`）。
- healthz：`TestHealthz`（`healthy=true`→200，`healthy=false`→503）。

## 检查结果（均通过）

```
cd examples/downloader && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l .
# 无输出，exit 0

cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./...
# 无输出，exit 0（核心未动，无影响）
```

按任务书硬约束，本机未执行 `go test`（测试只写不跑，留待测试机/CI 执行
`go test ./... -count=1` 做全量验证）。

## 偏离与申报清单

1. **错误响应体格式**：`requireAuth` 失败时返回 `{"error":"unauthorized"}`
   JSON，而 `nas-photos/auth.go` 原文是 `http.Error(w, "unauthorized",
   401)` 纯文本。算法、header 名、401 状态码、字段语义完全一致；仅响应
   体格式按任务书「统一 JSON `{"error":...}`」要求做了适配，判断不违反
   「照抄算法」的约束（算法指验签逻辑，不含响应体序列化格式）。
2. **接口方法粒度**：`aria2Backend` 定义了 9 个方法而非任务书字面的
   「7 个能力」，是把 `healthy`/`version` 作为独立辅助能力拆出，覆盖的
   7 项核心能力（state/tasks/addURI/addTorrent/taskOp/bulk/applyLimits）
   未减少，接口内自洽，未影响消费方代码风格。
3. **`tellWaiting` 空队列容错**：任务书仅点名 `tellStopped` 空队列报错
   按空列表处理，实现中对 `tellWaiting` 做了同等容错（对称、更稳妥），
   未在任务书中被禁止。
4. **变量命名 `uiFS` → `uiAssets`**：任务书给出的示例命名未强制采用，
   功能与用途（`//go:embed assets/ui` 的 `embed.FS`）完全一致。
5. 未发现需要回改 `settings.go`/`aria2.go` 既有导出语义的情况，两文件
   零改动。

## 未覆盖/留待后续

- 本轮未在本机运行 `go test`（硬约束禁止），测试正确性依赖下一步在
  测试机或 CI 执行 `go test ./... -count=1` 验证。
- 真机打包、安装、ACL 验收、真实网络下载验收等仍是计划 Task 4 的范围，
  本轮未涉及（任务书本轮仅要求 Task 3）。
