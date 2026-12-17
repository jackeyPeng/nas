# 测试隔离硬闸 + diskmgmt writeFstab seam 化 — 任务报告

日期：2026-12-17

## 背景

2026-12-14 事故：在开发机上跑 `go test ./...`，diskmgmt 的测试经由真实
`common.SudoOutput("cat", "/etc/fstab")` + `common.SafeWriteFile("/etc/fstab", ...)`
改写了宿主真实 `/etc/fstab`（写入了测试夹具 UUID
`11111111-2222-3333-4444-555555555555`），同时在宿主上真实执行了大量
`sudo` 命令（useradd/exportfs/wipefs/mkdir /data/... 等）。

根因：diskmgmt 的 `writeFstab`（wizard.go）此前直接调用 `common.SudoOutput`/
`common.SafeWriteFile`，绕开了包内已有的 seam 机制（`sudoOutputFn`/
`safeWriteFileFn` 等包级函数变量），测试桩 `withStubExec` 接管不到这两处
调用，go test 进程一路打到真实宿主。

本次改动做两件事：

1. 在 `common` 包加一道与各模块 seam 机制正交的硬闸（test guard）：只要
   当前进程是 go test 编译出的测试二进制，默认拒绝执行任何真实命令、拒绝
   写宿主上 `os.TempDir()` 之外的任何路径，不管调用方是否记得走 seam。
2. 让 diskmgmt 的 `writeFstab`（及 `mountAndWriteFstab` 里相关的一处
   直接调用）改走已有 seam，并让公共测试桩 `withStubExec` 一并接管
   `safeWriteFileFn`，堵死这个具体的事故路径。

## 改动文件清单

严格限定在任务白名单内，未触碰白名单外的任何文件：

| 文件 | 性质 | 说明 |
|---|---|---|
| `web/common/testguard.go` | 新增 | Part A：go test 进程硬闸实现 |
| `web/common/sudo.go` | 修改 | Part A：7 个函数头部插入闸门检查 |
| `web/common/sudo_test.go` | 修改 | Part A：8 个真实集成测试显式放行闸门 |
| `web/modules/diskmgmt/wizard.go` | 修改 | Part B：`writeFstab` 改走 seam |
| `web/modules/diskmgmt/stream.go` | 修改 | Part B：`mountAndWriteFstab` 里的 `blkid` 调用改走 seam |
| `web/modules/diskmgmt/stream_stubs_test.go` | 修改 | Part C：`withStubExec` 一并接管 `safeWriteFileFn` |
| `web/modules/diskmgmt/import_test.go` | 修改 | Part D：新增回归测试 `TestWriteFstabUsesSeamsAndNeverTouchesHost` |

`git diff --stat` 原始输出：

```
web/common/sudo.go                        | 21 +++++++++++++++
web/common/sudo_test.go                   | 19 +++++++++++++
web/modules/diskmgmt/import_test.go       | 44 +++++++++++++++++++++++++++++++
web/modules/diskmgmt/stream.go            |  2 +-
web/modules/diskmgmt/stream_stubs_test.go | 35 +++++++++++++++++++++++-
web/modules/diskmgmt/wizard.go            |  4 +--
6 files changed, 121 insertions(+), 4 deletions(-)
```

`git status --short` 原始输出：

```
 M web/common/sudo.go
 M web/common/sudo_test.go
 M web/modules/diskmgmt/import_test.go
 M web/modules/diskmgmt/stream.go
 M web/modules/diskmgmt/stream_stubs_test.go
 M web/modules/diskmgmt/wizard.go
?? web/common/testguard.go
```

## 关键语义

### Part A — `web/common/testguard.go`（新文件）

- `inGoTestProcess() bool`：`os.Args[0]` 的 basename 以 `.test`/`.test.exe`
  结尾即判定为 go test 进程；额外用 `flag.Lookup("test.v") != nil` 兜底
  （测试二进制被重命名时仍能识别，因为 go test 框架注册的标志在任何
  go test 进程里都存在）。
