package common

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// SudoExec runs a command with sudo prefix and returns output
func SudoExec(name string, args ...string) (string, error) {
	if err := denyRealCommand(name); err != nil {
		return "", err
	}
	cmdArgs := append([]string{name}, args...)
	out, err := exec.Command("sudo", cmdArgs...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// SudoOutput runs a command with sudo prefix and returns output (Output mode)
func SudoOutput(name string, args ...string) (string, error) {
	if err := denyRealCommand(name); err != nil {
		return "", err
	}
	cmdArgs := append([]string{name}, args...)
	out, err := exec.Command("sudo", cmdArgs...).Output()
	return string(out), err
}

// SudoExecStdin runs a command with sudo prefix, feeding stdin on its standard
// input, and returns the combined output. Avoids shell injection issues from
// piping secrets (e.g. passwords) through "echo ... | cmd" string building.
func SudoExecStdin(stdin string, name string, args ...string) (string, error) {
	if err := denyRealCommand(name); err != nil {
		return "", err
	}
	cmdArgs := append([]string{name}, args...)
	cmd := exec.Command("sudo", cmdArgs...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Exec runs a command without sudo and returns combined output.
//
// 不经过 denyRealCommand 硬闸：Exec/ExecOutput 以当前进程自身权限执行，
// 没有 sudo 提权，无法改写 /etc 等宿主系统文件，不属于"碰宿主"风险面。
// filemgmt 等模块的测试依赖对 t.TempDir() 内临时文件真实执行 getfattr/
// setfattr 等命令，若在这里设闸会误杀这类正当用法。闸门只保留在
// SudoExec/SudoOutput/SudoExecStdin（真实 sudo 提权通道）与
// SafeWriteFile/SafeAppendFile（宿主路径写入）上。
func Exec(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// ExecOutput runs a command without sudo and returns output.
//
// 同 Exec：不经过 denyRealCommand 硬闸，理由见上。
func ExecOutput(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).Output()
	return string(out), err
}

// SafeWriteFile writes content to a file safely using a temp file + sudo mv.
// Avoids shell injection issues with echo/tee patterns.
func SafeWriteFile(destPath, content string) error {
	if err := denyRealWritePath(destPath); err != nil {
		return err
	}
	// S1: 先尝试直接写——面板以 NAS_USER 运行时,自有数据目录(/opt/nas/data 等
	// fm 属主路径)直写即可,不必绕 sudo cp(白名单 cp 形状只覆盖 /etc/*,写自己
	// 的 .last_reload 曾被拒,48 强化验收 journal 实证)。权限不够再走 sudo 路径。
	if err := os.WriteFile(destPath, []byte(content), 0644); err == nil {
		return nil
	}
	// 目标文件存在但属主/权限不容直写(如 root 面板时代 sudo cp 写出的 600 root
	// 遗留在 fm 属主数据目录里,48 实证 .last_reload):父目录可写则删除重建,
	// 仍不必动用 sudo。
	if dir := filepath.Dir(destPath); isDirWritable(dir) {
		_ = os.Remove(destPath)
		if err := os.WriteFile(destPath, []byte(content), 0644); err == nil {
			return nil
		}
	}
	tmpFile, err := os.CreateTemp("", "nas-panel-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmpFile.Name())
	if _, err := tmpFile.WriteString(content); err != nil {
		tmpFile.Close()
		return err
	}
	tmpFile.Close()
	// cp to destination via sudo, preserving permissions
	_, err = SudoExec("cp", tmpFile.Name(), destPath)
	return err
}

// SafeAppendFile appends content to a file safely using a temp file.
// Avoids shell injection issues with echo/tee -a patterns.
func SafeAppendFile(destPath, content string) error {
	if err := denyRealWritePath(destPath); err != nil {
		return err
	}
	// Read existing content
	existing, _ := SudoOutput("cat", destPath)
	// Write combined content
	return SafeWriteFile(destPath, existing+content)
}

// ExecFirstLine runs a command and returns its first line of output, trimmed
func ExecFirstLine(name string, args ...string) string {
	out, err := ExecOutput(name, args...)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) > 0 {
		return strings.TrimSpace(lines[0])
	}
	return ""
}

// NasHomeACLScriptDefault 是生产环境 ACL 脚本的绝对路径（防回归测试锁定）。
const NasHomeACLScriptDefault = "/opt/nas/scripts/nas-home-acl.sh"

// nasHomeACLScriptPath 是实际调用路径。测试用 SetHomeACLScriptForTest 覆盖，
// 避免在开发机/测试机上误跑真实 ACL 脚本（真机上该脚本存在且会经 sudo 生效）。
var nasHomeACLScriptPath = NasHomeACLScriptDefault

// SetHomeACLScriptForTest 仅供测试使用：临时覆盖 ACL 脚本路径，返回恢复函数。
func SetHomeACLScriptForTest(p string) (restore func()) {
	old := nasHomeACLScriptPath
	nasHomeACLScriptPath = p
	return func() { nasHomeACLScriptPath = old }
}

// ApplyHomeACL 调用 /opt/nas/scripts/nas-home-acl.sh 给用户 home 目录挂管理员
// POSIX ACL（S1-R3c：面板降权为 NAS_USER 运行后，其他用户的 0700 home 对面板
// 进程天然不可读，管理员文件管理器浏览/预览/du 统计全部 EACCES——这是 fm 面板
// 下最大的功能回归。ACL 恢复管理员能力，同时不影响用户互相之间的隔离）。
// 失败只记日志不返回 error——调用方（建池/建户/fix-home-perms）的主流程不应
// 因为 ACL 这层"管理员便利层"失败而中止，用户本身已经能通过 SMB 正常访问
// 自己的 home。
func ApplyHomeACL(homePath, nasUser string) {
	out, err := SudoExec(nasHomeACLScriptPath, homePath, nasUser)
	if err != nil {
		log.Printf("WARNING: ApplyHomeACL(%s, %s) 失败: %s: %v", homePath, nasUser, out, err)
	}
}

// isDirWritable 报告当前进程能否在 dir 内创建/删除文件（实测探针,不猜权限位）。
func isDirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".nas-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	_ = os.Remove(name)
	return true
}
