# 下载中心收尾（时段限速 + arm64）实施与真机验收记录

> 日期：2026-12-28
> 计划：`docs/superpowers/plans/2026-12-28-downloader-schedule-arm64.md`
> 前序：`docs/plans/2026-12-25-download-center-record.md`（v1 落地）

## 提交列表

| 提交 | 内容 |
|------|------|
| `7641e13` | 计划文档 |
| `40ef21c` | 时段限速：settings 扩展（5 字段向后兼容）、parseHHMM/inSchedule/effectiveLimits/limitOptionsFor、schedule.go 调度器（30s tick，变化才下发）、API `applyLimits(ctx,down,up)` 与新 `state.effective`、UI 控件与生效回显、单测 |
| `3dc42aa` | arm64：fetch-aria2.sh 接受 `amd64|arm64`（sha256 固定），README 多架构打包说明 |
| `4c64ba6` | 归档第 3 轮任务书与报告 |
| `7a1202d` | **计划外修复**：mkapp.sh 在 `GOARCH=arm64` 交叉打包时 genicon/appsign 用宿主架构 `go run`（原会 exec format error，真机暴露） |

## 单测（edition=nas 测试机）

`cd examples/downloader && GOSUMDB=off GOTOOLCHAIN=local go vet ./... && go test ./... -count=1`
→ `ok downloader 0.054s`

## 真机验收（edition=hub 测试机；e2e 信任锚构建；mkapp --dev-key）

### 时段限速
1. 旧格式 settings.json（仅 4 个旧字段）写入 DATA_DIR → 重启应用 → `/api/state` 正常返回：旧值生效（effective 512/128，scheduleActive=false），新字段零值补位（**向后兼容通过**）
2. POST `/api/settings`：`scheduleEnabled=true`，窗口为当时 ±1h，`scheduleDownloadKiB=256`、`scheduleUploadKiB=64`，基础 `maxDownloadKiB=2048` → 返回 ok；`/api/state.effective = {downloadKiB:256, uploadKiB:64, scheduleActive:true}`
3. 实际限速验证：本地临时 HTTP 服务提供 4MiB 随机文件 → 添加 HTTP 直链 → 任务 17.2s 完成（4MiB / 256KiB/s ≈ 16s，实测 ~243KiB/s；不限速应 <1s）→ 文件落 `/data/nas1/downloads/dl-throttle.bin`（nasapp-downloader 属主）——**限速确实经 changeGlobalOption 生效**
4. 把窗口改到「现在 +1h ~ +2h」→ `/api/state.effective = {2048, 0, scheduleActive:false}`（窗口外回到基础限速）
5. 卸载 keepData=false：DATA_DIR 删除；`journalctl -u nas-panel | grep -ci DENIED` = 0；测试文件已清
- 未覆盖：跨时间边界（例如 08:00 到点）由后台调度器自动切换的「实时」行为仅在单测 `syncLimits` 覆盖（真机验证了 API 立即下发与窗口内外 effective 计算）；UI 时段控件为代码+页面 200 验证，未逐控件真浏览器点测。

### arm64
1. 测试机执行 `bash examples/downloader/fetch-aria2.sh arm64`：下载 `aria2-aarch64-linux-musl_static.zip`、sha256 `0c681a89…` 校验通过、解出 `aria2c`（ELF ARM aarch64 静态）
2. `GOARCH=arm64 bash scripts/mkapp.sh examples/downloader <出包>/downloader-1.0.0-arm64.tar.gz --dev-key` → 8,757,622 字节包；解包 `app/downloader` 为 `ELF 64-bit LSB executable, ARM aarch64, statically linked`
3. 同时修复 mkapp 交叉打包缺陷（genicon/appsign 按宿主架构运行，commit `7a1202d`）
- 未覆盖：arm64 包未在真 arm64 机器上运行验证（只做了二进制架构/静态链接检查）；amd64 包本轮重新构建并在真机回归（时段限速 E2E 即用此包）

## 市场索引上架（未做，前置缺失）

- `scripts/market-upload.py` 要求 `--pubkey` 与信任锚 `APP_TRUSTED_PUBKEY` 逐字节一致，且用对应正式私钥签包；当前 `~/.hermes/.env` 无 `APP_TRUSTED_PUBKEY`，仓库内只有开发密钥（`web/modules/apps/testdata/devkey`，仅本地/测试有效），正式私钥离线保管不在本机 → 无法正式签包与上传。
- 待正式密钥/信任锚就位后流程：`mkapp.sh examples/downloader out/downloader-1.0.0.tar.gz <正式key-dir>` → `python3 scripts/market-upload.py --id downloader --name 下载中心 --tarball … --sig … --pubkey <信任锚> --summary … --changelog …` → 线上 `get.z1.sale/apps/index.json` 复核 + 真面板市场安装回归。
