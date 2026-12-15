# TASK-REPORT：应用反代票据会话 Cookie（修复浏览器应用页后续请求 401）

> 说明：本轮会话在工作中途经历了一次服务端重启（环境时间从 2026-11-25 跳到
> 2026-11-26，工作目录从 `/home/jacky/soft/nas` 的临时目录提示变为
> `/tmp/opencode`）。重启前的实现与提交已经在重启前完成；本轮恢复后核对了
> 全部代码与 git 历史，确认交付物 1/2/3 均已落地且已提交，commit message
> 与任务书要求的文案完全一致（`ad78170`）。本报告基于对现状的复核撰写，
> 并重新跑了一遍 vet/test 作为验证证据。

## 做了什么

### 交付物 1：`web/modules/apps/appsess.go`（新文件）

- `appSessCookieName = "nas_app_sess"`，Path 作用域 `/apps/<id>/`。
- `appSessTTL = 8 * time.Hour`。
- `DeriveAppSessSecret(jwtSecret)`：`hmac-sha256(jwtSecret, "nas-apps-session-cookie")`，
  与 `DeriveTicketSecret` 平行但标签不同。
- `InitAppSessSecret(secret []byte)`：与 `InitTicketSecret` 同模式的包级变量注入。
- `IssueAppSessCookie(user, appID) (string, error)`：payload `<user>.<appID>.<expiry>`，
  签名串用 `"\n"` 连接（`appSessPayload.signingString()`），编码用 `base64.RawURLEncoding`。
- `verifyAppSessCookie(value, appID, now) (user string, ok bool)`：解码、按 `.` 拆 4 段、
  appID 精确匹配、expiry 未过、HMAC 常量时间比较，任何一步失败统一返回 `ok=false`。
- `delAppSessCookie(h http.Header)`：从转发给应用进程的出站 `Cookie` 头里精确剔除
  `nas_app_sess=...` 这一段，其余段原样保留，用 `"; "` 重新拼接。

### main.go 接线

紧邻 `apps.InitTicketSecret(apps.DeriveTicketSecret(secret))` 之后追加：

```go
apps.InitAppSessSecret(apps.DeriveAppSessSecret(secret))
```

同一个 `secret`（面板 JWT secret）来源，与票据密钥不同标签、不同派生结果。

### 交付物 2：`web/modules/apps/proxy.go`

会话判定改为三级，顺序与任务书一致：

1. Bearer 有效（`common.ValidTokenFromRequest(r) && user != ""`）——不动。
2. Bearer 失败 → `appSessCookieUser(r, id)`：读 `nas_app_sess` Cookie，调用
   `verifyAppSessCookie(c.Value, id, time.Now())`，appID 必须等于当前路由的 `id`。
3. 仍失败 → `ticketFallbackUser(r)`（现状票据回退逻辑不变），票据验证+消费
   通过后，立即 `IssueAppSessCookie(user, id)` 并 `http.SetCookie` 种下：
   `Path: "/apps/"+id+"/"`、`MaxAge: int(appSessTTL.Seconds())`、`HttpOnly: true`、
   `SameSite: http.SameSiteLaxMode`，不设 `Secure`。Set-Cookie 调用在
   `proxy.ServeHTTP(w, r)` 之前（判定阶段内完成），顺序天然满足。

`Rewrite` 回调里追加 `delAppSessCookie(pr.Out.Header)`，在票据 query 剥离
（`q.Del(ticketQueryParam)`）与伪造头剥离（`X-Nas-*` Del 再 Set）两段逻辑之间
插入，三段红线均保持原样未改动顺序语义。

### 交付物 3：`web/modules/apps/appsess_test.go`

覆盖任务书列出的全部 7 个场景，均已验证通过（见下方真实输出）：

1. `TestProxy_TicketExchange_SetsAppSessCookie` — 票据首次兑换响应含
   Set-Cookie，校验 Path/HttpOnly/SameSite=Lax/非 Secure/非空值。
2. `TestProxy_AppSessCookie_AllowsSubsequentRequest_NoTicketNoBearer` — 凭
   Cookie 二次请求 200，上游收到 `X-NAS-User` 为票据绑定用户，且转发
   Cookie 头不含 `nas_app_sess` 段。
