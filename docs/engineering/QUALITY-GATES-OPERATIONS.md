# P1 质量门禁操作手册

## 目的

本手册把 `docs/engineering/TEST-GATES.md` 的规则落实为本地命令、CI 检查和功能验收。它只证明被执行的门禁，不替代 Debian 13 真机、Chrome、协议客户端或故障注入测试。任何没有实际命令输出或脱敏运行证据的“通过”都无效。

## 本地基线

在仓库根目录执行：

```bash
make verify-local
make check-format
make check-shell
```

`make verify-local` 严格执行六项：

1. `cd web && go test ./... -count=1`
2. `cd web && go vet ./...`
3. `cd web && go build ./...`
4. `cd web && go test . -run '^TestArchBoundaries$' -count=1`
5. `python3 scripts/check-i18n.py`
6. `python3 scripts/check-apt-deps.py`

`verify-local` 不会执行 gofmt、shellcheck 或任何格式化操作。`make check-format` 只运行 `gofmt -l` 并在存在差异时失败，不会修改文件。`make check-shell` 必须找到 `shellcheck`，然后检查 `scripts/*.sh`；缺少工具或出现 warning/error 均视为失败。CI 先安装 shellcheck，再运行同样的严格目标。开发机缺工具不能记为通过。

兼容目标仍保留：`make test`、`make lint`、`make build`、`make fmt`、`make fmt-all`。其中 fmt 目标允许开发者主动格式化；合入门禁使用只读的 `check-format`。

## 变更等级

- M0：纯文档、注释或不影响执行的元数据。需要 diff 检查；前端文案仍需 i18n 检查。
- M1：新增不改变既有行为的代码、测试、模块 SDK 或只读功能。需要完整本地基线和相关单测。
- M2：修改现有行为、API、数据格式、协议配置或用户权限。需要本地基线、相关测试 ID、错误路径和必要的 Chrome/协议验证。
- M3：认证、签名、root/sudo、磁盘、RAID、文件系统、防火墙、备份恢复、OTA、服务生命周期或数据目录变更。必须有 Gitee issue、回滚方案、Debian 13 隔离环境证据；没有条件时标 BLOCKED，不得降低等级。

触达多个子系统时取最高等级。风险登记册中未复现风险对应路径的改动，按 M3 处理，直到风险被验证关闭或修复回归完成。

## 功能门禁

按改动触达范围，从 `docs/test-execution-and-feedback.md` 取测试 ID 并集。认证使用 `AUTH-01/02`，系统安全使用 `SEC-01~05`，存储使用 `STO-01~09`，文件使用 `FILE-01~04`，协议使用 `PROTO-01`，用户和服务使用 `USR-01`、`SVC-01/02`，应用使用 `APP-01~06`，备份使用 `BAK-01~03`，升级使用 `UPD-01/02`，同步使用 `SYNC-01`，AI 使用 `AI-01~03`，前端使用 `UI-01/02`。实际选择以 `TEST-GATES.md` 矩阵为准。

代码测试通过不等于系统功能通过。磁盘、协议、systemd、sudo、证书、备份和升级必须对照真实系统状态；API 200 不足以证明 UI 或副作用正确。Chrome 测试要记录控制台、网络请求、截图和中英文状态；协议测试要记录客户端、账号、共享、读写结果和服务监听状态。

## 状态和证据

每个 ID 只能是 `PASS`、`FAIL`、`BLOCKED`、`NOT RUN` 或 `N/A`。

- PASS：执行完成，预期和实际一致，有可追溯证据。
- FAIL：实际行为不符合预期，必须创建缺陷并保留现场。
- BLOCKED：环境、授权、设备、签名材料或带外条件不足，不能执行。
- NOT RUN：已分配但尚未执行。
- N/A：确实不适用，必须说明适用性依据。

`BLOCKED` 和 `NOT RUN` 都不等于 PASS。M2/M3 变更存在必需的 BLOCKED、NOT RUN 或 FAIL 时，不得宣称已验证、合入或发布。不能用 N/A 掩盖缺环境。报告必须包含 commit、二进制版本、系统版本、步骤、预期/实际、状态码或系统状态、脱敏日志/截图路径、清理状态和重测条件。

## CI 规则

GitHub workflow `.github/workflows/ci.yml` 的 push 和 pull request 目标为 `master`。verify job 使用 Go 1.25，安装 `shellcheck` 和 Python，再执行 `make verify-local`、`make check-format`、`make check-shell`。单测、静态检查和跨平台构建仍保留；任一 job 失败即不能把 CI 视为绿色。Gitee 的实际 CI 若使用另一配置，也必须达到同等门禁，差异需记录。

## 失败处理

先停止可能造成数据损失或扩大暴露面的操作，记录现场，不反复重跑破坏性步骤。源码失败先判断是产品缺陷、测试夹具错误、环境阻塞还是文档漂移；不要直接修改预期让测试变绿。M3 缺陷必须关联 issue，写明影响、复现频率、回滚和停止条件。修复后重新执行原测试 ID 和整条回归路径，更新 `docs/engineering/RISK-REGISTER.md`，必要时同步 KB。

## 真实环境门禁

Debian 13 真机用于 systemd、sudo、磁盘、LVM、RAID、SMART、UFW、协议和部署脚本。磁盘和恢复只在已授权可销毁环境进行，先记录设备身份、快照、挂载和回滚点。Chrome 用于 UI-01；SMB/NFS/FTP/WebDAV/S3 用于 PROTO-01；故障注入用于换盘、服务失败、队列失败、升级回滚和备份恢复。没有目标盘、备份、带外访问或签名材料时必须 BLOCKED。

## 完成定义

合入前必须能从 PR 找到变更等级、issue、Intent、测试 ID、每项结果、命令退出码、证据、回滚方案和文档/KB 判断。发布前还必须有版本与制品一致性、签名校验、升级/回滚和必要的灾备证据。不能用“全部正常”代替逐项记录。