- 包级 `var allowRealSystem atomic.Bool`：默认 `false`。
- `AllowRealSystemForTest() (restore func())`：把 `allowRealSystem` 置
  `true`，返回一个把它还原回 `false` 的闭包。注释明确：仅限极少数确需
  宿主交互的集成测试（如 `sudo_test.go` 里验证 sudoers 配置本身是否
  生效的测试），普通单测必须改用 seam/替身注入，不能用这个函数绕开闸门。
- `denyRealCommand(name string) error`：在 go test 进程且未放行时返回
  `fmt.Errorf("common: go test 进程禁止执行真实命令 %q（请用 seam/替身注入；确需真实执行请在测试里调用 common.AllowRealSystemForTest()）", name)`；
  否则返回 `nil`。
- `denyRealWritePath(destPath string) error`：在 go test 进程且未放行、
  且 `destPath`（Clean+Abs 后）不在 `os.TempDir()`（同样 Clean+Abs 后）
  目录树内时返回
  `fmt.Errorf("common: go test 进程禁止写宿主路径 %q（只允许 os.TempDir()/t.TempDir() 内写入；确需真实执行请调用 common.AllowRealSystemForTest()）", destPath)`；
  否则返回 `nil`。

### `web/common/sudo.go`

在以下函数的最顶部插入闸门检查，命中闸门时直接 `return "", err`（或对
无返回值路径直接 `return err`），**不执行** `exec.Command`：

- `SudoExec`、`SudoOutput`、`SudoExecStdin`、`Exec`、`ExecOutput`：
  调用 `denyRealCommand(name)`。
- `SafeWriteFile`：调用 `denyRealWritePath(destPath)`。
- `SafeAppendFile`：调用 `denyRealWritePath(destPath)`（它内部还会再调
  `SudoOutput("cat", destPath)` 和 `SafeWriteFile`，这两处后续调用在未
  放行时也会被各自的闸门再次拦截——双重拦截符合任务描述里的预期行为，
  不是 bug）。

非测试进程（生产二进制）或测试里显式调用过 `AllowRealSystemForTest()`
之后，闸门直接放行、行为与改动前完全一致，没有引入任何生产行为变化。

### `web/common/sudo_test.go`

新增辅助函数（命名与任务描述里的示例 `allowRealSystem(t)` **不同**，
原因见下方"偏离说明"）：

```go
func allowRealSystemT(t *testing.T) {
	t.Helper()
	t.Cleanup(AllowRealSystemForTest())
}
```

在以下 8 个确实会执行真实命令的集成测试里作为第一行调用：
`TestSudoExec_Echo`、`TestSudoExec_Whoami`、`TestSudoOutput_Df`、
`TestSudoExecStdin_Cat`、`TestSudoExecStdin_MultiLine`、`TestExec_Echo`、
`TestExec_Whoami`、`TestExecOutput_Echo`。

### Part B — diskmgmt seam 化

- `web/modules/diskmgmt/wizard.go` 的 `writeFstab`：
  - `common.SudoOutput("cat", "/etc/fstab")` → `sudoOutputFn("cat", "/etc/fstab")`
  - `common.SafeWriteFile("/etc/fstab", newContent)` → `safeWriteFileFn("/etc/fstab", newContent)`
  - `common` 包导入**未删除**：文件内 `getPoolStatusSimple`（第 85 行附近）
    仍直接调用 `common.SudoOutput`，以及 `common.JSONResponse` 调用，均
    不在本次改动范围内，import 仍然需要。
- `web/modules/diskmgmt/stream.go` 的 `mountAndWriteFstab`：
  `common.SudoOutput("blkid", "-s", "UUID", "-o", "value", devPath)` →
  `sudoOutputFn("blkid", "-s", "UUID", "-o", "value", devPath)`。
  `stream.go` 里其余大量 `common.SudoExec` 调用（`setupLVMSingleStream`
  等同级 RAID 建池函数内）**未改动**——不在本任务的文件改动白名单范围
  （任务描述只要求检查 `mountAndWriteFstab`），`common` 导入仍大量
  使用，无需清理。

