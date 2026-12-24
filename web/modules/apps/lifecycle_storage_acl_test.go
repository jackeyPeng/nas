package apps

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"nas-panel/common"
	"nas-panel/modules/diskmgmt"
)

// ─── 本文件专用 helper ──────────────────────────────────────────────────────

// withSharedFolders 临时替换 lookupSharedFolderFn（t.Cleanup 恢复原值）。
// hits 为 path->true 表示该路径是共享文件夹；不在 map 中的路径返回 false, nil。
func withSharedFolders(t *testing.T, hits map[string]bool) {
	t.Helper()
	orig := lookupSharedFolderFn
	lookupSharedFolderFn = func(p string) (diskmgmt.FolderMeta, bool, error) {
		if hits[p] {
			return diskmgmt.FolderMeta{Path: p}, true, nil
		}
		return diskmgmt.FolderMeta{}, false, nil
	}
	t.Cleanup(func() { lookupSharedFolderFn = orig })
}

// withSharedFolderLookupError 临时替换 lookupSharedFolderFn 使其始终返回 err。
func withSharedFolderLookupError(t *testing.T, err error) {
	t.Helper()
	orig := lookupSharedFolderFn
	lookupSharedFolderFn = func(p string) (diskmgmt.FolderMeta, bool, error) {
		return diskmgmt.FolderMeta{}, false, err
	}
	t.Cleanup(func() { lookupSharedFolderFn = orig })
}

// appEntriesWithStorage 基于 appEntriesWithID，把 manifest 里的
// "/data/nas1/photos" storage 路径替换为 storagePath（单路径场景）。
func appEntriesWithStorage(t *testing.T, id, version, storagePath string) []tarEntry {
	t.Helper()
	entries := appEntriesWithID(id, version)
	for i, e := range entries {
		if strings.HasSuffix(e.name, "manifest.json") {
			entries[i].content = []byte(strings.Replace(
				string(e.content),
				`"/data/nas1/photos"`,
				fmt.Sprintf("%q", storagePath),
				1,
			))
		}
	}
	return entries
}

// appEntriesWithStorages 基于 appEntriesWithID，把 manifest 里的
// storage 数组替换为给定的多条路径（升级 diff 场景需要两条路径）。
func appEntriesWithStorages(t *testing.T, id, version string, paths []string) []tarEntry {
	t.Helper()
	entries := appEntriesWithID(id, version)
	// 构造 JSON 数组字符串
	parts := make([]string, len(paths))
	for i, p := range paths {
		parts[i] = fmt.Sprintf("%q", p)
	}
	newArray := "[" + strings.Join(parts, ", ") + "]"
	for i, e := range entries {
		if strings.HasSuffix(e.name, "manifest.json") {
			entries[i].content = []byte(strings.Replace(
				string(e.content),
				`["/data/nas1/photos"]`,
				newArray,
				1,
			))
		}
	}
	return entries
}

// indexOfCall 在 calls 切片中找到第一个包含 sub 的元素下标；找不到返回 -1。
func indexOfCall(calls []string, sub string) int {
	for i, c := range calls {
		if strings.Contains(c, sub) {
			return i
		}
	}
	return -1
}

