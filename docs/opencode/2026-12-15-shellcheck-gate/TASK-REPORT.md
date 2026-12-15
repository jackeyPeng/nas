# ShellCheck 门禁清零 — 执行报告

> 2026-12-15。任务来源：P1 质量门禁落地后 `make check-shell` 在 master 上为红（48 条 → 实计 51 条 finding，含 warning 与 note）。

## 执行方式

- 编码由 opencode（gpt-5.6-terra）在本机仓库完成，只允许改 `scripts/*.sh`，只允许静态验证（shellcheck / bash -n / make check-shell），禁执行任何项目脚本、禁 sudo、禁读写 `/etc`、`/data`、`/opt/nas`。
- 该轮改动落地后**未提交、未写报告即退出**（exit 0 无 report），由 parent 复核 diff、补两处行为回归修复后提交。

## 处理结果（按 SC 编号汇总）

| 编号 | 条数 | 处理方式 |
|---|---|---|
| SC2155 | 13 | 拆成 `local x` + `x=$(...)`（monitor.sh 为主） |
| SC2034 | 11 | 全仓 grep 确认无人引用后删除死变量（`i`/`RED`/`TOTAL_FREED`/`SOFT`/`CLOUDFLARE_ID`/`GOARCH`(setup.sh)/`JSON_MODE`/`CPU_USAGE`/`CYAN`/`BUCKET_WEB`） |
| SC2086 | 7 | 加引号；`rm -rf "$dir"/*` 改 `${dir:?}` 形式 |
| SC2162 | 6 | `read -r` |
| SC2012 | 5 | 计数/排序改 `find -printf`（保持"保留最近 3 个"语义）；`ls -lh`/`ls -lht` 的人类可读列无法等价替代，行级 disable + 理由 |
| SC2115 | 3 | 上游有非空校验的两处加 disable + 理由；`nas-app-provision.sh`/`disk-cleanup.sh` 改 `${var:?}` |
| SC2024 | 3 | `sudo cmd > file` 改 `cmd \| sudo tee file` |
| SC1090 | 3 | 加 `# shellcheck source=/dev/null` |
| SC2028 / SC2059 / SC2126 / SC2015 / SC2002 | 各 1–5 | print f/markdown→printf、`%s` 格式化、`grep -c`、`A && B \|\| true` 改显式 if、`cat file \| awk` 改 `awk file` |

## parent 复核发现并修复的两处行为回归

1. **setup.sh rclone 安装失败被静默吞掉**（SC2024 修法的副作用）：`if sudo dpkg -i ... 2>&1 | sudo tee log; then` 取的是管道末端 `tee` 的退出码，而 setup.sh 没有 `pipefail` → 判定恒真，安装失败不再走错误分支。改为显式取 `PIPESTATUS[0]`（已用纯 shell 内建用例验证 fail→1 / ok→0）。
2. **disk-cleanup.sh 旧内核计数出现 "0\n0"**：`grep -vc pat || echo 0` 在无匹配时 grep 已输出 `0` 且退出码 1，`echo 0` 再追加一个 → 后续 `[[ -gt ]]` 整数比较报错，旧内核清理分支静默失效。改为 `|| true` 保退出码 + `${OLD_KERNELS:-0}` 兜底（已验证零匹配得 `[0]`、单匹配得 `[1]`）。

## 验证证据（两套 shellcheck 版本都过）

- 本机 shellcheck 0.11.0：`shellcheck scripts/*.sh` 无输出、退出码 0
- 测试机 10.216.10.57 shellcheck 0.10.0（apt）：同样无输出、退出码 0
  —— 0.10.0 额外报 7 条（SC2015×5 / SC2002×2，0.11 不报），已一并修掉，避免 CI 与开发机版本差异导致门禁抖动
- `bash -n` 覆盖全部 `scripts/*.sh`：无语法错误
- `make check-shell` → `✓ Shell 检查通过`；`make check-format` → `✓ gofmt 无差异`

## 遗留

- `scripts/system-health.sh` 头部用法仍写 `[--json]`，但该 flag 从未实现（原 `JSON_MODE` 是死变量，本轮已删）。属既有文档/实现漂移，未在本轮改动范围内扩大修复。
- 全部改动均为静态可达证据：脚本行为等价性靠 diff 逐行复核，**未在真机执行**（开发机禁止跑项目脚本；脚本行为验证需在测试机上按验收流程单独安排）。