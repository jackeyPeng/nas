package common

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// ============================================================
// testguard.go — go test 进程宿主隔离闸门
//
// 事故背景（2026-12-14）：diskmgmt 的单测经由真实
// common.SudoOutput("cat", "/etc/fstab") + common.SafeWriteFile("/etc/fstab", ...)
// 改写了宿主 /etc/fstab，并在宿主上真实执行了大量 sudo 命令
// （useradd/exportfs/wipefs/mkdir /data/... 等）。
//
// 根因是 diskmgmt 的生产代码里有大量调用点直接调 common.SudoExec/
// SudoOutput/SafeWriteFile，绕开了各模块自己维护的 seam（包级函数变量），
// 导致测试替身根本接管不到这些调用，go test 进程一路打到真实宿主。
//
// 这里加一道与各模块 seam 机制正交的硬闸：只要当前进程是 go test 编译出的
// 测试二进制，就默认拒绝执行任何真实命令、拒绝写宿主上 os.TempDir() 之外
// 的任何路径——不管调用方是否记得走 seam。这是纵深防御的最后一道闸，不
// 取代、也不豁免"新代码必须走 seam"的要求。
// ============================================================

// inGoTestProcess 判断当前二进制是否 go test 编译出的测试二进制。
//
// go test 默认把测试二进制命名为 "<pkg>.test"（Windows 下 "<pkg>.test.exe"），
// os.Args[0] 即该二进制路径。额外用 flag.Lookup("test.v") 兜底——测试框架
// 注册的标志在任何 go test 进程里都存在，即使二进制被重命名也能识别。
func inGoTestProcess() bool {
	base := filepath.Base(os.Args[0])
	if strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".test.exe") {
		return true
	}
	return flag.Lookup("test.v") != nil
}

// allowRealSystem 为 true 时，即使处于 go test 进程中也放行真实命令执行与
// 真实宿主路径写入。默认 false。
var allowRealSystem atomic.Bool

// AllowRealSystemForTest 显式放行当前测试进程执行真实命令/写真实宿主路径，
// 返回还原函数。
//
// 仅限极少数确需宿主交互的集成测试（如 sudo_test.go 里验证 sudoers 白名单
// 配置本身是否生效的测试，必须真的跑一次 sudo）。普通单测必须改用各模块
// 自己的 seam（包级函数变量）注入替身，而不是调用这个函数绕开闸门——闸门
// 存在的意义就是让"忘记走 seam"在 CI/开发机上立刻炸，而不是悄悄碰到真实
// 系统。
func AllowRealSystemForTest() (restore func()) {
	allowRealSystem.Store(true)
	return func() { allowRealSystem.Store(false) }
}

// denyRealCommand 在 go test 进程且未显式放行时拒绝执行名为 name 的真实
// 命令。
//
// 仅 SudoExec/SudoOutput/SudoExecStdin（真实 sudo 提权通道）调用本函数。
// Exec/ExecOutput 不经过这道闸：它们以运行者自身权限执行，没有 sudo 提权，
// 无法改写 /etc 等宿主系统文件，不属于"碰宿主"风险面；filemgmt 等模块的
// 测试依赖对 t.TempDir() 内临时文件真实执行 getfattr/setfattr 等非 sudo
// 命令，在此设闸会误杀这类正当用法。闸门因此只覆盖 sudo 通道本身与宿主
// 路径写入（denyRealWritePath），而不是"任何命令执行"。
func denyRealCommand(name string) error {
	if !inGoTestProcess() || allowRealSystem.Load() {
		return nil
	}
	return fmt.Errorf("common: go test 进程禁止执行真实命令 %q（请用 seam/替身注入；确需真实执行请在测试里调用 common.AllowRealSystemForTest()）", name)
}

// denyRealWritePath 在 go test 进程且未显式放行、且 destPath 不在
// os.TempDir() 目录树内时拒绝写入。
func denyRealWritePath(destPath string) error {
	if !inGoTestProcess() || allowRealSystem.Load() {
		return nil
	}
	abs, err := filepath.Abs(filepath.Clean(destPath))
	if err != nil {
		abs = filepath.Clean(destPath)
	}
	tmpRoot, err := filepath.Abs(filepath.Clean(os.TempDir()))
	if err != nil {
		tmpRoot = filepath.Clean(os.TempDir())
	}
	if abs == tmpRoot || strings.HasPrefix(abs, tmpRoot+string(filepath.Separator)) {
		return nil
	}
	return fmt.Errorf("common: go test 进程禁止写宿主路径 %q（只允许 os.TempDir()/t.TempDir() 内写入；确需真实执行请调用 common.AllowRealSystemForTest()）", destPath)
}