// doInstallAndConfirm 完整执行安装两步流程（upload + confirm），确认成功后返回。
func doInstallAndConfirm(t *testing.T, mux *http.ServeMux, id string, entries []tarEntry) {
	t.Helper()
	tb, sig := buildSignedPackage(t, entries)
	body, ct := multipartInstallBody(t, tb, sig)
	rec := doRequest(mux, http.MethodPost, "/api/apps/install", body, ct)
	if rec.Code != http.StatusOK {
		t.Fatalf("install upload: %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doRequest(mux, http.MethodPost, "/api/apps/install/"+id+"/confirm", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("install confirm: %d body=%s", rec.Code, rec.Body.String())
	}
}

// ─── 测试用例 ──────────────────────────────────────────────────────────────

// TestStorageACL_ACLPathConfirm 验证 acl 路径安装后调用 grant-storage-acl、
// 不调 chown-app、且台账 StorageGrants 记录 acl 模式。
func TestStorageACL_ACLPathConfirm(t *testing.T) {
	mux, fe := setupLifecycleTest(t)
	withSharedFolders(t, map[string]bool{"/data/nas9/downloads": true})

	entries := appEntriesWithStorage(t, "nsacltest", "1.0.0", "/data/nas9/downloads")
	doInstallAndConfirm(t, mux, "nsacltest", entries)

	wantChown := "nas-app-provision.sh chown-app nsacltest /data/nas9/downloads"
	if indexOfCall(fe.calls, "grant-storage-acl nsacltest /data/nas9/downloads") < 0 {
		t.Errorf("confirm acl 路径应调用 grant-storage-acl, got: %v", fe.calls)
	}
	if indexOfCall(fe.calls, wantChown) >= 0 {
		t.Errorf("confirm acl 路径不应调用 chown-app, got: %v", fe.calls)
	}

	a, err := getInstalledApp(reg.db, "nsacltest")
	if err != nil || a == nil {
		t.Fatalf("getInstalledApp: %v", err)
	}
	wantJSON := `[{"path":"/data/nas9/downloads","mode":"acl"}]`
	if a.StorageGrants != wantJSON {
		t.Errorf("StorageGrants 应为 %q，got %q", wantJSON, a.StorageGrants)
	}
}

// TestStorageACL_ChownPathConfirm 验证非共享路径安装后调用 chown-app、
// 不调 grant-storage-acl、且台账 StorageGrants 记录 chown 模式。
func TestStorageACL_ChownPathConfirm(t *testing.T) {
	mux, fe := setupLifecycleTest(t)
	// 空 hits：/data/nas1/photos 不是共享文件夹
	withSharedFolders(t, map[string]bool{})

	doInstallAndConfirm(t, mux, "photos", appEntriesWithID("photos", "1.0.0"))

	if indexOfCall(fe.calls, "chown-app photos /data/nas1/photos") < 0 {
		t.Errorf("confirm chown 路径应调用 chown-app, got: %v", fe.calls)
	}
	if indexOfCall(fe.calls, "grant-storage-acl") >= 0 {
		t.Errorf("confirm chown 路径不应调用 grant-storage-acl, got: %v", fe.calls)
	}

	a, err := getInstalledApp(reg.db, "photos")
	if err != nil || a == nil {
		t.Fatalf("getInstalledApp: %v", err)
	}
	grants := decodeStorageGrants(a.StorageGrants)
	if len(grants) != 1 || grants[0].Mode != storageModeChown {
		t.Errorf("StorageGrants mode 应为 chown，got %v", grants)
	}
}

// TestStorageACL_LookupFailClosedOnConfirm 验证 lookup 返回 error 时 confirm
// 返回 500、不调 chown-app 也不调 grant-storage-acl、台账状态仍是 pending。
func TestStorageACL_LookupFailClosedOnConfirm(t *testing.T) {
	mux, fe := setupLifecycleTest(t)
	withSharedFolderLookupError(t, errors.New("db down"))

	// 先 upload（不触发 lookup）
	entries := appEntriesWithStorage(t, "nsacltest2", "1.0.0", "/data/nas9/downloads")
	tb, sig := buildSignedPackage(t, entries)
	body, ct := multipartInstallBody(t, tb, sig)
	rec := doRequest(mux, http.MethodPost, "/api/apps/install", body, ct)
	if rec.Code != http.StatusOK {
		t.Fatalf("install upload: %d body=%s", rec.Code, rec.Body.String())
	}

	// confirm 应失败
	rec = doRequest(mux, http.MethodPost, "/api/apps/install/nsacltest2/confirm", nil, "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("lookup 失败时 confirm 应返回 500，got %d body=%s", rec.Code, rec.Body.String())
	}

	if indexOfCall(fe.calls, "chown-app") >= 0 {
		t.Errorf("lookup 失败时不应调用 chown-app, got: %v", fe.calls)
	}
	if indexOfCall(fe.calls, "grant-storage-acl") >= 0 {
		t.Errorf("lookup 失败时不应调用 grant-storage-acl, got: %v", fe.calls)
	}

	a, err := getInstalledApp(reg.db, "nsacltest2")
	if err != nil || a == nil {
		t.Fatalf("getInstalledApp: %v", err)
	}
	if a.Status != statusPending {
		t.Errorf("lookup 失败后台账状态应仍为 pending，got %q", a.Status)
	}
}

// TestStorageACL_UpgradeDiff 验证升级后对「旧有新无」的 acl 路径调用
// revoke-storage-acl，对新路径调用 grant-storage-acl，台账收窄为新路径集合。
func TestStorageACL_UpgradeDiff(t *testing.T) {
	mux, fe := setupLifecycleTest(t)
	withSharedFolders(t, map[string]bool{
		"/data/nas9/downloads": true,
		"/data/nas9/media":     true,
	})

	// 安装旧版本（downloads + media 两条）
	oldEntries := appEntriesWithStorages(t, "nsacltest3", "1.0.0",
		[]string{"/data/nas9/downloads", "/data/nas9/media"})
	doInstallAndConfirm(t, mux, "nsacltest3", oldEntries)

	// 清空 calls，只关注升级产生的调用
	fe.mu.Lock()
	fe.calls = nil
	fe.mu.Unlock()

	// 升级新版本（只保留 downloads）
	newEntries := appEntriesWithStorage(t, "nsacltest3", "1.1.0", "/data/nas9/downloads")
	tb2, sig2 := buildSignedPackage(t, newEntries)
	body2, ct2 := multipartInstallBody(t, tb2, sig2)
	rec := doRequest(mux, http.MethodPost, "/api/apps/nsacltest3/upgrade", body2, ct2)
	if rec.Code != http.StatusOK {
		t.Fatalf("upgrade: %d body=%s", rec.Code, rec.Body.String())
	}

	if indexOfCall(fe.calls, "grant-storage-acl nsacltest3 /data/nas9/downloads") < 0 {
		t.Errorf("升级应对新路径调用 grant-storage-acl, got: %v", fe.calls)
	}
	if indexOfCall(fe.calls, "revoke-storage-acl nsacltest3 /data/nas9/media") < 0 {
		t.Errorf("升级应对旧有新无的路径调用 revoke-storage-acl, got: %v", fe.calls)
	}
	if indexOfCall(fe.calls, "revoke-storage-acl nsacltest3 /data/nas9/downloads") >= 0 {
		t.Errorf("升级不应对新路径调用 revoke-storage-acl, got: %v", fe.calls)
	}

	a, err := getInstalledApp(reg.db, "nsacltest3")
	if err != nil || a == nil {
		t.Fatalf("getInstalledApp: %v", err)
	}
	grants := decodeStorageGrants(a.StorageGrants)
	if len(grants) != 1 || grants[0].Path != "/data/nas9/downloads" || grants[0].Mode != storageModeACL {
		t.Errorf("升级后 StorageGrants 应收窄为 downloads-acl 单条，got %v", grants)
	}
}

// TestStorageACL_UpgradeRollbackRevokesOnlyNewACL 验证升级回滚时只撤销
// 「本次新授予且不在旧授权里」的 ACL，旧授权保留。
func TestStorageACL_UpgradeRollbackRevokesOnlyNewACL(t *testing.T) {
	mux, fe := setupLifecycleTest(t)
	withSharedFolders(t, map[string]bool{
		"/data/nas9/downloads": true,
		"/data/nas9/media":     true,
	})

	// 安装旧版本（只有 downloads）
	oldEntries := appEntriesWithStorage(t, "nsacltest4", "1.0.0", "/data/nas9/downloads")
	doInstallAndConfirm(t, mux, "nsacltest4", oldEntries)

	// 显式预置台账（确保 StorageGrants 只有 downloads）
	if err := updateInstalledAppStorageGrants(reg.db, "nsacltest4",
		`[{"path":"/data/nas9/downloads","mode":"acl"}]`); err != nil {
		t.Fatalf("updateInstalledAppStorageGrants: %v", err)
	}

	// 清空 calls
	fe.mu.Lock()
	fe.calls = nil
	fe.mu.Unlock()

	// 升级包含 downloads + media；注入 healthz 失败使其回滚
	fe.failers["CheckHealthz"] = fmt.Errorf("模拟 healthz 永不通过")
	restore := setUpgradeHealthzTimeoutForTest(t, 50*time.Millisecond)
	defer restore()

	newEntries := appEntriesWithStorages(t, "nsacltest4", "1.1.0",
		[]string{"/data/nas9/downloads", "/data/nas9/media"})
	tb2, sig2 := buildSignedPackage(t, newEntries)
	body2, ct2 := multipartInstallBody(t, tb2, sig2)
	rec := doRequest(mux, http.MethodPost, "/api/apps/nsacltest4/upgrade", body2, ct2)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("healthz 失败应触发回滚并返回 500，got %d body=%s", rec.Code, rec.Body.String())
	}

	// 本次新授予的 media 应被 revoke
	if indexOfCall(fe.calls, "revoke-storage-acl nsacltest4 /data/nas9/media") < 0 {
		t.Errorf("回滚应撤销本次新授予的 media ACL, got: %v", fe.calls)
	}
	// 旧授权 downloads 不应被 revoke
	if indexOfCall(fe.calls, "revoke-storage-acl nsacltest4 /data/nas9/downloads") >= 0 {
		t.Errorf("回滚不应撤销旧授权 downloads, got: %v", fe.calls)
	}

	// 台账 StorageGrants 仍是回滚前的值（只含 downloads）
	a, err := getInstalledApp(reg.db, "nsacltest4")
	if err != nil || a == nil {
		t.Fatalf("getInstalledApp: %v", err)
	}
	grants := decodeStorageGrants(a.StorageGrants)
	if len(grants) != 1 || grants[0].Path != "/data/nas9/downloads" {
		t.Errorf("回滚后 StorageGrants 应仍只含 downloads，got %v", grants)
	}
}

