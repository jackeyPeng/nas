# 下载中心收尾：时段限速 + arm64（Implementation Plan）

> 日期：2026-12-28
> 承接：`docs/superpowers/specs/2026-12-25-download-center-design.md`（v1 已落地并真机验收，见 `docs/plans/2026-12-25-download-center-record.md`）
> TODO #23 剩余项：时段限速（本轮做）、arm64（本轮做）、市场索引上架（缺依赖，见文末）

## 一、时段限速（settings 扩展 + 调度器 + UI）

### 数据模型（向后兼容旧 settings.json：缺字段零值合法）

```go
type Settings struct {
    MaxDownloadKiB int     `json:"maxDownloadKiB"`
    MaxUploadKiB   int     `json:"maxUploadKiB"`
    SeedRatio      float64 `json:"seedRatio"`
    SeedTimeMin    int     `json:"seedTimeMin"`

    ScheduleEnabled     bool   `json:"scheduleEnabled"`
    ScheduleStart       string `json:"scheduleStart"`       // "HH:MM" 限速时段开始（含）
    ScheduleEnd         string `json:"scheduleEnd"`         // "HH:MM" 限速时段结束（不含）
    ScheduleDownloadKiB int    `json:"scheduleDownloadKiB"` // 限速时段内下行 KiB/s，0=不限
    ScheduleUploadKiB   int    `json:"scheduleUploadKiB"`   // 限速时段内上行 KiB/s，0=不限
}
```

语义：
- 限速时段 = `[ScheduleStart, ScheduleEnd)`；`Start > End` 表示跨午夜（如 22:00–06:00）；`Start == End` 非法（启用时 validate 拒绝）。
- 启用 + 在时段内 → 生效值为 `ScheduleDownloadKiB/ScheduleUploadKiB`；其它情况（未启用或时段外）→ `MaxDownloadKiB/MaxUploadKiB`。
- 默认值：`ScheduleEnabled=false`、`ScheduleStart="09:00"`、`ScheduleEnd="23:00"`、`ScheduleDownloadKiB=0`、`ScheduleUploadKiB=0`。

### 必须新增的纯函数（settings.go，均有单测）

```go
func parseHHMM(s string) (int, bool)                                 // "HH:MM" → 0..1439；非法（格式/越界）false
func inSchedule(now time.Time, start, end string) bool              // [start,end)；start>end 跨午夜；无效或相等 false
func effectiveLimits(s Settings, now time.Time) (downKiB, upKiB int, scheduleActive bool)
func limitOptionsFor(downKiB, upKiB int) map[string]string           // {"max-download-limit": "<kib*1024>", "max-upload-limit": "..."}，0→"0"
```

- `validate()` 增加：ScheduleDownloadKiB/ScheduleUploadKiB 不能为负；`ScheduleEnabled` 为真时 `parseHHMM(ScheduleStart/End)` 都必须 true 且 Start != End。（未启用时不校验空串格式。）
- `Settings.limitOptions()` 可改为 `limitOptionsFor(downKiB, upKiB)`；现有单测相应更新。

### 生效链路（调度器 + API 签名变更）

- `aria2Backend` 接口方法改为 `applyLimits(ctx context.Context, downKiB, upKiB int) error`；`aria2ClientBackend.applyLimits` 用 `limitOptionsFor` 调 `aria2.changeGlobalOption`。
- `handleSettings`（POST /api/settings）：validate → saveSettings → `down, up, _ := effectiveLimits(newSettings, time.Now())` → `backend.applyLimits(ctx, down, up)`。
- `GET /api/state` 响应增加字段：
  `"effective": {"downloadKiB": <int>, "uploadKiB": <int>, "scheduleActive": <bool>}`，由 `effectiveLimits(settings, time.Now())` 得出。
- main.go：启动后 `go runLimitScheduler(ctx, backend, settingsPath, 30*time.Second, time.Now)`：
  - 每 tick `loadSettings`（坏配置记日志跳过）→ `effectiveLimits(s, now())` → 与上次成功下发的 (down,up) 不同时才 `applyLimits`（初始无缓存值 → 首次 tick 必下发）；ctx 取消退出。
  - 为可测，拆出 `syncLimits(ctx, backend, settingsPath string, last *limitsPair, now time.Time) error`（或等价结构）：计算并仅变化时调用 backend，记录 last。单测覆盖：初次下发、值未变不重复调用、跨进/跨出时段切换、跨午夜窗口、坏 settings 不崩。

### UI（assets/ui/index.html）

设置区新增（样式沿用现有 settings-grid）：
- 复选框「启用时段限速」(`#scheduleEnabled`)
- `type="time"` 输入：开始 (`#scheduleStart`)、结束 (`#scheduleEnd`)
- 数字输入：时段内下载限速 / 时段内上传限速 (`#scheduleDownloadKiB` / `#scheduleUploadKiB`)
- 顶部状态条或设置区回显当前生效限速：用 `state.effective`（`当前生效：↓X KiB/s ↑Y KiB/s（时段限速中）`，0 显示「不限」）
- 加载设置时回填新字段；保存时 POST 全部 9 个字段（旧 4 + 新 5）。

## 二、arm64 支持

- `examples/downloader/fetch-aria2.sh` 接受可选位置参数 `amd64|arm64`（默认 `amd64`；兼容 `aarch64` 别名）：
  - amd64：`https://github.com/abcfy2/aria2-static-build/releases/download/1.37.0/aria2-x86_64-linux-musl_static.zip`，sha256 `e0a09b12ef67f35f8a8e4fdddbec851d235b7c31da549d0578bff459032b499a`
  - arm64：`https://github.com/abcfy2/aria2-static-build/releases/download/1.37.0/aria2-aarch64-linux-musl_static.zip`，sha256 `0c681a89a40e0f82d1f5137608e86257eb0af201459c002941ea098f2b8c26b6`
  - 两资产 zip 内都只有单文件 `aria2c`；其余逻辑（sha256 校验、unzip/python3 兜底、原子替换、输出行）沿用，输出里带架构。
- README 增「多架构打包」小节：先 `bash examples/downloader/fetch-aria2.sh arm64` 再 `GOARCH=arm64 bash scripts/mkapp.sh examples/downloader <出包路径> --dev-key`；说明 assets/aria2c 按目标架构覆盖、不入库；注明 amd64 已真机验收、arm64 产物仅做 ELF 检查。
- 不新增第三个输入文件，不改 embed 路径（仍 `assets/aria2c`）。

## 三、市场索引上架（本轮不做，前置缺失）

- `scripts/market-upload.py` 要求 `--pubkey` 与信任锚 `APP_TRUSTED_PUBKEY` 一致且与正式签名私钥配对；当前机器 `~/.hermes/.env` 无 `APP_TRUSTED_PUBKEY`、仓库内仅有开发公钥/开发私钥（testdata/devkey），正式私钥离线保管不在本机 → 无法完成正式签名与上传。
- 本轮只在记录文档写明待办与清单：正式私钥签包 → `market-upload.py --id downloader ... --pubkey <信任锚>` → 线上索引校验；等正式密钥/信任锚就位再做。

## 提交

- opencode 一轮，两个提交：
  1. `feat(downloader): 时段限速（settings/scheduler/API/UI + 单测）`
  2. `feat(downloader): arm64 打包支持（fetch-aria2.sh arch 参数 + README）`（含 UI 若拆开也可放同一提交；以功能完整为准）
- orchestrator 在测试机 `go test ./...` + 真机验证；更新记录文档与 TODO。
