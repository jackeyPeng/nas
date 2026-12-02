package diskmgmt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nas-panel/common"
)

// item 5 回归测试：删除一个已设置了 XFS project 配额的文件夹时，
// executeDeleteFolder 此前只做 rm -rf + RemoveFolderMeta，从未调用
// setFolderQuota(..., 0) 清理 /etc/projects、/etc/projid 里的映射和文件
// 系统上的 project 配额（TODO.md 声称"删除文件夹时自动清理配额"，代码
// 里并不存在这一步）。目录被删掉之后，这条孤儿 project 映射还指向一个
// 已经不存在的路径，下次 getNextProjectID 或 xfs_quota report 仍会看到
// 这条脏数据；如果后续另一个文件夹复用到同一个 projID，还可能继承到
// 残留的配额限制。现在删除时若元数据带 QuotaGB>0，必须清理配额，
// 清理失败要如实返回 error，不能悄悄吞掉。

// withQuotaCleanupFiles 把 quotaProjectsFile/quotaProjidFile 指向临时文件，
// 复用 quota_test.go 的 seam，但避免跨文件重复定义辅助函数名。
func withQuotaCleanupFiles(t *testing.T) (projectsPath, projidPath string) {
	t.Helper()
	dir := t.TempDir()
	projectsPath = filepath.Join(dir, "projects")
	projidPath = filepath.Join(dir, "projid")

	origProjects, origProjid := quotaProjectsFile, quotaProjidFile
	quotaProjectsFile = projectsPath
	quotaProjidFile = projidPath
	t.Cleanup(func() {
		quotaProjectsFile = origProjects
		quotaProjidFile = origProjid
	})
	return projectsPath, projidPath
}

func withQuotaSupportedStub(t *testing.T) {
	t.Helper()
	orig := mountQuotaSupportFn
	mountQuotaSupportFn = func(mountPoint string) common.QuotaStatus {
		return common.QuotaStatus{Supported: true, FSType: "xfs"}
	}
	t.Cleanup(func() { mountQuotaSupportFn = orig })
}

// TestExecuteDeleteFolder_WithQuota_CleansUpProjectQuota 验证：删除带配额的
// 文件夹时，/etc/projects、/etc/projid 里对应这个 project 名字的映射必须被
// 清掉，且 xfs_quota "project -C" 必须被调用（不是只删本地映射文件）。
func TestExecuteDeleteFolder_WithQuota_CleansUpProjectQuota(t *testing.T) {
	withQuotaCleanupFiles(t)
	withQuotaSupportedStub(t)

	poolName := "poolX"
	folderName := "delquota1"
	mountPoint := "/data/" + poolName
	path := filepath.Join(mountPoint, folderName)

	if err := SyncFolderMeta(FolderMeta{
		Name: folderName, Path: path, Pool: mountPoint,
		Permission: "readwrite", SambaShare: true, QuotaGB: 10,
	}); err != nil {
		t.Fatalf("预置元数据失败: %v", err)
	}

	// 预置一条已存在的 project 映射，模拟 setFolderQuota 此前已经把配额
	// 落了地——删除文件夹时必须能找到并清掉这条映射。
	projName := projectName(filepath.Base(mountPoint), folderName)
	if err := os.WriteFile(quotaProjectsFile, []byte(fmt.Sprintf("100:%s\n", path)), 0644); err != nil {
		t.Fatalf("预置 projects 文件失败: %v", err)
	}
	if err := os.WriteFile(quotaProjidFile, []byte(fmt.Sprintf("%s:100\n", projName)), 0644); err != nil {
		t.Fatalf("预置 projid 文件失败: %v", err)
	}

	var sawProjectClear bool
	orig := sudoExecFn
	sudoExecFn = func(name string, args ...string) (string, error) {
		if name == "/usr/sbin/xfs_quota" {
			joined := strings.Join(args, " ")
			if strings.Contains(joined, "project -C "+projName) {
				sawProjectClear = true
			}
			return "", nil
		}
		return "", nil
	}
	t.Cleanup(func() { sudoExecFn = orig })

	err := executeDeleteFolder(PendingOp{
		Action: "delete", FolderName: folderName, FolderPath: path,
	})
	if err != nil {
		t.Fatalf("预期成功，got error: %v", err)
	}

	if !sawProjectClear {
		t.Error("删除带配额的文件夹时应调用 xfs_quota project -C 清理文件系统上的配额")
	}

	projidData, err := os.ReadFile(quotaProjidFile)
	if err != nil {
		t.Fatalf("read projid: %v", err)
	}
	if strings.Contains(string(projidData), projName) {
		t.Errorf("projid 文件应清除 %s 的映射，got: %s", projName, projidData)
	}
}

// TestExecuteDeleteFolder_QuotaCleanupFailure_ReturnsErrorNotFakeSuccess 验证：
// 配额清理失败时，executeDeleteFolder 必须如实返回 error，不能假装删除成功
// （否则 ApplyPendingOps 会打"✓ delete"，但文件系统上残留了一个指向已删除
// 目录的 project 配额）。
func TestExecuteDeleteFolder_QuotaCleanupFailure_ReturnsErrorNotFakeSuccess(t *testing.T) {
	withQuotaCleanupFiles(t)
	withQuotaSupportedStub(t)

	poolName := "poolX"
	folderName := "delquotafail1"
	mountPoint := "/data/" + poolName
	path := filepath.Join(mountPoint, folderName)

	if err := SyncFolderMeta(FolderMeta{
		Name: folderName, Path: path, Pool: mountPoint,
		Permission: "readwrite", SambaShare: true, QuotaGB: 5,
	}); err != nil {
		t.Fatalf("预置元数据失败: %v", err)
	}

	projName := projectName(filepath.Base(mountPoint), folderName)
	if err := os.WriteFile(quotaProjectsFile, []byte(fmt.Sprintf("101:%s\n", path)), 0644); err != nil {
		t.Fatalf("预置 projects 文件失败: %v", err)
	}
	if err := os.WriteFile(quotaProjidFile, []byte(fmt.Sprintf("%s:101\n", projName)), 0644); err != nil {
		t.Fatalf("预置 projid 文件失败: %v", err)
	}

	orig := sudoExecFn
	sudoExecFn = func(name string, args ...string) (string, error) {
		if name == "/usr/sbin/xfs_quota" {
			return "xfs_quota: 配额子系统不可用", fmt.Errorf("配额子系统不可用")
		}
		return "", nil
	}
	t.Cleanup(func() { sudoExecFn = orig })

	err := executeDeleteFolder(PendingOp{
		Action: "delete", FolderName: folderName, FolderPath: path,
	})
	if err == nil {
		t.Fatal("配额清理失败时 executeDeleteFolder 应返回 error，got nil")
	}
	if !strings.Contains(err.Error(), "配额") {
		t.Errorf("error 应说明是配额清理阶段失败，got: %v", err)
	}

	// 元数据此时不应被清除——目录本应已经被删（rm 没失败），但配额清理失败
	// 这件事必须让用户看到，保留元数据是现有 executeDeleteFolder 失败语义
	// 的延续（rm 失败同样保留元数据，见 TestExecuteDeleteFolder_RmFailure_KeepsMetadata）。
	found := false
	for _, m := range GetAllFolderMeta() {
		if m.Path == path {
			found = true
		}
	}
	if !found {
		t.Error("配额清理失败后元数据应保留，不能假装整个删除已完成")
	}
}
