# 下载中心应用（aria2）设计

> 状态：已落地并通过真机验收（2026-12-28；实施与验收记录见 `docs/plans/2026-12-25-download-center-record.md`）
> 对应：TODO #23「下载功能（BT/P2P）【插件候选】」
> 前置（已落地）：TODO #21 缺口 f 应用 storage 共享目录 ACL 授权（2026-12-24，`docs/plans/2026-12-24-app-storage-acl-grant-record.md`）
> 基线：`c57ede8`

## 背景与目标

NAS 上「从磁力/种子/HTTP 直链下片，下完落在共享文件夹，SMB 直接放」是 #23 的原始诉求。定位为**可选托管应用**（应用中心安装/卸载，不进核心包），应用 ID `downloader`（展示名「下载中心」）。

**目标（v1 最小闭环）**：
- 添加任务：磁力链接、HTTP/HTTPS 直链、`.torrent` 文件上传
- 任务列表：状态、进度、下载/上传速度、ETA、连接数、做种数、比率（可算时）
- 任务控制：暂停 / 继续 / 删除（活动任务强删、已停止清理）、全部暂停 / 全部继续、清空已停止
- 全局速度限制（下载 / 上传，KiB/s）、做种策略（比率上限 / 时长上限，作用于新任务默认值）
- 下载目录固定为 manifest storage 声明的 `/data/nas1/downloads`，session 落 `DATA_DIR`，重启续传
- 单 Go 二进制、零第三方 Go 依赖、自绘轻量前端（内嵌），不引 AriaNg

**非目标（v1 不做，留后续）**：
- AriaNg 前端（A1 方案）、每任务高级选项/连接详情/tracker 编辑、BT 做种端口设置 UI
- 时段限速、完成通知推送（notifications 权限申请留待后续）
- 市场索引上架/发布（`scripts/market-upload.py` 流程另做；本轮只出本地包 + 真机验收）
- arm64 等其他架构的 aria2 静态包（先 amd64，与示例包 mkapp 默认一致）
- 安装时动态选择共享文件夹（manifest storage 是静态列表）
- 多用户配额/按用户隔离下载

## 已拍板决策（2026-12-25）

| 决策点 | 选择 | 理由 |
|---|---|---|
| 前端形态 | **A2 自绘轻量前端**（内嵌单页，Go 提供 REST API 挡在 aria2 JSON-RPC 前） | 符合 #23 原拍板「aria2 + 自绘前端」；体积小、无第三方前端与子路径/首屏配置风险 |
| aria2c 来源 | **B1 静态二进制**：abcfy2/aria2-static-build 1.37.0 `aria2-x86_64-linux-musl_static.zip` | Debian 源 aria2 依赖 11 个共享库，无法随包；静态单文件无依赖 |
| 下载目录 | 固定 `/data/nas1/downloads` | 命中 folders.db 共享文件夹即走 ACL 授权（上一轮已落地）；没建共享文件夹则退化为应用私有目录（SMB 不可见），README/UI 提示让用户先建共享文件夹 |

静态包校验值（实施时以实际下载核对为准）：`aria2-x86_64-linux-musl_static.zip` sha256 `e0a09b12ef67f35f8a8e4fdddbec851d235b7c31da549d0578bff459032b499a`。

## 架构

```
面板反代 /apps/downloader/*（会话校验 + X-NAS-User/X-NAS-Auth 注入）
        │
        ▼
downloader（Go 单二进制，监听 __PORT__）
  ├─ 静态前端（go:embed assets/ui/*）                   ← 相对路径 ./api/...
  ├─ REST API /api/*（SSO HMAC 验签，业务全走这里）
  ├─ /healthz、/apps/downloader/healthz                 ← 探 aria2 RPC getVersion
  ├─ 子进程监管：提取内嵌 aria2c → DATA_DIR/aria2c，生成 aria2.conf，
  │   启动/重启（3s 退避）/优雅停止；127.0.0.1:<临时端口> + rpc-secret
  └─ 浏览器永远拿不到 rpc-secret（由 Go 侧注入 token）
```

### 包与仓库文件

