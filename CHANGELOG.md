# NAS 项目变更日志

## [未发布]

（暂无）

## 2026-12-28 - v1.5.0-beta.4 双档位 + 应用平台增强 + 下载中心

- feat(edition): 双档位统一为 `NAS_EDITION=nas|hub`（纯 NAS 版 / 家庭数字中心版，旧值 home/server 兼容）；纯 NAS 版不注册应用与基座路由（API 404）；`/api/version` 返回 edition
- feat(apps-platform): Provider/Runtime/Orchestrator 状态机与操作持久化；应用 storage 命中共享文件夹时走 POSIX ACL 授权（不改属主、SMB 双向可读，卸载撤销），托管共享统一 inherit acls
- feat(downloader): 下载中心应用 1.0.0（aria2 内核）——磁力/HTTP/种子任务、任务控制、全局限速与时段限速、做种策略、重启续传、amd64/arm64 打包
- feat(module-registry): LifecycleModule 元数据 + `GET /api/modules`，首批 version/hardware/health/vault 迁移
- fix(filemgmt): 回收站嵌套路径恢复残留目录属主修复；fix(scripts): mkapp 交叉打包按宿主架构生成 icon/签名
- test: 回收站 / ACL / 下载中心真机验收；测试进程禁真实 sudo/宿主写

## 2026-11-27 - v1.5.0-beta.3 存储安全与降权建池修复

- fix(storage): 存储池、目录、权限、配额、上传覆盖和跨文件系统复制失败路径加固；不安全重置入口 fail-closed，避免无法证明纳管范围时执行磁盘破坏操作
- fix(storage): 删池恢复记录持久化、设备身份核验、失败步骤保留与手工确认；共享配置和 pending 操作错误正确传播
- fix(storage): 降权面板通过 sudo 仅管理明确的 public/home 等目录，修复新挂载 XFS 池无法创建共享目录的问题
- fix(security): Samba/rclone/FTP 用户输入校验、ACL/xattr 覆盖保留、attr 安装依赖和中英文前端提示同步
- test: Debian 13 测试机完成 LVM merge 与 RAID1 建池验收，重置接口验证为 fail-closed

---

## 2026-11-25 - v1.5.0-beta.2 应用平台 M2/M3（市场·升级·外部应用）+ 会话与权限硬修复

- fix(apps): 升级目录搬移 EPERM — defaultExecutor 的 Rename/RemoveAll 对 `/var/lib/nas/apps/` 直接子项自动路由 sudo `mvapp`/`rmapp`（APPS_BASE 属主 root，面板用户对父目录无 rename/unlink 权限，真机升级实测 rename EPERM 回滚；provision 脚本加 mvapp/rmapp 子命令 + `check_appname` 白名单双侧校验；双机升级 0.1.0→0.2.0 实证）
- fix(apps): 浏览器应用页后续请求 401 — 一次性票据只覆盖「打开」按钮的首次导航，应用页内自身同源请求（fetch/img）无 Bearer 无票据恒 401（hello-app 被演示语义掩盖）。票据兑换放行时反代 Set-Cookie `nas_app_sess`（HMAC-SHA256 签名、Path 限 `/apps/<id>/`、HttpOnly、SameSite=Lax、TTL 8h、绑定 app id），反代会话判定改三级（Bearer → Cookie → 票据），转发前从 Cookie 头剥离该段（应用进程不可见）；8 个新单测 + 双机 curl + Chrome 端到端实证（画廊渲染 = 页内 fetch 成功）
- feat(market): scripts/market-upload.py — 市场索引/包手工发布通道（R2 nas bucket `apps/` 前缀；get.z1.sale 绑 nas 桶，www-z1-sale 是官网桶勿传错；Cloudflare 404 负缓存 3 分钟坑写进注释）
- feat(apps): 外部应用注册（APP-SPEC §10/#37）— 门户卡直连登记（零文件落盘）、可选 unit 启停、healthz 监测与 external.* 事件、应用中心统一列表（托管/外部两循环渲染 + 四态徽章）
- feat(examples): nas-photos 试点应用 v0.1.0→v0.2.0 — 家庭照片应用（上传/缩略图画廊/lightbox/删除），标准库零依赖，APP-SPEC 标杆实现；v0.2.0 修反代前缀形态 404（LastIndex 定位 marker）并经双机市场下载升级链路实证
- feat(base): M2 基座服务（一）— PG16/Valkey8/Mosquitto 纳管（安装停用态/一键启用/健康探活/注册表项）+ CapabilitiesSupported 运行时翻转 + 生命周期接线（DSN/db 号/MQTT 凭据注入）
- fix(base): 健康轮询器补运行时对帐 — pollOnce 只读台账，setup.sh 装的组件被当未安装跳过（fresh install 真机实锤：桥 40 分钟零日志）；事件桥启动回调改探测成功即调（幂等）；probeComponentHealth 拆 ok/flipped 双返回值；eventbus 包级变量加锁（-race 数据竞争）
- fix(scripts): mosquitto passwd/acl 写入后 SIGHUP 重读（.57 真机实锤：申领成功但连接 not authorised）；install.sh 透传 NAS_EDITION 支持家用服务器版一条命令直装
- docs(spec): APP-SPEC §10 外部应用契约 + §0 目录分层不变式；§5.2 会话判定三级化（nas_app_sess Cookie）

---

## 2026-11-23 - v1.5.0-beta.1 应用平台 M1（托管应用核心）

首个应用平台版本：面板从「存储设备管理器」升级为「家庭数字化底座」，支持安装/运行/托管第三方应用（APP-SPEC v0.1 契约）。应用中心六切片全部落地并双机真机验收。

- feat(apps): M1-1 契约层 — manifest 校验/包解包/ed25519 验签（APP-SPEC v0.1 §1-2）
- feat(apps): M1-2 应用注册与生命周期 — 两步安装（验签→权限确认→落地）/端口分配 18000-18999（表+真探测）/nasapp-<id> 专用用户/启停/升级回滚/卸载 keepData（APP-SPEC §3，sudo 白名单最小化增量，无 root-equivalent 通配）
- feat(apps): M1-3 统一入口与 SSO — /apps/<id>/ 前缀原样透传反代（出站强制 127.0.0.1）/会话门禁 401/X-NAS-User/Roles/Auth(HMAC-SHA256 ±60s)/Time 注入 + 伪造头四种大小写变体剥离（APP-SPEC §4-5）
- feat(apps): M1-4 健康纳管 — healthz 60s 轮询/连续 3 次失败才翻转/状态翻转才发事件/不自动重启/注册表应用健康项（APP-SPEC §6）
- feat(apps): M1-5 前端 — 应用中心/应用详情/两步权限确认对话框/本地上传安装/市场占位（独立 apps.js，单页不膨胀约束，i18n 中英）
- feat(apps): M1-6 hello-app 演示应用 + mkapp.sh 打包签名工具（APP-SPEC 参考实现，独立 Go module，SSO 验签/healthz/DATA_DIR 演示）
- fix(apps): M1-6b 真机集成修复 — 应用目录供给/chown/清理收口进 nas-app-provision.sh（S1-R3b 模式，整脚本进 sudoers）；pending 态应用可轻量卸载（修真机 mkdir /var/lib/nas permission denied）
- fix(apps): M1-6c 安装器保证执行位 — 解包统一 0644 后按 unit Exec* 路径补 0755 + mkapp.sh 打包侧 chmod 双保险（真机 203/EXEC 根因修复）
- feat(apps): M1-7 收尾 — 验收脚本 acceptance-apps.sh 入库（19 项断言固化真机全链路；数据保留用例先植入标记文件再卸载）；应用「打开」改一次性票据跳转（页内 fetch 取票据 URL 后 window.open，30s 一次性防重放，票据 query 转发前剥离）；hello-app 前端 XHR 沿用票据（消费后 401 属预期降级）；mkapp.sh 版本一致性提示
- docs: 应用平台架构设计（家庭数字化底座：两发行版两分支/基座服务选型 PG16+Valkey8+Mosquitto+ntfy/应用契约/市场 get.z1.sale/apps/index.json）
- docs: 《NAS 应用开发规范 v0.1》定稿 + M1 实施计划（六切片）
- docs: 产品双定位拍板 — basic = 家用 NAS 版（文件共享核心，v1.4.x 快修线）/master = 家用服务器版（+应用平台+基座服务，v1.5.0 起）；同名双版本不做单独产品，下载页双按钮

真机验收：两台测试机（LVM/RAID）部署 master 构建后 acceptance-apps.sh 19/19 全过——install 验签→confirm→nas-app-hello active（执行位 0755）→healthz ok→SSO whoami valid→伪造头剥离→未登录 401→停止 503→恢复 200→卸载 keepData 双态→数据保留跨重装；Chrome UI 实测应用中心卡片/详情/启停/安装对话框/「打开」票据全链。

---

## 2026-11-20 - v1.4.0-beta.42 安装布局与 --version 修复

- fix(panel): `--version`/`-v` 早退输出版本信息 — 此前不解析参数直接启动完整面板（含全部 DB 初始化与 :8090 监听），backup-config.sh 以 root 调用时会以 root 创建全部面板数据库（fm 面板从此无法打开）甚至在面板停止时拉起 root 权限面板进程
- fix(install): root 直跑 install.sh 时仓库落到 NAS_USER 家目录 — /root 700 使降权面板无法穿透 /opt/nas 软链，data/.env/configs 全不可达（.48/.57 真机实锤）；已有布局的升级机沿用现路径
- fix(scripts): backup-config.sh 版本采集加 timeout 防护
- test: 架构边界白名单补 diskmgmt→system（beta.41 注册表自动刷新 0cef275 引入的有意依赖未同步白名单，TestArchBoundaries 自 beta.41 起恒红）

真机验收：两台重置测试机以 root 直跑一键安装（复现路径）→ 仓库正确落 /home/fm/soft/nas、面板数据库全 fm 属主零权限错误；--version 即时退出不建库；门禁四件套/建池（LVM merge + RAID1）/注册表默认读 41/41/acceptance-suite 45/45/Chrome UI 实测全绿

---

## 2026-11-19 - v1.4.0-beta.41 快修轮：注册表自动刷新与流式操作断连中止

- refactor(diskmgmt): waitForResync 抽出 waitForResyncCore/resyncPollOnce 纯核 — resync 轮询期间的断连/取消即时停止（R3 声明缺口收口），resync 超时上限与 streak 判定参数化（R6/R7 用例锁定）
- fix(diskmgmt): 流式扩容/RAID 扩容 handler 感知客户端断连与 ctx 取消 — SSE 写错误不再被丢弃、命令链即时中止（此前客户端 kill 后后台命令继续跑到底）；正常路径事件序列不变，P7/P8/R8 用例锁定语义
- fix(registry): 磁盘状态变更（建池/删池/重置/导入/共享配置投影）后注册表自动后台重算（3s 尾随去抖，goroutine 执行不阻塞请求）——修「安装 41/41、建池后回读仍 9 条『存储池未配置』warn」的面板自相矛盾（真机实抓）；GetRegistry 快照语义不变，action=refresh 显式刷新保留

### docs: beta.37-40 三轮文档同步（协议默认/门禁/密码口径对齐代码现状，2026-11-17）

- `docs/protocol-service-configs.md` 新增 §0.1「协议默认启用状态」：新装机默认只开 SMB + 面板、服务页 on/off API、升级机现有开关不动、FRESH_INSTALL 判定链、注册表/仪表盘计数口径、systemd 四坑
- `docs/feature-operation-checklist.md` 补 beta.37-40 全量操作口径：新增「协议一键开关 on/off」「修改密码」两行（+2），存量行补 A1 默认密码门禁、.env 敏感键掩码、管理面 AdminMiddleware、备份目标校验、上传 10 GiB 上限、密码下限 8 位、服务页卡片化；汇总统计按附录 awk 重算 232 → 234（模块数 23 不变）
- `docs/nas-product-manual.md` 新增 §8.5「全局协议的能力边界」（对应存储权限模型已知问题 §八#2）与 §8.6「密码与登录门禁策略」；§7/§11 补协议默认开关口径
- `docs/storage-permission-model.md` 已知问题 §八#2 标记已处置（文档强调缺失已补）
- `TODO.md` 头部刷新（2026-11-17 复核：30/37 计数不变；商业决策待拍板项标注暂缓）
- `docs/opencode/` 归档整理：55 个平铺在根下的任务书/报告按轮次收进 7 个日期主题目录（ai-assistant/agent-f1/agent-f2/least-privilege-s1/badge-alert-docs/gate-modal/passwd-8 + consensus），README 重写为目录索引并固化「一轮一目录」约定
- `docs/plans/2026-11-17-next-iteration-proposal.md` 新增下一轮迭代规划提案（快修轮 + 主线 A 外部应用注册/安康迁入 + 穿插 PWA 照片备份 + AI M3 仅立项设计；商业决策冻结）

---

## 版本变更一览

