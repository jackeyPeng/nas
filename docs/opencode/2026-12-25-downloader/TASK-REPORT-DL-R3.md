# 下载中心收尾任务报告（DL-R3）

日期：2026-12-28

## 完成内容

### 时段限速

- 扩展 `Settings`，增加 5 个时段限速字段，默认时段为 `09:00`–`23:00`；旧
  `settings.json` 缺少新字段时仍可加载。
- 新增 HH:MM 解析、普通/跨午夜 `[start, end)` 判断、生效限速计算与独立的
  aria2 限速选项换算函数。
- 增加配置校验：时段限速不能为负；仅在启用时校验时间格式及起止不相同。
- `POST /api/settings` 保存后按当前时刻下发生效限速；`GET /api/state` 增加
  `effective.downloadKiB`、`effective.uploadKiB` 与 `effective.scheduleActive`。
- 新增限速调度器：启动时立即同步，此后每 30 秒读取配置；仅在生效值变化时
  调用 aria2，配置损坏时记录并跳过，随主 `context` 取消退出。
- 前端新增时段开关、开始/结束时间、时段下载/上传限速控件，并回显当前生效
  限速；保存请求包含全部 9 个设置字段。
- 新增/更新单测，覆盖旧配置兼容性、HH:MM、时段边界、跨午夜、实际生效值、
  API 生效值下发、调度器初次/去重/切换/损坏配置行为。

### arm64 打包

- `fetch-aria2.sh` 支持 `amd64`（默认）与 `arm64`，兼容 `aarch64` 别名；两种
  目标使用计划指定的下载 URL 与 SHA-256，完成输出包含归一化架构。
- README 增加时段限速说明、多架构打包命令、`assets/aria2c` 按目标架构覆盖且
  不入库的说明，以及 amd64 真机验收/arm64 仅 ELF 检查的验证边界。

## 提交

1. `40ef21c feat(downloader): 时段限速（settings/scheduler/API/UI + 单测）`
2. `3dc42aa feat(downloader): arm64 打包支持（fetch-aria2.sh arch 参数 + README）`

## 验证

在 `examples/downloader` 执行并通过：

```bash
GOSUMDB=off go build ./...
GOSUMDB=off go vet ./...
gofmt -l .
bash -n fetch-aria2.sh
git diff --check
```

任务书明确禁止本机执行 `go test`，因此未执行。新增测试已随代码提交，需由
指定测试机执行 `go test ./...`。

## 偏离说明

- 未修改计划列为后续事项的市场索引、`docs/`、`TODO.md`、`manifest.json`、
  `aria2.go` 或 `assets/aria2c`。
- 未执行真实下载脚本；只进行了 Bash 语法检查。
- `TASK-REPORT-DL-R3.md` 保持未跟踪，按任务书要求不加入提交。
