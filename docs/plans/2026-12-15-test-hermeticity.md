# 测试密闭性（hermeticity）修复计划

> 2026-12-15。目标：`go test ./...` 在**任意非 root 环境**（开发机、已部署面板的测试机）得到同样结果，不再依赖宿主是否存在 `/opt/nas/scripts/*`、`/data/nas1`、宿主的用户名/gid。

## 背景（实测证据）

- 开发机（user `jacky`、无 `/opt/nas/scripts`）：`go test ./...` 全绿。
- 测试机 10.216.10.57（user `fm`、面板已部署）：4 项失败，且 `modules/backup` 的用例**真跑了** `/opt/nas/scripts/backup-data.sh`，把真实 `/data/nas1` rsync 进临时目录。
- 用 user+mount namespace 把 `/opt/nas`、`/data` 盖成空 tmpfs 后：`modules/apps` 12 项 + `modules/diskmgmt` 6 项 + `modules/filemgmt` 3 项失败（其中 filemgmt 3 项是 namespace 下 euid=0 造成的假阳性，不列入本次范围）。

结论：当前绿灯是宿主状态的产物，不能作为门禁证据。

## 根因（已定位到 file:line）

1. **`web/modules/backup/backup.go:288`** 硬编码 `/opt/nas/scripts/backup-data.sh`；`backup_event_test.go` 依赖"脚本不存在→500"，在已部署机器上脚存在即真跑。
2. **`web/common/sudo.go:111`**（`ApplyHomeACL`）硬编码 `/opt/nas/scripts/nas-home-acl.sh`；已部署机器上会经 sudo 真执行 ACL 变更。
3. **`web/modules/filemgmt/path_test.go:9 setupFakePool`** 固定 `os.MkdirAll(root/"fm", 0700)`——写死开发机的 NAS 用户 `fm`。当运行者恰好是 `fm`（测试机）时：
   - `TestHandleFixHomePermsNoHomeDirRejected` 期望"home 不存在→400"，但夹具已经建了 `root/fm` → 走到 ACL 分支返回 200；
   - `TestHandleFixHomePermsSymlinkHomeRejected` 建符号链接时 `file exists` 直接失败。
4. **`TestHandleUploadPermsWithPublicFolderMeta`** 假设运行者 gid=1000，测试机真实 public 目录 meta 的 gid=1001 → 断言失败。

## 任务

1. 把两处脚本路径改成包级 var（默认值不变），并提供测试用覆盖入口：
   - `web/modules/backup`：`var backupDataScriptPath = "/opt/nas/scripts/backup-data.sh"`，测试覆盖为不存在路径。
   - `web/common`：`var nasHomeACLScriptPath = "/opt/nas/scripts/nas-home-acl.sh"` + `SetHomeACLScriptForTest(p string) (restore func())`。
2. `setupFakePool` 不再写死 `fm` 目录：只建 `public/photos` 与 `public/evil`（池外符号链接），并提供 `mkdirHome(t, root, name)` 辅助函数供需要的用例显式建 home。
3. 三个 home-perms 用例改为与宿主用户名无关；ACL 脚本路径显式注入为不存在/受控路径，断言只看 handler 契约（400/200）。
4. upload perms 用例的 gid 断言改为从夹具自身推导（用运行者 gid 或夹具里显式设置的组），不再假设 1000。
5. 生产语义不变：缺 home / 符号链接 home 仍 400；ACL 补挂失败仍是"警告但 200"（现状契约，本轮不改变）。

## 验收

- 在 10.216.10.57（user `fm`、面板已部署）以非 root 跑：`go build ./... && go vet ./... && go test ./... -count=1` 全绿。
- 同样在 10.216.10.48 复核一遍（第二环境，证明可移植）。
- 开发机不允许跑 `go test`（见 nas-devbox-safety 技能）；只做 `gofmt -l` / `go vet` 之外的静态复核由 parent 在测试机完成。

## 不在本轮范围

- namespace 内以 euid=0 运行导致的 apps/diskmgmt 假阳性（门禁明确以非 root 运行）。
- apps/diskmgmt 对 `/var/lib/nas`、`/data/nas1` 的依赖（后续单独一轮，若需要把门禁扩到"空机器"）。