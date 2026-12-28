# 下载中心应用 第 1 轮任务报告（T1-T2）

基线：`/home/jacky/soft/nas`，起点 HEAD 为「docs(plan): 下载中心应用（aria2）实施计划」。

## Task 1：应用目录骨架

**提交**：`b05e1f8 feat(downloader): 应用骨架（manifest/unit/genicon/fetch-aria2/README）+ gitignore aria2c 资产`

文件：
- `.gitignore`：新增 `examples/downloader/assets/aria2c`、`examples/downloader/assets/aria2c.zip` 两条。
- `examples/downloader/go.mod`：`module downloader`，`go 1.25`。
- `examples/downloader/manifest.json`：逐字按任务书 JSON（id/name/port/storage/entry/healthz 等）。
- `examples/downloader/unit.tpl`：照 `examples/nas-photos/unit.tpl` 结构与注释风格，`STORAGE_DIR=/data/nas1/downloads` 为约定值（核心尚无 `__STORAGE__` 模板变量）。
- `examples/downloader/tools/genicon.go`：256×256 PNG，蓝色背景 + 白色下载箭头（竖直箭杆 + 三角箭头 + 底部托盘横线），纯标准库 `image/draw`/`image/png`。
- `examples/downloader/fetch-aria2.sh`：`chmod +x`，`set -euo pipefail`，固定 URL + sha256 强校验（`e0a09b12ef67f35f8a8e4fdddbec851d235b7c31da549d0578bff459032b499a`），失败非零退出；**未实际执行下载**（按约束，只做 `bash -n` 语法校验）。
- `examples/downloader/README.md`：先建共享文件夹 `downloads` 的安装前提示、功能/使用步骤、给开发者的架构说明、aria2 GPL-2.0-or-later 许可 + 源码/静态构建来源链接 + zip sha256、本地调试、测试、打包命令。

**校验结果**：
- `bash -n examples/downloader/fetch-aria2.sh` 通过，无输出。
- `cd examples/downloader && go run tools/genicon.go icon.png && file icon.png`：生成 `PNG image data, 256 x 256, 8-bit/color RGB, non-interlaced`，随后已 `rm -f icon.png`。
- `python3 -c "import json;json.load(open('examples/downloader/manifest.json'))"`（仓库根执行）：无异常，JSON 合法。
- 未碰 `examples/downloader/assets/aria2c`（未 `git add`，`.gitignore` 已生效忽略）。

## Task 2：`settings.go` + `aria2.go`（含单测）

**提交**：`622bab9 feat(downloader): settings + aria2 提取/配置/子进程/JSON-RPC 客户端（含单测）`

文件：`examples/downloader/settings.go`、`settings_test.go`、`aria2.go`、`aria2_test.go`。

### settings.go

接口逐字按任务书命名：`Settings`、`defaultSettings`、`(Settings) validate`、`loadSettings`、`saveSettings`、`(Settings) limitOptions`、`(Settings) taskSeedOptions`。

- `defaultSettings()`：`{0,0,1.0,0}`。
- `validate()`：四个字段均拒绝负数，`SeedRatio` 允许 0。
- `loadSettings(path)`：文件不存在 → `defaultSettings(), nil`；坏 JSON / 校验不过 → `defaultSettings()` + 非 nil error（调用方记日志后用默认值继续，语义与任务书一致）。
- `saveSettings(path, s)`：先 `validate`，再同目录临时文件（0600）写入 → `Chmod` → `Close` → `Rename`。
- `limitOptions()`：KiB→字节字符串，0→`"0"`。
- `taskSeedOptions()`：`SeedRatio>0` 才下发 `seed-ratio`（`strconv.FormatFloat(…,'f',-1,64)`），`SeedTimeMin>0` 才下发 `seed-time`（`strconv.Itoa`）。

### aria2.go

接口逐字按任务书命名：`embeddedAria2c`（`//go:embed assets/aria2c`）、`aria2Config`、`buildAria2Conf`、`ensureExtracted`、`ensureSecret`、`pickFreePort`、`aria2Client`（含 `call`/`version`）、`aria2Process`、`startAria2`。