3. `TestProxy_AppSessCookie_CrossAppRejected` — A 应用 Cookie 访问 B 应用
   401，且 B 应用上游未被实际调用（`fuB.count.Load() == 0`）。
4. `TestProxy_AppSessCookie_TamperedRejected` — 三种篡改（追加字符/整体
   替换/空值）均 401（子测试表驱动）。
5. `TestAppSessCookie_Verify_RejectsExpired` — 纯函数级验证过期 payload
   验签失败。
6. `TestProxy_AppSessCookie_ExpiredRejectedOnProxy` — 过期 Cookie 走完整
   反代路径 401，上游未被调用。
7. `TestProxy_BearerValid_NoCookieSet_StillOK` — Bearer 有效时 200 且不种
   Cookie。
8. `TestProxy_NoBearerNoCookieNoTicket_401` — 三者皆无 401，上游未被调用
   （现状回归）。

## 测试输出（真实粘贴）

### 模块级定向测试

```
$ cd /home/jacky/soft/nas/web && GOSUMDB=off go test ./modules/apps/... -run AppSess -v -count=1
=== RUN   TestProxy_TicketExchange_SetsAppSessCookie
--- PASS: TestProxy_TicketExchange_SetsAppSessCookie (0.00s)
=== RUN   TestProxy_AppSessCookie_AllowsSubsequentRequest_NoTicketNoBearer
--- PASS: TestProxy_AppSessCookie_AllowsSubsequentRequest_NoTicketNoBearer (0.00s)
=== RUN   TestProxy_AppSessCookie_CrossAppRejected
--- PASS: TestProxy_AppSessCookie_CrossAppRejected (0.00s)
=== RUN   TestProxy_AppSessCookie_TamperedRejected
=== RUN   TestProxy_AppSessCookie_TamperedRejected/末尾追加字符破坏签名
=== RUN   TestProxy_AppSessCookie_TamperedRejected/整体替换为不相关字符串
=== RUN   TestProxy_AppSessCookie_TamperedRejected/空字符串
--- PASS: TestProxy_AppSessCookie_TamperedRejected (0.00s)
    --- PASS: TestProxy_AppSessCookie_TamperedRejected/末尾追加字符破坏签名 (0.00s)
    --- PASS: TestProxy_AppSessCookie_TamperedRejected/整体替换为不相关字符串 (0.00s)
    --- PASS: TestProxy_AppSessCookie_TamperedRejected/空字符串 (0.00s)
=== RUN   TestAppSessCookie_Verify_RejectsExpired
--- PASS: TestAppSessCookie_Verify_RejectsExpired (0.00s)
=== RUN   TestProxy_AppSessCookie_ExpiredRejectedOnProxy
--- PASS: TestProxy_AppSessCookie_ExpiredRejectedOnProxy (0.00s)
PASS
ok  	nas-panel/modules/apps	0.021s
```

（`TestProxy_BearerValid_NoCookieSet_StillOK`、`TestProxy_NoBearerNoCookieNoTicket_401`
名字不含 `AppSess` 子串，未被上面 `-run` 过滤器命中，已在下方全量 `go test ./...`
里一并跑过，均 PASS。）

### 全量 vet + test（仓库内 Go module 根是 `web/`，不是仓库根——见下方「偏离申报」）

```
$ cd /home/jacky/soft/nas/web && GOSUMDB=off go vet ./...
（无输出，exit 0）

$ cd /home/jacky/soft/nas/web && GOSUMDB=off go test ./... -count=1
ok  	nas-panel	0.099s
ok  	nas-panel/common	0.837s
ok  	nas-panel/modules/ai	10.883s
ok  	nas-panel/modules/apps	2.777s
ok  	nas-panel/modules/backup	0.031s
ok  	nas-panel/modules/base	0.188s
ok  	nas-panel/modules/config	0.006s
ok  	nas-panel/modules/dashboard	0.007s
ok  	nas-panel/modules/diagnostics	0.010s
ok  	nas-panel/modules/diskmgmt	8.431s
ok  	nas-panel/modules/events	0.021s
ok  	nas-panel/modules/filemgmt	0.621s
ok  	nas-panel/modules/firewall	0.195s
?   	nas-panel/modules/hardware	[no test files]
ok  	nas-panel/modules/health	1.017s
ok  	nas-panel/modules/logs	0.006s
ok  	nas-panel/modules/monitor	0.040s
ok  	nas-panel/modules/notifications	0.138s
ok  	nas-panel/modules/rclone	0.064s
ok  	nas-panel/modules/services	0.008s
?   	nas-panel/modules/storage	[no test files]
ok  	nas-panel/modules/system	1.393s
ok  	nas-panel/modules/tasks	0.633s
ok  	nas-panel/modules/triggers	1.216s
?   	nas-panel/modules/update	[no test files]
ok  	nas-panel/modules/users	0.956s
ok  	nas-panel/modules/vault	0.070s
ok  	nas-panel/modules/version	0.007s
```

