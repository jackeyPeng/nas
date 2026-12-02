package diskmgmt

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// 批次2-itemA 回归测试：handleFolderQuota 的 POST 分支在 setFolderQuota 成功
// 之后，此前从未同步 folders.db 里对应文件夹的 FolderMeta.QuotaGB——
// /etc/projects、/etc/projid 和文件系统上的 project 配额已经按新值生效，
// 但 folders.db（共享文件夹的权威数据源，见 config_sync.go SyncFolderMeta
// 注释）里的 quota_gb 列还是旧值，导致后续任何读 folders.db 的路径（面板
// 文件夹列表、SambaShare/NFSExport 配置生成等）看到的配额与文件系统上
// 真实生效的配额不一致。现在要求：
//  1. 设置配额成功后必须同步更新 FolderMeta.QuotaGB，且不能丢失该文件夹
//     其他既有字段（Permission/SambaShare/NFSExport/...）。
//  2. 同步失败必须让 handleFolderQuota 返回显式的 HTTP 500，不能一边报
//     "配额已设置成功"一边元数据实际没同步。

func postFolderQuota(t *testing.T, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/disk/folders/quota", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handleFolderQuota(rec, req)
	return rec
}

// TestHandleFolderQuotaPost_SyncsFolderMetaQuotaGB_KeepingOtherFields 验证：
// 设置配额成功后，folders.db 里该文件夹的 QuotaGB 必须更新为新值，同时
// Permission/SambaShare/NFSExport/ValidUsers 等其他字段必须原样保留，不能
// 被这次调用意外抹掉（SyncFolderMeta 是整条记录 upsert，必须先取出既有
// 记录再只改 QuotaGB，否则会重现 write_users 字段被覆盖丢失的事故模式）。
func TestHandleFolderQuotaPost_SyncsFolderMetaQuotaGB_KeepingOtherFields(t *testing.T) {
	stubQuotaSudoExecSuccess(t)
	stubMountQuotaSupported(t)
	setupQuotaTestFiles(t)

	poolName := "poolQA"
	folderName := "quotasync1"
	mountPoint := "/data/" + poolName
	path := mountPoint + "/" + folderName

	if err := SyncFolderMeta(FolderMeta{
		Name:       folderName,
		Path:       path,
		Pool:       mountPoint,
		Permission: "readonly",
		ValidUsers: "alice,bob",
		WriteUsers: "alice",
		SambaShare: true,
		NFSExport:  true,
		QuotaGB:    0,
	}); err != nil {
		t.Fatalf("预置元数据失败: %v", err)
	}

	form := url.Values{}
	form.Set("pool", poolName)
	form.Set("folder", folderName)
	form.Set("mountpoint", mountPoint)
	form.Set("path", path)
	form.Set("quota_gb", "20")

	rec := postFolderQuota(t, form)
	if rec.Code != http.StatusOK {
		t.Fatalf("预期 200，got %d, body=%s", rec.Code, rec.Body.String())
	}

	var found *FolderMeta
	for _, m := range GetAllFolderMeta() {
		if m.Path == path {
			meta := m
			found = &meta
		}
	}
	if found == nil {
		t.Fatal("folders.db 里找不到该文件夹的元数据")
	}
	if found.QuotaGB != 20 {
		t.Errorf("QuotaGB 应同步为 20，got %d", found.QuotaGB)
	}
	if found.Permission != "readonly" {
		t.Errorf("Permission 字段应保留原值 readonly，got %q（配额同步不应覆盖其他字段）", found.Permission)
	}
	if found.ValidUsers != "alice,bob" {
		t.Errorf("ValidUsers 字段应保留原值，got %q", found.ValidUsers)
	}
	if found.WriteUsers != "alice" {
		t.Errorf("WriteUsers 字段应保留原值，got %q", found.WriteUsers)
	}
	if !found.SambaShare {
		t.Error("SambaShare 字段应保留原值 true")
	}
	if !found.NFSExport {
		t.Error("NFSExport 字段应保留原值 true")
	}
}

// TestHandleFolderQuotaPost_MetaSyncFailure_Returns500NotFakeSuccess 验证：
// setFolderQuota 本身成功，但随后同步 FolderMeta.QuotaGB 失败时，
// handleFolderQuota 必须返回显式 HTTP 500，不能向用户报"配额已设置"的
// 假成功消息——否则用户以为配额生效，但面板后续展示的配额信息仍是旧值。
func TestHandleFolderQuotaPost_MetaSyncFailure_Returns500NotFakeSuccess(t *testing.T) {
	stubQuotaSudoExecSuccess(t)
	stubMountQuotaSupported(t)
	setupQuotaTestFiles(t)

	poolName := "poolQA"
	folderName := "quotasyncfail1"
	mountPoint := "/data/" + poolName
	path := mountPoint + "/" + folderName

	if err := SyncFolderMeta(FolderMeta{
		Name: folderName, Path: path, Pool: mountPoint,
		Permission: "readwrite", QuotaGB: 0,
	}); err != nil {
		t.Fatalf("预置元数据失败: %v", err)
	}

	origSync := syncFolderMetaFn
	syncFolderMetaFn = func(m FolderMeta) error {
		return fmt.Errorf("模拟元数据库写入失败")
	}
	t.Cleanup(func() { syncFolderMetaFn = origSync })

	form := url.Values{}
	form.Set("pool", poolName)
	form.Set("folder", folderName)
	form.Set("mountpoint", mountPoint)
	form.Set("path", path)
	form.Set("quota_gb", "30")

	rec := postFolderQuota(t, form)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("元数据同步失败时应返回 500，got %d, body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"message"`) {
		t.Errorf("同步失败时不应返回 message 字段的成功响应，got: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"error"`) {
		t.Errorf("同步失败时应返回 error 字段，got: %s", rec.Body.String())
	}

	for _, m := range GetAllFolderMeta() {
		if m.Path == path && m.QuotaGB == 30 {
			t.Error("同步失败时 folders.db 不应反映新的 QuotaGB 值")
		}
	}
}