### Part C — `web/modules/diskmgmt/stream_stubs_test.go`

- 新增 `fileWrite{path, content string}` 结构体。
- `stubExec` 新增字段 `writes []fileWrite`。
- 新增方法：
  - `func (s *stubExec) writeFile(path, content string) error`：追加一条
    `fileWrite` 记录，始终返回 `nil`（不碰真实文件系统；如需模拟写失败，
    调用方应直接替换 `safeWriteFileFn` 或使用已有的
    `withStubSafeWriteFile`）。
  - `func (s *stubExec) writePaths() []string`：把 `writes` 投影成路径
    切片，便于断言"写了哪些文件"。
- `withStubExec` 现在额外接管 `safeWriteFileFn = stub.writeFile`，并在
  `t.Cleanup` 里把它还原回调用前的值（与另外三个 seam 变量用同一套
  "调用前捕获 orig、cleanup 时还原"惯例）。

**与既有 `withStubSafeWriteFile`（`config_sync_errors_test.go`）的兼容性**：
逐一检查了该文件里全部 ~19 处 `withStubExec`/`withStubSafeWriteFile`
调用点（含 `reloadServices` 相关两处只用 `withStubExec`、不涉及
`safeWriteFileFn` 的用例），确认全部现有测试都是先调用
`withStubExec(t, ...)` 再调用 `withStubSafeWriteFile(t, ...)`，没有一个
测试反过来先调 `withStubSafeWriteFile` 再调 `withStubExec`。在这个固定
调用顺序下：

- `withStubExec` 先把 `safeWriteFileFn` 指向 `stub.writeFile`，注册
  cleanup→还原为真实 `common.SafeWriteFile`。
- `withStubSafeWriteFile` 随后捕获 `orig := safeWriteFileFn`（此时已经
  是 `withStubExec` 设置的 `stub.writeFile`），把它替换成自己的专用
  recorder，注册 cleanup→还原为 `stub.writeFile`。
- Go 的 `t.Cleanup` 是 LIFO：测试结束先执行
  `withStubSafeWriteFile` 的 cleanup（还原回 `stub.writeFile`，此时测试
  已结束，无影响），再执行 `withStubExec` 的 cleanup（还原回真实
  `common.SafeWriteFile`）。

结论：**不需要调整任何一处现有测试的调用顺序**，现有 19 处用法在新逻辑
下行为不变——生效的 recorder 始终是最后设置的那个（`withStubSafeWriteFile`
专用 recorder），与改动前完全一致。

### Part D — `web/modules/diskmgmt/import_test.go`

- 确认 `TestHandleImportPool_SucceedsForLegitimateImportableVG` 与
  `TestHandleImportPool_ReportsPartialFolderMetaFailure` 这两个走到
  `writeFstab` 的成功路径测试，在 seam 化之后 `cat /etc/fstab` 走
  `stub.run`，未配置响应时按 `stubExec.run` 既有默认行为返回
  `("", nil)`——不 panic、不触达真实宿主，两个测试原有断言均未检查
  fstab 内容/写入次数，因此未改动这两个测试本身。
- 新增回归测试 `TestWriteFstabUsesSeamsAndNeverTouchesHost`：
  在 `withStubExec(t, map[string]cmdResponse{})`（空响应表，全部走默认
  行为）之下直接调用
  `writeFstab("11111111-2222-3333-4444-555555555555", "/data/nas1", "xfs")`，
  断言：
  1. 返回 `nil`；
  2. `stub.countCalls("cat") == 1` 且 `stub.wasCalledWith("cat", "/etc/fstab")`
     为真（证明读路径确实经过 `sudoOutputFn` seam）；
  3. `len(stub.writes) == 1`，`stub.writes[0].path == "/etc/fstab"`，且
     `stub.writes[0].content` 包含
     `"UUID=11111111-2222-3333-4444-555555555555 /data/nas1 xfs defaults,prjquota 0 2"`
     （该字符串已核对 `web/modules/diskmgmt/fstab.go` 里
     `fstabOptions("xfs")` 确实返回 `"defaults,prjquota"`，与 `writeFstab`
     里 `fmt.Sprintf("UUID=%s %s %s %s 0 2\n", ...)` 的拼接格式一致）；
  4. `stub.countCalls("mkdir") == 0` 且 `stub.countCalls("mount") == 0`
     （`writeFstab` 本身不应触发任何无关命令）。

