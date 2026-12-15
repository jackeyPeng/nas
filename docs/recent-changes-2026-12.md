# NAS 近期变更与当前状态（2026-12）

> 更新时间：2026-12-15
> 代码基线：`5a31a88`（本文档提交前）
> 分支：`master`，与 `origin/master` 同步
> 适用范围：2026-12-01 至 2026-12-15

## 1. 三条主线

| 主线 | 提交 | 状态 |
|---|---|---|
| 存储/共享安全加固（batch1、batch2、降权回收站路径） | `948f0cc`、`546418f`、`24b6719` | 源码加固 + 单测完成；真机验收待授权 |
| 应用平台 Provider/Runtime 重构 Task 1–3 | `655afb7`、`6b63c57`、`ae1d65d` | 领域类型 / Provider-Runtime 契约与注册表 / operation+grant 的 SQLite schema 已落地；未接主流程 |
| P1 质量门禁落地与门禁清零 | `528adba`、`01a4cea`、`ecbff29`、`777f14c`、`99903a2`、`5a31a88` | 门禁可执行且全绿 |

## 2. 存储与共享安全加固

本轮把存储写路径从"能执行"进一步收紧到"能证明范围才执行"：

- 存储池删除增加设备身份核验、持久恢复记录、失败步骤保留与手工确认；无法证明纳管范围时重置入口 fail-closed。
- 存储池导入、扩容、换盘（RAID 替换）的失败传播与前置校验加固，配套单测覆盖失败分支。
- 降权面板（面板以非 root 用户运行）通过受限 sudo 创建池内回收站目录。
- 共享/配额/fstab 同步路径的错误传播与并发保护补齐。

尚未闭环（真机验收，需授权）：RAID 换盘失败与重建、scrub、断电恢复；多 LV 导入在配额/fstab/配置同步失败时的完整行为；SMB/NFS/FTP/WebDAV/S3 客户端访问与跨协议权限边界；真实 Chrome 页面逐项操作与 SSE 进度。

## 3. 应用平台 Provider/Runtime 重构

设计文档 `docs/superpowers/specs/2026-12-11-app-provider-runtime-design.md` 与实施计划 `docs/plans/2026-12-11-app-provider-runtime-implementation.md` 定义 11 个 Task，已完成前 3 个：

- Task 1：`web/modules/apps/platform/types.go` — Provider/Runtime/ApplicationSpec/授权/结果/错误类型，未知枚举不映射默认值，错误文本不含 secret。
- Task 2：`interfaces.go` + `registry.go` — Provider 与 Runtime 独立注册、组合 allowlist 显式声明、Runtime 只接收已授权应用。
- Task 3：`schema.go` — `app_operations` / `app_grants` 两张表与迁移，`apps/registry.go` 打开库时执行迁移。

边界：尚未把托管包安装、市场、外部应用迁移到 Orchestrator（Task 4–11）；platform 包未接 `main.go`；不实现 OCI；wrapper 仅契约不注册。

## 4. P1 质量门禁

`docs/engineering/TEST-GATES.md` 的规则已落成可执行目标：

- `make verify-local`：go test / go vet / go build / 架构边界测试 / i18n 一致性 / apt 依赖静态断言，六项严格串联。
- `make check-format`：`gofmt -l`，只读不改文件。
- `make check-shell`：`shellcheck scripts/*.sh`，缺工具视为失败，不静默跳过。
- `docs/engineering/QUALITY-GATES-OPERATIONS.md` 记录本地基线、变更等级与证据要求。
- `.github` issue/PR 模板与 CI 工作流同步改造。

门禁零清的实做：

- 全仓 `gofmt`（18 个文件）使 `check-format` 通过。
- `shellcheck` 从 51 条告警清到 0（本地 0.11.0 与测试机 0.10.0 两套版本都为 0），过程修掉两处安全相关的行为回归：rclone 安装失败被管道退出码吞掉、旧内核计数出现 `"0\n0"` 使清理分支静默失效。
- 测试密闭性：脚本调用路径改为可注入 seam（备份脚本、home ACL 脚本），filemgmt 夹具不再预建写死的 home 目录，权限断言不再写死 uid/gid，diskmgmt 池删除闸门用例不再假设宿主"没有真实池"。修复前在已部署面板的测试机上跑 `go test` 会真调用备份脚本并把真实共享数据 rsync 到临时目录。

