# NAS 近期变更与当前状态

> 更新时间：2026-11-30
> 代码基线：`f91648f3a8dceba33cdcb522e525041ce6093f73`
> 分支：`master`，与 `origin/master` 同步
> 适用范围：2026-11-23 至 2026-11-30 的近期主线变更

## 1. 近期提交

| 提交 | 日期 | 主题 | 状态 |
|---|---|---|---|
| `f91648f` | 2026-11-30 | 新增全功能测试任务书与统一反馈模板 | 已推送 master |
| `4a681e1` | 2026-11-30 | Module SDK 与服务托管抽象 Phase 1 | 已推送 master |
| `c41e3ea` | 2026-11-27 | v1.5.0-beta.3 存储安全与降权建池修复说明 | 已推送 master；tag `v1.5.0-beta.3` |
| `a0fa65b` | 2026-11-27 | 新挂载池目录通过受限 sudo 创建 | 已合入 beta.3 |
| `6520dee` | 2026-11-27 | 存储安全加固合并 | 已合入 beta.3 |
| `54a7c00` | 2026-11-27 | 存储生命周期与不安全重置 fail-closed | 已合入 beta.3 |
| `ed1a359` | 2026-11-27 | 基座服务与 NAS 工作流加固文档 | 已合入 beta.3 |

应用平台主线的近期基线还包括 `v1.5.0-beta.1`/`beta.2`：托管应用、市场、外部应用、PG/Valkey/Mosquitto 基座服务、应用反代会话和 nas-photos 试点。详细历史见仓库 `CHANGELOG.md` 和 `docs/APP-SPEC.md`。

## 2. 存储安全与降权修复

本轮重点是把存储写操作从“能执行”收紧到“只能证明范围后执行”。

已落地：

- 存储池、共享目录、权限、配额、上传覆盖和跨文件系统复制的失败路径加固。
- 存储池删除增加设备身份核验、持久恢复记录、失败步骤保留和手工确认。
- 无法证明只操作本面板纳管池时，重置接口 fail-closed；当前 reset/reset-stream 会拒绝执行破坏性步骤。
- 降权面板通过受限 sudo 管理明确的 public/home 等目录，修复新挂载 XFS 池创建共享目录失败。
- Samba、rclone、FTP 输入校验、ACL/xattr 保留和 attr 依赖同步加固。
- 继续保留 LVM merge 和 RAID1 两套真实建池验收路径。

当前明确的产品语义：

- 低级 format/mount/unmount/mkdir 默认受 debug gate 保护，不应按普通用户可用功能验收。
- 共享创建和权限修改部分路径立即执行；共享删除走 pending operation，需要 apply 后才完成配置和目录删除。
- 跨文件系统移动在当前实现中可能复制后保留源，并提示人工核对，不能按“复制后自动删源”验收。
- 重置入口在不能证明纳管范围时必须拒绝，不能为了测试强行打开。

尚未完成的实机闭环：

- RAID 换盘失败、重建、scrub 和断电/重启恢复。
- 存储池导入在多 LV、配额、fstab 和配置同步失败时的完整行为。
- SMB/NFS/FTP/WebDAV/S3 客户端实际访问和跨协议权限边界。
- 真实 Chrome 页面逐项操作与 SSE 进度显示。

## 3. Module SDK 与服务托管 Phase 1

新增文档：

- `docs/MODULE-SDK.md`
- `docs/SERVICE-HOSTING.md`
- `docs/superpowers/specs/2026-11-30-module-sdk-service-hosting-design.md`
- `docs/superpowers/plans/2026-11-30-module-sdk-service-hosting.md`

新增代码：

- `common.LifecycleModule`：提供 Name、Init、Routes、Migrations、Health、Capabilities 生命周期。
- 保留原有 `common.Module` 单方法接口不变，避免存量模块和 mock 破坏。
- `WrapLegacy`：把旧的裸 `RegisterRoutes` 模块包装成新生命周期接口。
- `common.Registry`：统一注册、初始化、迁移安全门、路由、健康状态和能力声明。
- `common.ManagedService` 与 `common.ServiceRegistry`：为后台服务生命周期提供受限抽象。
- `web/modules/examplemodule`：示例模块和 fake/no-op 服务执行器。
- 示例模块已在 `web/main.go` 真实接线，并有鉴权 API smoke test。