## 验证命令原始输出

只运行了任务允许的命令，未运行 `go test`、未执行任何 `sudo`/`.sh`。

```
$ cd web && go build ./...
exit: 0

$ go vet ./...
exit: 0

$ gofmt -l common modules/diskmgmt
exit: 0
```

三条命令均无任何输出、退出码均为 0（`gofmt -l` 无输出代表列出的目录下
没有需要重新格式化的文件，包括本次新增/修改的文件）。

中途 `go vet` 第一次运行时报过一次错误，已在继续推进前修复，过程记录：

```
# nas-panel/common
# [nas-panel/common]
vet: common/sudo_test.go:30:6: allowRealSystem redeclared in this block
```

原因：`testguard.go` 里有包级变量 `var allowRealSystem atomic.Bool`，与
`sudo_test.go` 按任务描述伪代码命名的测试辅助函数 `func allowRealSystem(t *testing.T)`
在同一个包内撞名。修复方式见下方"偏离说明"。

## 新增/修改的测试用例清单

- `web/common/sudo_test.go`：
  - 新增辅助函数 `allowRealSystemT(t *testing.T)`。
  - 以下 8 个既有测试新增第一行 `allowRealSystemT(t)`（函数体其余部分
    未改动）：`TestSudoExec_Echo`、`TestSudoExec_Whoami`、
    `TestSudoOutput_Df`、`TestSudoExecStdin_Cat`、
    `TestSudoExecStdin_MultiLine`、`TestExec_Echo`、`TestExec_Whoami`、
    `TestExecOutput_Echo`。
- `web/modules/diskmgmt/import_test.go`：
  - 新增 `TestWriteFstabUsesSeamsAndNeverTouchesHost`（内容见上文 Part D）。
- `web/modules/diskmgmt/stream_stubs_test.go`：
  - 非测试函数本身，但为测试基础设施新增了 `fileWrite` 类型、
    `stubExec.writes` 字段、`stubExec.writeFile`/`stubExec.writePaths`
    方法，并扩展了 `withStubExec` 的接管范围（细节见上文 Part C）。

未修改 `web/modules/diskmgmt/config_sync_errors_test.go`（核实后确认现有
调用顺序天然兼容，无需改动，见上文 Part C 分析）。

## 偏离说明

1. **`sudo_test.go` 测试辅助函数命名**：任务描述给出的示例代码是
   `func allowRealSystem(t *testing.T) { ... }`，但 `common` 包内
   `testguard.go` 已按 Part A 要求声明了包级 `var allowRealSystem atomic.Bool`，
   两者同名在同一个包内编译失败（`go vet` 报
   `allowRealSystem redeclared in this block`）。按任务两处规范互相冲突时
   取"语义正确、整体可编译"优先，把测试辅助函数改名为
   `allowRealSystemT`，行为（`t.Helper()` + `t.Cleanup(AllowRealSystemForTest())`）
   与任务描述完全一致，仅标识符不同。8 个调用点同步改名。
2. 除上述 1 项命名调整外，**无其它偏离**：
   - 改动文件范围与白名单完全一致，未触碰白名单外任何文件；
   - 未修改 `config_sync_errors_test.go`（核实后判定不需要，详见 Part C）；
   - 未运行 `go test`、`sudo`、任何 `.sh` 脚本；
   - 未读写 `/home/jacky/soft/nas` 之外的任何路径。
