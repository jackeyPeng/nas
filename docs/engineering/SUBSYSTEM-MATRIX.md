# 子系统矩阵

> 第一期（P0）治理文档，本轮新增。数据来源：`web/modules/` 实际目录列表、`web/common/` 实际文件列表、`web/arch_boundary_test.go` 的 `allowedModuleDeps`/`coreModules`/`restrictedConsumers`（机器强制，截至本文档撰写时的真实内容，非人工记忆）。
> 依赖方向一律指"谁 import 谁"；箭头 `A → B` 表示 `A` import `B`，即 `A` 依赖 `B`。

## 1. 分层总览

```
web/common/           —— 横切能力层（auth/sudo/logger/eventbus/registry/service/totp/validate/quota/...）
       ↑ 被所有模块依赖，不反向依赖任何 modules/*
web/modules/<28个目录> —— 业务域层，模块间依赖受 allowedModuleDeps 白名单约束
       ↑
web/main.go            —— 接线层，注册路由，不被任何模块依赖
       ↑
scripts/、configs/     —— 部署运维层，操作 systemd/磁盘/网络
```

`web/common/` 当前文件（非测试）：`audit_ctx.go, auth.go, common.go, cron.go, dirsize.go, disklock.go, eventbus.go, logger.go, loginlimit.go, module.go, quota.go, registry.go, secret.go, service.go, services.go, sqlite.go, sudo.go, systemd.go, totp.go, validate.go, versions.go`。

注意 `service.go`（单数，`ManagedService`/`ServiceRegistry`，模块生命周期 SDK 的服务托管抽象）与 `services.go`（复数，`AllowedManagedServices()`，systemctl 白名单校验）是两个不同概念，不合并、不互相调用（见 `docs/MODULE-SDK.md`/`docs/SERVICE-HOSTING.md`）。

## 2. 子系统明细表