| 版本 | 日期 | 主要变化 |
|------|------|---------|
| v1.5.0-beta.2 | 2026-11-25 | 应用平台 M2/M3 — 市场一键安装/升级（失败自动回滚）+ 升级目录搬移 root 路由（mvapp/rmapp）、外部应用门户登记（可选 unit 启停/healthz 监测/external.* 事件）、浏览器应用页会话 Cookie（票据兑换种 nas_app_sess，页内 fetch/img 不再 401，反代三级会话判定+转发剥离）、nas-photos 家庭照片试点应用（上传/缩略图画廊/lightbox/删除）与 market-upload.py 发布通道、基座服务 M2 一（PG16/Valkey8/Mosquitto 纳管）、健康轮询运行时对帐/eventbus 加锁/mosquitto SIGHUP 热重载/install.sh NAS_EDITION 透传。双机真机验证（升级链路/cookie E2E/Chrome UI） |
| v1.5.0-beta.1 | 2026-11-23 | 应用平台 M1 — 面板升级为家庭数字化底座：托管应用全链（ed25519 验签两步安装/nasapp-<id> 专用用户/systemd 硬化 unit/18000-18999 端口池）、/apps/<id>/ 反代 + X-NAS-SSO HMAC 注入与伪造剥离、健康纳管（3 次失败翻转才发事件）、应用中心前端（独立 apps.js）、hello-app 参考实现 + mkapp.sh 打包签名、一次性票据「打开」跳转；basic/master 双定位与同名双版本拍板。真机验收 acceptance-apps 19/19 双机全过 + Chrome UI 全链 |
| v1.4.0-beta.42 | 2026-11-20 | 安装与版本查询修复 — `nas-panel --version` 此前不解析参数直接启动完整面板（以 root 调用会创建 root 属主数据库毒化面板、面板停止时甚至拉起 root 权限实例），现早退输出版本；root 直跑 install.sh 时仓库正确落到 NAS_USER 家目录（此前落 /root 使降权面板无法穿透 /opt/nas，data/.env/configs 全不可达，.48/.57 双机实锤），已有布局的升级机沿用现路径；backup-config 版本采集加 timeout；架构边界白名单同步。真机验收：root 路径全新安装双机全绿（门禁四件套/建池/注册表 41/41/套件 45/45/Chrome UI） |
| v1.4.0-beta.41 | 2026-11-19 | 快修轮 — 注册表自动后台刷新（磁盘/共享配置变更后 3s 去抖重算，面板默认读取即最新，不再需要手动 refresh）；流式扩容/RAID 扩容感知客户端断连与 ctx 取消（SSE 断开命令链即时中止，不再后台跑到底）；waitForResyncCore 抽取（resync 轮询断连即时停止，超时/streak 参数化）；beta.37-40 三轮文档同步与 opencode 归档整理。真机验收：两台重置测试机全新安装（LVM merge + RAID1）注册表 41/41 + acceptance-suite 45/45 + RAID 机重启装配 md0/跨重启健康 + Chrome UI 实测全绿 |
| v1.4.0-beta.40 | 2026-11-16 | 密码策略放宽 — 面板登录/用户/改密/AI 建号的密码长度下限 12 → 8 位，不引入任何大小写/数字/符号复杂度要求（家庭用户高频输入成本）；凭证保险箱主口令同降 8 位（PBKDF2-600k+AES-256-GCM 强度不依赖口令长度单一因子）；`ValidSecret` 仍拒换行/控制字符（chpasswd stdio 注入防护不变）；安装脚本 MIN_PASS_LEN 与全部文档/双语 i18n 文案同步。真机验收：.48 一键安装 exit 0 + 注册表 41/41 + acceptance-suite 45/45 + 首登改密四件套（8 位新密码）+ Chrome 实测（7 位被拒/8 位通过，用户向导与保险箱建库/锁定/解锁全链） |
| v1.4.0-beta.39 | 2026-11-12 | 门禁与安装收尾修复 — A1 默认密码门禁收敛为仅对已认证会话生效（未登录访客不再被 403 must_change_password 误弹不可关闭改密框盖死登录页；登录页三个无守卫 x-init 加 page/tab 守卫）+ setup.sh/install.sh 收尾段不再被门禁 403 响应噎死（安装成功却 exit 1、横幅丢失）。真机验证：登录页零 API 抢跑无弹框、未认证 401/已认证默认密码 403 语义正确、门禁单测全绿 |
| v1.4.0-beta.38 | 2026-11-11 | 授权与凭据收口（A1）— 出厂默认密码强制改密门禁（非白名单 /api/* 一律 403 must_change_password，403 响应带 username 防前端空用户名改密路径）；管理操作统一 AdminMiddleware（用户/备份/配置文件/告警配置，单用户架构下唯一登录用户即管理员）；.env 与告警配置敏感键（PASS/SECRET/TOKEN/KEY/WEBHOOK/CREDENTIAL/PRIVATE）读取一律掩码为 ********、.env 写回拒绝 NAS_PASS/JWT_SECRET；备份目标校验收口（本地 /mnt、/data/backup + rsync user@host:/path 逐项校验，拒选项注入/空白/.. 段/符号链接）；审计日志与登录限流 IP 口径统一为仅直连私网采信反代 X-Forwarded-For（公网直连不可伪造 XFF）；上传接口 10 GiB MaxBytesReader（413）；安全响应头（CSP 放行 Alpine eval）。真机验收：两台重置测试机一键安装全绿（merge + RAID1），注册表 41/41 + 套件 45/45 + AI/F2 E2E 全 PASS + Chrome UI 实测 + 首登改密四件套 + .env 掩码泄漏面核验 |
| v1.4.0-beta.37 | 2026-10-30 | 协议收敛版本 — 新装机默认只开 SMB + 面板（FTP/WebDAV/NFS/S3 配置照常生成但服务默认关闭，服务页一键开启并立即显示访问地址/凭据/风险提示；升级机现有开关状态一律不动）；服务页人话卡片化（核心区表格只剩重启+日志，防误关；协议区 2×2 卡片带用途说明、大开关、状态徽章、风险文案，双语）；仪表盘服务计数新口径（禁用协议不计异常）；注册表协议项三态化（默认关闭=pass，总数仍 41）；服务开关 on/off API 带 optional 门禁（核心服务 400）+ 富 detail 审计。附 parent 复核四个真机实锤修复：FRESH_INSTALL 一键路径判定失效（install.sh 先建 .env）、set -e 下裸 $(systemctl is-active) 中止安装、nfs-kernel-server alias 单元 is-enabled 恒报 alias（注册表误 fail + 升级误重开）、restart 对 stopped 单元的「复活」语义（首登改密偷偷拉起默认关闭的 S3，RestartIfActive 五处收口）。真机验收：两台重置测试机用户级全流程（LVM merge + RAID1）一次通过零错误，默认态/开关往返/门禁/改密不复活全链实测，注册表 41/41、套件 38/38、AI/F2 E2E 全 PASS、Chrome 卡片视觉+UI 实点开关验证；RAID 机 resync 42.6% 重启 → md0 装配、续跑、协议关闭态跨重启持久化 |
| v1.4.0-beta.36 | 2026-10-29 | 一致性小版本 — SyncAllConfigs 全局互斥（12 个调用点并发编辑不再交错生成 smb.conf/exports 并重载服务，已知问题 §八#7 关闭）；SSE 流式操作警告可见性根修：前端 5 处解析器不再丢弃 running 事件的 Detail（建池/扩容中的非致命警告如 initramfs 失败，此前只进日志），进度列表新增琥珀色警告子行；安装完成横幅 Samba UNC 路径修复（echo -e 双解释吞掉前导反斜杠，`\\IP\public` 显示成 `\IP\public`）。真机验收：两台重置测试机用户级全流程（LVM merge + RAID1）一次通过零错误，注册表 41/41 + 套件 38/38 + AI/F2 E2E 全 PASS + Chrome UI 实测；RAID 机 resync 43% 时重启 → md0 装配、续跑跨重启、面板进度与内核实时一致 |
| v1.4.0-beta.35 | 2026-10-29 | RAID 持久化与安装健壮性 — 重启后 RAID 阵列名称漂移根修（流式建池从不更新 initramfs，md0 重启变 md127）：persistRAIDConfig 全链路（带设备 scan/UUID 去重替换/写后验证/initramfs 跟进）接入三条建池路径，出厂重置只删 ARRAY 行保留系统默认；删池清理被删阵列 ARRAY 行并跟进 initramfs（灭两行同名冲突）；独立审查回炉（cat 失败留痕透出警告/测试 stub 泄漏修正/SSE 补 Index）；安装脚本 apt 瞬时失败加固（DPkg 锁等待+3 次重试，实锤 apt-daily-upgrade 撞锁中止安装）+ install.sh 失败路径保全完整日志并回显真实错误（此前删日志谎称"已保留"）。真机验收：两台测试机重置后用户级全流程（LVM merge + RAID1）一次通过，注册表 41/41 + 套件 38/38 + AI/F2 E2E 全 PASS + Chrome UI 实测；RAID 机 resync 中途重启装配仍为 md0、续跑进度面板与内核实时一致 |
| v1.4.0-beta.34 | 2026-10-28 | 存储控制面安全大版本 — diskmgmt 五轮加固（外部审查五项高危：假成功/吞错/选盘退化全盘/删池顺序错/fstab 误删 + P0 残项 + 回炉）+ 三模型共识审查落地：删池服务端重解析与系统盘闸门、出厂重置擦盘收敛为纳管盘（外来数据盘不再误擦）、包级缓存竞态修复、配置漂移真比对、mdstat 统一块解析；RAID 健康监控全盲根修（无 shell glob 恒失败）+ 状态链 sysfs 优先重写（健康/活动分离、降级计数、重建 ETA）；删用户即时重投影 SMB/NFS 托管段；升级路径保留已改密码；专用整机定位收敛（separate 下线、低级别 API 调试开关）。真机验收：两台测试机用户级全流程（LVM merge + RAID1）注册表 41/41 + 套件 38/38 + AI/F2 E2E 全 PASS + RAID 降级/重建/恢复全生命周期实测 + Chrome UI 实测 |
| v1.4.0-beta.33 | 2026-10-27 | S1 最小权限 — 面板从 7×24 常驻 root 降为以家庭管理员账号（如 `fm`）运行，面板 RCE 不再等同整机 root；安装/清理脚本改「用户身份直跑 + 特权步骤逐条 sudo」（`curl|bash` 去 sudo 前缀，六载体同步）；sudoers 白名单 root-equivalence 复审（115→145 条：按实际调用面收窄/补齐裸奔调用/铲除死条目，灭裸 chpasswd/gpasswd/`sed -i *` 提权后门）。附 S1 强化验收修复轮（48/57 真机 journal 实证）：chpasswd 路径错配、隐性 root 依赖（blkid/fstab/journalctl）、重装 ETXTBSY 原子替换、用户 home ACL、share 级回收站 fm 失效等七轮根修 + cleanup.sh 非交互 `--yes` 与 RAID wipefs 顺序修复。真机验收：48(LVM merge)+57(RAID1) 双机用户级全流程，acceptance-suite 38/38 + AI E2E 31 项 + F2 E2E 全 PASS + 本机 Chrome UI 实测 |
| v1.4.0-beta.32 | 2026-10-23 | 家庭管家底座 F2（主动管家）— 面板从「被动等命令」升级为「主动发现、提出建议、经确认后干活」：notifications 轻量收件箱（eventbus 订阅式）+ triggers 建议卡引擎（健康异常/备份失败/同步失败/磁盘水位≥85% 触发，同事项 24h 冷却+最多 5 条待处理反骚扰）+ 建议接受链（点「执行」→ 确认卡 → 任务引擎，零新确认语义）+ 家庭周报（周日 9 点自动生成，存储/任务/健康三块，零 LLM 依赖）+ 前端通知中心（铃铛/未读徽标/建议卡/周报卡/人话文案插值，关 AI 即整体隐藏）+ cronMatch 抽取 common 共享。附验收修复：周报通知去重、PoolUsage 补 RAID/直挂池回退（此前 raid 直挂机水位检查永远哑火）、cleanup.sh 重置补删仓库实体（防旧数据库穿越复活）。真机验收：F2 E2E 15/15 + UI 全流程 Chrome 实测 + AI E2E 31 项 + 套件 38/38 + 真实 DeepSeek 回归 |
| v1.4.0-beta.31 | 2026-10-23 | 家庭管家底座 F1（任务引擎垂直切片）— AI 助手从「会聊天」升级为「能干活」：任务引擎（jobs 六态状态机/单 worker 串行/checkpoint 断点续跑/暂停恢复取消/REST+SSE 进度流/崩溃重启落 paused 保守恢复）+ photo_dedupe 重复照片清理全链（两级哈希扫描/最短路径保留/删除只进回收站）+ AI 任务工具 7 枚（规划只读、启动/取消/恢复走确认门，执行体服务端固化模型不可改写）+ 前端任务 tab（六态徽章/进度轮询/完成报告）+ 架构边界测试（import 图机器锁分层：tasks 不依赖 ai、核心模块不依赖 ai/tasks）+ filemgmt 回收站内核抽取复用。真机验收：任务 E2E 18/18（含 kill -9 续跑与计数器持久化修复）、验收套件 38/38、本机 Chrome UI 实测、真实 DeepSeek 回归 |
| v1.4.0-beta.30 | 2026-10-22 | AI 配置保存与错误反馈修复（用户实报：保存成功后点「测试连通性」无反应）——① 配置保存的 key 覆盖根修：保存后前端清空 key、「测试连通性」先保存再测试，空 key 被 POST 回后端直接覆盖已存真 key（掩码回显 `****xxxx` 原样保存同理会存进掩码串）；现在空值/掩码回显一律视为「未修改」保留原 key，仅非空新值才更新 ② ai 模块 34 处错误响应从 text/plain 改 JSON content-type——此前前端 api() 不识别、失败完全静默，现在错误原因（如 DeepSeek 返回的「api key is invalid」）直接弹 toast ③ 前端 testAIConnection 补失败兜底分支；补 5 个单测（空值保留/掩码保留/新值更新+Verified 重置/JSON content-type）。实机验证：真实 DeepSeek 端点测试连通、开关开启、对话与三工具链全通过 |
| v1.4.0-beta.29 | 2026-10-21 | AI 助手入口可发现性修复 — 关闭态侧边栏此前无任何「AI」字样（仅剩工具箱组头部一个 27px 小 emoji，用户实测找不到模块）：导航项改为常驻可见并带「未启用」灰徽标（开启后自动消失），点击进入引导卡+开启向导；移除冗余小入口；引导文案同步更新（删除「开启后才出现在工具箱」过时表述，补「关闭态零足迹」说明，双语） |
| v1.4.0-beta.28 | 2026-10-21 | AI 助手模块（M1+M2）— 可开关内置功能模块（默认关闭零足迹）：OpenAI 兼容端点接入（DeepSeek/Ollama 预设+连通性测试+Key 0600 存储掩码回显）、NAS 域 15 工具（9 只读+6 写，ToolDomain 抽象+schema 校验，直调既有模块内核）、SSE 流式对话+SQLite 会话历史、写操作 type-to-confirm 确认门（参数服务端留存/一次性 Take/TTL 5 分钟）、create_user 密码前端生成直注（永不进模型上下文/落库/审计）、对抗性安全测试集（注入/schema 攻击/Key 泄漏面/开关守卫）。附验收修复集：删用户补 WebDAV 凭据撤销（被删用户仍能过 rclone 认证）、shell 管道调用点清零、AI 页 Alpine 响应式修复（气泡/工具轨迹不随流式更新）、控制面守卫豁免（关闭态无法存配置）、建池文案按模式报实际用盘数；双机重置用户级全流程验收（RAID1+LVM merge 各 38 项套件+31 项 AI E2E 全 PASS+本机 Chrome UI 实测） |
| v1.4.0-beta.27 | 2026-10-21 | 运维脚本审计修复 + 收尾 — cleanup.sh 存储拆除段前置到卸载软件包与删 /data 之前（修复 set -e 下 rm 挂载点 busy 即中止、RAID/LVM/软链接全残留的实踩事故；数据目录删除加"仍有挂载即跳过并警告"守卫）；配置备份/恢复补面板数据库整目录（folders.db/vault.db/registry.db/2fa.json/rclone tasks 等）、rclone.conf（root+用户）、/etc/projects+projid——重装恢复不再丢保险箱/云同步/共享元数据/2FA；rclone 升级下载按架构取 deb（arm64 不再必败，R2 已补 arm64 制品）；sudoers 白名单按实测调用面补全并收敛为具体子命令/路径粒度（115 条，拒绝 bash -c/cat */rm -rf * 等 root-equivalent 通配，visudo 校验通过）；仪表盘存储池卡片类型标签不再写死「单盘」（RAID 显示级别、LVM 按盘数区分单盘/合并，双语 i18n） |
| v1.4.0-beta.26 | 2026-10-20 | 安全审计全量修复 — P0：命令/sed 注入根除（证书 domain 校验+openssl 直传参、chpasswd/smbpasswd 走 stdin、.env 与 rclone-s3 unit 改纯 Go 行级重写、htpasswd 直传参、密码统一拒绝换行/控制字符）、/api/system/check 免认证暴露收口（loopback+JWT）、登录/TOTP IP 限流（5 次失败锁 15 分钟）、服务开关白名单、Samba/SSH 配置注入防护、备份路径穿越防护；P1：面板 HTTPS 真正生效（TLS_CERT/TLS_KEY→ListenAndServeTLS）、XFS 配额根修（建池挂载+fstab 加 prjquota、/etc/projects 改标准 id:path、建文件夹配额真正落地）、防火墙端口范围/备注回显/sudoers 补齐、xfs_growfs 改挂载点（扩容静默失败根除）、NVMe 分区名+mkfs 参数、删池/重置清脏数据、诊断三 bug；P2：磁盘操作全局锁补漏、rclone 状态事务锁、SQLite 统一 WAL（顺带根治 logger/eventbus 旧 DSN 参数被驱动静默忽略）、monitor 后台采样（1.5s→<1ms）+du/smartctl 缓存（不再反复唤醒休眠盘）、RAID 注册表区分初始重建与降级；双机重置验收全 PASS（用户一键安装 RAID5 机 + 分支构建 LVM 机，套件 33 项+五协议+配额 E2E+限流/注入实测） |
| v1.4.0-beta.25 | 2026-10-20 | 零知识凭证保险箱 v2（浏览器端 PBKDF2-600k+AES-256-GCM，服务器只存密文；独立口令/5 错锁 30 分钟/自动锁定/查看自动遮罩/旧版一键迁移）+ 独立密码生成器页 + 侧边栏「🧰 工具箱」分组；附发布前审查与体检修复集：迁移失败即停防明文丢失、解锁失败计数原子化、改口令实时拉取+覆盖校验、输错保险箱口令误踢登录修复、PWA sw.js 网络优先+旧缓存清理（根治升级后界面陈旧）、rclone 状态真实版本显示、配置一致性不再误报池根用户目录、staticcheck 清零；第八轮双机重置用户级全流程验收（merge/RAID1 各 33 项全 PASS + Chrome 实测） |
| v1.4.0-beta.24 | 2026-10-19 | 彻底移除 FileBrowser — 面板文件管理已完全取代；装机链/服务页/注册表(46→41)/HTTPS/密码同步/监控/备份/i18n/文档全链路清理；setup.sh 升级迁移自动卸载存量并备份 /etc/filebrowser；R2 安装包同步清理。附验收修复集：升级机注册表幽灵项剪枝、用户服务开关静默失败×2、x-for 重复 key 崩溃（'after' 错误真身，导航失效根因）、关于页 hardware null 守卫；第七轮双机重置完整验收全 PASS + Chrome 实测 |
| v1.4.0-beta.23 | 2026-10-17 | UI 巡检修复集 — 共享影子身份（建共享时的 nologin 占位用户）不再泄漏为用户页幻影用户；仪表盘/用户页 null 数组崩溃修复；面板停止的服务不再误标「失败」（is-active exit3 四态归一 + rclone unit SuccessExitStatus=143，已停止显黄色徽章）；健康中心口径对齐（not-installed 不计 warn、新增「N 个已停止」warn）；权限报错文案与校验对齐；第六轮双机重置完整验收（merge/RAID1 各 34 项全 PASS）+ Chrome 实测 |
| v1.4.0-beta.22 | 2026-10-16 | rclone 安全升级 v1.75.2（修 serve webdav 路径遍历 GHSA-44pm-2q5p-fm63 等命中我方暴露面的高危项 + Go 1.26.9 HTTP/2 CVE；新装必落 pin 版本；服务页重装路径 serve 根对齐 /data/nas1/public 消除越权隐患）+ 系统健康注册表存储层 6 项按池模式感知（RAID 池机器不再恒 fail，46/46 可达）；双机重置重装完整验收（merge/RAID1 各 35 项断言全 PASS） |
| v1.4.0-beta.21 | 2026-10-15 | 文件管理页新增「上传目录」— webkitdirectory 整目录树保留子路径上传（后端 Content-Disposition 原始 filename 逐段消毒、缺失父目录逐段 0755 创建、既有目录权限一律不动、409 覆盖重试不拍平、并发 EEXIST 加固）；穿越用例（`../pwn`）由 stdlib 剥路径后巧合放行改为显式 400 拒绝；修复仪表盘把未安装的可选服务（FileBrowser）计入异常导致全新安装恒显「1 个异常」假告警；两台 Debian 13 测试机部署 + Chrome 实机 E2E 全过 |
| v1.4.0-beta.20 | 2026-10-15 | beta.19 后续修复 — 回收站合并式恢复（原位已有同名目录时逐子项合并回原位，替代整树 .restored 旁落）+ folders.db 读取加固（坏行跳过+日志，不再静默半填充）+ install.sh FileBrowser 条件化补漏（全新安装不再报假「验证未通过」）+ 服务管理页状态徽章四态修复；两台 Debian 13 测试机重置后全新安装完整验收（各 34 项断言全 PASS） |
| v1.4.0-beta.19 | 2026-10-13 | 文件管理器 M3 权限管理全量落地 — stat/chmod/chown/fix-home-perms 四 API + 前端 v3（属性对话框八进制输入+符号位实时预览+预设、批量改权限串行进度、用户页一键修复 home 权限）；递归 Walk 免 sudo（符号链接 chmod 跳过/chown Lchown）；mode 白名单拒 setuid/setgid/sticky；三场景 type-to-confirm；FileBrowser 存量机器可经 cleanup.sh 卸载 |
| v1.4.0-beta.18 | 2026-10-13 | 文件管理器 M2 写操作全量落地 — 上传(XHR 进度)/新建/重命名/移动/复制/删除(进 .recycle 与回收站页联动) 六 API + 前端多选工具栏；setup.sh 新装默认不装 FileBrowser(--with-filebrowser 保留一版)；注册表 FileBrowser 4 项按安装态条件化(保 46/46) |
| v1.4.0-beta.17 | 2026-10-12 | 面板文件管理器 M1 v1 只读基线 — 内置「文件」页取代 FileBrowser 外链（浏览/面包屑/下载/zip 打包/预览/用量）+ resolvePoolPath 路径安全核心（穿越/符号链接逃逸 fail-closed）+ checklist 新增模块 17（166 项/18 模块，修正存量统计口径）+ 产品手册 7.8 章节 |
| v1.4.0-beta.16 | 2026-10-08 | 文档快照 — 新增《协议服务配置详解》(docs/protocol-service-configs.md，6 协议 + 横切配置代码逐项核对)+ 修正 GenerateNFSConfig 过期注释(与 no_root_squash 默认行为对齐)。文件管理器开发前的回滚基线，不含二进制变更 |
| v1.4.0-beta.15 | 2026-09-24 | 家用可用性优先 — NFS 默认 no_root_squash+insecure（挂载即可写、NAT 后可挂）+ public 共享 guest ok + fail2ban 放宽（ban 10 分钟/10 次）+ S3 短用户名 access key 修复 + 审计日志全覆盖加固 + rclone 同步实时进度 |
| v1.4.0-beta.14 | 2026-09-19 | 在线升级加固 — 二进制原子替换 + CLI 升级验签 + 升级后配置幂等迁移（setup.sh --config-only）+ FileBrowser 版本单一事实源 |
| v1.4.0-beta.13 | 2026-09-19 | NFS 导出对所有网段开放（跨网段客户端可挂载） |
| v1.4.0-beta.12 | 2026-09-18 | 创建向导按已选磁盘实时预估容量（选目标后预览面板 + 各方案可用容量/注意事项）+ 登录页品牌 slogan |
| v1.4.0-beta.11 | 2026-09-18 | 当前连接展示（监控页，SMB 会话 + 各协议端口归类）+ 回收站改 per-share `.recycle/`（删除=rename 零拷贝，恢复保留目录树，旧 `#recycle` 兼容）+ 存储页 tab 切换跳动修复 |

---

## [2026-11-16] - v1.4.0-beta.40 — 密码策略放宽（8 位下限，无复杂度要求）