// TestStorageACL_DeleteOrdering 验证卸载顺序：revoke-storage-acl 下标
// < nas-app-provision.sh remove 下标 < userdel 下标。
func TestStorageACL_DeleteOrdering(t *testing.T) {
	mux, fe := setupLifecycleTest(t)
	withSharedFolders(t, map[string]bool{"/data/nas9/downloads": true})

	entries := appEntriesWithStorage(t, "nsacltest5", "1.0.0", "/data/nas9/downloads")
	doInstallAndConfirm(t, mux, "nsacltest5", entries)

	// 清空 calls，只看 DELETE 产生的调用
	fe.mu.Lock()
	fe.calls = nil
	fe.mu.Unlock()

	// keepData=true：跳过基座服务 Deprovision（本测试未初始化 base 包，
	// 与既有 TestDelete_RemovesUserUnitAndPortButKeepsStoragePaths 同法）
	rec := doRequest(mux, http.MethodDelete, "/api/apps/nsacltest5",
		bytes.NewBufferString(`{"keepData":true}`), "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE: %d body=%s", rec.Code, rec.Body.String())
	}

	idxRevoke := indexOfCall(fe.calls, "revoke-storage-acl nsacltest5 /data/nas9/downloads")
	idxRemove := indexOfCall(fe.calls, "nas-app-provision.sh remove nsacltest5")
	idxUserdel := indexOfCall(fe.calls, "userdel nasapp-nsacltest5")

	if idxRevoke < 0 {
		t.Fatalf("DELETE 应调用 revoke-storage-acl, got: %v", fe.calls)
	}
	if idxRemove < 0 {
		t.Fatalf("DELETE 应调用 nas-app-provision.sh remove, got: %v", fe.calls)
	}
	if idxUserdel < 0 {
		t.Fatalf("DELETE 应调用 userdel, got: %v", fe.calls)
	}
	if !(idxRevoke < idxRemove) {
		t.Errorf("revoke-storage-acl(%d) 应在 remove(%d) 之前", idxRevoke, idxRemove)
	}
	if !(idxRemove < idxUserdel) {
		t.Errorf("remove(%d) 应在 userdel(%d) 之前", idxRemove, idxUserdel)
	}
}

