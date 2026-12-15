# P1 质量门禁落地报告

## 状态

本轮只落地流程和质量门禁，没有修改 `web/`、`scripts/` 业务代码或部署配置。当前工作区分支为 `p1/quality-gates`，尚未提交或推送。

P1 文件已完成：

- `.github/PULL_REQUEST_TEMPLATE.md`
- `.github/ISSUE_TEMPLATE/bug_report.md`
- `.github/ISSUE_TEMPLATE/feature_request.md`
- `.github/workflows/ci.yml`
- `Makefile`
- `docs/engineering/QUALITY-GATES-OPERATIONS.md`
- `TASK-REPORT-P1.md`

## 变更内容

- PR 模板要求填写 M0-M3 变更级别、Intent、Issue、子系统依赖、测试 ID、证据、环境要求、回滚、文档/KB 和敏感信息检查。
- Bug 和 Feature Issue 模板增加目标、范围边界、验收标准、精确版本、风险、复现/验证、回滚和停止条件。
- Makefile 新增 `verify-local`、`check-format`、`check-shell`；`lint-all` 改为严格包含 ShellCheck 和 apt 依赖检查；格式检查只读，不自动修改文件。
- GitHub CI 的 push 和 pull request 目标分支改为 `master`，新增 Go 1.25 严格 verify job，显式安装 `shellcheck` 和 Python 后执行严格门禁；原单测、lint、覆盖率和跨平台构建保留。
- 新增 `docs/engineering/QUALITY-GATES-OPERATIONS.md`，说明本地/CI 门禁、M0-M3、真实环境验收、证据和 BLOCKED/NOT RUN 判定。

## 实际验证结果

以下命令均在仓库根目录执行；退出码是本轮真实结果。

| 命令 | 退出码 | 结果 |
|---|---:|---|
| `make verify-local` | 0 | 通过：go test、go vet、go build、架构边界测试、i18n、apt 依赖检查均通过 |
| `make check-format` | 2 | 失败：发现 18 个已有未通过 gofmt 的 Go 文件，未由本轮修改 |
| `make check-shell` | 2 | 失败：ShellCheck 报告既有 warning/info，未由本轮修改 |
| `make build` | 0 | 通过 |
| `make lint` | 0 | 通过；当前环境未安装 golangci-lint，按兼容规则使用 go vet |
| `make test` | 0 | 通过；所有 Go 测试包通过，部分测试按项目既有逻辑 skip |
| `git diff --check` | 0 | 通过 |

`make check-format` 报出的 18 个文件包括：

```text
common/loginlimit_test.go
common/secret_test.go
common/sudo.go
main_audit_test.go
modules/ai/agent.go
modules/ai/llm_test.go
modules/ai/store.go
modules/apps/appdirentry_test.go
modules/apps/lifecycle_base_test.go
modules/base/executor_test.go
modules/base/health_test.go
modules/config/config_test.go
modules/diskmgmt/export_test.go
modules/diskmgmt/overview.go
modules/diskmgmt/pool_create_test.go
modules/diskmgmt/pool_test.go
modules/triggers/report_test.go
modules/triggers/triggers.go
```

ShellCheck 失败包含 SC2034、SC2012、SC2162、SC2086、SC2115、SC2155、SC2024、SC1090 等既有告警/提示，涉及多个已有脚本。没有在本轮通过关闭规则、忽略文件或修改业务脚本来掩盖失败。

## 判定

- 本地功能/编译基线：通过。
- 严格格式门禁：未通过，原因是历史格式债务。
- 严格 Shell 门禁：未通过，原因是历史 ShellCheck 债务。
- P1 流程文件本身：已落地，但质量门禁体系暂不能报告为“全绿”。
- CI 严格 verify job 会如实暴露上述失败；这是预期的门禁行为，同时意味着后续需要单独创建质量债务 issue，分批清理 18 个 gofmt 文件和 ShellCheck 告警。

## 范围和未完成项

本轮没有：

- 修复 OTA、2FA、服务 API、备份恢复、存储或应用平台风险；
- 修改 Go、JavaScript、Shell 业务代码；
- 在 Debian 13 真机执行服务、磁盘、防火墙、协议或升级操作；
- 执行 Chrome、SMB/NFS/FTP/WebDAV/S3 或故障注入验收；
- 提交或推送代码。

后续应创建独立 issue：

1. 清理并验证 18 个 Go 文件的 gofmt 债务。
2. 分批修复 ShellCheck 告警，逐脚本回归部署/备份/升级行为。
3. 在这些门禁变绿后，再开始 RISK-001/002/003/004/011 的 M3 风险验证。

## 证据

- 本轮工作区 diff：`git diff`。
- 格式检查输出：`make check-format`。
- ShellCheck 输出：`make check-shell`。
- 全量测试输出：`make test`；完整输出由执行环境保存，最终结果为退出码 0。
- 所有命令均未输出密码、token、私钥或连接串。