家庭用户反馈 12 位密码输入太困难（NAS 面板与家庭账号要频繁输入）。本轮把密码长度下限统一降到 8 位，且**不引入任何复杂度要求**（不要大小写/数字/符号组合规则）——安全边界靠"长度 8 位 + 登录限流 5 次/15 分钟锁 + fail2ban"守住，纯长度门槛不再是主要防线。

### 覆盖范围（一条策略，全产品线对齐）

- **面板登录与改密**：`POST /api/users/{name}/password` 长度校验 `< 12` → `< 8`
- **新建用户**：`handleCreateUser` 同改；**AI 助手 create_user 工具**同步（密码由前端生成直注，下限对齐）
- **前端三处校验**：新建用户表单、改密弹窗、用户创建向导
- **凭证保险箱主口令**：`vaultSetup` / `submitChangePassphrase` 两处 `< 12` → `< 8`，index.html 四处输入框 `minlength="12"` → `"8"`。保险箱是浏览器端 PBKDF2-600k + AES-256-GCM 零知识加密，安全性来自 KDF 迭代与 GCM 认证，不依赖口令长度的单一因子
- **安装链**：`install.sh` 的 `MIN_PASS_LEN=12` → `8`、`setup.sh` 的长度门禁与提示文案同步
- **文案与文档**：中英双语 i18n（3 组键）、README 中英、`.env.example`、产品宣传页

### 明确不变的部分

- `common.ValidSecret` 继续拒绝换行与全部控制字符——这是 `chpasswd`/`smbpasswd` 走 stdin 时的协议注入防线（`user:pass\n` 里塞一行即可改 root 密码），与长度策略无关
- 密码生成器仍默认 16 位、滑块下限本就 8，未调整
- 登录限流、fail2ban、默认密码强制改密门禁（beta.38/39）全部保留

### 验收

.48（4×50G，RAID1）用户级全流程：cleanup 实查干净 → 一键安装 exit 0 + 🎉 横幅 + 无 KeyError → 建池后注册表 41/41 → **acceptance-suite 45 PASS / 0 FAIL** → 首登改密四件套用 8 位新密码全过（出厂密码 must_change=true → 改密 200 → 旧密码 401 → 新密码 must_change 消失）→ 门禁语义正确（无 token 401 / 有 token + 默认密码 403）。

本机 Chrome 实测：8 位密码可正常登录；用户页文案为「密码（至少8位）」；新建用户向导 7 位被拦在步骤 1、8 位正常进步骤 2；保险箱四处 `minlength` 均为 8，8 位口令建库成功、锁定后用同口令重新解锁成功、7 位在设置与改口令两处均被拦下。

---

## [2026-11-12] - v1.4.0-beta.39 — 门禁与安装收尾修复：未登录误弹改密框根修 + 安装脚本门禁交互加固

beta.38（A1 授权与凭据收口）的两个回归修复轮，共三个用户可感知修复：

### 未登录访客被误弹不可关闭改密框（53c48be，涉及二进制）

A1 默认密码门禁写在最外层中间件、先于鉴权执行——未登录请求（无 token/无效 token）撞非白名单 /api/* 也返回 403 must_change_password。叠加前端两个既有缺陷后在登录页炸出：diskmgmt/wizard/maintenance 三个 x-init 不带 page 守卫，Alpine 初始化时无视 x-show 隐藏照常发请求（/api/disk/pending、/api/disk/wizard/status、/api/disk/operations 三发全 403）；api() 收到 must_change_password 无条件弹无关闭按钮的强制改密框——用户全新打开面板还没登录就被改密框盖死（beta.38 前这些请求拿到 401 静默 logout，故未暴露）。

三层修复（纵深防御）：
- web/main.go：门禁条件加 common.ValidTokenFromRequest(r)，语义收敛为「已认证会话不得带默认密码使用系统」；未认证请求放给各路由 AuthMiddleware 回 401
- web/frontend/app.js：api() 的 must_change_password 分支加 this.token 非空守卫，空 token 静默 logout 不弹框
- web/frontend/index.html：三个 x-init 加 page/tab 守卫（参照 files 页既有模式），wizard/maintenance 改 tab 点击时加载（参照 recycle 按钮）
- web/default_pass_gate_test.go：补未认证放行（无 token/无效 token）与有效 token 仍 403 用例

真机验证（.57 部署 beta.38-fix1 构建）：登录页零 API 抢跑、无弹框（Chrome 实测）；curl 语义断言——未认证 /api/dashboard 回 401，默认密码登录后带 token 回 403 must_change_password（门禁对已认证会话不打折）；go test 全绿。

### 安装脚本被门禁 403 噎死（31be6cb + ed3ff52，不涉及二进制）

- setup.sh：出厂默认密码装机时注册表刷新段的 python 解析撞门禁 403 响应 KeyError，set -e 中止——安装实际已完成却误报「setup.sh 执行失败」、访问信息横幅丢失。门禁响应改打友好跳过提示（「首次登录改密后自动刷新」）、解析加 || 兜底
- install.sh：收尾「验证安装结果」段同一交互在 set -euo pipefail 下中止，🎉 完成横幅丢失、整条 curl|bash 以 exit 1 收尾。同法修复并加 || true；已重传 get.z1.sale/install.sh

---

## [2026-11-11] - v1.4.0-beta.38 — 授权与凭据收口（A1）：默认密码门禁 + 敏感配置脱敏 + 备份目标校验

安全加固轮（63faf59），收紧面板授权与凭据面，不改变产品面行为：

### 默认密码门禁（web/main.go + common/defaultPassGate）

出厂默认密码生效期间，除白名单（/api/login、/api/version、/api/health、本人改密路径）外所有 /api/* 一律 403 `{"error":"must_change_password","username":"<NAS_USER>"}`；非 /api 路径（静态资源/SPA）放行。改密成功即解除。403 必须带 username —— 前端刷新恢复会话时才能拼出 /api/users/{username}/password，否则改密打到空用户名路径、用户被自己的门禁锁死。前端 api() 识别 must_change_password 直接弹改密框回登录页（pitfall 12 的 server-side 落实）。

### 授权口径统一（web/common/auth.go + 各模块路由）

- AdminMiddleware / IsAdmin：单用户架构下唯一登录用户（NAS_USER）即管理员；/api/users、/api/user-groups、/api/users-matrix、/api/users-login-log、/api/config/file、/api/backup/{create,restore,delete,data}、/api/monitor/alert-config 写路径、备份目标等敏感操作全部挂管理身份门禁
- 备份 restore 失败/成功均补 LogAuditRequest 富 detail 记录
- 客户端 IP 口径：审计日志和登录限流统一走 RequestIP —— 仅直连方落在私网（127/8、::1、10/8、172.16/12、192.168/16）才采信 X-Forwarded-For 首段，公网直连客户端伪造 XFF 无法污染审计溯源或共享限流桶

### 敏感配置脱敏（web/common/secret.go + config/monitor 模块）

- IsSensitiveEnvKey / MaskSensitiveEnv / MaskSensitiveEnvLine：敏感键名正则（PASS|SECRET|TOKEN|KEY|WEBHOOK|CREDENTIAL|PRIVATE）命中即值替换为 ********，仅用于 GET 读取路径
- /api/config/env GET 掩码返回；POST 只允许 NAS_USER / ALERT_* 非敏感键，敏感键显式拒绝（防掩码回显被原样写回）
- /api/config/file 仅管理员可读写；.env 内容 GET 掩码、POST 拒 NAS_PASS/JWT_SECRET 行；其它配置文件不变
- /api/monitor/alert-config GET 掩码返回（ALERT_*_PASS / *_TOKEN / *_WEBHOOK），前端保存时跳过仍为掩码的字段，避免把真值覆盖成掩码

### 备份目标校验（web/modules/backup/backup.go）

validateBackupTarget：本地目录（/mnt 子目录或 /data/backup，Clean + Lstat 非符号链接 + 最长存在祖先 EvalSymlinks + 前缀复判 + 必须 IsDir，不存在则 MkdirAll）与 rsync 远程目标（user@host:/path，host 字符集、remote 路径不得含空白/控制字符/以 - 开头、不得含 .. 段，防选项注入与穿越）双通道；此前仅做字符串前缀黑名单，symlink 与 rsync 注入未覆盖。backup_target_test.go 216 行表驱动单测。

### 其它

- filemgmt 上传入口 http.MaxBytesReader 10 GiB，超限映射 413 file too large（isMaxBytesError 纯函数 + 单测）
- diskmgmt SSE 移除 Access-Control-Allow-Origin: *（响应头已统一由中间件处理）
- web/frontend/app.js：alert-config 保存时跳过掩码值；默认密码门禁 403 识别后弹改密框

### 真机验收（两台重置测试机：.48 merge LVM+XFS 200G / .57 RAID1 md0 50G）

- 一键安装（含默认密码首登）全链通过：默认密码登录 must_change=true → 非白名单 API 403 → 改密 200 → 旧密码 401 / 新密码登录 must_change=false → 受保护 API 200
- 注册表 41/41（0 fail 0 warn），acceptance-suite 45 PASS / 0 FAIL，AI E2E 31 PASS / 0 FAIL，F2 E2E 15 PASS / 0 FAIL
- .env 泄漏面核验：/api/config/env 三个敏感键全掩码；/api/config/file?name=env 内容掩码（3 处）、0 泄漏；配置漂移 has_issues=false

---

## [2026-10-30] - v1.4.0-beta.37 — 协议收敛（新装只开 SMB+面板）+ 服务页人话卡片化

产品决策（用户拍板）：目标「让用户使用起来方便」——默认路径越少越清楚，关掉的协议必须一键能开、开启即给访问地址和凭据。方向 1（协议收敛）落地；方向 2（远程访问）不做产品功能、官网支持页新增三路线方案文档（Tailscale/Cloudflare Tunnel/DDNS+端口映射）。opencode 编码 + parent 复核抓出 4 个真机实锤 bug 直修 + 双机第五轮全流程验收零错误。

### 协议默认收敛（c827db7 / a833922 / 8e29e7c）

- **新装机**：SMB + 面板之外，FTP/WebDAV/NFS/S3 四协议配置与 unit 文件照常生成（开启即可用的前提），但服务 `disable --now` 默认关闭；install.sh 横幅只印 Samba + 一行「更多协议默认关闭，可在面板服务管理页一键开启」；验证循环对默认关闭显示 ○ 不置失败
- **升级机**：现有开关状态一律不动（enabled 或 active 才刷配置+重启；用户手动关过的维持关闭）
- **服务开关 API**：`POST /api/services/{name}/on|off`（enable --now / disable --now + is-active 复核），optional 门禁——核心服务（smbd/nmbd/fail2ban）调用返回 400 防误关；成功路径富 detail 审计（协议开关是安全相关操作）
- **口径联动**：仪表盘服务计数 = 核心 + 已启用可选（禁用协议不进分母不算异常）；注册表协议项三态化（disabled+inactive = pass「默认关闭」，总数仍 41）——均抽纯函数带单测

### 服务页人话卡片化（c0e15cf）

- 核心区表格精简为重启+日志（去掉对核心服务的 stop/disable 误操作入口）
- 协议区 2×2 卡片：图标 + 用途一句话（「监控摄像头、老式设备…」「Linux/Unix 设备与部分媒体播放器…」）+ 大开关 + 状态徽章 + 开启后显示访问地址（真实 IP）与凭据提示 + 橙色风险提示（FTP 明文/ NFS 无按用户权限）；双语 i18n 1414 key 对齐

### Parent 复核四修复（全部真机实锤）

- **9fa8f37**：FRESH_INSTALL 判定一键路径失效——install.sh 先建 .env 再调 setup.sh，本地信号恒为升级态（新装会全量开协议，功能失效级）；改由 install.sh 按 REPO_ENV_EXISTED（与密码保留同源信号）判定经 env 传入
- **1d36b07**：set -e 下裸赋值 `$(systemctl is-active)` 对 inactive 退出码 3 中止安装（新装必现，靠 beta.35 保全日志定位）
- **f9bbafb**：nfs-kernel-server 是 nfs-server 的 alias，`is-enabled` 恒报 "alias" → 注册表把默认关闭判 fail、升级会误重开用户关着的 NFS；`|| echo` 兜底对非零退出码拼双行值致 ○ 分支必假。新增 common.ResolveServiceEnabled（show -p Id 解析规范单元）四处统一
- **cb1c0b4**：`systemctl restart` 对 stopped 单元是启动语义——首登改密无条件 restart 把默认关闭的 S3 偷偷拉起（实锤）；FTP 白名单/HTTPS 开关同款，common.RestartIfActive 五处收口

### 真机验收（第五轮双机重置，错误账本零）

- 测试机48（LVM merge 200G）+ 测试机57（RAID1）：一次装成零错误；默认态正确（4 核心 active + 4 协议 ○）；首登四件套 + 改密后 S3 不复活回归；建池后注册表 41/41（协议关/开两态）；开关往返（含 alias 单元、smbd 门禁 400）；全开后套件 38/38、AI E2E 31 项、F2 E2E（含 kill -9 续跑）全 PASS、F1 双向零漂移
- Chrome：服务页卡片视觉确认（用途/开关/徽章/地址/凭据/风险齐全）+ UI 实点开关全链（点击→confirm→后端 inactive/disabled→再点恢复）；仪表盘/存储页无漂移无幽灵
- RAID 标准项：resync 42.6% 时重启 → md0 装配、续跑至 91.9%、面板实时跟随、协议关闭态跨重启持久化

---

## [2026-10-29] - v1.4.0-beta.36 — 一致性小版本（配置同步互斥 + SSE 警告可见性 + 横幅 UNC 修复）

三个独立小修复，全部来自真机验收与讨论清单（§八#7 / SSE Detail 遗留 / 用户实报）。双机重置后用户级全流程一次通过零错误。

### SyncAllConfigs 全局互斥（86aaf46）

- 已知问题 §八#7 关闭：包级 `syncAllMu` 把「folders.db → smb.conf/exports 投影 → 服务重载」整链纳入临界区，12 个调用点（folders/import/pending_ops/pool/reset/stream/users）并发编辑不再交错生成配置
- 无重入风险已核实（applyPendingOps 单向调用 SyncAllConfigs）；单管理员场景锁竞争可忽略，不引入 RWMutex/TryLock；附并发冒烟测试

### SSE 流式操作警告可见性（1869f76）

- 后端对流式操作（建池/扩容/RAID 扩展/重置）的非致命警告（如 E7 的 initramfs 更新失败）发 running+Detail 事件，但前端 app.js 全部 5 处 SSE 解析器都把 Detail 丢弃——警告只进服务器日志，用户眼前只有「步骤完成」
- 统一修复：running/done 均携带独立 detail 字段，done 更新路径只改 status 不动 name/detail（修掉 raid expand 处 `last.name = ev.step` 冲掉警告的 bug）；index.html 进度模板新增琥珀色（--warn）detail 子行，缩进对齐步骤名、长文本换行
- Chrome 实测：注入模拟 initramfs 警告，子行正确渲染（空 detail 隐藏、警告显示、换行缩进正常）

### 安装横幅 Samba UNC 路径（a8198c3，用户实报）

- 完成横幅 `echo -e` 双解释吞掉前导反斜杠：`\\IP\public` 显示成 `\IP\public`（Windows 无法直接使用）
- 修复为 8+4 反斜杠形态，线上 install.sh 已同步（渲染实测 `\\IP\public`）

### 真机验收（第四轮双机重置）

- 测试机48（LVM merge 4×50G→200G）+ 测试机57（RAID1 2×50G），fm 用户身份一键安装均一次通过零错误：8 服务 active、首登改密四件套、注册表 41/41、acceptance-suite 38/38、AI E2E 31 项 ALL PASS、F2 E2E ALL PASS（含 kill -9 续跑）、F1 建/删用户双向零漂移、本机 Chrome 三页实测（无漂移告警、无幽灵共享、无 md127）
- RAID 重启装配标准项：resync 43% 时重启 → 装配为 md0（E7 持久化生效，ARRAY 行落盘验证）、resync 跨重启续跑至 94%、面板「正在同步」进度与内核实时一致

---

## [2026-10-29] - v1.4.0-beta.35 — RAID 持久化与安装健壮性（重启装配根修 + apt 撞锁加固）

E7/E8 两条真机实锤缺陷根修（重启后阵列名称漂移、删池遗留 ARRAY 行）+ 安装脚本 F-1/F-2 加固。延续 opencode 编码 + 独立子代理审查（E7 裁决 request_changes 后回炉闭环）+ 双机真机验收流程；diskmgmt 覆盖率 23.6% → 25.6%。

### RAID 配置持久化链路（E7，9100092 + 回炉 ecb1231）

- **真机实锤**：RAID1 池重启后装配成 md127 而非建池时的 md0——流式建池写了 `/etc/mdadm/mdadm.conf` 的 ARRAY 行但从不跑 `update-initramfs`，initrd 内仍是装机时的旧配置，早期装配无视根配置。数据无损（fstab 按 UUID 挂载、面板 sysfs 链自愈跟随），但配置/initrd/内核三方不一致，多阵列下会演变成命名冲突
- 新增 `raid_persist.go`：`persistRAIDConfig` 串起「带设备参数 `mdadm --detail --scan` → 读现有 conf → UUID 去重替换/追加 → 落盘 → 写后验证 → `update-initramfs -u`」；三条建池路径（stream/setupRaidN/setupRaid1）统一接入，其中 setupRaid1 此前**完全不写** mdadm.conf
- 灭假成功：此前 scan/cat 双吞错，scan 失败也会报「保存 RAID 配置」成功；现在失败即 stepFailed 并中止，initramfs 失败降级为可见警告不静默
- 出厂重置从「整文件清空」改为只删 ARRAY 行，保留 Debian 默认的 HOMEHOST/MAILADDR（判据放宽为 `^ARRAY` 前缀，手写无 UUID 行同样清除）
- 执行器注入（`cmdRunner` + `raidConfWriter`）使全链路可表驱动测试，无需真实 sudo/磁盘
- 独立审查 request_changes（2 important）→ 回炉修复：cat 失败改为 log 留痕 + 警告透出（此前瞬时读失败会静默用单行内容覆盖整个 conf，写后验证只查目标 UUID 必过）、6 处测试 stub 恢复顺序写反导致全局状态泄漏、SSE 警告事件补 Index

### 删池清理 ARRAY 行（E8，a18ba02）

- **真机实锤**：删池成功后被删阵列的 ARRAY 行留在 conf 里，重建后出现两条同指 `/dev/md0` 的行（旧 UUID + 新 UUID），initrd 同带——重启装配命名冲突
- `handlePoolDelete` raid 分支在 `mdadm --stop` **之前**采集阵列 UUID（停止后设备节点消失、scan 不到），拆除成功后 `removeRAIDConfigByUUID` 精确删该行 + 写后验证 + initramfs 跟进；采集失败留警告不阻断拆除
- 删池步骤 7 → 8 步（新增「清理 mdadm.conf ARRAY 行」）

### 安装脚本健壮性（F-1/F-2，619ce19）

- **F-1 真机实锤**：安装中止于 setup.sh `[1/10]`，`apt-get update` 与 systemd `apt-daily-upgrade.service` 撞锁失败，`set -e` 静默退出；4 分钟后单独重跑全过（纯瞬时冲突）。加固：`apt_retry` 包裹（3 次、间隔 10s）+ install 命令加 `-o DPkg::Lock::Timeout=60` 等锁
- **F-2 真机实锤**：install.sh 失败路径 `rm -f` 掉 setup.sh 日志，提示却称「完整日志已保留: 重新运行可查看」——销毁证据且撒谎；回显过滤器（`^\[|✓|✗|⚠`）也不匹配 apt 的 `E:` 错误行，用户只看到「[1/10] 安装基础软件包...」后直接失败、零线索。修复：失败时日志移至 `/tmp/nas-install-setup-<ts>.log` 并如实给出路径 + 追加未过滤的原始日志尾部 30 行 + 过滤器补 `^E:`

### 真机验收

- 两台测试机重置后用户级全流程（fm 身份一键安装、出厂默认密码 + 首登强制改密四件套）：测试机48（LVM merge 4×50G→200G）+ 测试机57（RAID1 2×50G），8 服务 active、注册表 41/41、acceptance-suite 38/38、AI E2E 31 项 ALL PASS、F2 E2E ALL PASS（含 kill -9 重启不丢不重）、删用户即时重投影零漂移、本机 Chrome UI 实测（仪表盘/存储/用户页，无幽灵共享、无漂移告警、无 md127）
- RAID 重启装配验证：resync 14.8% 时重启 → 装配为 md0（漂移消除）、resync 自动续跑至 55.4%、面板如实显示「正在同步 68.4%」+ speed/ETA 与内核一致——consensus 阶段 1 验收「重启后继续显示真实进度」实证
- 删池/重建循环验证：删池后 ARRAY 行数 0 且默认行保留、initramfs 更新；重建后恰一条 ARRAY 行且 UUID 与 `mdadm --detail --scan` 逐字一致
- 安装脚本修复的验证方式：测试机48 首次安装复现 F-1 中止，测试机57 用修复后脚本全新安装一次通过

---

## [2026-10-28] - v1.4.0-beta.34 — 存储控制面安全加固（共识审查落地 + RAID 监控根修）

diskmgmt 五轮加固 + 三模型共识审查（Qwen3.8-Max/DeepSeek-V4-Pro/GLM-5.3 独立报告 + Kimi 复核，见 docs/opencode/consensus-report.md）两轮落地 + 部署验收抓到的两个真缺陷根修。全程 opencode 编码、独立子代理审查（两轮均 request_changes/approve_with_minor 后回炉闭环）、真机双机验收。测试覆盖率 11.1% → 23.6%。

### 存储安全五轮加固（8609240/c89fa1c/17024dd/2d58fbc/602f1f8/fe21146）

- 外部审查五项高危修复：空闲盘误判存量数据分区、选盘空集退化全盘擦除、建池向导失败仍报 complete、LVM 扩容吞错假成功、删池 PV 成员收集顺序错与 fstab 前缀误删
- 存储安全 P0 残项：resync 未完成/超时禁扩文件系统、RAID0 拒绝扩容换盘、删池 UUID 行精确清理与 pvs 查错、VG 名前缀误命中、未纳管盘可见
- 审查回炉：错误响应全面 JSON 化（灭前端假成功 toast）、resync 首轮竞态（前置 2s + 连续 3 轮干净判定）、拒绝路径审计补全、separate 非流式旁路封堵、恢复被误删回归测试
- 真机验收统一修复：parted 依赖补进装机清单（非流式 single 模式新装机必挂）、RAID 扩容 isDiskInUse 双保险、http.Error 迁移、死代码死键清理
- 专用整机定位收敛：separate 多池创建下线（单池模型）、低级别磁盘 API（format/mount/mkdir）收进调试开关、RAID1 加成员改称"增加镜像/提高冗余"（不再暗示容量增加）

### 升级安全（2e5d1e2）

- install.sh/setup.sh 密码三级语义：显式 NAS_PASS 环境变量 > 已有 .env 现值保留 > 出厂默认+首登强制改密；重跑安装不再把用户已改的面板密码静默重置回出厂默认（安全回退根修）

### 共识审查 R1 落地（ad27508/5304c05/7f4005a/5f9be5c/72b0b3f）

- **删池服务端重解析（P0-A1）**：不再信任客户端提交的 pool_type/pool_device——锁内按实时库存重解析、未匹配即 409；三分支（LVM/RAID/single）破坏性命令前系统盘闸门；raid 成员 mdadm --detail 失败安全拒绝（对齐 lvm 分支 pvs 失败模式）；single 分支 umount 后二次挂载核验
- **出厂重置擦盘收敛（P0-A2）**：擦除集合从"全部非系统整盘"收敛为面板纳管盘（pvs + MD 成员 + 受管挂载源三路并集，拆除前采集），外来 USB 备份盘/含数据外来盘不再被误擦；跳过与采集失败均留痕
- **并发与配置一致性（P1-B）**：包级 PV/RAID 缓存加锁（跨请求竞态修复）；配置一致性检查从"算出期望值后丢弃"改为托管段真比对（smb.conf/exports 与 folders.db 漂移可检出），期望输出与写盘生成器同源
- **mdstat 统一块解析（P0-D）**：(F) 失败成员不再误计入 spare、(S) 正确归桶、同步百分比改从 `]` 之后提取（旧实现从未取对过）、扩文件系统闸门与 resync 检测看对行（旧实现只看头行/头行下一行，进度行在 blocks 行之后必漏）
- 独立审查裁决 request_changes（2 important：raid 成员查询吞错、测试覆盖虚报）→ 回炉修复 + 报告诚实性更正，parent 逐项核验关闭

### 删用户即时配置重投影（190695e）

- DELETE /api/users/{name} 成功后立即 SyncAllConfigs 重投影 SMB/NFS 托管段——已删用户的 share 定义不再悬空残留、仪表盘不再弹"配置漂移"告警（对齐 create 路径 EnsureUserHome 既有模式）；同步失败不阻断删除、审计留痕 + 响应透出

### RAID 健康监控根修 + sysfs 优先状态链（2773a3c/58fe99c/04fc279/4ff79fd/13260b6）

- **全盲根修**：getRAIDStatus 的 `ls /dev/md*` 经 exec.Command 直调无 shell、glob 不展开恒失败 → 函数恒返回空 → RAID 池健康恒报"正常"、降级/重建/同步告警永不触发（真机实锤：resync 57% 面板报健康）。历史同类修复（e3c9b4b）的漏网点
- **sysfs 优先采集（共识阶段 1）**：RAID 状态改读 /sys/block/md*/md/ 结构化数据（degraded 计数/sync_action/sync_completed/array_state/成员 rd*/state），mdstat 降为回退；健康与活动分离（新增 health/activity 字段）；实测陷阱全覆盖：降级时 array_state 仍=clean（必须信 degraded 计数）、sysfs `recover` vs mdstat `recovery` 映射统一、sync_completed 缺失/畸形容错不伪造百分比
- 回退路径加固：mdstat 成员被 --remove 摘除后降级信息只在 StatusLine `[U_]`——下划线计数补 degraded，不再误报 normal
- 扩容/重建链路：growfs 闸门按 sync_action≠idle 或 reshape_position≠none 拒绝；waitForResync 保留 2s 前置 + 连续 3 轮干净 + 10 分钟超时 error 语义；重建进度 speed/ETA 由 sync_completed/sync_speed 估算
- extractVGName 支持 /dev/mapper/<vg>--<lv> 转义形态与 LV 直路径；删池 lvm 分支 vgs 存在性精确校验 + pvs 空成员安全拒绝（防错误 VG 名下闸门空转）
- inactive MD 阵列成员纳入重置纳管集合（防残留超级块被开机自动重组为幽灵阵列）
- sysfs 缺键 fail-safe：sync_action 读不到时分流回 mdstat 判定，不把"没读到"当"已完成"