// TestStorageACL_DeleteChownModeNoRevoke 验证 chown 模式应用卸载时
// 不调用 revoke-storage-acl。
func TestStorageACL_DeleteChownModeNoRevoke(t *testing.T) {
	mux, fe := setupLifecycleTest(t)
	// 空 hits → chown 模式
	withSharedFolders(t, map[string]bool{})

	doInstallAndConfirm(t, mux, "photos", appEntriesWithID("photos", "1.0.0"))

	fe.mu.Lock()
	fe.calls = nil
	fe.mu.Unlock()

	// keepData=true：同 TestStorageACL_DeleteOrdering，跳过未初始化 base 的 deprovision
	rec := doRequest(mux, http.MethodDelete, "/api/apps/photos",
		bytes.NewBufferString(`{"keepData":true}`), "application/json")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE: %d body=%s", rec.Code, rec.Body.String())
	}
	if indexOfCall(fe.calls, "revoke-storage-acl") >= 0 {
		t.Errorf("chown 模式卸载不应调用 revoke-storage-acl, got: %v", fe.calls)
	}
}

// TestStorageACL_OldDBCompat 验证旧版 installed 表（无 storage_grants_json 列）
// 经 openAppsDB 迁移后正常读写，StorageGrants 字段为空串。
func TestStorageACL_OldDBCompat(t *testing.T) {
	dir := t.TempDir()
	// 预建旧版 schema（不含 storage_grants_json）
	db, err := common.OpenSQLite(dir + "/apps.db")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	oldSchema := `CREATE TABLE IF NOT EXISTS installed (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL DEFAULT '',
		version TEXT NOT NULL DEFAULT '',
		spec TEXT NOT NULL DEFAULT '',
		port INTEGER NOT NULL DEFAULT 0,
		unit TEXT NOT NULL DEFAULT '',
		secret TEXT NOT NULL DEFAULT '',
		healthz TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT '',
		installed_at TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT ''
	)`
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatalf("建旧表: %v", err)
	}
	now := time.Now().Format(time.RFC3339)
	_, err = db.Exec(`INSERT INTO installed
		(id, name, version, spec, port, unit, secret, healthz, status, installed_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"oldapp", "旧应用", "0.9.0", "1.0", 18099,
		"nas-app-oldapp.service", "s3cr3t", "/healthz",
		statusInstalled, now, now)
	if err != nil {
		t.Fatalf("插入旧行: %v", err)
	}
	db.Close()

	// openAppsDB 应成功（ALTER TABLE ADD COLUMN 对已有列是幂等的）
	newDB, err := openAppsDB(dir)
	if err != nil {
		t.Fatalf("openAppsDB 对旧 schema 应成功，got: %v", err)
	}
	defer newDB.Close()

	a, err := getInstalledApp(newDB, "oldapp")
	if err != nil {
		t.Fatalf("getInstalledApp: %v", err)
	}
	if a == nil {
		t.Fatal("旧行迁移后应能查到，got nil")
	}
	if a.Version != "0.9.0" {
		t.Errorf("Version 应为 0.9.0，got %q", a.Version)
	}
	if a.StorageGrants != "" {
		t.Errorf("旧行迁移后 StorageGrants 应为空串，got %q", a.StorageGrants)
	}

	// 验证 JSON 中 storage_grants_json 字段有效（encode/decode 往返）
	grant := `[{"path":"/data/nas9/downloads","mode":"acl"}]`
	if err := updateInstalledAppStorageGrants(newDB, "oldapp", grant); err != nil {
		t.Fatalf("updateInstalledAppStorageGrants: %v", err)
	}
	a2, err := getInstalledApp(newDB, "oldapp")
	if err != nil || a2 == nil {
		t.Fatalf("getInstalledApp after update: %v", err)
	}
	if a2.StorageGrants != grant {
		t.Errorf("StorageGrants 应为 %q，got %q", grant, a2.StorageGrants)
	}

	// 确认 JSON 可解码
	grants := decodeStorageGrants(a2.StorageGrants)
	if len(grants) != 1 || grants[0].Mode != storageModeACL {
		t.Errorf("解码后应含一条 acl 授权，got %v", grants)
	}
}
