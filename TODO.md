# NAS 项目优化路线图

> 最后更新: 2026-11-17（2026-12-04 复核，见下方「2026-12-04 复核」块；基线提交 `546418f`）
>
> 商业化 P0 已全部完成（7/7）；37 项 TODO 完成 30 项（#37 代码侧已落地、真机验证待确认），进行中 2 项（#12 移动设备支持、#21 应用平台缺口补齐），待办 4 项（#9/#23/#24/#29）。2026-12-23 复核：#21/#23/#24 已按应用平台（#37 托管/外部应用）重新定性，详见各条目。
> 2026-11-17 复核：计数不变。beta.37-40 属安全与产品打磨轮（协议收敛/A1 凭据收口/门禁修复/密码 8 位），未新增 TODO 项；同轮完成三份漂移文档同步与 opencode 归档整理。待拍板的商业决策（硬件定价、free/Plus/Enterprise 分层）暂缓——无实体产品前不启动。
>
> ### 2026-12-04 复核（基线提交 `546418f`）
>
> **当前优先级**：存储与共享真机验收授权——Gitee issue [IL08YY](https://gitee.com/gitdogcat/nas/issues/IL08YY)（2026-12-04 创建，当前为待办，验收结果尚未核实）。授权覆盖指定测试机上的 LVM 建池、扩容和共享读写，以及另一台测试机上的 RAID1 建池和换盘；目标设备及操作范围以 issue 正文为准。操作前必须核对磁盘身份、容量、挂载和签名，禁止操作系统盘及生产机；测试后记录操作、结果和机器状态。没有实际执行证据的验收项不得标为通过；其他测试的授权应分别核实。
> - 近期 `948f0cc`（硬化存储与共享安全路径）、`546418f`（硬化建池导入与 RAID 换盘）两个提交属代码加固，有配套 TASK-REPORT-STORAGE-BATCH1.md / BATCH2.md，**但这是源码层证据，不构成真机运行结果**；真机验证仍需走 IL08YY 授权流程。
> - OTA / 2FA / 备份按 `docs/engineering/RISK-REGISTER.md` 的 RISK-001、002、006、011、013 列为待验证风险；其中有源码审查发现，也有待排查项，未运行复现，不应当作已证实漏洞。
> - 应用（app）与系统（base）备份恢复链路需要专项复核（对应 RISK-013，关联测试项 BAK-03），当前仅有源码层分析，无运行复现记录。
> - Module SDK（`docs/MODULE-SDK.md`，提交 `4a681e1`）Phase 1 已完成，但**明确不包含**将现有模块（`dashboard`、`storage` 等）迁移到 `LifecycleModule` 的工作——该迁移是 Phase 2，需独立评审，尚未开始。
> - 下方「📊 进度统计」表格中的完成数/完成率是 2026-11-17 口径，**#37 的状态描述已随本次复核更正（见条目 37），其余条目未逐一重新核实，统计数字可能过期**，使用前请对照各条目正文。

## 🎯 商业化优先级（2026-09-09 评审后修正 · 2026-09-10 P0 全部落地）

> 依据《Z1 / Abwen NAS 商业化架构与开源许可证审查报告》逐条核对后按 P0→P3 重排。
> 详见 docs/plans/2026-09-09-commercial-review-decisions.md

### P0 — 商业化前必须（数据安全 / 恢复 / 安全 / 合规）✅ 全部完成

| # | 事项 | 状态 |
|---|------|------|
| 1 | Pool/Volume 恢复 + 换机 Import Pool（Storage metadata 可从磁盘重扫） | ✅ 已落地（v1 LVM 导入） |
| 2 | OTA 签名校验（release.sig + SHA256，防供应链攻击） | ✅ 已落地（ed25519 签名 + 面板校验） |
| 3 | 2FA / TOTP | ✅ 已落地（默认关闭，未启用） |
| 4 | 危险操作补强：删池/删卷/格式化加「影响范围展示 + 输入确认词」 | ✅ 已落地（服务端 type-to-confirm） |
| 5 | 云凭证 Credential Store 落地（脱离 .env 明文） | ✅ 已落地（AES-256-GCM vault） |
| 6 | License 页面 + 源码链接（AGPL §13 网络源码义务） | ✅ 已落地 |
| 7 | 配置 vs 数据备份 UI 明确区分 | ✅ 已落地（backup-data.sh 接入面板） |

> 另：#19「版本更新功能」（面板一键升级）已随 #2 一并落地（update 模块 + apply-upgrade.sh）。

### P1 — 产品化

- Health Center（健康中心）✅ 已落地（web/modules/health + 前端健康中心页）
- rclone Cloud Engine 抽象 ✅ 现有 rclone 模块即 Cloud Engine；补了定时调度器（scheduler.go，见 #18）
- SBOM / THIRD_PARTY_LICENSES 自动生成 ✅ 已落地（scripts/gen-sbom.py + release.sh 集成）
- 亮色主题视觉打磨（统一字阶/间距、卡片/表格/按钮一致性、hover 微交互、聚焦态、空状态）✅ 已完成。首轮：内联残留色→CSS 变量（37 处）、磁盘卡片选中态统一。第二轮（2026-09-15）：字阶/间距 token 化完成——font-size 归一 432 处、padding/gap/margin 约 560 组件 token 化、border-radius token 化 117 处、14 处内联可点卡片挂 .clickable-card。第三轮（2026-09-17）收尾：徽章微距 token 化——39 处内联小 padding（1/2/3/5/6px）归入 .badge-xs（2px 8px）/.badge-sm（3px 7px）/.badge-sm.pill/.btn-xs 四档类，计算样式扫描 0 内联微距残留；空状态统一——.empty-state 组件（图标+标题+hint+action，含 --inline 表格紧凑变体）替换 19 处零散"暂无数据"；表格密度分级——.table-dense（8px 行距+fs-sm）应用于登录日志/防火墙规则/操作日志/诊断历史/事件中心 5 张高行数表格
- Hardware Profile 硬件抽象 ✅ v1 已落地（web/modules/hardware，GET /api/hardware/profile：平台识别 + CPU/内存/网卡/物理盘/温度档案，30s 缓存；.57 与本地 Fedora 均实测通过；2026-09-17 修复 zram 虚拟盘混入物理盘列表——过滤改为只收 TYPE=disk）——风扇/LED/槽位映射依赖真实背板硬件，留 P2
- 事件中心 Event Bus ✅ 已落地（2026-09-17）——web/common/eventbus.go：进程内 pub/sub（Subscribe/Unsubscribe）+ events.db SQLite 持久化（WAL，独立于 audit.db）+ 非阻塞投递 + 90 天自动清理；web/modules/events：GET /api/events（分页+source/type/days 过滤）+ /api/events/stats；生产方接入 health（状态迁移去抖，只在变化时发事件）/diskmgmt（换盘）/storage（删池/重置/导入/pending 应用/共享夹增删）/update（升级失败漏斗+派发）/rclone（同步成败）/firewall（规则增删/启停）/backup（数据备份）；前端事件中心页（统计卡+筛选+dense 表格+分页）+ dashboard 最近告警卡 + i18n 命名占位符插值（{disk}/{task}）中英双语
- AI 助手 M1+M2 ✅ 已落地发版（2026-10-21，v1.4.0-beta.28/beta.29）——web/modules/ai：可开关内置功能模块（默认关闭零足迹，控制面/功能面守卫分离）、OpenAI 兼容客户端（DeepSeek/Ollama 预设+连通性测试+Key 掩码存储）、NAS 域 15 工具（9 只读+6 写，ToolDomain 抽象+schema 校验，直调模块内核）、SSE 流式对话+会话历史、写操作 type-to-confirm 确认门（服务端参数留存/一次性/TTL）、create_user 密码前端生成直注（永不进模型上下文）、对抗性安全测试集；前端聊天页+设置页+常驻导航入口（未启用徽标）；双机用户级验收全绿。**M3 家用助手域（健康管理/生活秘书工具域）待规划**——ToolDomain 插座已就位，见 docs/plans/2026-10-21-ai-assistant-design.md

### P2 — 暂缓

- Snapshots（已在 Volume 预留能力位）
- 故障注入测试
- 多实例服务端口（#29）

### P3 — 不做 / 最后

- Docker 应用管理、HA、Cluster、Kubernetes（AI 已移出：助手模块 M1+M2 已落地，见上方 ✅ 清单；M3 家用助手域待规划）

### 待拍板（商业决策）

- 硬件定价策略（不依赖订阅填硬件利润）
- 收费分层 free / Plus / Enterprise

---

## 📋 待优化清单

### 🔴 高优先级

#### 1. 密码策略统一
**状态**: ✅ 已完成  
**优先级**: 高  
**描述**:  
所有服务密码统一为至少 12 位，通过 .env 文件管理，不再硬编码在脚本中。

**完成内容**:
- ✅ 统一所有服务密码最少 12 位
- ✅ 密码从 .env 文件读取，带长度校验
- ✅ .env.example 提供模板
- ✅ git 历史已清洗，无明文密码残留

---

#### 2. setup.sh 脚本加入 FileBrowser 部署
**状态**: ✅ 已完成  
**优先级**: 高  
**描述**:  
setup.sh 已包含 FileBrowser 的完整安装和配置。

**完成内容**:
- ✅ FileBrowser 下载逻辑（多源回退：file.abwen.com / GitHub / 镜像）
- ✅ 自动初始化数据库和创建管理员用户
- ✅ 配置 systemd 服务并启用
- ✅ 防火墙规则开放 8081 端口

---

### 🟡 中优先级

#### 3. 数据盘扩容方案
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
LVM 扩容和 RAID 扩容均已完成，支持在线扩容不丢数据。

**完成内容**:
- ✅ LVM 扩容 (vgextend + lvextend + xfs_growfs, SSE 实时进度)
- ✅ RAID1 扩容 (mdadm --add + --grow --raid-devices=N, 等 resync)
- ✅ RAID5/6 在线扩容 (mdadm reshape, 后台异步, expand-fs 扩展文件系统)
- ✅ RAID 重构进度查询 API (百分比/速度/ETA)
- ✅ 前端扩容按钮 (LVM 蓝色 / RAID 绿色, 弹窗区分提示)
- ✅ 存储配置向导支持 7 种模式 (single/merge/raid0/1/5/6/separate)

---

#### 4. 备份策略
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
配置备份恢复系统已完成，支持手动/自动备份和一键恢复。

**完成内容**:
- ✅ 配置备份脚本 (backup-config.sh)
- ✅ 恢复脚本 (restore-config.sh)
- ✅ 升级前自动备份 (setup.sh 集成)
- ✅ 定期自动备份 (cron 每周日凌晨3点)
- ✅ 保留最近 5 个备份，自动清理
- ✅ Web 面板备份恢复模块（创建/列表/恢复/删除）
- ✅ 备份内容: 系统配置/服务文件/项目配置/Samba用户数据库/crontab/状态快照

---

#### 5. 监控告警
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
监控告警系统已完成，包含 Web 面板实时监控和 Shell 脚本定时告警。

**完成内容**:
- ✅ CPU、内存、磁盘使用率（Web 面板实时显示，SVG 环形仪表盘）
- ✅ CPU 使用率精确百分比（/proc/stat 两次采样）
- ✅ CPU 型号、负载 1/5/15 分钟、核数
- ✅ Swap 使用量监控
- ✅ 系统运行时间、主机名显示
- ✅ 系统负载、进程数、登录用户
- ✅ 服务状态检查（8个服务，结构化列表）
- ✅ 日志监控（journalctl 系统错误日志）
- ✅ 磁盘空间使用率告警（超过阈值告警）
- ✅ 磁盘健康状态（SMART）
- ✅ 分区使用情况表（所有挂载点，颜色进度条）
- ✅ 物理磁盘/Inode/LVM 信息（可折叠高级面板）
- ✅ 内存占用 Top 10 进程
- ✅ 网络流量监控（实时上下行速率，人性化格式化）
- ✅ 多通道告警（钉钉/Telegram/Bark/Email）
- ✅ 告警渠道配置状态显示
- ✅ 告警去重（1小时内不重复）
- ✅ Web 页面可编辑告警配置（可折叠区域）
- ✅ cron 每5分钟自动检查

---

#### 6. 用户管理模块重构
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
用户管理从简单列表重构为完整模块，包含用户列表、用户组、权限矩阵、登录日志四个Tab页。

**完成内容**:
- ✅ Tab 布局：用户列表 / 用户组 / 权限矩阵 / 登录日志
- ✅ 用户列表增强：服务权限徽章(Samba/FTP/WebDAV)、私有目录、配额显示、共享数、创建时间
- ✅ 向导式添加用户（4步：基本信息→服务权限→存储配额→共享权限）
- ✅ 用户组管理：创建/删除组、查看组成员（基于 Linux 用户组，过滤系统组及 nogroup）
- ✅ 权限矩阵：用户×共享文件夹的权限表格，点击切换读写/只读/禁止
- ✅ 登录日志：last + journalctl SSH 失败日志聚合
- ✅ 服务开关：可单独启用/禁用用户的 Samba/FTP/WebDAV 服务
- ✅ 私有目录配额：支持 /data/private/xxx 的 XFS project quota（GET/PUT API）
- ✅ 用户名白名单校验（小写字母开头，2-32位）
- ✅ 后端拆分为6个文件：users.go/create.go/groups.go/matrix.go/logs.go/quota.go
- ✅ 路由全部注册：/api/user-groups /api/users-matrix /api/users-login-log /api/users/create /api/users/{name}/services /api/users/{name}/quota
- ✅ 增强版 NASUser 列表与前端向导页配套

---

#### 7. 防火墙模块重写
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
防火墙从"输入框 + 原始 ufw 文本"重写为结构化模块。

**完成内容**:
- ✅ 后端结构化 JSON API：状态（安装/启用/默认策略）+ 规则数组（编号/端口/协议/动作/来源/v6）
- ✅ 添加规则：端口范围（30000:31000）、tcp/udp/any、允许/拒绝、来源 IP（CIDR）、备注；格式白名单校验
- ✅ 按编号删除规则（此前无删除能力）
- ✅ 启用/禁用防火墙；启用前自动放行 SSH(22) 和面板(8090) 防锁死
- ✅ 前端重设计：状态卡片（运行状态/默认策略/规则数）、常用服务快捷按钮（SSH/Samba/FTP/NFS/WebDAV/面板）、规则表格（动作徽标/v6 标记/逐条删除 confirm）
- ✅ 未启用时黄色横幅提示、未安装 ufw 时友好提示

---

#### 8. 存储管理（四层抽象模型）
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
存储管理重构为四层抽象模型（Physical Disk → Storage Pool → Volume → Shared Folder），参考群晖/TrueNAS 专业建议，屏蔽底层路径。

**架构设计（四层）**:
- **物理磁盘层**：接口识别(SATA/NVMe/VirtIO/USB)、温度、SMART、序列号、通电时间、坏块、分区信息
- **存储池层**：RAID/LVM VG 组成的数据池，UI 不暴露底层实现（md0/vg_nas），展示类型+RAID级别+健康状态
- **逻辑卷层**：池上可分配空间，挂载点/文件系统/容量，预留 Quota/Compression/Snapshot 能力位
- **共享文件夹层**：三级权限(读写/只读/禁止)、回收站、配额、Source(local/usb/remote)、多协议开关(SMB/NFS/FTP/WebDAV/S3)、备注

**RAID方案推荐引擎**:
- 根据空闲盘数动态推荐：1盘→LVM单盘，2盘→RAID1，3盘→RAID5，4盘→RAID6
- 每方案标注目标(goal)：数据安全(safety)/最大容量(capacity)/更高性能(performance)/平衡(balance)
- 每方案显示：安全等级/可用容量/利用率/注意事项/推荐标记

**存储配置向导（目标导向 + SSE 流式）**:
- 首步选目标（数据安全/最大容量/更高性能/平衡），不出现 RAID 字样
- 二步展示匹配方案 + 技术细节 + 人话解释
- 7种模式：single(LVM)/merge(LVM合并)/raid0/raid1/raid5/raid6/separate
- 实时进度推送：每步完成即推送事件
- 自动选择下一个可用挂载点(/data/nas2,nas3...)，避免覆盖已有空间

**盘位图（NAS机箱式）**:
- 固定4槽位，浅色机箱外壳
- 四色状态：深蓝(已安装)/黄(待配置)/灰(空闲)/红(故障)
- 槽位号紫色，槽位内显示设备路径+容量+接口

**LVM扩容 + RAID扩容(SSE)**:
- LVM扩容5步流式进度：wipe→pvcreate→vgextend→lvextend→xfs_growfs
- RAID扩容：mdadm --add + --grow，支持RAID1/5/6

**共享文件夹管理**:
- CRUD + 权限(读写/只读/禁止访问) + 回收站 + 配额
- Samba vfs objects = recycle

**API清单**:
- `/api/disk/overview` — 存储总览(四层嵌套结构: Pool→Volume→Folder)
- `/api/disk/wizard/status` — 向导状态+方案列表(含goal字段)
- `/api/disk/wizard/setup-stream` — SSE配置
- `/api/disk/wizard/reset-stream` — SSE重置
- `/api/disk/pool/extend-stream` — SSE扩容
- `/api/disk/raid/expand-stream` — RAID扩容(SSE)
- `/api/disk/folders` — 文件夹CRUD
- `/api/disk/folders/permission` — 权限管理

**首页 Pool 总览卡片**:
- 仪表盘底部按 Pool 维度展示容量/健康状态卡片，盘位图保留在上方

---

#### 9. 性能调优
**状态**: ⏳ 待规划  
**优先级**: 中  
**描述**:  
优化网络和 I/O 性能，提升 NAS 响应速度和吞吐量。

**优化方向**:

**9.1 网络优化**
- [ ] 调整 TCP 窗口大小和缓冲区
- [ ] 启用 TCP BBR 拥塞控制
- [ ] 优化 MTU 设置（如支持 Jumbo Frame）
- [ ] 配置网络队列和流量控制

**9.2 I/O 优化**
- [ ] 调整文件系统挂载参数（noatime、nobarrier 等）
- [ ] 配置 I/O 调度器（deadline/mq-deadline）
- [ ] 启用预读缓存
- [ ] 优化 NFS 和 Samba 的读写缓冲区

**9.3 缓存策略**
- [ ] 配置页面缓存和目录缓存
- [ ] Samba 启用 oplocks 和 write cache
- [ ] NFS 调整 rsize/wsize
- [ ] 考虑使用 SSD 作为缓存层

**待办**:
- [ ] 测试基准性能（iperf3、fio）
- [ ] 逐项应用优化配置
- [ ] 对比优化前后性能
- [ ] 记录最佳实践参数

---

#### 10. HTTPS 加密访问
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
Web 面板「系统设置 → HTTPS 证书」模块，用户可一键生成自签名证书或上传自定义证书，自动应用到所有 Web 服务。

**完成内容**:
- ✅ 自签名证书一键生成（openssl，10年有效，默认域名=主机名.local）
- ✅ 自定义证书上传（PEM 格式，带证书/私钥匹配校验）
- ✅ 自动应用到 4 个 Web 服务（面板/FileBrowser/WebDAV/S3）
- ✅ 自动更新 systemd unit 文件，重启服务
- ✅ 证书状态显示（类型/域名/到期/剩余天数/各服务 HTTPS 状态）
- ✅ 一键移除证书，恢复 HTTP
- ✅ 部署到 3 台 NAS 服务器（213.85 / 10.52 / 10.48）

---

#### 11. 项目官网
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
VitePress 静态官网，已部署上线 https://www.z1.sale。

**已完成**:
- ✅ 技术选型：VitePress 静态站点
- ✅ 独立仓库: gitee.com/gitdogcat/nas-website
- ✅ 页面内容：首页 / 产品介绍 / 功能特性 / 软件下载 / 服务支持 / 开源社区 / 关于我们
- ✅ 功能特性页与面板模块同步（12 个模块，含远端同步、防火墙新页面）
- ✅ 部署上线：Cloudflare R2 静态托管 + CDN（www.z1.sale，2026-10 已验证 200）
- ✅ 自定义域名：z1.sale（www/get 两个子域，get.z1.sale 分发安装脚本与二进制）
- ✅ Web 面板截图更新到功能特性页（2026-10-17：12 模块真实截图×中英双语，演示环境数据，内网信息替换为示例地址，webp+懒加载）
- ✅ ~~CI 自动同步 Release 版本信息，下载链接指向 file.abwen.com~~（已过时并被现行方案取代：版本历史由发版流程同步官网四文件+dist 重建；下载分发统一走 get.z1.sale R2 渠道，不再使用 file.abwen.com）

---

#### 12. 移动设备支持（iPhone / Android）
**状态**: 🟡 进行中（PWA 已落地，响应式 + 抽屉导航已完成）  
**优先级**: 中  
**描述**:  
让手机和平板方便地访问 NAS：文件浏览、照片备份、媒体播放。不求功能全，求"躺沙发上能用"。**不开发原生 App**（依据《Architecture v1.0》第十四条：维护成本太高，PWA + 第三方生态即可覆盖）。

**功能设想**:
- Web 面板移动端适配（响应式布局，侧边栏改抽屉，表格改卡片）
- 照片自动备份（手机相册 → NAS 指定共享目录）
- 移动端文件浏览/上传/下载（FileBrowser 已自带移动端 UI，可作为入口）
- 媒体流播放（视频/音乐直接在手机浏览器播放）
- 分享链接（生成临时外链发给微信好友）

**技术方案**:
- 阶段 1（纯 Web）：面板响应式改造 + FileBrowser 作为移动端入口，零新组件
- 阶段 2（协议层）：SMB/WebDAV 已可被手机原生支持（iOS 文件 App 支持 SMB，安卓用第三方 App），补充访问指南文档
- 阶段 3（可选 App）：PWA 打包（加 manifest + service worker，可"添加到主屏幕"），不开发原生 App
- 推荐第三方 App（Architecture v1.0 第十四条清单）：
  - Android：CX File Explorer / Solid Explorer / FolderSync（自动同步）
  - iPhone：FE File Explorer / Documents / PhotoSync（照片备份）/ Infuse（视频播放）

**待办**:
- [x] 面板响应式改造（导航抽屉化、表格卡片化、弹窗全屏化）
- [x] PWA 支持（manifest.json + 图标 + 离线壳）
- [ ] iOS 文件 App / 安卓 SMB 访问指南文档
- [ ] 照片备份方案调研（WebDAV 上传 vs 第三方 App 如 PhotoSync）
- [ ] 视频流播放验证（Samba/WebDAV 直链在手机浏览器的兼容性）

---

#### 13. 多语言支持（i18n）
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
Web 面板完整多语言框架，支持中英文切换，语言包 JSON 文件易于维护扩展。

**完成内容**:
- ✅ i18n.js 框架：自动检测浏览器语言、动态加载语言包、源语言回退
- ✅ 语言包：zh-CN.json (970 keys) + en-US.json (970 keys) 完整翻译
- ✅ 侧边栏语言切换下拉框（中文/English），即时生效存 localStorage
- ✅ index.html 全站静态文本节点（约 349 处）替换为 `$t()` 调用
- ✅ app.js 运行时文案（约 90 处 confirm/toast/预设标签）改为 `this.t()`
- ✅ 后端数据型文案前端映射（服务名/描述、存储池/卷、组件详情、sysctl、诊断项、RAID 方案、告警渠道、防火墙预设）
- ✅ 同步检查脚本 scripts/check-i18n.py（--fix 自动补充缺失 key）
- ✅ 添加新语言只需复制 JSON 文件翻译 + 2 行注册

---

### 🟢 低优先级

#### 14. 多用户配额管理
**状态**: ✅ 已完成  
**优先级**: 低  
**描述**:  
XFS project quota 硬限制，按共享文件夹设置存储配额。

**完成内容**:
- ✅ XFS project quota 内核级硬限制
- ✅ fstab 挂载参数加 prjquota（两台机器）
- ✅ 自动分配 project ID（从 1000 起）
- ✅ 写入 /etc/projects + /etc/projid
- ✅ 新建文件夹时可选设置配额（GB，0=无限制）
- ✅ 删除文件夹时自动清理配额
- ✅ 文件夹列表显示配额标签（已用/上限）
- ✅ 批量查询所有挂载点配额（避免 N×M 调用）
- ✅ GET/POST /api/disk/folders/quota API

---

#### 15. 自动化运维脚本
**状态**: ✅ 已完成  
**优先级**: 低  
**描述**:  
4 个核心运维脚本，覆盖健康检查、数据备份、磁盘清理、用户配额。

**完成内容**:
- ✅ `system-health.sh` — 一键体检（CPU/内存/磁盘/RAID/SMART/服务/网络）
  - 彩色输出，通过/警告/失败三档，退出码反映状态
  - 支持中文 locale（free 内存：/交换：）
  - 兼容 VMware 虚拟盘（SMART OK）
- ✅ `backup-data.sh` — rsync 数据备份到本地/远程
  - --dry-run 预览模式，--source 指定源
  - 自动排除回收站/临时文件/lost+found
- ✅ `disk-cleanup.sh` — 清理系统日志/临时文件/缩略图/APT缓存
  - --dry-run 预览，--aggressive 深度清理
  - 清理前后磁盘状态对比
- ✅ `list-users.sh` — Samba/FTP 用户 + 数据目录 + XFS 配额 + 共享权限

**部署**: 两台机器 /opt/nas/scripts/

---

#### 16. 产品手册补充 FileBrowser 章节
**状态**: ✅ 已完成  
**优先级**: 低  
**描述**:  
产品手册已包含 FileBrowser 的安装、配置、使用说明。

**完成内容**:
- ✅ FileBrowser 安装步骤
- ✅ 配置说明
- ✅ 用户管理
- ✅ 访问指南
- ✅ 故障排查

---

#### 17. NFS 固定端口配置
**状态**: ✅ 已完成  
**优先级**: 低  
**描述**:  
NFS 服务已配置固定端口（2049、20048、32768、32769），防火墙规则已更新。

**完成内容**:
- ✅ 修改 `/etc/nfs.conf` 设置固定端口
- ✅ 更新防火墙规则
- ✅ 测试挂载成功

---

#### 18. rclone 远端同步
**状态**: ✅ 已完成（SSE 进度 + bisync 基线除外）  
**优先级**: 低  
**描述**:  
通过 rclone 与远端存储（S3/OSS/网盘）或本地其他主机进行文件同步，实现数据备份和多机同步。

**完成内容**:
- ✅ 远端管理：5 种类型（S3/SFTP/WebDAV/FTP/Local），卡片展示，测试连接，创建/**编辑**/删除
- ✅ 远端编辑：配置回填，名称/类型锁定，敏感字段脱敏（留空=不变），rclone config update 增量更新
- ✅ 同步任务 CRUD + **编辑**（全部字段可改，含定时清空回手动）
- ✅ **同步方向**：上传（本地→远端）/ 下载（远端→本地），表单和列表联动
- ✅ 三种模式：sync / copy / bisync；下载+sync 显示删除警告
- ✅ **本地路径白名单**：限制在 smb.conf 已配置共享目录内，创建/更新硬校验
- ✅ **子目录创建**：共享目录下拉 + 子路径输入 + 一键 mkdir（防目录穿越，属主对齐父目录）
- ✅ 带宽限制、并发数配置（收进"高级选项"折叠区）
- ✅ 同步日志：开始/结束/结果/输出，保留 200 条，可清空
- ✅ 弹窗布局：两列网格 + 高级选项折叠

**待办**:
- [x] 定时任务调度器（cron parser）— 已实现（web/modules/rclone/scheduler.go，每 30s 扫描 + cronMatch，支持 */,-/步进）
- [ ] SSE 实时同步进度输出
- [ ] bisync 双向同步基线管理

---

#### 19. 版本更新功能
**状态**: ✅ 已完成  
**优先级**: 低  
**描述**:  
Web 面板内一键检查更新、下载、升级 nas-panel，无需 SSH 登录服务器。已随商业化 P0 #2（OTA 签名）一并落地。

**完成内容**:
- ✅ 版本号嵌入二进制 + `/api/version` 返回
- ✅ 检查更新 API（`/api/update/check`，对比远端 manifest 版本号）
- ✅ 一键升级（`/api/update/upgrade`：下载 → SHA256 校验 → ed25519 签名校验 → ELF 魔数检查 → 写临时文件）
- ✅ 分离 apply 脚本（`apply-upgrade.sh`，systemd-run 独立 cgroup：替换 → 重启 → 健康检查 → 失败自动回滚）
- ✅ 升级状态 API（`/api/update/status`）+ 前端升级按钮/进度显示
- ✅ OTA 签名（ed25519 公钥内嵌，防供应链攻击；私钥仅发布环境）

---

#### 20. AI 功能集成
**状态**: ✅ 主体已落地（beta.28-32：AI 助手 M1+M2 + 任务引擎 F1 + 主动管家 F2）  
**优先级**: 低  
**描述**:  
在 NAS 面板中集成 AI 能力，提供智能文件管理和系统运维辅助。

**功能设想**:
- 智能文件分类（自动识别照片/文档/视频并归档）
- 文件内容搜索（自然语言描述找文件）
- 系统异常检测（AI 分析日志，提前预警磁盘故障/性能瓶颈）
- 智能问答（基于系统状态的运维助手，如"磁盘快满了怎么办"）
- 照片人脸识别/物体识别（相册自动分类）

**技术要点**:
- 本地轻量模型或云端 API（OpenAI/Claude/国产大模型）
- 向量数据库（文件 Embedding 索引）
- 异步任务队列（AI 处理不阻塞面板）
- 隐私考虑：敏感数据不出本地

**完成内容**: web/modules/ai（OpenAI 兼容客户端，DeepSeek/Ollama 预设+SSE 流式对话，beta.28/29/30）、web/modules/tasks（任务引擎 F1，beta.31，含 photo_dedupe 重复照片清理）、web/modules/notifications + web/modules/triggers（主动管家 F2，beta.32，建议卡引擎+家庭周报）。

**待办**:
- [x] 确定 AI 方案（本地模型 vs 云端 API）——采用 OpenAI 兼容云端 API（DeepSeek/Ollama 预设）
- [ ] 智能搜索原型（未做）
- [ ] 异常检测规则引擎（未做；主动管家 F2 的触发规则是阈值/失败事件类，非 AI 日志分析）
- [x] 前端 AI 助手入口——常驻导航入口（beta.29 修复可发现性）
- [ ] 照片识别模块（可选，未做；实际落地的是 photo_dedupe 重复照片清理，不是人脸/物体识别分类）

**后续**: M3 家用助手域（健康管理/生活秘书工具域）待规划——ToolDomain 插座已就位，见 docs/plans/2026-10-21-ai-assistant-design.md

---

#### 21. 应用平台缺口补齐（原「功能插件系统」）
**状态**: 🟡 主体已由应用平台实现，剩余缺口待规划  
**优先级**: 低（平台收尾随 apps 主线推进；权限模型对接为 #23 前置）  
**描述**:  
原「功能插件系统」的设想（Go plugin / HTTP 微服务插件、plugin.json 前端动态路由、插件市场）已由 2026-11-20 应用平台方案取代，不再单独做插件机制。插件即托管应用：应用包（tar.gz：manifest.json + app/ + unit.tpl）安装为独立 systemd 服务 `nas-app-<id>.service`，由面板反代 `/apps/<id>/` 并注入 SSO 头，入口在应用中心页。依据：`docs/APP-SPEC.md` v0.1、`docs/plans/2026-11-20-app-platform-design.md`、`docs/architecture-v1.0.md` §四（原生二进制 + systemd 模板 + 面板页，否决 Docker-first）。

> 2026-12-04 备注的评估结论：#21 与 #37 应用门户/外部应用的重叠问题已定——托管应用在应用平台，外部应用走 external 注册（#37），本条目改记为「应用平台缺口清单」，不再作为 #23/#24 的前置阻塞项。

**已落地（原待办逐项对照）**:
- [x] 确定架构：应用包 + systemd 服务 + 反代（非 Go plugin `.so`，非动态前端加载）
- [x] 注册和发现：`/api/apps/install`、`/api/apps/market/install`、市场索引 `get.z1.sale/apps/index.json`（v1 自托管）；验签 sha256 + ed25519 公钥编译注入 fail-closed；权限确认、专用用户 `nasapp-<id>`、unit 硬化、反代 SSO（X-NAS-User/X-NAS-Auth + 票据 + Cookie）、启停升级卸载回滚
- [x] 示例应用：`examples/hello-app`、`examples/nas-photos`（首个试点）
- [x] 市场页面：应用中心页 + 应用详情页
- [x] 前端动态路由加载：明确不做（app-platform-design §十一 YAGNI；托管应用 UI 一行不进面板单页）

**剩余缺口**:
- [ ] 平台收尾：apps provider/runtime 计划 Task 6d→11——`handleInstall`/`handleUpgrade`/`handleAppDelete` 尚未改调 `Orchestrator.Execute`（含 detached `.sig` 暂存前提）；市场安装仍走老路径（`docs/plans/2026-12-11-app-provider-runtime-implementation.md`）
- [ ] 应用配置项 schema：manifest 无 `config` 字段，面板无法按声明生成应用设置页（现阶段应用设置自管、自绘页面）——待评估是否要做
- [ ] 应用资源限额按应用定制（MemoryMax/CPU 现为统一值）
- [ ] `permissions.requires`（如 `ai-runtime`）落地校验（现仅校验并提示）
- [ ] 市场第三方提交/签名准入流程（二期）
- [x] 应用用户 ↔ 共享目录权限模型对接：manifest `storage` 现由核心整目录 chown 给 `nasapp-<id>`，与 #30「按用户 × 文件夹 × 协议」的属主/授权共存规则未定义（#23 下载目录的硬前置）——✅ 2026-12-24 落地并真机验收：storage 路径命中 folders.db 共享文件夹时改 POSIX ACL 授权（不 chown、卸载撤销+归还属主），未命中保持 chown；托管共享统一 `inherit acls = yes`；记录 `docs/plans/2026-12-24-app-storage-acl-grant-record.md`

---

#### 22. Web 面板"关于我们"页面  
**状态**: ✅ 已完成（「关于与隐私」独立页，前端 index.html；beta.24 修复「关于页 hardware null 守卫」）  
**优先级**: 低  
**描述**:  
在 Web 管理面板添加"关于我们"页面，展示项目信息，方便用户了解项目背景和参与贡献。

**页面内容**:
- 项目简介（NAS 家用存储系统，开源 Debian 13 方案）
- 版本信息（当前版本号、更新日期）
- 技术栈概览（Go + Alpine.js + 原生服务）
- 开源地址（Gitee 仓库链接）
- 贡献指南链接（CONTRIBUTING.md）
- 开发文档链接（DEVELOPMENT.md）
- 硬件方案链接（HARDWARE_SPEC.md）
- 许可证信息（AGPLv3 + 第三方组件）
- 功能模块一览表
- 更新日志摘要

**实现方案**（实际落地：后端未设独立 modules/about，接口由 version 模块注册，路由 `/api/system/notice`；前端新增独立页）:
- [x] 后端: 并入现有 version 模块（非独立 modules/about），`/api/system/notice` 返回分区内容 JSON
- [x] 前端: 左侧导航新增"关于"项（页面 ID `notice`），展示隐私声明/许可证/源码链接等卡片
- [ ] 内容从 CHANGELOG.md / README.md 自动提取版本和描述（未做：页面内容为静态分区文案，未动态抓取版本号/更新日志摘要）

---

#### 23. 下载功能（BT/P2P）【插件候选】
**状态**: 🟡 v1 + 时段限速 + arm64 打包已落地并真机验收（`examples/downloader`，「下载中心」应用；市场索引上架待正式信任锚/私钥）  
**优先级**: 低（非核心功能）  
**描述**:  
BT/磁力链接/P2P 下载，下载完成自动落入指定共享目录。定位为**可选托管应用**（应用中心可装可卸），不进核心包——有需要的用户自行安装。面板侧只出应用中心门户卡 + 详情页，任务列表与添加任务弹窗属于应用自己的前端（相对路径，走 `/apps/<id>/` 反代）。

**功能设想**:
- 添加任务：磁力链接 / 种子文件上传 / HTTP 直链
- 任务列表：进度、速度、做种数、ETA、比率
- 下载目录指向专用「下载」共享文件夹，普通用户经 SMB/NFS 可读写（依赖 #21 应用用户权限模型对接）
- 完成后可选自动做种（限速，避免占满上行带宽）
- 全局速度限制、时段限速（工作时间限速，夜间放开）

**技术选型**:
- 首选 **aria2**（单二进制 ~4MB，支持 BT/磁力/HTTP，自带 RPC API）+ 静态前端（AriaNg 或自写）打进同一应用包；一个 app 一个 `nas-app-<id>.service`，unit.tpl 里用 wrapper 脚本同起 aria2c + 静态服务
- 备选 **qBittorrent-nox** 不推荐：体积大、自带 WebUI 有绝对根路径与登录体系，`/apps/<id>/` 反代 + 面板 SSO 适配成本高

**前置约束**:
- 下载目录写权限走「应用用户」身份，必须先解决 #21 里的应用用户 ↔ 共享目录权限模型对接（不能把现有用户共享目录整目录 chown 给应用用户）
- 白名单校验限定在已配置共享目录范围内

**待办**:
- [x] 前置：应用用户与共享目录权限模型对接（#21 缺口条目）——✅ 已落地（2026-12-24，见 `docs/plans/2026-12-24-app-storage-acl-grant-record.md`）：共享目录 storage 走 POSIX ACL 授权，不 chown 原属主
- [x] 应用包：aria2 + 前端 + manifest.json（storage 声明专用下载共享目录、port、healthz、dataDir）+ unit.tpl —— ✅ `examples/downloader`（aria2c 静态二进制内嵌进 Go 二进制，自绘单页前端内嵌；2026-12-28 真机验收，见 `docs/plans/2026-12-25-download-center-record.md`）
- [x] aria2 RPC API 封装（添加/暂停/删除/查询任务）—— ✅ Go 侧 JSON-RPC 客户端 + REST 映射（state/tasks/add/upload/op/bulk/settings），SSO HMAC 验签，rpc-secret 不暴露浏览器
- [x] 前端任务列表页 + 添加任务弹窗（应用自己的前端，相对路径）—— ✅ 内嵌单页（相对路径 `./api/...`，2s 轮询），curl 验证页面 200 与 API；逐按钮真浏览器交互待补测
- [x] 下载目录白名单校验（共享目录范围内）—— ✅ 目录固定 `STORAGE_DIR=/data/nas1/downloads`（manifest storage 声明的共享文件夹），API 不接受任何路径参数
- [x] 完成后自动做种限速 + 全局/时段限速 —— 全局限速 + 做种比率/时长默认 + **时段限速**（窗口内/外自动切换，30s 调度器 + API 立即下发；2026-12-28 真机验收，见 `docs/plans/2026-12-28-downloader-schedule-arm64-record.md`）
- [x] systemd 服务模板 + 卸载清理逻辑（应用卸载保留/清除数据按用户选择）—— ✅ unit.tpl + 卸载 keepData true/false 双测（ACL 撤销、文件保留、DATA_DIR 按选项）
- [x] arm64 打包支持 —— ✅ fetch-aria2.sh 支持 `amd64|arm64`（固定 sha256）+ README 多架构说明 + mkapp 交叉打包宿主架构修复；产出 aarch64 静态包（8.4MB），仅 ELF 检查未真机跑
- [ ] 市场索引上架（`market-upload.py`）—— 阻塞：本机无 `APP_TRUSTED_PUBKEY` 信任锚与正式签名私钥（只有开发密钥），待正式密钥就位后按记录文档流程发布

---

#### 24. 多媒体播放【插件候选】
**状态**: ⏳ 待规划（路线待拍板：Jellyfin 走外部应用 or 托管应用；轻量播放器归核心）  
**优先级**: 低（非核心功能）  
**描述**:  
NAS 里的视频/音乐/照片直接在浏览器播放，带媒体库海报墙。定位为**可选**：媒体服务器（Jellyfin）不进核心包，走应用平台接入；面板内的轻量播放器是核心文件管理页的预览增强，不是插件。

**路线评估**:
- **外部应用注册（推荐落点）**：Jellyfin 自带 Web UI 用绝对根路径 `/web/`、自带用户/登录体系，与 `/apps/<id>/` 反代前缀 + 面板 SSO 冲突；用 #37 外部应用登记 `url`/`unit`/`healthz`，门户卡新标签直连、独立登录、面板只管启停与健康监测，零改造。`docs/architecture-v1.0.md` §四 另有豁免口：重依赖应用允许插件以「调用用户自己装的 Docker 跑 docker run，面板不管生命周期」方式部署。
- **托管应用**：需专项评估 Jellyfin base path / 反代前缀适配、SSO 与 Jellyfin 用户体系并存方案、体积与升级；收益一般。
- **轻量播放器**：文件管理页内图片/音频/视频预览（Video.js + 目录浏览），归核心文件预览增强（#34 / 前端），不在本条目插件线内。

**待办**:
- [ ] 路线拍板：Jellyfin 走外部应用注册（推荐）还是托管应用
- [ ] 若外部应用：按 #37 注册 Jellyfin（url/unit/healthz），门户卡入口 + 启停/健康监测
- [ ] 若托管应用：Jellyfin 反代前缀/SSO/用户体系适配评估
- [ ] 轻量播放器：核心面板文件预览增强（图片/音频/视频），归 #34 不属本条目
- [ ] 硬件转码评估（N150 核显 QSV 是否够用）——需真机，先定路线

---

#### 25. 回收站改为按共享目录分散
**状态**: ✅ 已完成（2026-09-18）  
**优先级**: 中  
**描述**:  
现状是集中回收站，跨设备移动变 copy+delete，恢复时丢失原路径上下文。改为每个共享目录下独立 `.recycle/`：删除 = rename，恢复 = rename 回去，零数据拷贝。

**完成内容**:
- ✅ Samba `vfs_recycle` 改 per-share：`recycle:repository = .recycle/%U`（按删除者隔离）+ keeptree 保留目录树 + `directory_mode 0700` + `hide files` 对 SMB 客户端隐藏
- ✅ 面板回收站 tab（存储管理第 6 个 tab）：按共享筛选 + 条目/删除者/时间/大小 + 恢复/彻底删除/清空（confirm_name=共享名服务端校验）
- ✅ 恢复 = rename 回原路径（零拷贝、保留目录结构；目标冲突加 .restored 后缀不覆盖）
- ✅ 旧 `#recycle/` 集中布局兼容：只读展示（「旧版」徽章）、可恢复/删除，不再写入
- ✅ 全仓扫描排除点同步 `.recycle`：config_sync/folders/overview/import + backup-data/list-users/disk-cleanup 脚本
- ✅ 事件总线接入（recycle.restored/deleted/cleared）+ 防目录穿越单测
- ✅ 自动清理复用 disk-cleanup.sh --aggressive（按天/容量 per-share 可配未做，见下）

**遗留（低优先）**:
- [ ] per-share 清理策略配置（按天/按容量，面板可配）——现由 disk-cleanup.sh --aggressive 一刀切

---

#### 26. 存储四层模型重构（Disk → Pool → Volume → SharedFolder）
**状态**: ✅ 已完成（依据《Architecture v1.0》第五/六条）  
**优先级**: 中  
**描述**:  
将"存储空间"的 RAID（mdadm）+ VG/LV（LVM）+ 文件系统三层职责分离，增加 Volume 层，快照/配额/压缩有了挂靠的地方。

**完成内容**:

- ✅ 后端数据模型重构：
  - `PoolSummary` 瘦身：移除 mountpoint/fstype/folders（下放到 Volume），保留 type/raid_level/healthy/memberdisks/volumes
  - 新增 `VolumeSummary`：Name/Device/MountPoint/FSType/Size/Healthy + 预留 QuotaEnabled/CompressionEnabled/SnapshotCount
  - `SharedFolder` 加 Source(local/usb/remote)/Owner/多协议开关(NFS/FTP/WebDAV/S3)/Description
  - `DiskSummary` 加 Serial/PowerOnHours/BadBlocks
  - `RaidOption` 加 Goal(safety/capacity/performance/balance)
  - handler 按 `detectPoolDevice()` 归类 Pool，每个 Pool 下构造 Volume 列表
  - 文件夹通过 mountpoint 匹配到 Volume
  - `detectPoolDevice` 修复 LVM mapper 路径解析 bug（vgs 直查 VG 名）

- ✅ wizard.go 补全 raid0/raid5/raid6 模式分支 + `setupRaidN` 通用函数（自动找 md 设备号、等待设备出现、保存 mdadm.conf）

- ✅ 前端存储管理页改四层树状：Pool 卡片 → 成员磁盘 + Volume 节点 → 每个 Volume 下文件夹列表

- ✅ RAID 向导改目标导向两步：首步 4 个大卡片（数据安全/最大容量/更高性能/平衡），选目标后展开匹配方案

- ✅ 首页加 Pool 总览卡片（容量/健康状态/进度条），盘位图保留在上方

- ✅ 存储管理页布局优化：字体整体放大 2-4px、间距加宽、圆角加大、按钮触屏友好

- ✅ Design System v2.0：CSS 变量系统（配色梯度/字体7级/间距4px基线/阴影5级/圆角6级）+ 组件升级

---

## 📝 实施计划

### Phase 1: 基础完善 (已完成 ✅)
- [x] 密码策略统一（.env 文件 + 12位校验）
- [x] setup.sh 加入 FileBrowser
- [x] 用户名自动检测（不再硬编码）

### Phase 2: 数据安全 (已完成 ✅)
- [x] 配置备份脚本 (backup-config.sh)
- [x] 恢复脚本 (restore-config.sh)
- [x] 升级前自动备份
- [x] 定期自动备份 (cron)
- [x] Web 面板备份恢复模块
- [x] 数据盘扩容方案（LVM/RAID 在线扩容）

### Phase 3: 运维优化 (已完成 ✅)
- [x] 建立监控体系（monitor.sh + Web 面板）
- [x] 编写监控脚本
- [x] 配置告警通知（多通道：钉钉/Telegram/Bark/Email）
- [x] Web 管理面板（nas-panel, 端口 8090）

---

## 🔗 相关资源

- 产品手册: `docs/nas-product-manual.md`
- Git 仓库: https://gitee.com/gitdogcat/nas
- GitHub 镜像: https://github.com/jackeyPeng/nas
- 官网仓库: https://gitee.com/gitdogcat/nas-website
- 服务器: <NAS_HOST> / <NAS_HOST>

---

#### 27. 一键安装流程完善
**状态**: ✅ 已完成  
**优先级**: 高  
**描述**:  
重写 install.sh 为完整一键安装脚本，新用户一条命令完成所有 NAS 服务部署。

**完成内容**:
- ✅ install.sh 合并 setup.sh 全部 10 步部署功能
- ✅ 安装命令改用 wget（Debian 默认自带，无需 curl）
- ✅ 步骤进度条 + 每步耗时 + 安装后自动验证
- ✅ NFS 子网自动检测（不再硬编码 IP 段）
- ✅ 备份 cron 写到正确用户 + 部署后自动初始备份（保留 3 份）
- ✅ .env 自动写入 NAS_USER（面板登录必需）
- ✅ cleanup.sh 清理磁盘 RAID/LVM 签名
- ✅ FileBrowser 解压兼容多种 tar.gz 结构
- ✅ apt 镜像速度自动检测（慢速自动切清华源）
- ✅ 禁止自动安装 Go 编译（正式版行为）
- ✅ 在全新 Debian 13 上完整验证通过：9/9 服务 + 46/46 注册表

---

#### 28. 系统定期诊断功能
**状态**: ✅ 已完成  
**优先级**: 中  
**描述**:  
定期对系统硬件进行健康诊断，用户可自主设置诊断开关、运行频率和保护参数。

**完成内容**:
- ✅ 三个诊断项：SMART 短检 / SMART 长检 / RAID 数据清理（scrub）
- ✅ 手动触发 + 自动调度（每天/每周/每月）
- ✅ 保护机制：时间窗口限制、温度上限、IO 使用率保护、RAID 限速
- ✅ 诊断历史记录（SQLite 存储，保留 500 条）
- ✅ 前端页面：导航「维护 → 🔬 系统诊断」，状态卡片 + 进度条 + 配置面板
- ✅ API: /api/diagnostics/status, run, history, config

#### 29. 多实例服务端口可配置（WebDAV / S3 / Web）
**状态**: ⏳ 待规划  
**优先级**: 低  
**描述**:  
支持同一协议启动多个服务实例，各自监听不同端口、服务不同的数据目录。例如：内网 WebDAV 实例（8080，指向 /data/private）+ 外网只读 WebDAV 实例（8082，指向 /data/shared）。

**功能设想**:
- 服务实例管理页：每个协议（WebDAV/S3/Web 面板）可创建多个实例
- 每实例独立配置：监听端口 / 数据根目录 / 认证方式（htpasswd 或匿名只读）
- systemd 实例化单元：`rclone-webdav@<name>.service` 模板单元
- 端口冲突检测：创建时校验端口未被占用
- 防火墙联动：实例创建后自动放行对应端口

**前置依赖**:
- 当前服务端口先全部固定（已完成：WebDAV 8080 / FileBrowser 8081 / S3 9000 / 面板 8090）
- rclone 任务模型已支持多远端，可复用其配置存储模式

**待办**:
- [ ] systemd 模板单元设计（@ 实例化语法）
- [ ] 实例 CRUD API + 端口冲突校验
- [ ] 前端实例管理页
- [ ] 认证隔离（每实例独立 htpasswd）

---

#### 30. 用户与目录权限模型统一（按用户 × 按文件夹 × 按协议）
**状态**: ✅ SMB 核心已落地（2026-09-04 commit 0fcb362 / a84ff76 / 19dff10；2026-09-15 端到端复测通过）  
**优先级**: 中  
**描述**:  
原缺陷：权限是「文件夹级」，`read only` 是共享级开关，一个用户设只读会把整组变只读，权限矩阵 UI 的按用户三级选择无法真实落地。

**已完成（SMB 按用户读写粒度）**:
- ✅ `folders` 表加 `write_users` 列（幂等迁移，`PRAGMA table_info` 检测 + `ALTER TABLE`）
- ✅ 最小模型：`read only = yes`（默认）+ `write list`（写者覆盖只读）——单字段，不引入 read/write 双列表漂移。判定自洽：write_users 内→读写；valid_users 内但不在 write_users→只读；不在 valid_users→禁止
- ✅ `smbShareParams()` 纯函数生成；write_users 为空时兼容旧文件夹级 permission（旧数据行为不变，直到首次按用户编辑）
- ✅ `applyPermissionChange()`：deny 同时清 valid_users + write_users；不变式 write_users ⊆ valid_users
- ✅ `getUserFolderPermission()` 解析 write list（优先级覆盖 read only），矩阵回显正确
- ✅ **2026-09-21 回显事实源切换**：矩阵回显从解析 smb.conf（生成物）改为直读 folders.db（`FolderMetaUserPermission()`），SyncAllConfigs 失败/滞后不再漂移（storage-permission-model §八 #4 已修）；NFS 导出默认 root_squash，`nfs_no_root_squash` 按文件夹显式开启（§八 #3 已修，升级迁移保留既有导出行为）
- ✅ 协议 tag 诚实标注（commit 19dff10）：SMB=按用户(蓝)、NFS=网段级(灰)、DAV/S3=全局(黄)，FTP 从共享文件夹协议开关移除
- ✅ 单元测试（`config_sync_test.go` 4 场景 + `create_test.go` 列表辅助）
- ✅ **2026-09-15 .57 端到端复测**：fmnas 上 alice=readwrite/bob=readonly/charlie=noaccess，smbclient 实测 alice mkdir 成功、bob mkdir 被 NT_STATUS_ACCESS_DENIED 拒（但 ls 正常）、charlie tree connect failed；folders.db / smb.conf / 矩阵 API 三处一致。测试数据已还原

**剩余（明确不做 / 外部依赖，详见 docs/plans/2026-09-04-permission-model-smb-per-user.md §八）**:
- NFS 按用户（协议不支持，网段级是上限）
- FTP 共享文件夹矩阵（vsftpd 单 root chroot 架构限制；换 proftpd 是独立项目）
- WebDAV/S3 按文件夹隔离（需多实例，依赖 #29）

---

#### 31. 显示当前连接的设备与用户
**状态**: ✅ 已完成（2026-09-18）  
**优先级**: 中  
**描述**:  
实时展示当前有哪些设备/用户正在连接 NAS、通过什么协议、来自哪个 IP、连接时长。**归属：监控告警页**（该页已有 SSH 登录用户 `logged_in_users` + 网络流量 `network`，连接会话是同类实时运维状态；仪表盘保持健康摘要，不塞明细）。

**数据源**:
- SMB: `smbstatus`（用户名 / 客户端机器 / 连接时长 / 打开的文件）
- NFS: `showmount -a` / `nfsstat`
- SSH: `who`（已有）
- FTP / WebDAV / S3: netstat 按端口（21/8080/9000）+ 服务日志

**完成内容**:
- ✅ 后端聚合 API `GET /api/monitor/connections`（web/modules/monitor/connections.go）
- ✅ SMB 会话解析：`smbstatus --json`（用户/IP/共享列表/连接时间），IPv4-mapped IPv6 归一化
- ✅ 其余协议：`ss -Htn` 按本地端口归类 SSH(22)/FTP(21)/NFS(2049)/WebDAV(8080)/S3(9000)/面板(8090)/FileBrowser(8081)，`who` 补 SSH 用户名，回环过滤
- ✅ 前端：监控告警页「🔗 当前连接」卡片（协议徽章 + 用户/IP/详情/相对连接时长），随 loadMonitor 轮询刷新
- ✅ i18n 双语 + 单测（parseSMBStatusJSON/extractIP/normalizeMachine）

---

#### 32. 凭证保险箱（Credential Vault）
**状态**: ✅ 已完成（web/modules/vault；beta.25 零知识保险箱 v2：浏览器端 PBKDF2-600k + AES-256-GCM，服务器只存密文）  
**优先级**: 低  
**描述**:  
在面板中安全存放各类敏感凭据（密码 / API KEY / TOKEN / 密钥对），加密落盘，统一管理，避免散落在各配置文件里。

**功能设想**:
- 分类管理（网站/服务器/API/证书/其他，可自定义分类）
- AES-256-GCM 加密存储，密钥由主密码 + 随机 salt 派生（PBKDF2/Argon2）
- 列表脱敏显示（默认 ****，查看需二次确认），一键复制，复制后即时清除
- 主密码锁定机制（会话内解锁，超时/切页自动锁定）
- 搜索 + 标签过滤
- 与 rclone 远端 / 告警渠道 / 面板登录等字段联动，复用凭据避免重复录入

**完成内容（beta.25，2026-10-20，零知识保险箱 v2）**:
- ✅ 加密方案：浏览器端 PBKDF2-600k 派生 + AES-256-GCM 加解密，服务器只存密文（零知识）
- ✅ 凭证 CRUD API + SQLite 表（密文 + 元数据）
- ✅ 前端凭证保险箱页面（列表/新建/查看/复制）
- ✅ 独立主口令 + 5 次错误锁定 30 分钟 + 自动锁定（超时/切页）
- ✅ 旧版（服务器侧加密）数据一键迁移到零知识方案

**待办**:
- [x] 加密方案设计（主密码派生 + 加解密 API）
- [x] 凭证 CRUD API + SQLite 表（密文 + 元数据）
- [x] 前端凭证保险箱页面（列表/新建/查看/复制）
- [x] 主密码锁定/解锁流程
- [ ] 与 rclone 远端、告警渠道字段联动（未做：grep 确认 vault 与 rclone/notifications 模块代码无交叉引用，核心保险箱功能已完整，此项是增值联动，独立保留未勾）

---

#### 33. 密码生成器
**状态**: ✅ 已完成（2026-10-20，beta.25 独立密码生成器页）  
**优先级**: 低  
**描述**:  
面板内置强密码生成工具，创建用户 / 配置服务 / 设置 .env 密码时一键生成，替代手编密码。

**功能设想**:
- 长度可调（默认 16，范围 8-64）
- 字符集勾选（大写/小写/数字/符号）
- 排除易混淆字符开关（0O1lI 等）
- 强度指示（熵值估算，弱/中/强）
- 一键复制 + 批量生成
- 生成历史不落地（安全）

**待办**:
- [x] 可复用密码生成器组件（嵌入用户创建 / 服务配置弹窗）
- [x] 强度估算逻辑（熵值计算）
- [x] 一键复制 + 批量生成
- [x] 嵌入现有表单（用户创建、.env 密码设置等）

---

#### 34. 面板文件管理（取代 FileBrowser）
**状态**: ✅ 已完成（M1-M3 全部发版；FileBrowser 已于 beta.24 彻底移除；剩加固遗留 Minor 项）  
**优先级**: 中  
**描述**:  
面板内置整池文件管理器，取代 FileBrowser 外链。设计规格 + 16 Task TDD 计划见 docs/plans/2026-10-08-file-manager-{design,plan}.md，三里程碑 M1 只读 → M2 写操作 → M3 权限修复。

**已完成（M1+M2+M3，2026-10-13）**:
- ✅ Task 1 路径安全核心 resolvePoolPath（拒绝穿越/绝对路径/符号链接逃逸，最深已存在祖先 EvalSymlinks）
- ✅ Task 2 列目录 API（排序/属主/权限位/符号链接标注/2000 条截断）
- ✅ Task 3 下载（ServeContent+Range）+ 目录 zip 流式打包（符号链接不跟随）
- ✅ Task 4 文本/图片预览（SVG 拒绝防 XSS）+ 池/目录用量（du 异步 + 三态降级）
- ✅ Task 5 前端文件页 v1（浏览/面包屑/下载/预览），导航替换 FileBrowser 外链
- ✅ Task 6 文档同步（checklist 模块 17 + 产品手册 7.8 + CHANGELOG beta.17）
- ✅ Task 7 mkdir + rename（validateFileName 白名单 + renameat2 NOREPLACE 防 TOCTOU + 同名 no-op）
- ✅ Task 8 流式上传（MultipartReader 不撑内存 + 409/overwrite + 权限对齐 + O_EXCL 碰撞不误删）
- ✅ Task 9 move + copy（同 fs renameat2 零拷贝；跨 fs copyTree+字节校验+对齐后删源；子目录递归防御 EvalSymlinks）
- ✅ Task 10 删除进 .recycle（keeptree 与回收站页同源联动 + 防套娃真实路径判定 + RecycleBin=false 回退池根）
- ✅ Task 11 前端 v2（多选工具栏/XHR 上传进度/移动复制选择器/删除 type-to-confirm/i18n 双语）+ 浏览器全流程 E2E 通过
- ✅ Task 12 setup.sh FileBrowser 默认不装（--with-filebrowser 保留一版）+ 注册表 4 项条件化 + 文档同步（checklist 172 项/18 模块）
- ✅ Task 13 stat/chmod/chown（mode 白名单拒 setuid/setgid/sticky、递归 Walk 符号链接 chmod 跳过/chown Lchown、池根防御、chown owner/group 可选空=不变、stat mode 字符串八进制契约）
- ✅ Task 14 fix-home-perms 一键模板（home 递归 0700+chown 同名组回退主组、校验链含 username 纵深防御、Lstat 拒符号链接 home、不做 provisioning）
- ✅ Task 15 前端 v3（属性对话框 stat 回显+八进制输入实时符号位预览+预设、批量改权限串行进度+汇总、用户页修复 home 按钮、三场景 type-to-confirm 含函数级守卫）+ 浏览器 E2E 8 项全过（抓到并修复批量确认词 UI 绕过）

**待办**:
- [x] ~~feat/file-manager 合回 master~~（✅ 2026-10-13 快进合并已推）；FileBrowser 彻底移除——**评估已做（2026-10-13）：beta.19/20 不移除**，--with-filebrowser 承诺保留一版；移除清单（下一发布周期执行）：setup.sh [7/10] 段+开关、services.go 安装项与 installSingleService case、注册表 5 项删除（46→41 总数变更）、versions.go FileBrowserVersion 常量、users.go changePassword 的 fb 分支、dashboard/monitor/system 服务列表与 i18n、upload-filebrowser.sh、官网/手册措辞；cleanup.sh 的 filebrowser 清理**保留**（存量机器卸载路径）——**✅ 2026-10-19 彻底移除已完成**：按上述清单逐项清理（装机链/服务页/注册表 46→41/HTTPS/密码同步/监控/备份/i18n/文档全链路），cleanup.sh 按计划保留；详见 TASK-FB-report.md
- [x] 回收站 UI 粒度（D1 复审 Important 跟进）：✅ 29f775d 合并式恢复落地——dst 已存在目录时 mergeTreeRestore 逐子项 mv 回原位（碰撞落 .restored 不覆盖、符号链接 Lstat 语义、只删空目录禁 RemoveAll、失败即停部分恢复如实上报），独立审查「可合入」（数据安全核心命题成立：无覆盖/丢失分支，TOCTOU 与既有代码同级）；8 个真文件系统测试覆盖拍板 7 场景
- [ ] 加固遗留：~~diskmgmt GetAllFolderMeta rows.Scan 错误未检查~~（✅ d1f3a9d 已修：坏行跳过+日志+rows.Err）；审计 detail 用户输入转义；ownerShareOf/ownerShareOfVia 去重；resolveShareOrPoolRootPath 抽纯核心+排序单测（D1 复审 Minor）；回收站合并恢复 4 条 Minor（mergeRestoreConflictFree/mergeTreeRestore 的 Lstat 错误应区分 IsNotExist 而非一律当不存在——与 filemgmt recycleConflictFree 两处一起统一加固、纳秒循环加重试上限、src目录 vs dst文件 方向与 ≥3 层递归与错误分支测试盲区、restored_to 合并语义前端对接时注意）；目录上传复审 2 Minor（resolvePoolPath TrimSpace 与首/尾空格文件名组合触发双重锚定 500——宜 400，属既有 quirk 但 webkitRelativePath 的 Windows 尾随空格目录名更易撞；dashboard unknown 状态计入 down 但服务列表徽章按 info 显示的口径不一致 + not-installed 判定依赖 systemd is-active exit 4 语义、部分版本对不存在 unit 返回 exit 3 会标 failed 复现假告警）；handleUpload 错误类型判断用 strings.Contains 字符串匹配（宜 sentinel error）；注册表池模式判定复审 3 Minor（parseMdstat header 正则对 `active (auto-read-only) raid1` 变体会把括号串当 Level、raid0/linear 无槽位行时文案显示空 []——均纯外观；detectPoolMode 前缀面：/dev/mapper/ 涵盖 dm-crypt/multipath 会误归 lvm、LVM 经 /dev/vg-x/lv-y 符号链接挂载会落 other——NAS 语境低风险；poolDevice 回退取 df 序第一个 nasN，多池形态时需改显式池配置读取——已有注释标记）；~~Alpine 内部一次性 console TypeError「reading 'after'」~~（✅ 已破案修复 4db9f8e：真身是操作日志 `:key="op.time"`/登录日志 `:key=time+user` 同秒重复 key 触发 Alpine keyed x-for 重排分支 O.after TypeError，effect 调度器停摆致整页导航静默失效；改索引复合 key 后双机 boot 0 错误。附带教训：Chrome 窗口最小化/遮挡时 rAF 停摆也会呈现「导航死亡零错误」假象，浏览器验收必须先 Page.bringToFront 确认 visibilityState=visible）；go test 既有 flaky 一枚（与本周期改动无关，重跑即过）：根包 TestLoggingMiddlewareAuditDedup（SQLITE_BUSY 竞态，3 跑 1 挂）——遇 FAIL 先重跑确认再定回归；根治方向是迁 ForTest/Drain 隔离或加重试。common TestEventBusSubscribe 已根治（goroutine Drain 与 TempDir 清理竞态，done 通道同步后 5/5+全量稳定过）。**2026-10-19 全面体检（staticcheck 清零/shellcheck/i18n 扫描/安全 grep）遗留观察项**：①前端 191 个疑似死 i18n 键（common.* 居多）——扫描脚本对 `t(变量)` 动态引用有盲区，删除前需人工核对，暂留（体积影响 ~8KB）；②app.js 3945 行 / index.html 3532 行单文件持续膨胀——工具箱开了模块化先例，后续大功能（备份/监控）可考虑按模块拆 js 文件（defer 顺序加载，无需打包器）；③rclone-webdav/rclone-s3 systemd 单元无加固指令（ProtectSystem/PrivateTmp 等）——需要读 /data 与写日志，收紧收益有限且有破坏风险，暂缓；④shellcheck 50 处提示中 SC2155×13（declare+赋值同句掩码退出码）/SC2034×12（未用变量）为卫生项，SC2115×3 核实均为误报（变量上游有 -d 存在性或 id 校验守卫）；⑤pending_ops.go:405 操作日志 INSERT 错误未检查（best-effort 语义，可接受）

---

#### 35. 文件管理页目录上传（webkitdirectory）
**状态**: ✅ 已完成（749402d + 审查加固 854ac3e；双机部署 + Chrome E2E 全过）  
**优先级**: 中  
**描述**:  
「存储 → 打开文件管理 → 上传」目前只能传文件（input multiple）。增加「上传目录」：前端 `webkitdirectory` input 携带 `webkitRelativePath`（FormData filename 带子路径），后端 upload handler 用 `Part.FullFileName()` 取原始相对路径、逐段 validateFileName 消毒、缺失父目录逐段创建（已存在目录权限一律不动）、双重锚定与 409/overwrite/权限对齐语义不变。浏览器限制：空目录不会随 webkitdirectory 上传。  
**落地偏差**: Go stdlib 并无 `Part.FullFileName()`（`FileName()` 固定 filepath.Base 剥路径）——改自解析 Content-Disposition 取原始 filename，语义等价（独立审查确认无绕过面）。连带把穿越旧测试从「stdlib 剥离后巧合 200」改为显式 400 拒绝。

---

#### 36. 注册表存储项按池模式感知（RAID 池机器恒 fail/warn）
**状态**: ✅ 已完成（d359836 池模式感知：detectPoolMode/parseMdstat/storageItemStates 判定表 + 96b02f6 审查修复；实机验证：RAID 池机器 46/46、merge 机器无回归 46/46）  
**优先级**: 中  
**描述**:  
系统健康注册表 46 项中，存储层 6 项（34 VG/35 LV/36 PV/37 RAID/38 磁盘签名/39 池挂载）按「merge/LVM 模式」硬编码判定：37 项对任何 `/dev/md*` 无条件 fail（system_registry.go `updateItem(37,"fail",…)`），34-36 无 LVM 即 warn，38 只认 LVM 签名。**RAID 模式池（mdadm+XFS 直挂）机器上 md0 是健康正态却恒 fail、LVM 三项恒 warn、38 恒 warn——46/46 永远达不成**（2026-10-16 在测试机 48 实测暴露：RAID1 池 resync 中，注册表 42/1/3）。修法：判定前先取实际池类型（diskmgmt 池信息/挂载源），按 merge/raid 分别定义各项期望态；无池时维持现行「未创建」语义。属 beta.18 引入注册表时的设计缺口，非某次发布回归。

---

#### 37. 外部应用注册机制（应用门户 / 轻量"应用中心"雏形）
**状态**: 🟡 代码已落地，证据可核查，真机验证待确认（2026-12-04 更正：此前「⏳ 待规划」已过期）
**优先级**: 低  
**描述**:  
面板目前只管理 NAS 自身服务。增加通用「外部应用」注册机制：登记 名称/图标/访问 URL/systemd unit 名/healthz 端点，注册后自动获得——服务页启停与状态徽章、monitor/health 页健康检查与掉线告警、仪表盘门户入口（新标签页跳转；**不反代、不 iframe、不做鉴权透传**，外部应用保持独立鉴权边界）。

**首个接入对象**: 家庭健康系统「安康」（ankang，私有仓）——独立 systemd 服务栈（core-api / PostgreSQL / ntfy / backup timer），M4 从开发机迁入。**License 隔离为硬约束：安康代码不并入本仓（本仓 AGPLv3 公开，安康为家庭隐私系统）**，本机制只做注册与托管，不做代码集成。

**关联决策**（2026-10-19 与安康方案 A 一并定稿）:
- ntfy 升级为 NAS 级共享推送服务：面板告警与安康提醒共用一个实例（Debian 官方包 + systemd unit，面板 services 模块纳管）
- 安康 PG 数据目录放存储池（吃 RAID 保护）；pg_dump+age 备份产物归入 NAS 备份区/rclone 异地路径；age 密钥存面板 vault；防火墙走 firewall 模块统一管 ufw
- 本机制是产品化「应用中心」（对标群晖 Package Center）的第一步，接口设计时预留多应用扩展

**2026-12-04 证据复核**：源码层面已有实质性实现，可核查证据——`web/modules/apps/external.go` + `external_test.go`（注册/状态/healthz 逻辑与单测）、`docs/APP-SPEC.md` §10「外部应用」（完整规格：注册字段、API 端点 `/api/apps/external`、`external.*` 事件）、提交 `a633ff0`/`9d0a167`/`36a75f6`/`85382d7`；`examples/` 下有 hello-app、nas-photos 示例应用。**这些是源码审查层面的证据，不等同于当前版本的真机验证**；外部应用验收不属于 IL08YY 的授权范围，须单独核实授权和测试证据。下方「📊 进度统计」表格仍把本项计入「低优先级 · 待办」，是 2026-11-17 口径下的过期数字，未随本次更正同步重算。

---

## 📊 进度统计

> ⚠️ **2026-12-04 标注**：下表为 2026-11-17 口径，**已过期，未重新逐项核实**。至少 #37（外部应用注册机制）的状态已变化——源码证据显示已有实质实现，不再是单纯「待规划」（详见条目 37 的「2026-12-04 证据复核」），但表格数字尚未同步重算。其余条目未在本次复核范围内逐一重新验证，可能还有其他过期项。使用本表时请对照各条目正文的最新状态描述，不要只看数字。

| 类别 | 总数 | 已完成 | 进行中 | 待办 |
|------|------|--------|--------|------|
| 高优先级 | 3 | 3 | 0 | 0 |
| 中优先级 | 19 | 17 | 1 | 1 |
| 低优先级 | 15 | 10 | 0 | 5 |
| **合计** | **37** | **30** | **1** | **6** |

**完成率**: 81.1%（30/37，2026-11-17 口径，过期见上方标注）

> 注：#10 HTTPS 证书配置已完成；#13 多语言 i18n 已完成（970 keys 全站）；#28 系统定期诊断已完成；#11 官网已部署上线；#26 存储四层模型重构已完成；#27 一键安装流程已完成；#12 移动设备支持 PWA + 响应式已落地（进行中，文档/调研类待办未完）；#34 面板文件管理 M1-M3 全部发版，FileBrowser 已彻底移除（已完成，剩加固遗留 Minor 项见条目内）；#20 AI 功能集成主体已落地（beta.28-32：AI 助手+任务引擎+主动管家，M3 家用助手域待规划）；#22 关于我们页面、#32 凭证保险箱、#33 密码生成器均已完成（beta.24/25）；#23 BT下载、#24 多媒体播放规划为插件（依赖 #21 插件系统，与现有应用平台关系待评估，见 #21 备注），#9 性能调优、#21 插件系统、#29 多实例端口仍待规划；#37 外部应用注册**源码已落地**（2026-12-04 更正，见条目 37），不再计入「待规划」，但本表合计数字未同步重算。

## 🐛 已知 UI 问题

### 存储管理 tab 切换跳动 ✅ 已修复（2026-09-18）
- **日期**: 2026-08-20（记录）→ 2026-09-18（修复）
- **现象**: 存储管理页面点击 tab 时，内容从下方跳上来
- **根因**: tab 内容 div 是兄弟元素，切换时旧内容 x-transition 淡出期间仍占空间，新内容被顶到下方
- **修复**: 全部 tab div 包进 `.tab-stack` 容器（display:grid），每个 tab `grid-area:1/1` 层叠同一单元格；浏览器实测 6 个 tab 切换 stackTop 恒定，零跳动。弹窗（fixed 定位）在 grid 内渲染不受影响