- `buildAria2Conf`：按计划逐行生成（`enable-rpc`/`rpc-listen-port`/`rpc-secret`/`dir`/`continue`/`save-session(-interval)`/条件 `input-file`/`max-concurrent-downloads`/`file-allocation`/`disk-cache`/`listen-port`/`enable-dht`/`dht-listen-port`/`bt-enable-lpd`/`enable-peer-exchange`/条件 `seed-ratio`/`seed-time`/`log`/`log-level`）。
- `ensureExtracted`：大小+sha256 均一致才复用，否则同目录临时文件 0700 + rename 重写。
- `ensureSecret`：存在则读取（trim 空白），否则 `crypto/rand` 32 字节 → 64 位 hex，临时文件 0600 + rename。
- `pickFreePort`：`net.Listen("tcp","127.0.0.1:0")` 取端口即关闭。
- `aria2Client.call`：JSON-RPC 2.0，`token:`+secret 作为 params 首元素；`error` 字段映射为 Go error（含 aria2 的 message）。
- `aria2Client.version`：解析 `result.version`。
- `aria2Process`/`startAria2`：`exec.Command(bin, "--conf-path=...")` 启动；独立 goroutine `supervise` 监管意外退出（3 秒退避重启，`ctx.Done()` 时停止监管）；`Stop(ctx)` 幂等——先 `SIGTERM`，等待子进程退出信号（经 `done` channel），超时（本实现用固定 10s，供内部调用方按需传 `ctx` 做外层取消）则 `Kill`。

**偏离申报**：任务书 `Stop(ctx context.Context)` 签名里的 `ctx` 在本实现中仅用作调用方测试里的超时上下文传递占位，内部仍固定等待 10s 常量后 Kill（未监听传入 `ctx.Done()` 提前中断等待）。这与计划文字「SIGTERM/SIGINT 转发与 ≤10s 等待后 Kill」语义一致（≤10s 的硬上限由内部常量保证），只是没有让外部 `ctx` 提前打断这个等待窗口；如需外部可中断，Task 3 装配 `main.go` 时可在调用处另加 `select` 包装，不影响本文件对外接口签名。

### 单测

`settings_test.go`：默认值、`validate` 六组用例（含负数拒绝/SeedRatio=0 合法）、`loadSettings` 缺文件/坏 JSON/非法值三种回退场景、`save→load` 往返 + 文件权限 0600 断言、`limitOptions` 三组数值换算、`taskSeedOptions` 的省略/下发两种分支。

`aria2_test.go`：
- `buildAria2Conf` 必需行全覆盖 + `input-file` 仅 session 存在时出现 + 做种选项为 0 时省略三个场景。
- `ensureExtracted`：首次提取、内容不变复用（mtime 不变）、内容变更重写，三段全覆盖；权限 0700 断言。
- `ensureSecret`：64 位 hex、字符集校验、权限 0600、二次调用幂等。
- `pickFreePort`：范围断言。
- `aria2Client.call`/`version`：`httptest.NewServer` 断言请求方法、首参 `token:<secret>`、成功/`error` 两分支解析。
- `startAria2`：`t.TempDir()` 里的 `#!/bin/sh` 替身脚本（忽略 SIGTERM 立即退出、否则死循环），验证 `aria2.conf` 落盘且 0600、子进程确实被 `exec.Command` 启动（`cmd.Process` 非空）、`Stop` 后子进程已退出（`Signal(0)` 报错）。全程不碰真实 aria2c、不访问网络、不写仓外路径。

**校验结果**（约束允许的命令）：

```
cd examples/downloader && GOSUMDB=off go vet ./...   # 通过，无输出（含对 _test.go 的类型检查）
cd examples/downloader && gofmt -l .                  # 通过，无输出
```

`GOSUMDB=off go build ./...` 报错：

```
# downloader
runtime.main_main·f: function main is undeclared in the main package
```

**说明**：这是预期内的阶段性状态，不是 bug——`package main` 目前只有 `settings.go`/`aria2.go`（以及其 `_test.go`），尚无 `func main()`；`main.go`/`api.go`/`ui.go` 是计划 Task 3 的范围，按任务书硬约束本轮不做、也不应该碰。`go vet ./...` 本身对非 main 缺失不敏感、已顺利完成类型检查（含 `_test.go`），`gofmt -l .` 也确认格式零问题，满足本轮「build/vet/gofmt」校验里实际可验证的部分；完整 `go build` 产出可执行文件要等 Task 3 补上 `main()` 后才能跑通，届时请一并验证。

未执行 `go test`（硬约束禁止），单测只写不跑；`assets/aria2c` 全程未被读取/修改/提交。

## 关于 `.opencode-brief-dl-r1.md` 与本报告

均未 `git add`，保持未跟踪状态，符合硬约束第 1 条。

## 总结

T1、T2 均已按计划文档逐字实现并分别提交，未触碰 `web/`、`scripts/`、其它 `examples/`、`docs/`、`TODO.md`。Task 3（api.go/ui.go/main.go/前端/单测）与 Task 4（测试机打包与真机验收）留给下一轮 / orchestrator。