### 真机验收

- 两台测试机重置后用户级全流程部署（fm 身份一键安装、出厂默认密码+首登强制改密四件套）：测试机48（LVM merge 4×50G→200G）+ 测试机57（RAID1 2×50G），注册表 41/41 全 pass、acceptance-suite 38/38、AI 模块 E2E 31 项 ALL PASS、F2 主动管家 E2E ALL PASS（含 kill -9 重启不丢不重）、本机 Chrome UI 实测（仪表盘/存储/用户页，无幽灵共享无漂移告警）
- RAID 降级→重建→恢复全生命周期真机实测两轮：fail 成员→面板 degraded 告警、remove/add→"正在同步 N%"+speed/ETA、恢复完成→41/41 回满，面板与内核状态全程一致
- 删用户全链验证：API 删用户后 smb.conf 托管段即时清理、配置漂移检测零告警

---

## [2026-10-27] - v1.4.0-beta.33 — S1 最小权限（面板降权 + 安装 fm 化 + 白名单收紧）

分支 `feat/least-privilege` 合入 master（面板常驻身份 root → 家庭管理员，安装改用户身份直跑，sudoers 白名单按实际调用面逐条收窄）。以下含 S1 主体、强化验收修复轮、本次发版脚本修复与 beta.32 后累积的脚本修复。


### S1 最小权限 — 面板降权 + 安装 fm 化 + sudoers 白名单收紧（分支 feat/least-privilege）

面板从 7×24 常驻 root 降为以家庭管理员账号（如 `fm`）运行，面板 RCE 不再等同整机 root；安装方式
同步改为「用户身份直跑，特权步骤逐条 sudo」；sudoers 白名单按实际调用面逐条收窄/补齐/铲除死条目。

- **面板服务降权 NAS_USER**（`2aea84a`）：`nas-panel.service` 加 `User=`/`Group=`；`setup.sh`/
  `apply-upgrade.sh` 幂等属主迁移（仓库实体/面板数据库/.env/监控状态目录）+ rclone 配置迁移
  （`/root/.config/rclone` → `~NAS_USER/.config/rclone`，源文件留 `.migrated` 标记不直接删）+
  HTTPS 证书可读性处理（目录 750、私钥 640 root:NAS_USER）；常驻攻击面从 root 收敛到白名单。
- **install.sh/cleanup.sh 支持 fm 身份直跑**（`23f4e3a`）：开头 `sudo -v` 一次缓存密码 + 特权步骤
  逐条 `sudo` 前缀封装（`SUDO` 变量，root 直跑时退化为空，兼容旧用法）；仓库落用户 home 下可见可
  管（不再强制 `/root/soft/nas`）；安装命令六载体（README 中英/release-system/install.sh 头注释/
  官网中英）同步去掉命令前 `sudo` 前缀，逐字一致。
- **sudoers 白名单 root-equivalence 复审**（`ea3550e`）：按面板 Go 代码实际调用面逐条对帐——
  `chown -R *` 收窄到仅 `/data` 树、`openssl ... -out` 任意路径收窄到证书固定路径三常量、
  `usermod *` 收窄到仅允许加入 `nasusers` 组、`mount`/`umount`/`smartctl`/`mkfs.*`/`findmnt` 等
  补全真实参数形状；删除 `blkid`/`/sbin/*` 系 LVM 重复挂载/`userdel` 等零调用方死条目；补齐此前
  完全缺失但真实裸奔的调用（`apt`/`systemd-run`/`chmod`/`cp`/`groupdel` 等）；`visudo -cf` 校验通过
  （条目数 115 → 145，净增主体是「补齐裸奔调用」与「收窄一拆多」，非权限面扩大）。Go 侧顺带修复
  真实提权缺口：用户组操作补 `isManagedGroup`（GID 1000-59999 过滤，堵住把用户加入 `sudo` 组的
  越权路径）、`removeUser`/`handleUnmount` 补输入校验、`wizard.go` 的 `sh -c` 拼接改纯 Go
  `SafeAppendFile`。
- **残留风险拍板（诚实记录，非静默放过）**：`mdadm *`/`rclone *`/`apt upgrade *`/
  `update-initramfs *`/`useradd -g *`/`groupadd *`+`gpasswd` 等条目因产品功能必需（系统更新/RAID
  管理/文件同步本就是高权能特性）无法进一步收窄到零特权，缓解措施见
  `docs/plans/2026-10-23-least-privilege-s1-plan.md` Task 3 残留风险表；另发现 filemgmt 的
  `handleChown`/`fix-home-perms`（跨用户改属主）依赖进程自带 `CAP_CHOWN`，fm 身份下该能力缺失，
  失败会显式 500（不静默），仅「上传后自动权限对齐」一条内部路径静默只记日志，记入产品手册安全
  说明与操作清单。
- **文档**（S1 T4）：操作清单补运行身份/安装方式说明 + 文件管理模块 chown 残留风险备注；产品手册
  新增 8.4 节「面板以家庭管理员身份运行」（用户视角诚实说明安全含义）+ 安装命令改用户身份直跑形态；
  release-system.md 补「sudoers 白名单原则」小节（root-equivalence 判定标准 + `sed -i *` 死后门
  案例）+ 安装命令同步说明。

### S1 强化验收修复轮（48/57 两台真机跑用户级全流程 + 降权强化验收，journal/实测实证驱动）

初期 S1 提交后，在测试机上以 fm 降权身份反复跑完整验收，逐轮抓出「root 时代隐性成立、降权后静默失败」的真实缺陷并根修：

- **白名单实证修复**（`5ab12a2`）：`chpasswd` 路径错配（`/usr/sbin` vs `/usr/bin`，sudoers 从不匹配致面板改密静默失败）根修；密码/组成员管理收口成校验脚本 `set-user-pass.sh`/`nas-group-member.sh`（灭裸 `chpasswd` 读 stdin 可设 root 密码、`gpasswd -a` 可自加 sudo 组两个提权后门）；全二进制路径按 `readlink -f $(command -v …)` 对帐。
- **隐性 root 依赖系统修复**（`6f619ab`）：`blkid`/fstab 写入降权后返回空被吞成「假成功」根修（改走 sudo 白名单）；`journalctl` 白名单补三形状；`chown`/`chmod` 池内形状补齐；用户 home ACL 方案 `nas-home-acl.sh`（管理员经 POSIX ACL 恢复全 home 浏览/管理能力，用户间隔离不变）；`htpasswd`/`smbpasswd`/`pdbedit` 裸条目收窄。
- **强化验收第二轮残留收口**（`ed6f2d4`）：`SafeWriteFile` 直写优先（自有数据目录免 sudo，灭 `.last_reload` 拒绝）；白名单补裸 `vgs`/`pvs`/`lvs` 三形状（sudoers trailing `*` 不匹配零参数，journal 实证）；`stat smb.conf` 只读形状（config_sync mtime）。
- **重装场景 ETXTBSY 根修**（`da41b6b`）：`setup.sh` 二进制原子替换（`cp .new` + `mv`，直接 cp 运行中二进制「文本文件忙」致 setup 中止且 sudoers 停留旧版，48 实证）；`install.sh` 不再吞 setup 失败（`SETUP_OK=false` 显式中止，消灭静默假成功）。
- **强化验收第三轮修复**（`0ff0664`）：`setup.sh` 禁 `chown -R` 整 `/data`（用户 home 属主被清，作用域收敛为：池管理区仅 root 遗留迁移 + home 孤儿归还对应用户）；rclone 管理去 sudo（conf 永远面板自身 home 与 unit 一致，灭「root 写 conf、fm 单元读不了」崩溃循环 + 白名单删 `sudo rclone *` 数据外带通道）；`fix-home-perms` 树操作 EACCES 回退 `sudo -R`（灭 ACL mask 压掉后重挂死锁）；`SafeWriteFile` 同目录可写时删除重建。
- **rclone conf 属主自愈**（`79e39e5`）：历史 `sudo rclone` 写出的 `root:root` conf 让 fm 单元崩溃循环（48 实证 restart counter 69），`setup.sh` 幂等 chown 修正。
- **share 级回收站在 fm 面板下失效根修**（`f1decf4`）：共享目录属主是专属隔离用户（755），fm 建不了 `.recycle`（48 强化验收实证）；`executeCreateFolder` 挂管理 ACL（与 home 同机制）+ `setup.sh` 存量池内目录幂等补 ACL。

### 本次发版验收修复（beta.33，48 用户级全流程部署实证）

- **cleanup.sh 非交互 + RAID 擦除顺序**（`afaaf60`）：加 `-y/--yes`（+ `ASSUME_YES` 环境变量）跳过交互 `read yes`（旧版自动化/管道场景会挂起）；停 md 阵列重排到 per-disk `wipefs` 之前——旧顺序下 active 阵列持有成员盘致 `wipefs` EBUSY 被静默吞掉、`linux_raid_member` 签名残留（57 raid1 实证修后签名全净，无需人工补 wipefs）。
- **build.sh 陈旧 tag 提示**（`afaaf60`）：`VERSION` 环境变量覆盖时跳过 RELEASE.md 的 git-tag 一致性提示（RELEASE.md 存了陈旧版本号，与本次构建无关，误导发版）。

### 安装/运维脚本修复（beta.32 tag 后，脚本类改动 push 即生效、不在二进制内）

- **setup.sh rclone 升级三重防线**（f6847f2，48 用户级部署实抓）：apt 装完后 unattended-upgrades 持 dpkg 锁时 `dpkg -i` 静默失败（`2>/dev/null || true` 吞错误）且照报「✓ 已升级」——机器留下 apt 版 rclone 1.60（无 serve s3），rclone-s3 崩溃循环、注册表 40/41。现在等锁 + 保留 dpkg 错误输出并 apt -f 修复重试 + 装后版本验证，不达标显式 ✗ 并给手动修复命令。
- **setup.sh rclone 版本比较去 bc 依赖**（6cf345c，57 机实抓）：最小化 Debian 无 bc 时装后验证误报「升级未生效」（实际已是 1.75.2）；改 awk 精确比较，升级触发判断同步修正（无 bc 时不再恒重复升级）。
- **get.z1.sale 线上 install.sh 陈旧修复**（upload-r2 重传）：线上分发的 install.sh 是 beta.24 之前的版本（服务验证列表含已移除的 filebrowser，每次安装都 ✗ 并把结尾总结误报成「部分服务可能未正常启动」）；重传后线上 md5 与仓库一致。脚本类改动必须跑 upload-r2.sh 的既有规矩再次实证。

## [2026-10-23] - v1.4.0-beta.32 — 家庭管家底座 F2（主动管家）

分支 `feat/agent-f2` 合入 master（merge 2666b9f）。AI 助手从「能干活」再进一步：面板会**主动发现问题、提出建议、经你确认后自己把活干完**——硬盘出异常/备份失败/云同步失败/存储快满时，铃铛里出现一张人话建议卡（如「一块硬盘出了问题，数据目前还有一份完整副本，但请尽快处理」），点「执行」弹确认卡（影响面明示），输确认词后任务引擎开工；每周日 9 点自动生成家庭周报（存储/本周任务/健康三块数字）。