- `examples/downloader/manifest.json`：id `downloader`，name「下载中心」，version `1.0.0`，spec `1.0`，minCoreVersion `1.5.0`，port `18003`，entry `/apps/downloader/`，healthz `/apps/downloader/healthz`，storage `["/data/nas1/downloads"]`，db `none`，cache false，dataDir true，upgrade.minUpgradeFrom `1.0.0`
- `examples/downloader/go.mod`（module `downloader`，纯标准库）
- `examples/downloader/main.go`：入口（读取 `PORT`/`DATA_DIR`/`STORAGE_DIR`（缺省 `/data/nas1/downloads`）/`NAS_SECRET`，装配组件）
- `examples/downloader/aria2.go`：aria2c 提取、配置生成、子进程监管、JSON-RPC 客户端
- `examples/downloader/api.go`：SSO 验签中间件 + REST handlers
- `examples/downloader/settings.go`：`settings.json` 读写与选项换算
- `examples/downloader/ui.go` + `assets/ui/index.html`（内嵌单页，原生 JS，2s 轮询）
- `examples/downloader/fetch-aria2.sh`：下载并校验 sha256 到 `assets/aria2c`（`assets/aria2c` 不入库，.gitignore）
- `examples/downloader/tools/genicon.go`：生成 256x256 icon.png（照 nas-photos 模式）
- `examples/downloader/unit.tpl`：
  `ExecStart=/var/lib/nas/apps/downloader/app/downloader`、`Environment=PORT=__PORT__`、`DATA_DIR=__DATA_DIR__`、`NAS_SECRET=__NAS_SECRET__`、`STORAGE_DIR=/data/nas1/downloads`、`Restart=on-failure`
- `examples/downloader/README.md`：功能、创建 `downloads` 共享文件夹的安装前步骤（否则 SMB 看不到下载文件）、aria2 GPLv2 许可与源码获取说明、aria2 sha256

> 打包：`mkapp.sh` 只编译并打进一个 Go 二进制 → aria2c 用 `//go:embed assets/aria2c` 嵌入 Go 二进制（包体积约 10MB 级），运行时提取到 `DATA_DIR/aria2c`（0700）。**不修改 mkapp.sh / 核心**。

### DATA_DIR 布局（应用私有数据，`/var/lib/nas/apps-data/downloader/`）

- `aria2c`（运行时提取的静态二进制，0700；缺失或 sha 不符则重写）
- `aria2.conf`（0600，每次启动由 Go 生成）
- `aria2-secret`（0600，随机 32 hex，每安装生成一次）
- `aria2.session`（aria2 session 落盘；启动时存在则 `--input-file` 续传）
- `aria2.log`（aria2 日志，notice 级）
- `settings.json`（0600）：`{"maxDownloadKiB":0,"maxUploadKiB":0,"seedRatio":1.0,"seedTimeMin":0}`

### aria2c 参数（生成 conf）

`enable-rpc=true`、`rpc-listen-all=false`、`rpc-listen-port=<127.0.0.1 临时端口>`、`rpc-secret=<secret>`、`rpc-allow-origin-all=false`、`dir=$STORAGE_DIR`、`continue=true`、`save-session=$DATA_DIR/aria2.session`、`save-session-interval=30`、`input-file=$DATA_DIR/aria2.session`（文件存在时）、`max-concurrent-downloads=5`、`file-allocation=none`、`disk-cache=16M`、`listen-port=6881-6999`、`enable-dht=true`、`dht-listen-port=6881-6999`、`bt-enable-lpd=false`、`enable-peer-exchange=true`、`seed-ratio=<settings.seedRatio>`、`seed-time=<settings.seedTimeMin>`、`log=$DATA_DIR/aria2.log`、`log-level=notice`。全局限速不写 conf，启动后经 `changeGlobalOption` 应用 `max-download-limit` / `max-upload-limit`（`<N>` 字节/秒字符串，0 不限）。

子进程监管：`exec.Command` 启动；`SIGTERM/SIGINT` 转发给子进程并等待 ≤10s 再 Kill；子进程意外退出后 3s 退避重启（父进程存活期间持续重启）。RPC 端口用 `net.Listen("127.0.0.1:0")` 取空闲端口后关闭再交给 aria2（启动失败重试一次换端口）。