| 子系统（目录） | 职责 | 允许的跨模块依赖（白名单） | 主要数据目录 | 主要风险 | 验证层级 |
|---|---|---|---|---|---|
| `common/` | 横切能力：鉴权、sudo 调用、日志、事件总线、模块/服务注册表、TOTP、输入校验、配额、磁盘锁 | 无（恒允许被依赖，不依赖 modules/*） | — | sudo 调用边界、TOTP 失败开放、secret 管理 | 单元测试 + `TestArchBoundaries` |
| `storage` | 存储池总览、物理盘/SMART | 无跨模块依赖 | `/data/*` | 旧建池路径校验不足 | 单元 + Debian13 真机（STO-01~07） |
| `diskmgmt` | 建池、扩容、RAID 维护、删池 | `system`（注册表刷新） | `/data/*` | RAID 换盘失败恢复现场缺失 | Debian13 真机 + 故障注入（STO-02~06） |
| `filemgmt` | 文件浏览/上传/下载/回收站/权限修复 | `diskmgmt` | 共享目录、池根路径、回收站 | 路径逃逸、跨文件系统移动语义 | 单元 + 真机（FILE-01~04） |
| `users` | 用户/组管理、密码、服务开关 | `diskmgmt` | 系统账户、home 目录 | 密码多协议同步不一致（USR-01） | 真机 + 协议客户端 |
| `firewall` | 防火墙规则读写 | 无 | ufw 规则 | 规则生效与实际访问断通不一致 | Debian13 真机（SEC-03） |
| `system` | 系统配置（主机名/时区/sysctl）、注册表刷新、健康项聚合 | 无跨模块依赖（被多个模块依赖） | 系统配置文件 | SSH/HTTPS 写入/重启失败传播不准确（SEC-02） | 真机（SEC-02） |
| `config` | HTTP/HTTPS/SSH 证书与配置 | 无 | `/etc/nas` 等 | 证书写入/重启失败、恢复重新启用协议 | 真机（SEC-01） |
| `services` | systemd 服务列表/日志/启停、核心服务保护 | `dashboard` | — | GET 触发状态改变、HTTP 方法误用（SVC-01） | 真机 + API 方法测试 |
| `base` | 基座服务（PostgreSQL/Valkey/Mosquitto）托管 | `system`（健康轮询） | `/var/lib/<svc>` | 初始化失败、卸载是否真正移除软件包/数据（SVC-02） | 真机（SVC-02） |
| `apps` | 应用平台：签名校验、安装/升级/卸载、市场 | `version, system, base` | `/var/lib/nas/apps/<id>`、`/var/lib/nas/apps-data/<id>` | OTA/应用签名验证边界、市场兼容性与摘要校验（APP-01~04） | 真机 + 签名测试（APP-01~04, UPD-02） |
| `backup` | 配置备份/恢复、数据备份（rsync） | 无 | `/opt/nas/backups` | `rsync --delete` 覆盖范围、恢复跨重启未完成（BAK-01~03） | 真机故障注入 |
| `update` | 面板自升级、OTA | `version` | — | 特权签名验证绕过、升级失败回滚（UPD-01~02） | 真机 + 特权边界测试 |
| `rclone` | 远端对象存储同步任务 | 无 | 远端/本地同步目标 | 任务中断恢复、凭据脱敏（SYNC-01） | 真机 |
| `monitor` | 监控指标、连接状态 | `dashboard` | — | 展示与真实系统状态不一致 | 真机交叉核对（SYS-01） |
| `health` | 健康聚合 | `dashboard` | — | 不可用设备伪装为健康 | 真机交叉核对（SYS-01） |
| `diagnostics` | 诊断历史 | 无 | — | — | 单元 + 真机 |
| `logs` | 日志查询/清理 | 无 | — | 日志清理影响审计留痕 | 真机（SYS-02） |
| `events` | 事件/告警 | 无 | — | 告警去重逻辑 | 单元 + 真机（SYS-02） |
| `notifications` | 通知收件箱（叶子模块） | 无跨模块依赖；**只允许被 `triggers` 依赖**（`restrictedConsumers`） | — | 不得反向依赖任何业务模块 | 单元 + `TestArchBoundaries` |
| `hardware` | 硬件档案 | 无 | — | — | 真机 |
| `version` | 版本信息 | 无跨模块依赖（被 `apps`/`update` 依赖） | — | 版本/commit 与二进制不一致（见测试任务书 §3） | 单元 |
| `vault` | 密钥/凭据保管（v2） | 无 | — | secret 泄露、脱敏不足 | 单元 + 安全审查 |
| `dashboard` | 仪表盘聚合展示 | 无跨模块依赖（被 `health/monitor/services` 依赖） | — | — | 真机（SYS-01） |
| `ai` | AI 助手、模型调用 | `diagnostics, diskmgmt, firewall, logs, monitor, system, users, tasks` | — | 写操作确认门被绕过、敏感数据外泄（AI-01~03） | 单元 + 确认门测试 |
| `tasks` | 任务引擎 | `filemgmt`；**禁止依赖 `ai`（任何文件，含测试）** | — | 任务异常中断恢复、累计计数错误 | 单元（含规则 2 机器强制） |
| `triggers` | 规则触发、周报 | `tasks, ai, diskmgmt, notifications, health` | — | 事件风暴、误触发 | 单元 + 集成 |
| `examplemodule` | Module SDK 演示（非生产） | 无跨模块依赖 | 无（fake executor，无真实服务） | 被误认为"真实服务已托管" | 单元（APP-06 核验） |
| `scripts/` | 部署运维脚本 | — | 全系统 | 破坏性操作授权缺失 | shellcheck + 真机 + issue 授权 |

## 3. 显式禁止的反向依赖

机器强制，来源 `web/arch_boundary_test.go`：

1. **核心模块不得反向依赖 `ai`/`tasks`/`triggers`**。核心模块集合：`diskmgmt, users, firewall, monitor, diagnostics, logs, system, filemgmt, vault, rclone, events, hardware, update, storage, version, dashboard`。理由：防止把核心模块绑死在 agent 层，保证核心功能可以不依赖 AI/任务/触发器单独演进和测试。
2. **`tasks` 不得依赖 `ai`（含测试文件）**。理由：任务引擎必须可独立于模型测试，这是比规则 1 更严格的硬约束（规则 1 只管非测试文件，规则 2 连测试文件都不放过）。
3. **`notifications` 只能被 `triggers` 依赖**。理由：`notifications` 是零上游依赖的叶子模块，任何其他模块直接 import 它都会破坏"通知是纯收件箱"的设计意图；`triggers` 直接依赖是已拍板的例外（绕过事件总线是为了避免把整份报告 JSON 塞进事件参数）。
4. **任何模块的跨模块依赖都必须出现在 `allowedModuleDeps` 白名单中**，新增依赖 = 必须改白名单 = 必须过 review，不能通过先 import 再补白名单的方式规避审查顺序。

验证命令（任何涉及模块间依赖变化的 PR 必须跑绿）：

```bash
cd web && go test . -run TestArchBoundaries -v -count=1
```

## 4. 子系统新增/变更的默认动作

新增一个 `web/modules/<name>/` 子系统时：

1. 评估是否需要跨模块依赖；如需要，先在 PR 中提出 `allowedModuleDeps` 白名单变更并说明理由（参照现有条目的注释风格，如 `diskmgmt: {"system"} // beta.41 注册表自动刷新...有意依赖`）。
2. 若新模块属于"安全/特权敏感"类（涉及 sudo、磁盘、防火墙、签名），默认归类为 §6 变更分级中的 M3，需要 Gitee issue 授权与真机验证。
3. 补充本表一行，更新职责、依赖、数据目录、风险、验证层级。
4. 不默认加入 `coreModules`（除非该模块确实承担核心存储/用户/系统职责且需要防止被 agent 层反向依赖）。