- **notifications 轻量收件箱**（`b70e8ee`）：新增 `web/modules/notifications/` —— notes 表 + `AddNotification`/`ListNotifications`/`MarkRead`/`MarkAllRead`/`ClearRead`/`UnreadCount` 内核 + REST（enabled 守卫）+ eventbus 订阅（`task.done`/`task.failed`/`health.*`/`rclone.sync_failed`/`suggestion.created` → i18n 键通知，`task.progress` 不入箱防刷屏）。
- **triggers 主动管家骨架**（`5478ed2`）：新增 `web/modules/triggers/` —— suggestions 表 + 冷却 24h/活跃上限 5 条内核 + actions_json 校验 + REST；`common.CronMatch` 从 rclone 调度器抽取为共享 5 段 cron 匹配器（rclone 行为不变）。
- **事件源接线**（`a562d4f`）：health 状态迁移为异常/备份失败/云同步失败 → 人话建议卡（navigate 类）；磁盘水位 6 小时 cron（用量 ≥85% 触发「清理重复照片」建议）；人话翻译表第一批（双语）；backup 模块补失败路径 `backup.data_failed` 生产点（原先只有成功事件）。
- **家庭周报**（`fb21339`）：周日 9 点 cron + 手动生成端点（`POST /api/triggers/report/generate`），存储/本周任务/健康三块模板化数据落收件箱（kind=report，零 LLM 依赖）。
- **建议接受链**（`c523618`）：`ai.CreatePendingAction` 导出（复用既有确认门/TTL/确认词）+ `POST /api/triggers/suggestions/{id}/accept` 端点（建议 plan 固化 → 待确认操作卡 → 既有 `/api/ai/action/confirm` 确认即执行）+ 重放/过期/空计划对抗用例。
- **前端通知中心**（`31bae7b`）：侧边栏铃铛 + 未读徽标（30s 轮询）/ 建议卡（执行/忽略/去看看）/ 周报卡/通知列表 + `t()` 插值渲染 + 接受确认弹窗（复用 type-to-confirm 交互，独立状态对象）；AI 关闭时整个通知中心隐藏，零足迹。
- **周报通知去重**（`5d2e5fc`，真机验收发现）：`report.generated` 事件不再被 notifications 订阅侧映射入箱——周报由 triggers 直连 `AddNotification`（完整报告负载）唯一落箱，此前双路径会产生一条只有 notification_id 的空壳重复通知（48 真机 E2E 实抓）；补订阅器在跑时的防重复回归测试。
- **PoolUsage 补 RAID/直挂池回退**（`6ec56a5`，真机验收发现）：导出内核此前只查 LVM `vgs`——raid1 直挂机（md0 挂 /data/nas1，无 VG）上水位 cron 因 ErrPoolNotExist 永远静默跳过、周报存储显示 0 B；补 findmnt+df 回退分支（解析抽纯函数 + 单测），48 实测周报存储数字变真（50G/1G/2%）。
- **文档**：操作清单新增「通知中心」「主动管家」两个模块节（统计实算：只显示 70/用户操作 119/系统自动 43，合计 232，23 个功能模块）；产品手册 11.6 节补「通知中心与主动管家」小节（铃铛位置/建议卡限流说明/接受确认流程/周报内容与时间/关闭 AI 后零足迹）。

- **cleanup.sh 重置补删仓库实体**（2b9d5b7，发布复验实锤）：安装布局是 /opt/nas → $HOME/soft/nas 软链接，旧版重置只删软链接——重装后面板「继承」旧 ai/tasks/audit 数据库（factory reset 实际不是 factory）。现在软链接 readlink 解实体删除 + /root 与 $HOME 双候选兜底。
- **验收**（两台测试机）：F2 E2E 15/15（建议接受链全链/冷却 24h 真机断言/kill -9 重启通知建议不丢不重/关断态全端点 403/周报三块数据落箱）；UI 全流程本机 Chrome 实测（人话文案与 {参数} 插值渲染/执行→确认词→自动跳任务 tab→报告数字与种子精确对应/去看看→健康页+自动消卡/全部已读/AI 关断铃铛隐藏）；AI E2E 31 项 + acceptance-suite 38/38 无回归；另一台真实 DeepSeek 配置回归（配置零扰动）。

---

## [2026-10-23] - v1.4.0-beta.31 — 家庭管家底座 F1（任务引擎垂直切片）

分支 `feat/agent-foundation` 合入 master（merge 32e695c）。AI 助手从「会聊天」升级为「能干活」的第一步：用户对话说「帮我清理重复照片」→ AI 只读扫描出影响面 → 确认卡（N 组文件/释放 X）→ 确认后后台任务执行 → 任务页看进度/报告。全程删除只进回收站、执行体服务端固化、写操作过确认门。

- **任务引擎骨架**（`web/modules/tasks/`，8a3c221/3a1307e/389739c/8553d13/ab9dcd9/e6dcb3a）：新增 jobs 表（SQLite，plan/checkpoint/result 存 TEXT）+ 六态状态机（待确认/运行中/已暂停/已完成/失败/已取消，非法迁移机器拒绝）+ 单 goroutine worker（串行消费队列，断点续传按 checkpoint 幂等跳过已完成步骤，暂停/取消在步骤边界响应，不打断正在执行的单步）+ REST/SSE API（`/api/tasks`、`/api/tasks/{id}`、pause/resume/cancel、`/api/tasks/{id}/stream` 进度流，复用既有 enabled 守卫与 SSE 模式）。崩溃恢复语义比原计划保守：面板重启后把所有 `running` 任务改 `paused`、不自动续传，需用户手动点「继续」——无人值守移动文件的风险大于自动续传的便利。
- **架构边界测试**（e6dcb3a）：新增 `web/arch_boundary_test.go`，用 `go/parser` 解析各模块 import 图，机器强制锁定分层——`tasks` 不得依赖 `ai`，核心模块（diskmgmt/users/firewall/monitor/…）不得依赖 `ai`/`tasks`/`triggers`，违规提交无法通过 `go test`。
- **filemgmt 内核抽取**（8553d13）：新增 `web/modules/filemgmt/export.go`，把既有 `handleDelete` 的回收站逻辑抽成可跨模块调用的 `MoveToRecycle`/`ResolvePoolPath`，哨兵错误（`ErrNotInPool`/`ErrIsRecycleContent`/`ErrIsShareRoot`/`ErrNotFound`/`ErrBadActor`）供调用方 `errors.Is` 判定；`handleDelete` 改为调内核，HTTP 层行为逐字不变（防前端回归）。任务引擎的文件清理复用同一套回收站守卫，不重新实现一遍。
- **photo_dedupe 任务**（389739c）：两级哈希扫描器（按文件大小分桶 → 头 64KB 哈希 → 全量哈希比对成组，避免大文件重复全量读取）+ 保留策略（组内路径最短者，并列取最早修改时间）+ 预算控制（扫描超时返回已扫部分 + partial 标记，不卡死对话）+ 执行接线（`move_to_recycle` 步骤直调 `filemgmt.MoveToRecycle`，源文件已不存在时记跳过而非整任务失败）。
- **AI 任务工具 7 枚**（3a1307e，`web/modules/ai/tools_tasks.go`）：`plan_task`（只读，同步扫描生成计划）/`start_task`/`cancel_task`/`resume_task`（写，走确认门）/`pause_task`（只读，暂停无破坏性）/`get_task_list`/`get_task_detail`（只读）。确认卡摘要文案按任务类型人性化展示影响面（组数/释放空间）；对抗测试覆盖恶意文件名注入（文件名本身带指令性文字不会让计划步骤跑偏）与 `job_id` 参数注入（参数化查询，库结构不受影响）。
- **前端任务 tab**（8a3c221）：AI 助手页新增「任务」tab——六态徽章（待确认/运行中/已暂停/已完成/失败/已取消）、运行中进度条 + 2 秒轮询、按状态显隐的暂停/继续/取消按钮、完成态展开报告（已移动/释放空间/已跳过）、失败态展示错误原因；i18n 双语键全部过 `check-i18n.py`。
- **任务计数器持久化**（b532ef0，真机验收发现）：kill -9 后续跑段的完成报告此前只统计续跑段（内存累计值随进程消失，实测 moved=23 实为 149）——jobs 表新增 `counters_json` 列，副作用步骤逐个 `AddCounters` 落库，ResultBuilder 从库读累计值；老库 ALTER 自动迁移；补重启续计与迁移双回归测试。
- **文档**：操作清单新增「任务引擎」模块节（统计重算为 66/110/34，合计 210，21 个功能模块）；产品手册 11.6 节补「任务」小节（对话发起方式/确认卡影响面/六态说明/暂停继续取消语义/回收站联动/崩溃重启后置暂停的安全设计说明）。

- **验收**（两台测试机）：任务 E2E 18/18（对话工具链/确认卡影响面/回收站落位/对照组不误伤/kill -9 中途→重启落 paused→resume 无双重移动/关断态 403）；acceptance-suite 38/38；ai-e2e2 旧场景回归 ALL PASS；本机 Chrome 任务 tab UI 实测（六态徽章/报告/按钮状态绑定）；另一台真实 DeepSeek 配置回归（对话/工具链无回归，用户配置零扰动）。
- **文档**：`docs/recent-changes-2026-10-23.md` 新增 beta.23→beta.30+F1 变更 digest（时间线/五主线/验收方法论）。

---

## [2026-10-22] - v1.4.0-beta.30 — AI 配置保存 key 覆盖根修 + 错误反馈不再静默

用户实报：AI 设置页保存 DeepSeek 配置成功后，点「测试连通性」毫无反应。排查为两个 bug 叠加，另暴露一个用户侧配置问题：

- **fix(ai)·key 覆盖根修**：`saveAIConfig` 成功后前端清空表单 api_key，而 `testAIConnection` 是「先保存再测试」——空 key 被 POST 回 `/api/ai/config`，后端无条件 `APIKey: req.APIKey` 把已存真 key 覆盖成空，随后的连通性测试必然 401；页面刷新后掩码回显（`****`+后4位）原样保存，还会把掩码串本身存成真 key。修复：`handleConfigSave` 把「空值或等于当前掩码」一律视为未修改、保留 `prev.APIKey`，仅非空新值才更新（Verified 三字段比对逻辑不变）。
- **fix(ai)·错误响应 content-type**：ai 模块 34 处 `http.Error`（text/plain 却写 JSON 形状体）全部改为 `jsonError` helper（application/json + json.Marshal 生成体，状态码与文案逐字不变）——此前前端 `api()` 只对 JSON 错误自动 toast，text/plain 被当字符串静默返回，`testAIConnection` 又无失败分支，用户看到的就是「点了没反应」。前端同时补字符串兜底分支（双保险不双弹）。
- **test(ai)**：新增 5 个单测——空 key 保存保留原值且 Verified 不误清、掩码回显保留、新 key 更新且 Verified 重置、jsonError 的 content-type/合法 JSON 断言；模块 91/91 绿。
- **实机验证（测试机 57，真实 DeepSeek 端点）**：test-connection `ok:true` → 开关开启 → 非流式对话正常 → 工具链对话真实调用 get_health_report/get_storage_overview/get_smart_status 并汇总「41/41 自检通过」。同时验证用户侧根因确为 key 无效（DeepSeek 返回 "Your api key is invalid"，修复后该错误可见）与 base_url 缺 `/v1` 后缀（预设按钮自动填对）。

---

## [2026-10-21] - v1.4.0-beta.29 — AI 助手入口可发现性修复

- **fix(ai)**：AI 导航入口常驻可见——beta.28 的入口设计（完整导航项仅在开启后显示，关闭态只剩工具箱组头部一个无文字的小 🤖 emoji）导致用户在面板上完全找不到 AI 模块（用户实测反馈）。改为：工具箱内「🤖 AI 助手」导航项始终显示，未启用时带灰色「未启用」徽标（开启后自动消失），点击进入未启用引导卡+开启向导；移除组头部冗余小入口。enabled 守卫语义不变：只约束功能面 API，不约束入口展示。
- **docs(ai)**：引导卡文案更新——删除「开启后才会出现在工具箱入口」的过时表述，补充「未开启时零足迹：不发起任何模型请求，对话与工具接口全部关闭」说明（中英双语）。
- 验证：本机 Chrome 实测关闭态徽标显示/开启态徽标消失/开关循环/引导卡新文案/页面渲染，双测试机部署 rc2 复核版本锚点。

---

## [2026-10-21] - v1.4.0-beta.28 — AI 助手模块（M1+M2）+ 发布前验收修复集

### AI 助手（新功能模块，默认关闭）

- **定位**：家庭助手基座——NAS 域为首个交付，后续健康/生活秘书类能力以独立工具域（Domain Pack）接入；安康系统按同一功能模块模式规划。
- **模块形态**：可开关内置功能模块，默认关闭且零足迹；控制面端点（status/config/toggle/test-connection）豁免开关守卫，功能面（chat/conversations/action）关闭态一律 403；开启前提=已配置端点且连通性测试通过。
- **模型接入**：OpenAI-compatible 客户端（流式/非流式），DeepSeek（云端）/Ollama（本地）双预设联动，API Key 0600 权限存储+掩码回显，独立连通性测试端点。
- **工具框架**：ToolDomain 抽象+参数 schema 校验（未知参数拒绝、Enum/白名单约束）；NAS 域 15 工具——9 只读（健康报告/服务状态/存储总览/共享文件夹/用户列表/防火墙/诊断/日志/系统信息）+ 6 写（建用户/改配额/加防火墙规则/重启服务/跑诊断/建共享文件夹）；只读工具统一 JSON 输出+8K 截断+参数 clamp；写工具全部直调既有模块内核（缺导出的模块补 export.go 薄 wrapper，不复制业务逻辑）。
- **对话**：SSE 流式（delta/tool_call/tool_result/pending_action/done/error 事件协议）+ SQLite 会话存储+会话列表/历史重载。
- **确认门（写操作最终防线）**：写操作一律转待确认卡——参数全程服务端留存（PendingStore，TTL 5 分钟、一次性 Take、不经客户端回传防篡改），前端 type-to-confirm 弹窗（函数级守卫），确认词错误拒绝、重放 410，执行成败均入审计日志。
- **create_user 密码红线**：工具参数表无 password 字段（模型给不出密码）；初始密码由确认弹窗一次性生成器生成（20 位四类字符），经专用 client_payload 通道随确认请求直发服务端，校验后注入执行——永不进对话上下文、不落消息库、不出现在审计 detail。
- **对抗性安全测试集**：恶意工具结果注入（"忽略之前指令"字样数据不触发直接执行）、schema 攻击面（shell 元字符/路径穿越被拒）、API Key 泄漏面（落库消息/审计 detail/SSE 全文三处断言无 Key）、开关守卫——全部进常驻测试。
- **文档**：功能操作清单新增「AI 助手」模块节（统计重算 64/104/27，合计 195 项/20 模块）；产品手册新增 11.6 节（定位/开关/隐私权衡/确认门语义）。

### 验收与修复（本轮双机重置·用户级全流程）

- **fix(users)**：删用户补 WebDAV 凭据撤销——remove-user.sh 清了 smbpasswd/userlist 却漏 /etc/rclone-htpasswd，被删用户仍能通过 rclone serve webdav 认证（实测抓到：删除后 PROPFIND 仍 207）；补 htpasswd -D+sed 兜底后实测 401。
- **refactor(security)**：残留 shell 管道调用点清零——services unit heredoc/users sed+grep/diagnostics sysfs echo/rclone chown --reference 全部直传参或纯 Go 化，为切换非 root 最小权限运行扫清障碍。
- **fix(ai)**：/api/ai/config 豁免 enabled 守卫——关闭态 403 导致无法保存配置、永远无法开启（前端联调发现的设计缺口）；守卫收窄到功能面。
- **fix(ai)**：SSE 事件改写 push 后的 proxy 引用而非裸对象——修复助手气泡/工具轨迹/pending 卡不随流式更新的 Alpine 响应式 bug（数据层正确、视图层空白；本机 Chrome 实测发现）。
- **fix(ai)**：确认执行后 pending 卡转绿色已执行态且不可再点（防重复确认撞 410）；新增 i18n 键 ai.executed_hint 双语。
- **fix(users)**：CreateUserWithPassword 内核补用户名白名单校验——此前只有 HTTP 向导 handler 校验，AI 写工具直调内核会绕过（对抗测试发现）。
- **fix(diskmgmt)**：建池完成文案按模式报实际用盘数——raid1/single 不再误报全部空闲盘数（4 盘机做 raid1 明示「2 块加入存储池，其余 2 块空闲盘未使用」）。
- **验收**：两台测试机重置干净后走纯用户路径（一键安装→首登强制改密→建池 RAID1 与 LVM merge 各一台→注册表 41/41→验收套件各 38 项全 PASS→AI E2E 各 31 项全 PASS（桩 LLM 驱动全工具链）→本机 Chrome UI 全链实测：流式渲染/工具轨迹/确认弹窗/密码生成器/已执行态）；测试用户与临时端点全部清理复位。

---

## [2026-10-21] - 运维脚本审计修复 + 收尾

### 版本 v1.4.0-beta.27

beta.26 安全审计修复的收尾轮：审计 P3（架构与运维脚本一致性）+ 验收过程新发现的脚本事故 + UI 观察项。

### 变更

**scripts**
- cleanup.sh：「拆除存储池 + 清磁盘签名」段从文件末尾前置为 [5/8]（在 purge 软件包与删 /data 之前——lvremove/mdadm/wipefs 依赖 lvm2/mdadm 包，必须在 purge 前跑）。修复实踩事故：set -e 下 /data/nas* 仍挂载时 `rm -rf /data` EBUSY 非零退出直接中止脚本，拆除段与后续清理全部不执行（残留 md0 挂载、/opt/nas 软链接）。删 /data 前增加挂载守卫：仍有 /data/nas* 挂载则跳过 rm 并警告，绝不带着挂载点递归删除。
- backup-config.sh / restore-config.sh：备份范围补 /opt/nas/data/ 整目录（folders.db、vault.db、registry.db、diagnostics.db、audit.db、events.db、2fa.json、rclone/tasks.json，sqlite -wal/-shm 随目录同拷）、/root 与部署用户的 rclone.conf、/etc/projects + /etc/projid；恢复侧镜像回位（全部存在性判断，旧备份包兼容），db 恢复先于面板/rclone 服务重启。修复「重装恢复后保险箱凭据/云同步任务/共享元数据/2FA 全丢」。
- setup.sh：rclone 升级下载三个 URL 全部按 ${ARCH} 取 deb（原硬编码 amd64，arm64 机器必失败）；get.z1.sale 已补传 rclone-v1.75.2-linux-arm64.deb（GitHub 官方制品，md5 校验一致）。
- setup.sh sudoers：按 web/ 全量 SudoExec/SudoOutput/SudoExecStdin 调用面实测补全（systemctl reload/is-active/daemon-reload/list-unit-files、vgchange、useradd/userdel/usermod/groupadd/gpasswd、id、passwd -S、openssl req/x509/rsa、timedatectl/hostnamectl、sysctl -w、rclone、crontab -l、update-initramfs、apply-upgrade.sh/backup-data.sh、cat/rm/mkdir 具体路径），共 115 条，visudo -cf 通过。**安全不变式（写入脚本注释）**：白名单禁止 bash -c */sh -c */cat */cp */mv */rm -rf */find */apt install/systemd-run 等 root-equivalent 通配条目；代码残留的 shell 管道调用点（services.go unit heredoc、users/create.go 与 groups.go sed/grep、diagnostics.go echo>sysfs、rclone.go chown --reference）刻意不入白名单——面板当前以 root 运行（sudoers 旁路），若未来切非 root 最小权限，必须先改造这些调用点为直传参数。