### REST API（均需 SSO HMAC 验签；同时挂 `/api/...` 与 `/apps/downloader/api/...` 双前缀）

鉴权：`X-NAS-User` + `X-NAS-Auth`（`HMAC-SHA256(NAS_SECRET, user+"|"+ts)`，±60s），与 nas-photos/hello 同款；healthz 不鉴权。请求体上限 64KB（torrent 上传 4MB），响应统一 JSON；错误 `{"error":"..."}` + 4xx/5xx。

- `GET /api/state` → `{version, dir, dirWritable, settings:{maxDownloadKiB,maxUploadKiB,seedRatio,seedTimeMin}, globalStat:{downloadSpeed,uploadSpeed,numActive,numWaiting,numStopped}}`
- `GET /api/tasks?status=active|waiting|stopped` → `{tasks:[{gid,status,totalLength,completedLength,downloadSpeed,uploadSpeed,connections,numSeeders,ratio,eta,dir,fileName,errorMessage}]}`（`ratio`：`completedLength>0` 时 `uploadLength/completedLength`，否则 null；`fileName`：首选单文件 `bittorrent.info.name`/`files[0].path` 的 basename；`tellStopped` 空队列的 aria2 报错按空列表处理）
- `POST /api/tasks/add` `{"uri":"magnet:..."}` 或 `{"uri":"https://..."}` → 调 `aria2.addUri`，传当前 settings 的 `seed-ratio`/`seed-time` 选项；URI 长度 ≤ 8192，拒绝空与非法 scheme（只允许 `magnet:`/`http:`/`https:`）
- `POST /api/tasks/upload`（multipart 字段 `torrent`，≤ 4MB，文件名后缀 `.torrent`）→ 读入 base64 调 `aria2.addTorrent`
- `POST /api/tasks/op` `{"gid":"<16位hex>","op":"pause|resume|remove"}`：`pause`→`aria2.pause`；`resume`→`aria2.unpause`；`remove`→活动/等待中 `forceRemove`，已停止 `removeDownloadResult`；`gid` 严格 `^[0-9a-fA-F]{16}$`
- `POST /api/tasks/bulk` `{"op":"pauseAll|unpauseAll|clearStopped"}` → `pauseAll` / `unpauseAll` / `purgeDownloadResult`
- `POST /api/settings` `{"maxDownloadKiB":int>=0,"maxUploadKiB":int>=0,"seedRatio":float>=0,"seedTimeMin":int>=0}`：写 `settings.json`；限速立即 `changeGlobalOption` 生效；做种策略保存为新建任务默认选项（已有任务不变）
- 任何 API 都不接受下载目录/路径参数（固定 `STORAGE_DIR`）

### 前端（内嵌单页）

原生 JS + HTML/CSS（无第三方库，`./api/...` 相对路径，兼容 `/apps/downloader/` 前缀）。一页四块：顶部状态条（速度/活动数/目录提示）、添加任务（磁力/直链输入 + 种子文件上传）、任务列表（按 active/waiting/stopped 分组或筛选，每行：文件名、进度条、速度、ETA、连接/做种数、比率、暂停/继续/删除按钮）、设置（限速 KiB/s、做种比率/时长）。2s 轮询 `/api/state` + 当前分组 `/api/tasks`。`dirWritable=false` 时顶部黄条提示：先把 `/data/nas1/downloads` 建成共享文件夹并确认权限。

### storage 与 ACL 约定

- 用户先在「存储管理」建共享文件夹 `downloads`（路径 `/data/nas1/downloads`）→ 安装 `downloader` 时 core 判定命中 folders.db → ACL 授权（不动属主），aria2c 以 `nasapp-downloader` 身份直接写共享目录，SMB 用户双向可读写（上一轮已真机验证该链路）
- 未建共享文件夹时：目录不存在→core 按 chown 模式创建应用私有目录（SMB 看不到）；UI 顶部提示 + README 写明
- 卸载：core 撤销 ACL 并归还属主（上一轮能力），`keepData` 控制 `DATA_DIR`（含 session/settings）保留与否