安全边界：

- Phase 1 不允许任意 systemctl、任意 shell 或运行时拼接 unit 名。
- 示例 executor 对未实现安装/启用/禁用操作返回明确 unsupported 错误，不伪造成功。
- 服务名和模块名注册期校验；服务列表稳定排序。
- 迁移没有持久化版本机制时，只允许显式 NoOp migration，避免每次启动盲目重复执行。
- 初始化或迁移失败的 SDK 模块不暴露路由；存量模块仍采用旧启动策略，后续需要逐步统一。

Phase 1 的边界：

- 尚未迁移 diskmgmt、filemgmt、apps、base 等存量模块。
- 尚未把真实 PostgreSQL、Valkey、Mosquitto 控制面迁移到 ManagedService。
- 尚未提供生产态 ServiceExecutor，也未做真实 systemd 托管操作。
- 能力声明当前是静态声明，不是运行期权限强制。

## 4. 测试任务书与反馈规范

新增：`docs/test-execution-and-feedback.md`，共 46 个唯一测试项，供人工测试人员和 AI agent 使用。

覆盖：

- 安装、版本锚定、登录、首登改密、会话和 2FA。
- HTTPS、SSH、sysctl、防火墙、审计和降权特权边界。
- LVM/RAID 建池、扩容、换盘、导入、删池、重置和恢复。
- 共享、配额、SMB/NFS/FTP/WebDAV/S3、文件上传和回收站。
- 用户、服务、PG/Valkey/Mosquitto 基座。
- 应用中心、市场、外部应用、应用升级回滚和备份恢复。
- rclone、AI、任务、通知、主动建议和 Chrome UI。

统一反馈状态：`PASS`、`FAIL`、`BLOCKED`、`NOT RUN`、`N/A`。

每项反馈必须包含：

- ID、环境、版本和实际二进制 commit；
- 预期行为与实际行为；
- 脱敏日志、请求/响应、截图或系统状态证据；
- 缺陷编号或阻塞原因；
- 失败后的副作用、恢复状态和是否需要重测。

代码审查结论不能替代真机实测；没有授权、目标盘、备份或带外访问时必须标 BLOCKED。

## 5. 当前验证结果

在 `web/` 目录执行：

- `GOSUMDB=off go test ./... -count=1`：通过。
- `GOSUMDB=off go vet ./...`：通过。
- `GOSUMDB=off go build ./...`：通过。

在仓库根执行：

- `python3 scripts/check-i18n.py`：`zh-CN.json` 与 `en-US.json` 均 1532 keys，一致。
- `git diff --check`：通过。

这些是源码和自动化检查结果，不代表全部功能已完成 Debian 真机、协议客户端和 Chrome 验收。

## 6. 后续优先级

近期全功能审查发现以下项目应优先进入测试/修复队列：

1. OTA 升级特权边界是否能在脚本层绕过签名验证。
2. 2FA 重复 setup、状态文件损坏/不可读和禁用删除失败的行为。
3. 服务控制 API 的 HTTP 方法约束与核心服务保护。
4. apps/base 初始化失败后的路由暴露和错误反馈。
5. 基座服务停用/卸载时 StopUnit、DisableUnit 错误传播。
6. 配置恢复是否保留原服务启停状态，以及能否跨面板停止完成。
7. 数据备份 `rsync --delete` 的目标风险和备份范围。
8. 共享删除入队、改密多协议同步、RAID 换盘和存储导入的失败传播。
9. SSH/HTTPS 配置失败回滚、应用市场兼容性和摘要校验。
10. 更新 `docs/feature-operation-checklist.md`，消除与当前实现的漂移。

## 7. 当前仓库状态

- `master` 与 `origin/master` 同步到 `f91648f`。
- 当前文档记录不包含凭据、token、密码或连接串。
- 工作区原有未跟踪报告文件仍保留，未纳入本次近期变更文档。