全绿。

## 提交状态

```
$ git log --oneline -1 -- web/modules/apps/appsess.go
ad78170 fix(apps): 浏览器应用页后续请求 401——票据兑换种 Path 作用域签名会话 Cookie，反代三级会话判定 + 转发剥离 nas_app_sess 段

$ git show --stat ad78170
 web/main.go                      |   4 +
 web/modules/apps/appsess.go      | 174 +++++++++++++++++++++
 web/modules/apps/appsess_test.go | 327 +++++++++++++++++++++++++++++++++++++++
 web/modules/apps/proxy.go        |  73 +++++++--
 4 files changed, 567 insertions(+), 11 deletions(-)
```

commit message 与任务书要求逐字一致。涉及文件范围与交付物 1/2/3 完全对应，
未包含本报告文件（`TASK-REPORT.md` 未 git add，符合要求）。

提交之后仓库里还有后续的 docs 归档提交（`95417cc` `d7f7434` `27cf1f0`
`49f8b7d`），把本轮变更写进了 CHANGELOG / APP-SPEC / 产品手册并跟随
`v1.5.0-beta.2` 一起发布——这些是重启前会话里的后续工作，不属于本任务书
交付范围，这里仅作背景说明，未在本轮改动。

## 偏离申报

1. **运行目录**：任务书写「仓库根运行 `GOSUMDB=off go vet ./... && go test ./...`」，
   但 `go.mod` 位于 `web/`，仓库根没有 Go module（`nas/` 根目录混有
   `scripts/`、`docs/` 等非 Go 内容）。在仓库根直接跑 `go vet ./...` 报错
   `pattern ./...: directory prefix . does not contain main module or its
   selected dependencies`。按 AGENTS.md「常用命令」一节（`make test` 等价于
   `cd web && go test ./...`）的既有约定，改为在 `web/` 目录下执行，语义
   等价（覆盖同一个 module 的全部包），结果全绿。

2. **文件落位**：任务书建议「新文件 appsess.go」且给出倾向，实现采用了
   新文件而非追加进 `ticket.go`，与任务书倾向一致，非偏离，here 仅确认。

3. **本轮会话的性质**：由于中途服务器重启，本轮实际工作是「核对已完成
   实现是否与任务书要求一致 + 重新跑验证 + 补齐报告文件」，不是从零实现。
   复核过程中逐段比对了任务书的接口签名（`IssueAppSessCookie`、
   `verifyAppSessCookie`、`DeriveAppSessSecret`、`InitAppSessSecret`、
   `delAppSessCookie`、三级会话判定顺序、Cookie 属性）与现有代码，未发现
   不一致之处，故未做任何修改，直接补写本报告。

## 疑虑

- `appSessTTL` 定为 8 小时，任务书原文给的交付物 1 代码骨架里也是这个值，
  未见任务书正文对具体时长提出要求或异议，按骨架实现，无疑虑。
- 任务书要求「票据验证通过时追加 Set-Cookie」，现有实现里 `IssueAppSessCookie`
  失败（理论上只会是密钥未初始化）时选择静默跳过种 Cookie、不影响本次放行
  （见 proxy.go 注释）。这个容错分支任务书原文没有明确规定失败时的行为，
  实现选择了"不因为种 Cookie 失败而把已验证通过的票据请求判为 401"，判断
  这是合理默认，但在此申报供复核。
- 未发现任务书与代码现实冲突的符号或行为（`InitTicketSecret`、
  `ticketFallbackUser`、`common.RequestUsername`、`common.ValidTokenFromRequest`
  等任务书引用的既有符号在当前代码里都存在且签名匹配），因此本轮没有
  需要特别提请复核的"brief 与代码现实冲突"事项。