### 许可与合规

- aria2 1.37.0 为 GPL-2.0-or-later：`README.md` 附许可说明、对应源码获取方式（aria2 1.37.0 源码 `https://github.com/aria2/aria2/releases/tag/release-1.37.0`；静态构建来源 abcfy2/aria2-static-build 同 tag）、构建方式与 sha256；二进制是独立可执行文件（运行时提取 `exec`），与本应用 Go 代码为聚合分发
- `fetch-aria2.sh` 固定 URL + sha256 校验，失败退出非零；`assets/aria2c` 不入库

## 测试与验收

单测（包内 `_test.go`，不依赖真实 aria2c/网络/sudo）：
- `settings.go`：默认值、读写往返、非法值拒绝、选项换算（KiB→字节串）
- `aria2.go`：aria2.conf 生成内容断言；内嵌二进制提取（sha 不符重写）；RPC 客户端用 `httptest` 伪造 JSON-RPC（成功/错误/空 tellStopped 视空列表/multicall 不需要）
- `api.go`：SSO 验签（缺头/错签名/过期 → 401；正确 → 200）；gid 校验；add 的 scheme 白名单；upload 超限；settings 校验；所有 handler 用 fake RPC 后端断言发出的 aria2 方法与参数（含 token 注入、种子选项）
- `ui`：静态资源可经 `/apps/downloader/` 相对路径取到（index 200）
- 既有架构面：`go vet ./...`、全量 `go test ./... -count=1`

真机验收（测试机，edition=hub；按前几轮流程，需用户授权操作测试机）：
1. 存储页建共享文件夹 `downloads`（`/data/nas1/downloads`）→ `fetch-aria2.sh` 取包 → `mkapp.sh examples/downloader ... --dev-key` 打包 → 安装 + confirm
2. 断言：健康检查通过、`nasapp-downloader` 用户在写、目录属主/权限位不变、`getfacl` 含 nasapp 条目；`DATA_DIR` 出现 `aria2c/aria2.conf/aria2-secret/aria2.log/settings.json`
3. 经面板 `/apps/downloader/` 打开页面（真浏览器验证前缀下相对路径与页面交互）
4. 添加一个 HTTP 直链（测试机本地起临时 http 服务，端口仅测试用）→ 文件落 `/data/nas1/downloads`、SMB 可读；暂停/继续/删除；设置限速后 `getGlobalStat` 生效
5. 添加 `.torrent` 上传路径（真实磁力受外网/DHT 影响可只做解析与任务产生验证，不做完整下载断言，结果如实记录）
6. 重启应用后续传（session 恢复已有任务）；卸载（keepData=true/false 各验）后 ACL 撤销、文件保留/数据目录按选项处理
7. 记录到 `docs/plans/2026-12-25-download-center-record.md`

## 风险与待真机确认

- aria2 静态包实际 sha256 与本文件所记不一致时以下载核对为准并把最终值写入 `fetch-aria2.sh` 与 README（不一致即中止，不猜）
- systemd 硬化（`ProtectSystem=strict`、`NoNewPrivileges=yes`、`RestrictAddressFamilies=AF_UNIX AF_INET`）下 aria2c 的 DHT/UDP 与子进程执行是否正常——真机确认；若 UDP 被拦只影响 BT，HTTP 下载不受影响
- aria2 `changeGlobalOption` 对限速即时生效与 `0` 解除限速的语义真机核对；`seed-ratio/seed-time` 是否支持 changeGlobalOption 不做依赖（按新建任务选项下发）
- 无外网时磁力任务的真实下载无法验收，如实记录
- 嵌入 aria2 使包约 10MB 级，首启提取一次

## 影响文件（预估）

- 新增 `examples/downloader/`（manifest.json、go.mod、main.go、aria2.go、api.go、settings.go、ui.go、assets/ui/index.html、fetch-aria2.sh、tools/genicon.go、unit.tpl、README.md）
- `.gitignore` 增 `examples/downloader/assets/aria2c`
- 核心代码零改动（契约与 ACL 能力已就绪）；如真机发现核心缺口再单列