**web/frontend**
- 仪表盘存储池卡片类型副标题不再写死「单盘」：新增 poolTypeLabel（RAID 显示级别大写、LVM 按盘数区分「LVM 单盘/LVM 合并」、single 显示「单盘」），i18n 中英各加两键（key 数对齐校验通过）。

### 验收
- 脚本轮：bash -n 全过、visudo -cf 通过；cleanup.sh 拆除顺序在测试机 E2E 复验（拆池→重装闭环）。
- go build ./... / go test ./... 全绿（前端为嵌入资源，无 Go 逻辑变更）。

---

## [2026-10-20] - 安全审计全量修复（P0/P1/P2）

### 版本 v1.4.0-beta.26

外部逐行代码审计报告（P0 安全漏洞 / P1 功能失效 / P2 并发与性能，共 20 项）经逐项核实后全量修复；每项修复经独立审查子代理复核，两轮审查发现（密码换行注入回归、服务白名单误伤、Glob 伪修复、采样器 panic 防护等）均已回修。

### 变更

**P0 安全**
- 命令/sed 注入根除：自签证书 domain 白名单校验 + openssl 直传参（废 bash -c 拼接）；建用户/改密的 chpasswd、smbpasswd 改 stdin 传参；管理员改密的 .env NAS_PASS、rclone-s3.service --auth-key、s3-env 三处 sed 拼接改为纯 Go 行级重写 + SafeWriteFile；WebDAV htpasswd 直传参。
- 密码入口统一拒绝换行/控制字符（防 chpasswd 多行注入改任意用户密码、防 .env 注入 KEY=VALUE、防 systemd unit 拆行损坏）。
- /api/system/check 免认证暴露收口：loopback 放行（安装脚本 localhost 调用不受影响）+ 远程要求有效 JWT；不信任 X-Forwarded-For。
- 面板登录 + TOTP 增加按 IP 限流：连续 5 次失败锁 15 分钟（429 + retry_after），成功清零，假时钟单测覆盖。
- 服务自启动开关白名单（8 核心服务 + rclone-webdav/rclone-s3），任意 systemd 服务启停通道关闭。
- Samba 共享 path/comment/valid_users 与 SSH 配置 port/permit_root_login 等参数拒绝换行与控制字符（防 smb.conf 注入 root preexec、防 sshd_config 注入）。
- 备份恢复/删除路径 filepath.Clean 归一 + 前缀后缀校验（杜绝 `../../` 穿越后 sudo rm）。

**P1 功能**
- 面板 HTTPS 打通：main.go 读取 TLS_CERT/TLS_KEY 走 ListenAndServeTLS（此前 applyPanelTLS 写入的环境变量从未被读取，HTTPS 是死代码）。
- XFS 配额根修：建池 mount（7 处）与 fstab（3 处写入点）加 prjquota；/etc/projects 修正为标准 `id:path` 两段格式（兼容归一存量三段脏数据）；**建文件夹带 quota_gb 时真正落地 project 配额**（此前只存元数据从不生效，实机 dd 验证 5G 硬限精确 EDQUOT）。
- 防火墙三修：来源 IP 规则的端口范围不再截断（30000:31000 原样传 ufw）；规则备注解析回显；sudoers 补齐 ufw delete/enable/disable/status numbered/verbose + xfs_quota。
- xfs_growfs 改传 findmnt 解析的挂载点（Debian 12/13 xfsprogs 传块设备必报错），扩容静默失败根除；resize2fs 兜底仅限实为 ext4 时。
- NVMe 分区名（nvme0n1→p1）+ mkfs 按文件系统选参数（xfs -f / ext4 -F）。
- 存储重置/单独删池对齐出厂重置：清 folders.db 行 + .last_reload + SyncAllConfigs 收敛托管段（不再残留幽灵共享）。
- 诊断三修：保存配置不再清空 last_run/last_result/last_detail（防改计划即误触发）；时间窗口按分钟解析；SMART 多盘进度统一 + 轮询超时不再误报通过。

**P2 稳定性/性能**
- 破坏性磁盘操作全局锁补漏（建池/RAID 扩容/换盘/格式化/挂载/卸载/出厂重置互通一把锁）；廉价参数校验前置到锁外（错参请求不排队数小时）。
- rclone 任务状态"读-改-写"整体事务锁（后台调度与前端操作不再互相覆盖）；路径校验移出锁。
- SQLite 统一 common.OpenSQLite：WAL + busy_timeout 5s + MaxOpenConns(1)；**发现并根治 logger/eventbus 旧 DSN 参数写法被 modernc 驱动静默忽略**（并发 database is locked 隐患的真实根因）。
- 性能：/api/monitor 后台采样器（响应 1.5s→<1ms，panic 防护）；du 目录大小 60s TTL 缓存 + 60s 超时 + stale-while-revalidate；smartctl 30s 缓存（不再每次轮询唤醒休眠盘，超时错误不缓存）；存储页目录列表 Glob("/data/*/") 恒空伪展开修复（Glob+IsDir）。
- RAID 注册表项区分"初始重建中（warn + 进度/ETA）"与"真降级（fail）"——建池后重建窗口不再显示故障。
- 并入 beta.25 后未发布项：拆池 umount 竞态加固（00c3932）。

### 验收
- 双机重置验收：A 机走真实用户一条命令安装（RAID5 4 盘池，注册表 41/41，验收套件 33 项全 PASS）；B 机注入本分支构建（LVM merge 4 盘池，套件 33 项全 PASS）。
- 修复项实机实测：配额 E2E（id:path 落盘 + bhard 生效 + dd 精确停在 5GiB）、登录限流（5×401→429，锁定 IP 正确密码亦拒，loopback 不受影响）、单引号密码建户+SMB 登录、换行密码 400、备份穿越 400、防火墙范围规则+备注回显、system/check 远程 401/loopback 200、monitor <1ms。
- 本机 Chrome UI 实测：登录/仪表盘/用户页（配额回显）/防火墙页渲染正常。
- go build ./... / go test ./... / go vet / go test -race 全绿；新增单测 60+。

---

## [2026-10-20] - 零知识凭证保险箱 v2 + 密码生成器 + 工具箱菜单组

### 版本 v1.4.0-beta.25

### 变更
- **凭证保险箱升级为零知识加密模型**（`web/modules/vault/vault.go` 全量重写）：
  - 新增 `vault_meta`（每用户 salt/verify_hash/iterations/失败次数/锁定截止）与 `vault_items`（owner 行级隔离，`encrypted` 字段为浏览器端 AES-256-GCM 密文，服务器全程不接触明文/口令/派生密钥）两张表，所有查询按 `WHERE owner = ?` 隔离，管理员不例外
  - 新端点：`GET /api/vault/status`、`POST /api/vault/setup`、`POST /api/vault/unlock`（常数时间比较，连续 5 次失败锁定 30 分钟，423 响应带剩余秒数）、`GET /api/vault/items`、`POST /api/vault/create`/`update`/`delete`、`POST /api/vault/change-passphrase`（单事务重加密全部条目，任一条目不属于当前用户整体回滚）
  - 旧版（v1 服务端加密）保留只读迁移兼容：`GET /api/vault/legacy`、`POST /api/vault/legacy/reveal`、`POST /api/vault/legacy/purge`（需新保险箱已设置口令才可用，迁移完成后清空旧表）
  - 浏览器端加密内核 `web/frontend/zkvault.min.js`（基于 `@noble/hashes` + `@noble/ciphers` 预构建打包，MIT 协议，零 CDN 依赖）：PBKDF2-SHA256 600,000 次迭代派生密钥 + AES-256-GCM 加解密 + SHA-256 校验哈希
  - 前端新交互：三态页面（未初始化/已锁定/已解锁，`x-if` 惰性渲染）、查看明文 15 秒自动遮罩、复制剪贴板 30 秒自动清空、15 分钟空闲或切换页面自动锁定、修改口令、旧版数据一键迁移
- **新增独立密码生成器页面**（不依赖保险箱解锁）：`crypto.getRandomValues()` 浏览器端生成，长度 8-64 可调，字符类型可选，六档强度指示器，20 条内存生成历史
- **侧边栏新增「🧰 工具箱」菜单分组**（置于「维护」分组之后），收纳「🔐 凭证保险箱」与「🔑 密码生成器」；原「访问控制」分组移除凭证保险箱入口
- **i18n**：zh-CN/en-US 新增 `vault.*`、`pwgen.*`、`nav.toolbox`/`nav.pwgen`、`events.vault.*` 键，中英文严格对齐
- **Service Worker**：`web/frontend/sw.js` SHELL 清单加入 `/zkvault.min.js`（缓存策略与版本在下方修复集升级为 `z1-nas-v4`）
- **文档**：`docs/nas-product-manual.md` 新增 7.8 节（零知识保险箱架构图 + 密码生成器说明）；`docs/feature-operation-checklist.md` 第 9 节改写为零知识模型，新增第 10 节密码生成器，后续章节顺延编号（10-18 → 11-19），汇总统计重新复算
- **合规文档**：`NOTICE.md` / `web/modules/version/NOTICE.md`（镜像同步）/ `THIRD_PARTY_LICENSES.md` / `third_party/manifest.json` 新增 `@noble/hashes` 2.4.0 与 `@noble/ciphers` 2.4.0（MIT）条目；`web/modules/version/version.go` 的 `buildNoticeSections()` 开源许可证列表与关于页组件列表新增「ZkVault 加密内核 · MIT」
- 新增 `web/modules/vault/vault_test.go`：覆盖设置冲突/校验、解锁成功/失败/锁定/过期、条目 CRUD owner 隔离、修改口令事务性、旧版迁移前置条件等场景

### 发布前独立审查 + E2E 修复集（3c87c7f / a8f884a / cbcfd9e）
- **Critical×2**：①旧版迁移失败即停——此前单条 reveal/create 失败会静默跳过且无条件清空旧表，可致明文凭据永久丢失；改为失败即中断、如实报告、绝不 purge。②`vaultFetch` 把解锁接口的 401（口令错误）误判为会话过期直接登出——输错一次保险箱口令即被踢回登录页；改为按响应体区分业务错误与会话过期，错误提示内联显示剩余尝试次数
- **Important×4**：解锁失败计数改 SQL 原子自增（防并发稀释 5 次锁定阈值）；密码生成 randInt 改 rejection sampling（消模偏差）；保险箱口令下限 8→12 位对齐全站密码策略；修改口令改为实时拉取全部条目+逐条旧钥解密（失败即中止）+服务端事务内覆盖数校验（防旧标签页缓存漏加密其它设备新增条目）
- **Minor×7**：生成按钮字符类全关时禁用、强度改熵估算（bits=len×log2(pool) 六档）、isLocked 坏数据 fail-safe、锁定时清倒计时 interval、断网捕获、setup 并发 TOCTOU 归一 409、改口令对话框补 `vault.old_passphrase` 缺失 i18n 键（原显示裸键名）
- **PWA 陈旧根治**：`sw.js` 重写为网络优先+写穿缓存+activate 清理旧缓存（此前 cache-first 且无清理，`caches.match` 按创建顺序恒命中最老副本，升级后界面长期陈旧、离线缺 app.js）；SHELL 补 `/app.js`，缓存版本 → `z1-nas-v4`
- **staticcheck 清零**：删 8 个死函数（含 TODO 挂账的 ownerShareOf 去重项、被服务开关重构废弃的 enableWebDAVUser）+ 死变量/死赋值/测试恒真断言等 10 处卫生项
- **配置一致性检查移除池根未纳管目录扫描**：文件管理器时代池根直属目录是合法用户数据（web 上传目录曾被误报「存在但未在面板中管理」），真实配置漂移仍由 smb.conf/exports 托管段对账覆盖
- **rclone 状态显示真实版本**：此前前端硬编码「未知版本」未绑定 API 返回的 version 字段
- **UI 文案与对齐**（77a5a1f）：「池根」全链改「根目录」（面包屑/回收站伪共享 (根目录 nasN)/EN Root directory）；文件管理表补 `table` 基类修表头与内容对齐 + 单元格 `data-label`（移动端卡片有字段名）
- **加固与根治**：setup.sh 手工路径补 `chmod 600 .env`（含 NAS_PASS/JWT_SECRET）；`TestEventBusSubscribe` flaky 根治（goroutine Drain 与 TempDir 清理竞态，done 通道同步）
- **验收**：第八轮双机重置用户级全流程（48 merge / 57 RAID1）：一键安装零错误、8 服务 active、注册表 41/41、acceptance-suite 33/33、NFS/WebDAV/S3/FTP 协议断言全过、Chrome UI 实测（保险箱全链/工具箱/生成器/rclone 版本/健康页）0 JS 错误

---

## [2026-10-19] - 彻底移除 FileBrowser + 验收修复集

### 版本 v1.4.0-beta.24

### 变更
- **彻底移除 FileBrowser**（7a5990a + a0f1cf9，面板内置文件管理器已完全取代）：

- **装机链**：`scripts/setup.sh` 移除 `--with-filebrowser` 安装开关、`FILEBROWSER_VERSION` 变量与离线安装包文案；原「安装 FileBrowser」步骤改为升级迁移逻辑——检测存量机器上的 filebrowser 服务/二进制，自动 `systemctl stop/disable`，将 `/etc/filebrowser` 备份为 `/var/backups/filebrowser-$(date +%F).tar.gz`，再清理残留文件并 `daemon-reload`；同步移除 ufw 8081 放行规则与 sudoers 中 filebrowser 的 NOPASSWD 项
- **服务管理页**：`web/modules/services/services.go` 移除「安装全部服务」中的 FileBrowser 安装块与 `installSingleService` 的 `filebrowser` 特判分支
- **系统注册表**：`web/modules/system/system_registry.go` 移除 5 个 FileBrowser 相关检查项（原 ID 6/21/24/29/33，不重编号）及 `fileBrowserInstalled()` 辅助函数与全部调用点；总项数 46→41
- **HTTPS**：`web/modules/system/https.go` 移除 FileBrowser 证书应用分支与 `applyFileBrowserTLS()`
- **密码同步**：`web/modules/users/users.go` 移除修改密码时同步 FileBrowser 密码的逻辑
- **监控**：`web/modules/dashboard/dashboard.go`、`web/modules/monitor/connections.go` 移除 FileBrowser 服务定义与端口映射
- **版本信息**：`web/modules/version/version.go` 移除 FileBrowser 组件与许可证条目；`web/common/versions.go` 移除 `FileBrowserVersion`
- **运维脚本**：`scripts/install.sh`、`scripts/monitor.sh`、`scripts/backup-config.sh`、`scripts/restore-config.sh` 移除全部 filebrowser 服务/配置引用；`scripts/upload-filebrowser.sh` 删除
- **前端 + i18n**：`web/frontend/app.js`、`web/frontend/i18n/{en-US,zh-CN}.json` 移除全部 FileBrowser 相关文案与映射，中英文 key 保持对齐
- **文档**：`docs/nas-product-manual.md`、`docs/feature-operation-checklist.md`、`docs/protocol-service-configs.md`、`docs/storage-permission-model.md` 移除全部 FileBrowser 章节/表格/端口说明
- **升级迁移**：存量旧机器执行新版 `setup.sh` 时会自动卸载残留 FileBrowser 并备份其配置目录，不影响已有数据
- **`scripts/cleanup.sh` 保持不变**：仍保留全部 FileBrowser 卸载条目，作为唯一允许引用 filebrowser 的脚本，供手动清理残留使用
- **R2 上的 FileBrowser 安装包已随本版发布清理**（filebrowser/ 与 legacy 拼写 filebroswer/ 两组 key 删除）；旧版面板的「安装 FileBrowser」按钮自本版发布起不再可用，升级即移除
- third_party SBOM 重生成（20 组件，无 FileBrowser），NOTICE/THIRD_PARTY_LICENSES/gen-sbom.py 同步清理

### 修复（第七轮双机验收 + Chrome 巡检发现）
- **升级机注册表幽灵项**（977d4ce）：从旧版本升级后 registry.db 残留已删除目录项（FileBrowser 5 项），报告恒显 46 项——`syncRegistryMeta` 现按当前目录剪除退役行（ID 来自代码内常量，无注入面），报告口径恒等于目录（41）；TDD 内存库模拟旧库剪枝+状态保留
- **用户服务开关两个静默失败**（98bdf6f）：①`PUT /api/users/{name}/services` 把请求中缺失的字段当 false——前端快捷开关一次只发一个字段，导致「开 FTP 顺手关掉 Samba/WebDAV」；现只作用明确给出的字段（parseServiceToggles + 6 用例）②给不在 Samba 密码库/htpasswd 的用户开启服务返回 200 但登录被拒——现前置检查 pdbedit/htpasswd，缺失时 400 并指引「先修改一次密码（自动同步）再开启」
- **x-for 重复 key 崩溃根因**（4db9f8e）：操作日志 `:key="op.time"`、登录日志 `:key="log.time+log.user"` 同秒多条即重复，触发 Alpine keyed x-for 重排分支 `O.after` TypeError（即 beta.23 巡检观察项「reading 'after'」的真身），effect 调度器停摆致整页导航失效；改索引复合 key，双机 boot 错误清零
- **关于页 hardware null 守卫**（5d0990c）：`hardware` 初始 null 时 boot 期 8 条 null TypeError（profile/arch/cpu/memory_human/network），x-show 不阻止子绑定求值——hardware 区块改 `template x-if` 惰性渲染

### 验收
- 第七轮双机重置部署（install.sh 直装 → 替换 rc 二进制 → 57 merge 4×50G(LVM) / 48 向导 RAID1）：**API/文件系统 27 项 + SMB 7 项 + WebDAV(207)/FTP 白名单全 PASS**（目录上传建树含中文名、穿越拒、409 覆盖守卫、回收站合并式恢复 x+y+z 无旁落、chmod/chown/fix-home、setuid 拒、共享文件夹创建+影子身份过滤、pending/apply 队列删净、服务停止→inactive）；注册表 **41/41** 双机（升级机剪枝实证 fb_ghost=0）；Chrome 实测（窗口可见态）：boot 0 错误 0 警告、服务页 7 项无 FileBrowser、健康页 7/7 全绿、用户页 alice/bob/fm 无影子、关于页 hardware 渲染+组件无 fb、文件页正常、停止服务→黄色「已停止」徽章

