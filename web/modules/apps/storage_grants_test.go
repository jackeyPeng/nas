package apps

import (
	"errors"
	"strings"
	"testing"

	"nas-panel/modules/diskmgmt"
)

// withLookupSharedFolder 临时替换 lookupSharedFolderFn，t.Cleanup 恢复原值。
// hits 为 path->true 表示该路径是共享文件夹；不在 map 中的路径返回 false, nil。
func withLookupSharedFolder(t *testing.T, hits map[string]bool) {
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

// withLookupSharedFolderError 临时替换 lookupSharedFolderFn 使其始终返回 err。
func withLookupSharedFolderError(t *testing.T, err error) {
	t.Helper()
	orig := lookupSharedFolderFn
	lookupSharedFolderFn = func(p string) (diskmgmt.FolderMeta, bool, error) {
		return diskmgmt.FolderMeta{}, false, err
	}
	t.Cleanup(func() { lookupSharedFolderFn = orig })
}

// TestResolveStorageGrants_MixedModes 验证命中与未命中各自返回正确模式，且顺序与入参一致。
func TestResolveStorageGrants_MixedModes(t *testing.T) {
	withLookupSharedFolder(t, map[string]bool{"/data/nas9/downloads": true})

	grants, err := resolveStorageGrants([]string{"/data/nas9/downloads", "/data/nas1/photos"})
	if err != nil {
		t.Fatalf("resolveStorageGrants 不应报错: %v", err)
	}
	if len(grants) != 2 {
		t.Fatalf("应返回 2 条，got %d", len(grants))
	}
	if grants[0].Path != "/data/nas9/downloads" || grants[0].Mode != storageModeACL {
		t.Errorf("第 0 条应为 acl: %+v", grants[0])
	}
	if grants[1].Path != "/data/nas1/photos" || grants[1].Mode != storageModeChown {
		t.Errorf("第 1 条应为 chown: %+v", grants[1])
	}
}

// TestResolveStorageGrants_LookupError 验证 lookup 返回 error 时 fail-closed。
func TestResolveStorageGrants_LookupError(t *testing.T) {
	withLookupSharedFolderError(t, errors.New("db down"))

	grants, err := resolveStorageGrants([]string{"/data/nas9/downloads"})
	if err == nil {
		t.Fatal("lookup 失败时应返回 error")
	}
	if grants != nil {
		t.Fatalf("lookup 失败时 grants 应为 nil，got %v", grants)
	}
	if !strings.Contains(err.Error(), "查询共享文件夹失败") {
		t.Errorf("错误信息应包含'查询共享文件夹失败'，got: %v", err)
	}
}

// TestResolveStorageGrants_Empty 验证空路径列表返回空 slice 且无错误。
func TestResolveStorageGrants_Empty(t *testing.T) {
	withLookupSharedFolder(t, map[string]bool{})
	grants, err := resolveStorageGrants(nil)
	if err != nil {
		t.Fatalf("空路径列表不应报错: %v", err)
	}
	if len(grants) != 0 {
		t.Fatalf("空路径列表应返回空 slice，got %v", grants)
	}
}

// TestEncodeDecodeStorageGrants_RoundTrip 验证 encode→decode 往返一致。
func TestEncodeDecodeStorageGrants_RoundTrip(t *testing.T) {
	input := []storageGrant{
		{Path: "/data/nas9/downloads", Mode: storageModeACL},
		{Path: "/data/nas1/photos", Mode: storageModeChown},
	}
	encoded := encodeStorageGrants(input)
	if encoded == "" {
		t.Fatal("非空列表编码结果不应为空串")
	}
	decoded := decodeStorageGrants(encoded)
	if len(decoded) != len(input) {
		t.Fatalf("解码后长度应为 %d，got %d", len(input), len(decoded))
	}
	for i, g := range decoded {
		if g.Path != input[i].Path || g.Mode != input[i].Mode {
			t.Errorf("第 %d 条不一致: got %+v want %+v", i, g, input[i])
		}
	}
}

// TestEncodeDecodeStorageGrants_EmptyAndInvalid 验证边界情况。
func TestEncodeDecodeStorageGrants_EmptyAndInvalid(t *testing.T) {
	// 空/nil slice 编码为 ""
	if s := encodeStorageGrants(nil); s != "" {
		t.Errorf("nil slice 应编码为空串，got %q", s)
	}
	if s := encodeStorageGrants([]storageGrant{}); s != "" {
		t.Errorf("空 slice 应编码为空串，got %q", s)
	}
	// 空串解码为 nil
	if g := decodeStorageGrants(""); g != nil {
		t.Errorf("空串解码应返回 nil，got %v", g)
	}
	// 非法 JSON 解码为 nil
	if g := decodeStorageGrants("{not json}"); g != nil {
		t.Errorf("非法 JSON 解码应返回 nil，got %v", g)
	}
}

// TestApplyStorageGrant_ACLMode 验证 acl 模式调用 GrantStorageACL 且不调 ChownApp。
func TestApplyStorageGrant_ACLMode(t *testing.T) {
	fe := newFakeExecutor()
	g := storageGrant{Path: "/data/nas9/downloads", Mode: storageModeACL}
	if err := applyStorageGrant(fe, "photos", g); err != nil {
		t.Fatalf("applyStorageGrant acl: %v", err)
	}
	wantGrant := "nas-app-provision.sh grant-storage-acl photos /data/nas9/downloads"
	found := false
	for _, c := range fe.calls {
		if c == wantGrant {
			found = true
		}
		if strings.Contains(c, "chown-app") {
			t.Errorf("acl 模式不应调用 chown-app，got: %s", c)
		}
	}
	if !found {
		t.Errorf("acl 模式应调用 grant-storage-acl，got: %v", fe.calls)
	}
}

// TestApplyStorageGrant_ChownMode 验证 chown 模式调用 ChownApp 且不调 GrantStorageACL。
func TestApplyStorageGrant_ChownMode(t *testing.T) {
	// 临时替换 ensureDirFn 为空操作
	origEnsure := ensureDirFn
	ensureDirFn = func(string) error { return nil }
	t.Cleanup(func() { ensureDirFn = origEnsure })

	fe := newFakeExecutor()
	g := storageGrant{Path: "/data/nas1/photos", Mode: storageModeChown}
	if err := applyStorageGrant(fe, "photos", g); err != nil {
		t.Fatalf("applyStorageGrant chown: %v", err)
	}
	wantChown := "nas-app-provision.sh chown-app photos /data/nas1/photos"
	found := false
	for _, c := range fe.calls {
		if c == wantChown {
			found = true
		}
		if strings.Contains(c, "grant-storage-acl") {
			t.Errorf("chown 模式不应调用 grant-storage-acl，got: %s", c)
		}
	}
	if !found {
		t.Errorf("chown 模式应调用 chown-app，got: %v", fe.calls)
	}
}

// TestApplyStorageGrant_RevokeRecorded 验证 fakeExecutor 能正确记录 revoke-storage-acl。
func TestApplyStorageGrant_RevokeRecorded(t *testing.T) {
	fe := newFakeExecutor()
	if err := fe.RevokeStorageACL("photos", "/data/nas9/downloads"); err != nil {
		t.Fatalf("RevokeStorageACL: %v", err)
	}
	want := "nas-app-provision.sh revoke-storage-acl photos /data/nas9/downloads"
	found := false
	for _, c := range fe.calls {
		if c == want {
			found = true
		}
	}
	if !found {
		t.Errorf("RevokeStorageACL 应记录 %q，got: %v", want, fe.calls)
	}
}
