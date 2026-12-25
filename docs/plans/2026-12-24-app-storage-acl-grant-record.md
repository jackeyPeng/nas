# 应用 storage 共享目录 ACL 授权 实施与真机验收记录

> 日期：2026-12-24 ~ 2026-12-25
> 设计：`docs/superpowers/specs/2026-12-24-app-storage-acl-grant-design.md`
> 计划：`docs/superpowers/plans/2026-12-24-app-storage-acl-grant.md`
> 目标：TODO #21 缺口 f（应用用户 ↔ 共享目录权限模型对接）、#23 下载中心前置

## 提交列表（master）

| 提交 | 内容 |
|------|------|
| `bdc3e19` | 设计文档 |
| `16ae523` | 实施计划（+升级回滚撤销新授予补记） |
| `86d31bc` | APP-SPEC 契约：storage 共享目录 ACL 授权语义（T1） |
| `5f32c36` | diskmgmt.LookupSharedFolder（fail-closed 精确查找）+ 边界白名单 + 单测（T2） |
| `3351f2c` | nas-app-provision.sh grant/revoke-storage-acl（T3） |
| `4da31b0` | apps storage_grants.go（判定/编解码/apply）+ Executor Grant/RevokeStorageACL（T4） |
| `e5c51a6` | lifecycle 接线（confirm/upgrade/delete）+ installed.storage_grants_json（T5） |
| `ba96046` | 测试修复：新增的两个 DELETE 用例改传 keepData=true（未初始化 base 时 deprovision 空指针 panic，真机跑出） |
| `7d79ce5` / `c3e52f4` | opencode 两轮任务书与报告归档 |
| `fcf9f3d` | **计划外修复**：托管共享统一 `inherit acls = yes`（真机发现 SMB 新建文件 ACL mask 被 create mask 压 0） |

## 单测（测试机，edition=nas 那台）

```
cd ~/soft/nas/web
GOSUMDB=off GOTOOLCHAIN=local go vet ./...
GOSUMDB=off GOTOOLCHAIN=local go test ./... -count=1
```
结果：27 个有测试的包全绿（含 `nas-panel` 根包 arch_boundary、`modules/apps` 8 个新用例、`modules/diskmgmt` LookupSharedFolder 与 inherit acls 新用例），无失败、无跳过。

## 部署

- 两台测试机同步到 `fcf9f3d` 并替换 `/usr/local/bin/nas-panel`（旧二进制备份 `nas-panel.bak-20261224`）。
- edition=hub 那台（apps 路由只在 hub 注册）为 E2E 构建了带开发公钥信任锚的二进制（`-X nas-panel/modules/apps.TrustedPublicKeyB64=<dev pubkey>`，版本串带 `-e2e`），因为常规 `build.sh` 不注入正式信任锚（fail-closed 会拒绝一切安装），正式构建的信任锚由 `scripts/release.sh` 从 `~/.hermes/.env` 注入。E2E 包用 `scripts/mkapp.sh ... --dev-key` 签名。

## 真机 E2E（edition=hub 那台）

1. 建共享文件夹 `photos`（`POST /api/disk/folders/create` pool=/data/nas1）：`photos:photos 775`，已有 `u:fm:rwx` ACL；smb 段 `valid users = fm`、`force user = photos`、`create mask = 0700`。
2. 打包 `examples/nas-photos`（manifest storage `/data/nas1/photos`）→ 安装 → confirm：成功，`active`。
3. confirm 后断言（通过）：
   - 目录属主/权限位不变：`photos:photos 775`；
   - `getfacl` 含 `user:nasapp-nas-photos:rwx`、`default:user:nasapp-nas-photos:rwx`、`default:user:photos:rwx`；
   - `apps.db installed.storage_grants_json = [{"path":"/data/nas1/photos","mode":"acl"}]`。
4. 应用写文件：`sudo -u nasapp-nas-photos` 写 `app.txt`（属主 nasapp-nas-photos）→ `smbclient` 以 fm 读回 `from-app`（通过）。
5. **失败发现**：SMB 以 fm 写 `smb.txt` 后，`getfacl` 显示 `mask::---`，`user:nasapp-nas-photos:rwx #effective:---`，应用读文件 EACCES。原因：托管共享段 `create mask = 0700` 让 Samba 建文件时把 ACL mask 压成 0，默认 ACL 继承的命名用户条目全部失效。
6. 修复 `fcf9f3d`：`buildSambaManagedBlock` 每个共享段统一输出 `inherit acls = yes`（无默认 ACL 的共享行为不变）；部署新二进制后 `POST /api/disk/config/sync` 重新生成 smb.conf（7 个托管共享段各一条）。
   重测：SMB 写 `smb3.txt` → `getfacl` `mask::rwx`、`user:nasapp-nas-photos:rwx` 生效 → 应用读回 `from-smb-v2`（通过）。
7. chmod 掩码坑：`chmod 700 /data/nas1/photos` 后 ACL 条目变 `effective:---`；重跑 `grant-storage-acl nas-photos /data/nas1/photos` 幂等恢复 `mask::rwx`（目录权限位 other 段保持 `---`，`stat` 为 770——grant 不改 unix 位，符合设计）。
8. 卸载（`DELETE /api/apps/nas-photos` `{"keepData":true}`）：返回 deleted；断言全部通过——
   - `getfacl` 无 `nasapp-nas-photos` 条目（access + default 均消失）；
   - `app.txt` 属主由 `nasapp-nas-photos` 归还 `photos`；三个测试文件仍在；
   - `smbclient` 读 `app.txt` 仍成功；`id nasapp-nas-photos` 不存在；`/api/apps` 为空。
9. `journalctl -u nas-panel | grep -ci DENIED` = 0，无 sudo 命令被拒。
10. 清理：测试文件已删；`photos` 共享文件夹删除已入待应用队列（测试机残留，未 apply）。

## 未覆盖

- NFS 侧 POSIX ACL 生效性：`photos` 未启用 NFS 导出，未验证（设计风险栏保留）。
- edition=nas 机器只跑了单测（无 apps 路由，无法装应用 E2E）。
- 共享目录 `-R` 存量递归在大目录上的耗时未实测（本次目录为空）。

## 已知限制与后续

- `chmod` 会重置 ACL mask（S1 home ACL 同类坑）：管理员对共享目录手工 chmod 后需重跑授权（重装/升级/调 grant 脚本）恢复。
- 升级时同一路径从 acl 变 chown（folders.db 行被删）未做「先 revoke 再 chown」特判（低概率，按新判定直接 chown）。
- `inherit acls = yes` 现对所有托管共享统一生效；若后续要逐共享开关再评估。