---

## [2026-10-17] - UI 巡检修复集 + 共享影子身份过滤

### 版本 v1.4.0-beta.23

### 修复
- **共享影子身份不再泄漏到用户页/用户组页**（cc7c53a，Chrome 巡检发现）：建共享文件夹时 pending_ops 会 `useradd -M -s nologin -g 同名` 建占位用户（目录属主/force group 用，设计如此），但它此前出现在用户列表里成为幻影用户（如验收共享 rbtest 显示为可管理用户）。现按「nologin 类 shell + 同名主组」特征过滤（isShareIdentity 纯函数 + 8 用例；面板真实用户一律 /bin/bash 不受影响），users/user-groups 两 API 同步过滤；passwd 中身份保留（共享属主语义不变）
- **Chrome 深度巡检 5 项修复**（9aae591 + 8ee333e，第五轮双机重置部署 + 全 UI 走查发现）：①仪表盘 `configIssues.issues` 为 null 时模板 `.length` 崩溃（后端 config/check nil slice→`[]` + 前端赋值归一化双保险）②用户页空成员组 `g.members` null 连环 TypeError（后端 groups.go 初始化 `[]string{}` + 模板 `|| []` 守卫）③**面板停止的服务显示「失败」红色徽章 + 健康检查假告警**——双层根因：rclone serve 收 SIGTERM 退 143 被 systemd 标 failed（两 unit 加 `SuccessExitStatus=143`，setup.sh/services.go 重装路径/在役机原地三处同步）+ `GetServices` 把 is-active exit 3（inactive 已停止）一律映射 failed（抽纯函数 `classifyServiceActive` 四态归一，8 用例；健康检查新增「N 个已停止」warn 分支修「2/3 全部运行中」自相矛盾文案，3 用例；已停止徽章红→黄 badge-warn）④权限报错文案「3~4 位八进制」与实际校验（4 位 setuid 本就拒绝）矛盾，中英对齐。浏览器复测：登录 0 console 错误、UI 停止→黄色「已停止」+ 健康页「6/7 服务运行中，1 个已停止」、UI 合并式恢复/目录删除 type-to-confirm/批量守卫/递归 chmod 落盘/真实 webkitdirectory 目录上传全树落盘（含中文名）全过
- **健康中心系统服务检查口径与仪表盘对齐**（95160da）：`checkSystem` 不再把 not-installed（FileBrowser 等 beta.18 起默认不装的可选服务）计为 warn——此前默认安装的机器健康中心恒显「7/8 服务运行中，1 个未安装」警告、仪表盘「最近告警」常驻该事件（beta.21 只修了仪表盘统计侧，健康中心侧漏网）；已安装服务数为 0 时仍 warn「未检测到已安装的 NAS 服务」；抽纯函数 `systemCheckFrom` + 表驱动单测，`CGO_ENABLED=0 go test ./...` 全绿

### 验收
- 第六轮双机重置部署（install.sh 直装 control beta.22 + rclone 1.75.2 门槛自动升级 → 替换 rc 二进制 cc7c53a）：57 merge 4×50G / 48 向导 RAID1；**双机各 34 项断言全 PASS**（注册表 46/46 双布局、目录上传建树、穿越拒、回收站合并恢复、chmod/chown/fix-home、SMB 隔离全套）；Chrome 实测：仪表盘 0 console 错误、服务停止→黄色已停止徽章+健康 warn 文案、影子身份过滤后用户/组列表纯净（users=[alice,bob,fm]）

## [2026-10-16] - 注册表池模式感知 + rclone v1.75.2 安全升级

### 版本 v1.4.0-beta.22

### 变更
- **rclone v1.75.2 升级审计修复**（12ed66e）：setup.sh 升级门槛 1.62→1.75（此前发行版 rclone ≥1.62 的机器永远不会升到 pin 版本；现全新安装必落 v1.75.2，双机重装实证）；services.go 服务页重装路径的 WebDAV/S3 serve 根 `/data`→`/data/nas1/public`×4（对齐 setup.sh 产品语义，消除重装后越权暴露全部用户 home 的隐患）；手册 7.4/7.5 根目录/参数表/S3 密钥同步描述对齐产品实际（改密 sed unit 的 `--auth-key` 而非 s3-env），步骤 9 移除对不存在的 configs/rclone-s3.service 模板引用
- **rclone 升级 v1.75.2**（setup.sh 下载 pin 1.74.4→1.75.2 三 URL + 手册版本表/命令同步）：deb 已上传 R2（releases/rclone-v1.75.2-linux-amd64.deb，公网 200 验证）；两台 Debian 13 测试机实机升级验证——WebDAV PROPFIND 207/GET/PUT 落盘、S3 s3cmd 全链路（mb/put/ls/get/rm/rb）、面板 rclone 状态页正确上报 v1.75.2、服务重启后双 active；升级后双机完整验收各 34 项断言全 PASS（57 merge 池 / 48 向导建 RAID1 池——#36 池模式判定经真实建池流程复验 46/46）。已知 quirk（非本次引入，1.74.4 同款）：rclone 自身作 s3 客户端连 rclone serve s3 报 InvalidBucketName，标准客户端 s3cmd 正常
- **升级安全动机（1.74.4→1.75.2 跨三个版本，命中我方暴露面）**：serve webdav 越出服务目录的路径遍历（GHSA-44pm-2q5p-fm63，直接打在 rclone-webdav :8080 上，为本轮最高危项）；serve s3 presigned URL 可被变成复制任意对象（GHSA-w3h7-jxxq-vfrp）+ multipart 缓冲上限被超大 part size 绕过（GHSA-qjw8-8hmp-c3m6，DoS 向）+ 客户端声明 part size 内存耗尽（GHSA-2p48-j3qc-rx9f，1.75.1）；随 Go 1.26.9 消除 HTTP/2 服务端 CVE（HPACK 竞态崩溃 CVE-2026-97032 / Trailer 头内存耗尽 CVE-2026-78659 / Range 头无大小限制 CVE-2026-78667）。行为变化：OPTIONS 请求现要求认证（GHSA-gj73-fh6v-92fj），双机实测 WebDAV/s3cmd 客户端均不受影响；serve s3 新增 --multipart-max-uploads / --multipart-streaming-buffer-total / --metadata-max-objects 三个内存限制参数，默认值生效、无需改 unit。附带收益：s3 multipart 改流式直通后端（内存占用大降）+ 对象列表惰性分页（深层目录翻页变快）

### 修复
- **系统健康注册表存储层 6 项按池模式感知**（TODO #36，d359836 + 审查修复 96b02f6）：此前 34 VG/35 LV/36 PV/37 RAID/38 磁盘签名按 merge/LVM 模式硬编码——RAID 模式池（mdadm+XFS 直挂）机器上健康的 md0 恒 fail、LVM 三项恒 warn，46/46 永远达不成。新增纯函数 detectPoolMode（按 /data/nas1 挂载源判 raid/lvm/none/other）+ parseMdstat（阵列名/级别/槽位/降级/resync）+ storageItemStates 四模式判定表：RAID 池 34-36 pass「LVM 不适用」、37 查阵列健康（降级 fail/无阵列矛盾 fail/健康 pass 列出全部阵列含 resync 进度）、38 分模式文案；none 模式保留「LVM 存在但未挂载」诊断信号（pass+提示）；merge 模式语义不变（md 残留仍 fail）。39 恢复挂载计数文案。22+2 组表驱动测试；实机验证：RAID1 池测试机 46/46 全 pass（含 XFS 上目录上传/回收站合并恢复/SMB 隔离 34 项验收全过）、merge 池测试机 46/46 无回归

---

## [2026-10-15] - 目录上传 + 仪表盘假告警修复

### 版本 v1.4.0-beta.21

### 新增
- **文件管理页「上传目录」**（TODO #35，749402d）：webkitdirectory input 携带 webkitRelativePath，前端 FormData filename 带完整子路径（409 覆盖重试同样保留，不拍平）；后端自解析 Content-Disposition 取原始 filename（stdlib `Part.FileName()` 会 `filepath.Base` 剥路径，且并无 `FullFileName` 方法——已核实），`sanitizeUploadRelPath` 逐段过 validateFileName（拒 `..`/`.`/绝对路径/空段/控制字符/>255B），`ensureUploadParents` 缺失父目录逐段 Mkdir 0755+显式 chmod 消 umask，**既有目录权限一律不动**，中间段撞非目录 400；双重锚定/409 冲突 body/审计与单文件上传同款语义；穿越用例（`../pwn`）由旧「stdlib 剥路径后巧合 200」改为显式 400 拒绝；浏览器限制：空子目录不随 webkitdirectory 上传。新增/改写 9 个后端测试全绿
- 审查加固（854ac3e）：ensureUploadParents 并发 Mkdir EEXIST 重查视同已存在（目录 continue 不 chmod/非目录 400，对齐 handleMkdir 先例）；umask 测试改 0077 真正锁住显式 chmod；消毒拒绝表驱动测试补全树零残留断言

### 修复
- **仪表盘「N 个服务 · M 个异常」假告警**（87a772c）：serviceSummary 把 `not-installed` 的可选服务（FileBrowser，beta.19 起默认不装）计入异常，全新安装恒显「1 个异常」；现过滤 not-installed（不计异常也不计总数），failed/inactive/unknown 仍如实计入——与 beta.20 install.sh 条件化、服务页徽章四态同族收尾

### 验收
- 两台 Debian 13 测试机重置后 install.sh 纯用户路径直装 control 渠道 beta.20 → 替换本段二进制（854ac3e）；57 建池 merge 4×50G；Chrome 实机 E2E：仪表盘「7 个服务 · 全部正常」、目录上传全链路（嵌套 3 文件树/内容一致/新目录 0755）、409 冲突提示含完整相对路径 + 覆盖重试子路径不拍平（无散落文件）

---

## [2026-10-15] - 回收站合并式恢复 + 读取加固

### 版本 v1.4.0-beta.20

### 修复（tag v1.4.0-beta.19 之后）

- **回收站合并式恢复**（29f775d，D1 复审 Important 跟进）：restore 时目标位置已存在同名目录 → 不再整树旁落 `.restored`，改为逐子项合并恢复回原位（子项碰撞才落 `.restored` 后缀不覆盖既有数据；符号链接 Lstat 语义；只删空的回收站源目录）。默认配置下「删除嵌套文件 → 回收站页 UI 恢复」现在精确回原位。独立审查「可合入」，两台测试机实机 5 项断言全过
- **folders.db 读取加固**（d1f3a9d）：GetAllFolderMeta 检查 rows.Scan/rows.Err——NULL 列等坏行跳过+日志，不再静默半填充零值（曾致删除误走池根回退、回收站页 shares 为空，本地手工种库 E2E 因此误判产品 bug）
- **install.sh FileBrowser 条件化补漏**（d78cbce，双机部署抓出）：beta.18 只改了 setup.sh——install.sh 的 banner、服务状态循环（未安装的 filebrowser 打 ✗ 并误置 VERIFY_OK=false）、访问方式 URL 三处补齐与 setup.sh 相同的安装态条件化，全新安装不再报「验证未通过」假警告
- **服务管理页状态徽章恒显示 Running**（b134808）：徽章文字此前写死「运行中」只有颜色随状态变（pitfall 37 同型），未安装服务也显示 Running；改为按 active 四态映射文字+颜色（运行中/未安装/失败/已停止），复用既有 i18n 键

### 验收

- 两台 Debian 13 测试机重置后全新安装（install.sh 一条命令 + 本版二进制 0125d54）→ 建池 merge 4×50G → 各 34 项断言（27 API/文件系统 + 7 SMB）全 PASS 零 FAIL；注册表 46/46；nas-release「两台全过」口径满足

---

## [2026-10-13] - 文件管理器 M3 权限管理

### 版本 v1.4.0-beta.19

### 新增（feat/file-manager 分支，16 Task 计划的 Task 13-15，每 Task 均经独立代码审查+修复轮）

- **权限四 API（web/modules/filemgmt/perms.go）**：
  - 属性 `GET /api/files/stat?path=`：owner/group/mode（字符串八进制 "0644"）/mode_text/recursive_possible；Lstat 语义（符号链接报自身）；池根放行（只读）
  - 改权限 `POST /api/files/chmod` {path,mode,recursive}：mode 白名单（^[0-7]{3,4}$ 且 ≤0777，setuid/setgid/sticky 拒绝）；非递归符号链接拒 400（chmod 跟随链接会误改目标）；递归 filepath.Walk 符号链接跳过；池根拒 400；失败即停 500 带路径
  - 改属主 `POST /api/files/chown` {path,owner,group,recursive}：owner/group 均可选（空=不变传 -1，至少一项）；user.Lookup/LookupGroup 校验失败 400 含具体项；符号链接 os.Lchown 改链接本身（与递归 Walk 语义一致）；池根拒 400
  - 修复 home `POST /api/files/fix-home-perms` {username}：home=池根/<username> 递归 0700 + chown username:同名组（LookupGroup 失败回退主组）；校验链 405→username 含 `/`或`..` 400→用户不存在 400→home 不存在/非目录/符号链接 400（Lstat fail-closed）；不创建缺失子目录（修复不做 provisioning）；权限基准与 EnsureUserHome 同源
  - 面板 root 进程直接 os.Chmod/os.Chown/os.Lchown 免 sudo（sudoers 无 chmod -R 白名单，刻意不扩）；chmod/chown/fix-home-perms 全部纳入审计日志（高危操作富 detail）
- **前端 v3（Task 15）**：文件行内「属性」按钮 → 对话框回显 stat + mode 八进制输入（实时符号位预览 modeToSymbolic）+ 预设按钮（0644/0755/0700）+ recursive 勾选（仅目录）+ owner/group 下拉（users/user-groups 懒加载）；单条保存 chmod/chown 独立失败各自收集错误；多选工具栏「改权限」批量串行逐条 POST + 进度 N/M + 汇总 toast；用户页每行「修复 home 权限」；三场景 type-to-confirm（单条目录递归/批量=固定确认词、修复 home=输用户名），批量确认有函数级守卫（E2E 抓到的 UI disabled 绕过）；21 个 files.* 双语键（check-i18n parity 1213 键）

### 安全（独立审查驱动的关键修复，全部有回归测试）

- **D1（同构机验收抓出）：默认配置下删除文件在回收站页不可见不可恢复**——向导/建户创建的共享默认 recycle_bin=0，面板删除走池根回退且旧布局仅存 basename（原位信息丢失），而回收站页只枚举 RecycleBin=true 共享。修复：回退布局改池根相对 keeptree（`.recycle/<user>/<池根相对原路径>`，可精确还原原位）+ recycleRoots() 纳入「(池根 xxx)」伪共享（真实同名共享优先）+ restore/delete/clear 统一走「真实共享优先、伪名兜底」解析；伪共享 clear 的 confirm_name 服务端校验同款。同构机复跑：删除→伪共享可见→原位 restore→穿越/非法 user 拒绝→RecycleBin=true share 级路径回归，全过
- fix-home-perms home 根 Lstat 拒符号链接（防池根下链接把递归 chmod/chown 引到池外目标）
- 非递归 chmod 拒符号链接（防跟随链接误改池内其他目标）；递归 Walk 链接跳过/Lchown 语义全程一致
- mode 白名单双重校验（正则+数值 ≤0777）前后端对齐：前端 ^0?[0-7]{3}$ 实时预览即拒 1755，后端独立再校验
- stat 失败路径守卫：api() 对纯文本错误返回真值字符串，调用方按「含 mode 字段对象」判定，错误 toast 不开框（复审 I1）
- 保存前 mode 合法性闸门（单条+批量），杜绝空/非法 mode 直发注定 400 的请求（复审 I2）

### FileBrowser 退役进展

- beta.18 起新装默认不装；存量已装机器升级不受影响（整段不动）。**卸载路径**：跑 `scripts/cleanup.sh`（服务停止+unit/数据库/二进制全清）或手动 `systemctl disable --now filebrowser && rm -f /usr/local/bin/filebrowser /etc/systemd/system/filebrowser.service && rm -rf /etc/filebrowser`；注册表 FileBrowser 5 项（ID 6/21/24/29/33）按二进制存在性条件化，卸载后自动记「未安装」保持 46/46 口径。beta.19 后评估彻底移除 setup.sh 的 --with-filebrowser 开关（spec §十一）

### 验收

- 单测：filemgmt 131 测试全绿（chown 生效断言 root-gated 3 例 skip，生产同构机验收必测）；diskmgmt 回归绿
- 浏览器 E2E（本地 dev + /data/nas1 种池）：单条 stat 回显/预设/预览/保存落盘、批量守卫拦截与成功串行进度、递归目录 chmod 落盘+符号链接目标不变、非法 mode 400 文本展示、fix-home-perms 0777→0700 落盘、EN 确认词、审计落库、弹窗隔离——全过
- Debian 13 生产同构机全链路验收（含 smbclient force user 映射下 0700/0775 实测）见 Task 16 记录

---

## [2026-10-13] - 文件管理器 M2 写操作 + FileBrowser 默认退役

### 版本 v1.4.0-beta.18

### 新增（feat/file-manager 分支，16 Task 计划的 Task 7-12，每 Task 均经独立代码审查+修复轮）

- **写操作六 API（web/modules/filemgmt）**：
  - 上传 `POST /api/files/upload?path=[&overwrite=yes]`（upload.go）：MultipartReader 流式写盘不撑内存（32KB buffer，禁 ParseMultipartForm）；同名 409（带 conflict/written 列表）+ overwrite 覆盖；磁盘满 507 清半成品；O_EXCL 并发碰撞不误删（EEXIST→409）；落盘按目标共享权限对齐（public 0664+nasusers / 其他共享 0600+同名属主 / 无所属 0644，alignPermsDecision 纯函数 + chown 失败降级日志）
  - 新建目录 `POST /api/files/mkdir`（mutate.go）：validateFileName 白名单（拒 `/`、`..` 子串、控制字符、>255 字节）+ 双重路径锚定断言；mode 恒 0755（显式 chmod 消 umask 影响）
  - 重命名 `POST /api/files/rename`：renameat2(RENAME_NOREPLACE) 内核原子防 TOCTOU 覆盖；同名 no-op 200；池根拒绝 400
  - 移动 `POST /api/files/move` {src,dst_dir}：同 fs renameat2 零拷贝；跨 fs copyTree → 字节校验 → 权限对齐 → 全部通过才删源（任何失败点源保留）；目标在源内部（含 EvalSymlinks 解析后）400——堵无限递归写满磁盘
  - 复制 `POST /api/files/copy`：递归 copyTree（符号链接拷链接本身不跟随，目录/文件 mode 保源后经权限对齐）；失败半成品清理（EEXIST 例外不误删并发方文件）
  - 删除 `POST /api/files/delete` {path}：os.Rename 零拷贝进所属共享 `.recycle/<user>/<原相对路径>`（keeptree，与 diskmgmt 回收站页/SMB vfs recycle 同源，restore 直接恢复原位）；同名冲突加 `.<unixnano>` 后缀；无所属共享或共享未启用回收站回退池根 `.recycle`；共享根/池根/`.recycle` 段全拒（防套娃基于解析后真实路径，堵前导空格与池内符号链接两处绕过）
