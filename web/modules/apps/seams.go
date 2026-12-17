package apps

import "nas-panel/common"

// ensureDirFn 默认指向真实的 `sudo mkdir -p <path>`，用于 manifest 声明的
// storage 路径落地（lifecycle.go 安装/升级流程、native_systemd_runtime.go
// 的默认 mkdirStorage）。这两处之外的全部副作用都已经经 Executor 接口
// （见 executor.go）注入 fakeExecutor 替身，唯独这几个直接调用
// common.SudoExec("mkdir", "-p", path) 的点绕过了 Executor，单测环境里会
// 撞上 common/testguard.go 的硬闸（go test 进程禁止真实执行 sudo 命令），
// 导致本应由 fakeExecutor 兜底的测试在非 root 测试机上失败。
// 单测通过本 seam 注入空操作替身，不走 Executor 是因为 storage mkdir 发生
// 在 ChownApp（Executor 方法）之前、且不属于 nas-app-provision.sh 收口
// 脚本的职责范围（§M1-6b：裸 mkdir /data/* 走既有白名单，与 chown 分开）。
var ensureDirFn = func(path string) error {
	_, err := common.SudoExec("mkdir", "-p", path)
	return err
}
