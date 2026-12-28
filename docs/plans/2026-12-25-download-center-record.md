# 下载中心应用（downloader / aria2）实施与真机验收记录

> 日期：2026-12-25 ~ 2026-12-28
> 设计：`docs/superpowers/specs/2026-12-25-download-center-design.md`
> 计划：`docs/superpowers/plans/2026-12-25-download-center.md`
> 目标：TODO #23 下载功能（BT/P2P）——可选托管应用「下载中心」

## 提交列表（master）

| 提交 | 内容 |
|------|------|
| `e39d9d5` | 设计文档 |
| `4063811` | 实施计划 |
| `b05e1f8` | 应用骨架：manifest/unit/go.mod/genicon/fetch-aria2/README + .gitignore（T1） |
| `622bab9` | settings.go + aria2.go（提取/conf/子进程/JSON-RPC）及单测（T2） |
| `01e7835` | SSO 验签 REST API + 内嵌前端 + main 装配及单测（T3） |
| `c4aded1` / `e2d5d46` | opencode 两轮任务书与报告归档 |
| `cb7590c` | **计划外修复**：fetch-aria2.sh 无 unzip 时用 python3 zipfile 兜底并原子替换（测试机无 unzip 暴露：原脚本会把 assets/aria2c 截成 0 字节） |

## 单测（测试机，edition=nas 那台）

```
cd ~/soft/nas/examples/downloader
GOSUMDB=off GOTOOLCHAIN=local go vet ./...
GOSUMDB=off GOTOOLCHAIN=local go test ./... -count=1
```
结果：`ok downloader 0.047s`（settings/aria2/api 三组单测全过）；`web` 模块本轮零改动。

## 打包（测试机）

- `bash examples/downloader/fetch-aria2.sh`：下载 zip、sha256 校验通过（e0a09b12…），解包得到静态 `aria2c` 14,096,008 字节（ELF 64-bit statically linked），资产 sha256 `80e577dc58348b96da46dd12d326bc99794b5021be395a3e890f2d67c8790c22`
- `bash scripts/mkapp.sh examples/downloader <出包>/downloader-1.0.0.tar.gz --dev-key`：包 8.3M（Go 二进制内嵌 aria2c）

## 真机 E2E（edition=hub 那台）

面板为上一轮带开发公钥信任锚的 e2e 构建；应用包用 `mkapp.sh --dev-key` 签名。

1. 存储页建共享文件夹 `downloads`（`/data/nas1/downloads`）：`downloads:downloads 775`
2. 安装 `downloader` → confirm：`status=installed`、`activeState=active`、`nas-app-downloader.service active`
   - `getfacl` 含 `user:nasapp-downloader:rwx` + `default:user:nasapp-downloader:rwx`；目录属主/权限位不变（`downloads:downloads 775`）
   - `DATA_DIR`（`/var/lib/nas/apps-data/downloader/`，0750）：`aria2c`(0700, 14096008B)、`aria2.conf`(0600)、`aria2-secret`(0600, 64 位 hex)、`aria2.log`
3. `/apps/downloader/api/state`（带面板 Bearer）→ `{"version":"1.37.0","dir":"/data/nas1/downloads","dirWritable":true,"settings":{...默认},"globalStat":{...}}`；`/apps/downloader/` 返回 200（14KB 页面）
4. HTTP 直链下载：测试机本地临时 http 服务提供 1MiB 随机文件 → `POST /api/tasks/add` 返回 gid → 任务 `complete`（totalLength=completedLength=1048576、fileName=dl-test.bin、eta=-1）→ 文件落 `/data/nas1/downloads/dl-test.bin`（属主 nasapp-downloader）→ `smbclient` 以 fm 读回，sha256 与源一致
5. 设置：`POST /api/settings`（1024/512/2/30）→ 返回保存值；`settings.json` 落盘 0600；`/api/state` 反映；aria2 限速生效链路通
6. 任务控制：已停止任务 `op=remove` → ok；`bulk clearStopped` → ok，stopped 列表清空
7. 种子上传：`POST /api/tasks/upload`（multipart `.torrent`，1MiB 单文件有效 bencode）→ 返回 gid，tasks active 中 `fileName=tor-test.bin`（说明 addTorrent 映射与 base64 传递正常；真实磁力/做种受外网与 DHT 环境影响未做完整下载断言）
   - 观察：aria2 会把 `.torrent` 元数据文件与 `.aria2` 控制文件落在下载目录（可见于共享文件夹），属 aria2 默认行为
8. `systemctl restart nas-app-downloader` → 3s 内 `active`，`/api/state` 正常、settings 保留（1024/512/2/30）
9. 卸载：
   - `keepData=true`：ACL 中 nasapp 条目 0 条；目录仍 `downloads:downloads 775`；已下载文件保留；`DATA_DIR` 保留；`id nasapp-downloader` 不存在
   - 重装后 `keepData=false`：`DATA_DIR` 已删除；ACL 再次撤销
   - `/api/apps` 空
10. `journalctl -u nas-panel | grep -ci DENIED` = 0
11. 清理：测试文件已删，临时 http 服务已停；`downloads` 共享文件夹保留（空）

## 未覆盖 / 如实记录

- 真实磁力链接完整下载与做种未验证（需外网与 DHT；只验证了 `.torrent` 上传产生任务、HTTP 直链完整下载）
- 真浏览器交互未逐项点测：页面经 `/apps/downloader/` 返回 200 且为内嵌单页（相对路径 `./api/...`），API 全部经 curl 验证；浏览器端渲染/按钮交互建议后续在面板里打开确认一次
- 「时段限速」（工作时间/夜间不同限速）未实现（设计非目标，留后续）；做种比率/时长仅作为新建任务默认选项下发
- NFS 侧未验证（同上一轮限制）
- 市场索引上架/发布未做（`scripts/market-upload.py` 流程另做）
- arm64 未打包（仅 amd64 静态 aria2c）

## 已知限制与后续

- 安装前需先建共享文件夹 `downloads`（`/data/nas1/downloads`）；未建时按 chown 模式落应用私有目录，SMB 不可见（README 与 UI 黄条提示）
- aria2 进程内嵌 14MB 二进制，应用包约 8.3MB；首次启动提取到 DATA_DIR
- aria2 GPL-2.0-or-later：README 附许可与源码获取说明（聚合分发，运行时 exec 独立二进制）