- **前端文件页 v2（Task 11）**：复选框多选（全选/单选，切目录清空）+ 工具栏（上传/新建目录/刷新 + 选中后移动/复制/删除）；上传走 XMLHttpRequest 带真实进度条（percent + loaded/total），409 confirm 后带 overwrite=yes 重试；移动/复制共用目录选择器（逐级浏览，过滤 .recycle）；删除确认展示条目列表（>10 折叠），含目录时 type-to-confirm 输入目录名；rename 后 selected 同步剔除旧名；29 个 files.* 双语键（check-i18n parity 1192 键）
- **setup.sh FileBrowser 默认不装（spec §十一 M2 节点）**：新增 `--with-filebrowser` 开关（保留一个版本周期，beta.19 评估彻底移除）；新装默认整段跳过 [7/10]；已装机器整段不动（不重装不重配不重启）；尾部访问方式提示条件打印
- **注册表 FileBrowser 4 项条件化**（ID 6 服务/21 systemd unit/24 二进制/33 数据库）：以 `/usr/local/bin/filebrowser` 存在性为门，未安装记 pass「未安装(面板文件管理已取代)」——全新机器保持 46/46 验收口径，--with-filebrowser 机器全真检

### 安全（独立审查驱动的关键修复，全部有回归测试）

- rename/move 用 renameat2(RENAME_NOREPLACE)：Lstat 预检后的 TOCTOU 窗口不再静默覆盖目标（EEXIST/ENOTEMPTY→409）
- 上传 O_EXCL 碰撞不误删：清理责任收敛到 writePartToFile 内部（仅 copy 失败清自己建的半成品），handler 按错误类型分流 409/507
- copy/move 目标在源内部 → 400（GNU cp 同款），containment 用 EvalSymlinks 真实路径比较——堵字面前缀与池内符号链接两种无限递归构造
- 删除防套娃基于解析后路径判定（resolvePoolPath 归一 + EvalSymlinks），前导空格/池内链接指向 .recycle 两处实证绕过均堵死
- 跨 fs move 字节校验通过 + 权限对齐成功后才删源；失败清目标保源
- filemgmt 包为 Linux-only（renameat2/Stat_t），发布仅交叉编译 linux amd64/arm64 不受影响

### 验收

- 单测：filemgmt 96 个测试全绿（TDD，全部调真函数断言真实文件系统）；diskmgmt 回归绿
- 浏览器全流程 E2E（本地 dev 面板 + 真实 Chrome，2026-10-13）：mkdir/上传(8MB md5 一致+进度条 DOM 实测渲染)/rename/move/copy(选择器真实点击+落盘验证)/删除文件+目录(type-to-confirm)/回收站 keeptree 落位与 API 条目可见/409 覆盖重试/审计页富 detail/i18n EN 切换全通过
- 遗留（留 M3/同构机验收）：跨 fs 真实多盘路径、回收站页 UI restore 按钮联动、root 环境 chown 严格断言

### 文档

- feature-operation-checklist.md：模块 17 增至 14 项（+6 用户操作），汇总 172 项/18 模块（awk 实算）
- nas-product-manual.md：7.8 更新 v2 能力与 FileBrowser 退役说明
- TODO.md：#34 M2 完成勾选，M3 待办
- 遗留加固项（记录待评估）：diskmgmt GetAllFolderMeta 的 rows.Scan 错误未检查（NULL 列会静默半填充 meta）；审计 detail 用户输入转义（M2 收尾轮）

### 说明

- 面板服务页仍可手动安装 FileBrowser（opt-in），已装机器升级不受影响
- M3（Task 13-16）：stat/chmod/chown、fix-home-perms 一键模板、前端 v3 权限对话框、生产同构机全链路验收 + FileBrowser 卸载提示

---

## [2026-10-12] - 面板文件管理器 M1 v1 只读基线

### 版本 v1.4.0-beta.17

### 新增（feat/file-manager 分支，docs/plans/2026-10-08-file-manager-{design,plan}.md 16 Task 计划的 Task 1-6）

- **web/modules/filemgmt 模块（整池文件管理，取代 FileBrowser）**：
  - 路径安全核心 `resolvePoolPath`（path.go）：所有 handler 的唯一路径入口，入参一律池根相对路径；拒绝绝对路径/`..` 子串/池外路径；符号链接逃逸校验对**最深已存在祖先** EvalSymlinks（堵住「叶子不存在但中间目录是逃逸链接」的穿越）；池根 normalizedRoot 归一后比较（生产 /data/nas1 为符号链接时不误拒）
  - 列目录 `GET /api/files/list`（browse.go）：排序/属主/权限位/符号链接标注，2000 条截断 + truncated 标志
  - 下载 `GET /api/files/download` + 目录 `GET /api/files/zip`（transfer.go）：ServeContent+Range 断点续传；zip 流式写 ResponseWriter，符号链接存 stub 不跟随，zip 根为符号链接目录时先 EvalSymlinks 再 Walk（防空壳包）
  - 预览 `GET /api/files/preview` + 用量 `GET /api/files/usage`（preview.go）：文本 ≤1MB JSON 传输 + 前端 x-text 转义（无效 UTF-8→U+FFFD）；图片 ≤10MB；SVG 一律 415（可内联脚本，预览即存储型 XSS）；du 独立异步端点，du_status 三态 ok/timeout/error，前端非 ok 一律降级
- **前端「文件」页 v1**：目录浏览 + 面包屑导航 + 下载 + 预览 + 用量展示；导航「文件」入口由 FileBrowser 外链替换为面板内页面；blob URL closePreview 防泄漏；预览截断文案 i18n 化

### 安全

- download/preview 响应带 `X-Content-Type-Options: nosniff`；1MB 截断边界测试
- resolvePoolPath fail-closed 设计 + 全覆盖单测（穿越/逃逸/归一化）

### 文档

- feature-operation-checklist.md：新增模块 17「文件管理（FileMgmt）」8 操作项；**修正存量统计口径**（旧汇总表写 158/用户操作 83，awk 实算 157/82，本次按实算基数更新为 166 项/18 模块）；「系统自动任务汇总」重编号为第 18 节并收录路径锚定校验项
- nas-product-manual.md：新增 7.8「面板文件管理 — 内置 Web 文件页」；7.6 FileBrowser 加过渡期说明（入口已替换，M2 后默认不再安装）
- TODO.md：新增 #34 面板文件管理（取代 FileBrowser），状态进行中（M1 完成，M2/M3 待办）

### 说明

- FileBrowser 服务本期仍随 setup.sh 安装、仍可独立访问（8081），仅面板导航入口替换；setup.sh 默认不装 FileBrowser 在 M2（beta.18）落地
- v1 为只读基线：无上传/新建/重命名/移动/删除/权限操作，M2/M3 按里程碑推进

---

## [2026-10-08] - 文档快照（文件管理器开发前基线）

### 版本 v1.4.0-beta.16

### 文档

- **新增 docs/protocol-service-configs.md《协议服务配置详解》**：SMB/NFS/FTP/WebDAV/S3/FileBrowser 六协议的服务配置逐项代码核对版（配置源、生成规则、认证与隔离粒度、重载方式、端口），加横切配置（fail2ban/ufw/sudoers 白名单/SyncAllConfigs 链路）与本次核对发现的 4 项问题清单（1 已修 3 待办：回收站共享 vfs objects 覆盖 fruit 模块、vsftpd 双模板漂移、全局协议旁路表述精确化）
- storage-permission-model.md 头部加交叉引用

### 修正

- **GenerateNFSConfig 过期注释**（config_sync.go）：注释仍写"默认 root_squash 安全基线"，与 nfsExportOpts 实际行为（默认 no_root_squash，2026-09-24 产品决策）相反；已更新为决策记录。纯注释改动，无行为变化

### 说明

- 本版为文件管理器（面板整池文件管理，取代 FileBrowser）开发前的回滚基线：仅 tag + CHANGELOG，不跑 release.sh、不更新对外 control 渠道，一键安装拿到的仍是 beta.15 二进制（内容等价，beta.15 后无代码行为变更）

---

## [2026-09-24] - 家用可用性优先 + S3 修复 + 审计加固

### 版本 v1.4.0-beta.15

### 变更（产品决策：家用可用性优先）

- **NFS 导出默认反转为 `no_root_squash,insecure`**：覆盖 09-21 的 root_squash 安全基线方案——客户端 root 挂载后直接可写（不再出现"挂上了却 Permission denied"）；`insecure` 允许 ≥1024 源端口，NAT 后的客户端（跨网段访问常态）不再被 mountd 以 illegal port 拒绝。readonly 文件夹一律 `ro,...,insecure`；`nfs_no_root_squash` 列保留（DB 兼容）但不再生效。需要收紧的部署可将文件夹改只读或手工编辑 /etc/exports（注意配置同步会覆盖托管段）
- **public 共享 `guest ok = yes`**：局域网设备（电视/手机/访客电脑）免账号直接访问，写入经 force user 统一映射到服务账号；管理员一旦按用户编辑过权限，自动恢复账号制
- **fail2ban 放宽**：bantime 3600→600 秒、maxretry 5→10 次——避免家用用户输错密码把自己锁在门外（jail.local + setup.sh 模板同步）

### 修复

- **S3 access key 短于 3 字符被 gofakes3 拒绝**：rclone serve s3 内嵌库强制 accessKeyMinLen=3，短用户名（如 fm）的签名请求一律 InvalidAccessKeyId（403），匿名探测正常故长期未暴露；新增 `common.S3AccessKey()` 派生——<3 字符加 `z1-` 前缀（fm → z1-fm），setup.sh/services.go 两处单元生成/安装提示同步；实际值以 /etc/rclone/s3-env 为准
- **改密后 S3 静默失效**（既有缺口）：changePassword 更新 NAS_USER 密码时从不重写 rclone-s3 的 auth-key；现同步更新 s3-env + service ExecStart 并重启服务
- **审计日志结果徽章永远绿色**：前端固定显示 success，failed 记录也标绿；日志筛选缺"诊断"等分类，补齐
- **GetAllFolderMeta 返回 null**：无文件夹时 JSON 输出 null 而非 []，前端需判空；显式 make 空切片

### 新增

- **审计日志全覆盖加固**（09-21）：loggingMiddleware 拦截所有非 GET `/api/*` 写操作（此前 54 个接口漏记，现 100%）；JWT 真实身份 + client IP；HTTP ≥400 记 failed；/api/login 成败均入档（失败含尝试用户名+IP，可追溯暴力破解）；4 个 SSE 流式接口 handler 内显式审计
- **权限矩阵/总览回显改读 folders.db**（唯一事实源），不再解析 smb.conf 生成物；SyncFolderMeta 签名改整结构体，杜绝写入路径漏字段（write_users 事故的结构性修复）
- **rclone 同步任务实时进度**：进度面板展示传输速率/已传字节，新增文件数统计（海量小文件任务可估算完成度）；事件中心模块补录操作清单（158 项/17 模块）

### 验收

- 两台测试机清空重装：9 服务 active、注册表 46 项 37 过 + 9 警告（存储池未建，建池后消除）；RAID1 建池 + testshare（回收站+NFS）创建，/etc/exports 与 smb.conf 托管段生成正确（no_root_squash,insecure / guest ok 均生效）
- 工作站实测全协议：NFS v4.2 挂载 root 写入成功、SMB guest 免密上传成功、FTP 登录+上传、WebDAV PROPFIND+PUT 201、FileBrowser JWT 登录+列表、S3（z1-fm）boto3 list/put/get/list 全过；账号制隔离验证（fm 连 testshare 被拒，符合预期）

---

## [2026-09-19] - 在线升级加固

### 版本 v1.4.0-beta.14

### 新增

- **升级后配置幂等迁移**：`setup.sh --config-only` 只重生成托管配置（Samba/NFS/FTP/WebDAV/S3/防火墙），跳过 apt 安装、目录创建、FileBrowser/面板安装；CLI（upgrade.sh）与 OTA（apply-upgrade.sh）在健康检查通过后自动 `git pull` 更新模板 + 跑一次 --config-only，新版配置格式变更天然完成迁移，失败不回滚二进制（面板已健康）只提示手动重跑；NAS_USER 支持显式传入（systemd-run 环境无 SUDO_USER）
- **CLI 升级验签**：upgrade.sh 下载后拉 `latest-${ARCH}.json` manifest 做 SHA256 + ed25519 校验（openssl，公钥与 OTA update.go 内嵌一致；hex→binary 用纯 bash printf，无 xxd 依赖），与面板 OTA 安全水位拉平；manifest 不可达时降级为 ELF+大小检查并明示警告

### 修复

- **二进制替换原子性**：upgrade.sh / apply-upgrade.sh 原先从 /tmp `mv` 到 /usr/local/bin——跨文件系统时 mv=copy+delete，中途断电会留下半截二进制且旧文件已删；改为同目录 `install .new` + rename（同 fs 原子操作）
- **root 跑 git pull 撞 safe.directory**：apply-upgrade.sh 经 systemd-run 以 root 执行，git 对非 root 属主仓库做所有权检查导致配置模板更新失败；`git -c safe.directory=$(readlink -f /opt/nas)` 显式放行
- **回滚提示误导**：升级完成后的回滚命令从 `cp` 改为 `mv`（运行中二进制 cp 会报「文本文件忙」）
- **FileBrowser 版本三处不一致**（services.go 写死 ×3、setup.sh 变量、upload 脚本 v2.32.0 陈旧）：收敛到 `web/common/versions.go` 单一常量；R2 key 拼写 `filebroswer/` → `filebrowser/`（新旧 key 双上传/双源兜底）；upload-filebrowser.sh 重写为从 Go 常量读版本 + GitHub 官方源下载 + tarball 结构校验

### 验收

- 测试机 .48 实测：CLI 全链路（--check 验签 → 备份 → 原子替换 → 健康检查 → git pull → --config-only），升级后 7 服务全 active、SMB 托管段/NFS 导出完好；回滚双向（.bak mv 回退 → 再升级）通过；OTA 面板内升级派发 → apply 独立 unit 存活过重启 → 配置同步完成
- 设计文档：docs/plans/2026-09-19-upgrade-simplification.md

---

## [2026-09-19] - NFS 导出对所有网段开放

### 版本 v1.4.0-beta.13

### 新增

- **NFS 导出对所有网段开放**：导出客户端由「本机网段自动检测」改为 `*`，跨网段/多网卡客户端（如笔记本走路由访问 NAS）不再被 mountd 拒绝 `unmatched host`；setup.sh 移除内网段检测，旧托管导出行安装时统一归一为 `*`；面板 NFS 徽章提示文案同步更新

---

## [2026-09-18] - 创建向导容量预估 + 登录页 slogan

### 版本 v1.4.0-beta.12

### 新增

- **创建向导按已选磁盘实时预估容量**：第 2 步选择目标（安全性/容量/读写性能/平衡）后新增预览面板——「已选 N 块磁盘 · 总容量」摘要 + 该目标下每个方案的可用容量、安全性、注意事项；第 3 步方案卡片与第 4 步确认页的可用容量改为按第 1 步实际所选磁盘重算（后端按全部空闲盘计算，只选部分盘时数值不准）。混合容量盘按最小盘计算 RAID5/6，与 mdadm 实际行为一致（single=第一块盘、raid1=min(前两块)、raid5=min×(n-1)、raid6=min×(n-2)、merge/raid0/separate=总和）
- **登录页品牌 slogan**：「你的AI Nas / Your AI Nas」中英双语

### 修复

- 向导第 4 步确认页「可用容量:」「安全性:」双冒号
- `raidName`/`raidDesc`/`raidWarn`/`safetyLabel` 补 i18n 响应式依赖，语言切换后方案名称/注意事项正确刷新

### 验收

- 测试机真机验证：2/3/4 盘 × 四目标共 7 组容量断言全对（含 50G+2T 混合盘 RAID5=100G、独立模式=2.1T）；真实点击走完 4 步向导全流程；中英切换正常；i18n parity 1141/1141

---

## [2026-09-18] - 当前连接展示 + per-share 回收站 + tab 跳动修复

### 版本 v1.4.0-beta.11

### 新增

- **当前连接展示**（TODO #31）：监控告警页新增「🔗 当前连接」卡片——`GET /api/monitor/connections` 聚合各协议活跃会话：SMB 用 `smbstatus --json`（用户名/IP/共享列表/连接时间，Samba 4.22 schema，tcons 按 session_id 关联），SSH/FTP/NFS/WebDAV/S3/面板/FileBrowser 用 `ss` 按本地端口归类，`who` 补 SSH 用户名；回环过滤 + IPv4-mapped IPv6 归一；协议徽章 + 相对时长，随监控页轮询刷新
- **per-share 回收站**（TODO #25，Architecture v1.0 第十条）：Samba `vfs_recycle` 从集中 `#recycle` 改为每共享 `.recycle/%U`（按删除者隔离）+ keeptree 保留目录树 + `directory_mode 0700` + `hide files` 对 SMB 客户端隐藏。删除=rename（跨设备移动不再 copy+delete），恢复=rename 回原路径零拷贝。存储管理新增「🗑️ 回收站」tab：共享筛选/恢复/彻底删除/清空（confirm_name=共享名服务端校验，恢复冲突加 `.restored` 后缀不覆盖）；旧 `#recycle` 兼容只读展示（「旧版」徽章）；`resolveRecyclePath` 防目录穿越；事件总线接入 recycle.restored/deleted/cleared

### 修复

- 存储管理页 tab 切换跳动（2026-08-20 记录的已知问题）：全部 tab 内容包进 `.tab-stack` grid 层叠容器（`grid-area:1/1`），离开的 tab 淡出期间不再把新内容顶到下方；实测 6 tab 循环切换 stackTop 恒定零跳动
- 监控连接 IPv4-mapped IPv6（`::ffff:x.x.x.x`）显示归一为纯 IPv4
- 全仓回收站扫描排除点同步 `.recycle`：overview/import/config_sync/folders + backup-data/list-users/disk-cleanup 脚本

### 文档

- TODO.md 完成率 21/33 → 23/33（69.7%）；feature-operation-checklist.md 监控页 +1、存储页新增 5.6 回收站 Tab（6 项），汇总 141 → 148

### 验收

- 两台测试机全新安装 + 完整验收通过：注册表 46/46、SMB 真实删除→`.recycle/<user>/` 落盘→API 恢复整树回原路径、越权/穿越/无确认词全拒、事件落库、连接卡片实测显示 SMB 会话