## 5. 当前验证结果

在两台测试机（非 root、面板已部署）执行：

- `go build ./...`、`go vet ./...`、`go test ./... -count=1`：两机均通过，30 个包全 ok、无 FAIL。
- `shellcheck scripts/*.sh`：0.11.0 与 0.10.0 均零输出。
- `gofmt -l`：无差异。
- `python3 scripts/check-i18n.py`：zh-CN / en-US 均 1532 keys，一致。

这些是可移植的自动化证据；不代表 Debian 真机、协议客户端与 Chrome 端到端验收已完成。

## 6. 仓库整理

- 移除 6 个已合并的历史 worktree 与 2 个遗留的 agent 工作树，删除 12 个已合并本地分支、7 个已合并远端分支。
- 散落在各 worktree 与仓库根的 6 份 agent 任务报告归入 `docs/opencode/<日期-主题>/`。
- 删除两份 refurbished 前的全量旧备份目录（其 git 历史含清洗前的凭据信息）与根目录旧版产品手册副本。

## 7. 当前风险与待办

1. 生产机仍运行旧版本（缺少应用平台与存储安全修复），升级需单独排期与窗口。
2. ~~生产 NAS 上面板二进制为无版本注入的裸构建（`display_version=dev`），不可追溯~~ —— 已于 2026-12-15 重构建并部署为 `v1.5.0-beta.4-dev`（commit `5a31a88`），旧二进制保留为 `nas-panel.bak-20261215` 可回滚；该机原先由 root 手工以 `--version` 参数启动进程（非 systemd），现已改回 `systemctl` 托管。注意：本次构建未注入 `APP_TRUSTED_PUBKEY`（该环境无此配置），应用安装/升级保持 fail-closed。
3. 存储与共享的真机验收仍缺授权，源码层加固不能替代验收证据。
4. 风险登记册中 2FA 失败开放、重复 setup、服务接口未校验 HTTP 方法等条目仍是"源码审查发现、未运行复现"。
5. Provider/Runtime 剩 8 个 Task；Module SDK Phase 2（存量模块迁移）未启动。
6. 本文档之外的 KB 同步：TODO、CHANGELOG 与设计文档已随本轮同步，后续变更需按 KB-SYNC 规范继续。

## 8. 发布与官网（2026-12-15）

- `v1.5.0-beta.3` 已补发到发布通道：`get.z1.sale/control/latest-{amd64,arm64}.json` 均为 `v1.5.0-beta.3`，manifest 内 sha256 与上传的裸二进制一致，release tarball 可下载（amd64 6.5MB / arm64 6.0MB），`control/nas-panel.latest` 同步更新。构建在测试机按 tag `v1.5.0-beta.3`（`c41e3ea`）执行，签名用 `OTA_SIGN_KEY`，**未配置 `APP_TRUSTED_PUBKEY`**，因此该版本的托管应用安装/升级仍 fail-closed。
- 官网内容已对齐并推送（仓库 `nas-website@75466ab`）：面板模块数 14/15 → 21（features 表补 6 行：文件管理/事件中心/任务中心/通知中心/凭证保险箱/健康中心），系统注册表 46 → 41 项，版本历史（下载页 + 关于页，中英）补 `v1.5.0-beta.3` 行并保持最近 5 版，dist 已重建。
- `www.z1.sale` 线上已生效（人工发布 `nas-website@75466ab` 的 dist）：首页/features 显示 21 个模块（表补 6 行）、download/about 中英四页含 `v1.5.0-beta.3` 行且保持最近 5 版、注册表口径 41 项；新 hash 静态资源返回 200。线上站点由 Cloudflare Pages/Workers 托管（不是 `www-z1-sale` 桶），发布方式沿用人工发布，仓库内 `dist` 即发布源。