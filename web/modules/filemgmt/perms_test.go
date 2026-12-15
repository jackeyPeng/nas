package filemgmt

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
)

// ---------------------------------------------------------------------------
// parseMode
// ---------------------------------------------------------------------------

func TestParseMode(t *testing.T) {
	cases := []struct {
		in      string
		want    os.FileMode
		wantErr bool
	}{
		{"0644", 0644, false},
		{"755", 0755, false},
		{"0755", 0755, false},
		{"0777", 0777, false},
		{"9999", 0, true},
		{"rwx", 0, true},
		{"1755", 0, true}, // setuid 位不放行,>0777
		{"2755", 0, true}, // setgid 位不放行(Task 13 复审补)
		{"4644", 0, true}, // 混合特殊位不放行
		{"+644", 0, true}, // 前导 + 号
		{" 644", 0, true}, // 前导空格
		{"-644", 0, true}, // 负号
		{"644 ", 0, true}, // 尾随空格
		{"", 0, true},
		{"06440", 0, true}, // 5 位数
	}
	for _, c := range cases {
		got, err := parseMode(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("parseMode(%q) 应报错, got %v", c.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parseMode(%q) 应成功, got err=%v", c.in, err)
		}
		if got != c.want {
			t.Fatalf("parseMode(%q)=%o, want %o", c.in, got, c.want)
		}
	}
}

// ---------------------------------------------------------------------------
// resolveOwnerGroup
// ---------------------------------------------------------------------------

func TestResolveOwnerGroupKnownUser(t *testing.T) {
	root := setupFakePool(t)
	target := filepath.Join(root, "public", "owned.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	info, err := os.Lstat(target)
	if err != nil {
		t.Fatalf("Lstat 失败: %v", err)
	}
	owner, group := resolveOwnerGroup(info)
	if owner == "" {
		t.Fatalf("owner 不应为空")
	}
	if group == "" {
		t.Fatalf("group 不应为空")
	}
	// 当前进程 euid 对应的 owner 必须能解析出非空字符串(用户名或数字回退都算非空)。
	stat := info.Sys().(*syscall.Stat_t)
	if int(stat.Uid) != os.Geteuid() {
		t.Fatalf("测试环境假设:新建文件 uid 应等于当前进程 euid, got uid=%d euid=%d", stat.Uid, os.Geteuid())
	}
}

// ---------------------------------------------------------------------------
// handleStat
// ---------------------------------------------------------------------------

func statReq(path string) *http.Request {
	return httptest.NewRequest("GET", "/api/files/stat?path="+path, nil)
}

func TestHandleStatFile(t *testing.T) {
	root := setupFakePool(t)
	target := filepath.Join(root, "public", "f.txt")
	if err := os.WriteFile(target, []byte("hello"), 0640); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	rec := httptest.NewRecorder()
	handleStat(rec, statReq("public/f.txt"))
	if rec.Code != http.StatusOK {
		t.Fatalf("stat 文件应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非 JSON: %v", err)
	}
	info, err := os.Lstat(target)
	if err != nil {
		t.Fatalf("Lstat 失败: %v", err)
	}
	// Task 13 复审 Minor:独立断言(不与实现共用格式化公式)——0640 文件
	// mode 应为字符串八进制 "0640",mode_text 为符号位 "-rw-r-----"。
	if resp["mode"] != "0640" {
		t.Fatalf(`mode=%v want "0640"`, resp["mode"])
	}
	if resp["mode_text"] != "-rw-r-----" {
		t.Fatalf(`mode_text=%v want "-rw-r-----"`, resp["mode_text"])
	}
	if resp["recursive_possible"] != false {
		t.Fatalf("文件 recursive_possible 应为 false, got %v", resp["recursive_possible"])
	}
	// owner/group 独立对照:测试文件由本进程创建,uid/gid 即运行者。
	wantOwner, wantGroup := resolveOwnerGroup(info)
	if u, err := user.LookupId(strconv.Itoa(os.Geteuid())); err == nil && resp["owner"] != u.Username {
		t.Fatalf("owner=%v want %v(运行者)", resp["owner"], u.Username)
	}
	if resp["owner"] != wantOwner {
		t.Fatalf("owner=%v want %v", resp["owner"], wantOwner)
	}
	if resp["group"] != wantGroup {
		t.Fatalf("group=%v want %v", resp["group"], wantGroup)
	}
}

func TestHandleStatDirRecursivePossibleTrue(t *testing.T) {
	root := setupFakePool(t)
	os.MkdirAll(filepath.Join(root, "public", "subdir"), 0755)
	rec := httptest.NewRecorder()
	handleStat(rec, statReq("public/subdir"))
	if rec.Code != http.StatusOK {
		t.Fatalf("stat 目录应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["recursive_possible"] != true {
		t.Fatalf("目录 recursive_possible 应为 true, got %v", resp["recursive_possible"])
	}
}

func TestHandleStatSymlinkReportsSelf(t *testing.T) {
	root := setupFakePool(t)
	target := filepath.Join(root, "public", "real.txt")
	os.WriteFile(target, []byte("x"), 0600)
	link := filepath.Join(root, "public", "lnk")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("建符号链接失败: %v", err)
	}
	lstatInfo, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("Lstat 失败: %v", err)
	}
	rec := httptest.NewRecorder()
	handleStat(rec, statReq("public/lnk"))
	if rec.Code != http.StatusOK {
		t.Fatalf("stat 符号链接应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &resp)
	wantMode := "0" + strconv.FormatInt(int64(lstatInfo.Mode().Perm()), 8)
	if resp["mode"] != wantMode {
		t.Fatalf("符号链接 mode 应是链接自身的 mode=%v, got %v", wantMode, resp["mode"])
	}
	if resp["recursive_possible"] != false {
		t.Fatalf("符号链接 recursive_possible 应为 false, got %v", resp["recursive_possible"])
	}
}

func TestHandleStatNotFound(t *testing.T) {
	setupFakePool(t)
	rec := httptest.NewRecorder()
	handleStat(rec, statReq("public/nope.txt"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在应 404, got %d", rec.Code)
	}
}

func TestHandleStatPoolRootAllowed(t *testing.T) {
	setupFakePool(t)
	rec := httptest.NewRecorder()
	handleStat(rec, statReq(""))
	if rec.Code != http.StatusOK {
		t.Fatalf("池根 stat 应放行 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["recursive_possible"] != true {
		t.Fatalf("池根是目录, recursive_possible 应为 true, got %v", resp["recursive_possible"])
	}
}

// ---------------------------------------------------------------------------
// handleChmod
// ---------------------------------------------------------------------------

func chmodReq(body interface{}) *http.Request {
	b, _ := json.Marshal(body)
	return httptest.NewRequest("POST", "/api/files/chmod", bytes.NewReader(b))
}

func TestHandleChmodSingleFile(t *testing.T) {
	root := setupFakePool(t)
	target := filepath.Join(root, "public", "f.txt")
	os.WriteFile(target, []byte("x"), 0644)
	rec := httptest.NewRecorder()
	handleChmod(rec, chmodReq(map[string]interface{}{"path": "public/f.txt", "mode": "0600", "recursive": false}))
	if rec.Code != http.StatusOK {
		t.Fatalf("chmod 应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("Stat 失败: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode=%o want 0600", info.Mode().Perm())
	}
}

func TestHandleChmodRecursiveSubtree(t *testing.T) {
	root := setupFakePool(t)
	dir := filepath.Join(root, "public", "tree")
	os.MkdirAll(filepath.Join(dir, "sub"), 0755)
	f1 := filepath.Join(dir, "a.txt")
	f2 := filepath.Join(dir, "sub", "b.txt")
	os.WriteFile(f1, []byte("x"), 0644)
	os.WriteFile(f2, []byte("y"), 0644)

	rec := httptest.NewRecorder()
	handleChmod(rec, chmodReq(map[string]interface{}{"path": "public/tree", "mode": "0700", "recursive": true}))
	if rec.Code != http.StatusOK {
		t.Fatalf("recursive chmod 应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	for _, p := range []string{dir, filepath.Join(dir, "sub"), f1, f2} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("Stat(%s) 失败: %v", p, err)
		}
		if info.Mode().Perm() != 0700 {
			t.Fatalf("%s mode=%o want 0700", p, info.Mode().Perm())
		}
	}
}

func TestHandleChmodRecursiveSkipsSymlinkTarget(t *testing.T) {
	root := setupFakePool(t)
	dir := filepath.Join(root, "public", "tree2")
	os.MkdirAll(dir, 0755)
	realFile := filepath.Join(root, "public", "realtarget.txt")
	os.WriteFile(realFile, []byte("x"), 0644)
	link := filepath.Join(dir, "lnk")
	if err := os.Symlink(realFile, link); err != nil {
		t.Fatalf("建符号链接失败: %v", err)
	}

	rec := httptest.NewRecorder()
	handleChmod(rec, chmodReq(map[string]interface{}{"path": "public/tree2", "mode": "0777", "recursive": true}))
	if rec.Code != http.StatusOK {
		t.Fatalf("recursive chmod 应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	// 链接目标的 mode 必须保持原值(0644),递归时跳过符号链接。
	info, err := os.Stat(realFile)
	if err != nil {
		t.Fatalf("Stat(realFile) 失败: %v", err)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("符号链接目标 mode 被意外修改: got %o want 0644", info.Mode().Perm())
	}
	// 目录本身应被 chmod。
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("Stat(dir) 失败: %v", err)
	}
	if dirInfo.Mode().Perm() != 0777 {
		t.Fatalf("目录 mode=%o want 0777", dirInfo.Mode().Perm())
	}
}

func TestHandleChmodSymlinkNonRecursiveRejected(t *testing.T) {
	root := setupFakePool(t)
	realFile := filepath.Join(root, "public", "realtarget2.txt")
	os.WriteFile(realFile, []byte("x"), 0644)
	link := filepath.Join(root, "public", "lnk2")
	os.Symlink(realFile, link)

	rec := httptest.NewRecorder()
	handleChmod(rec, chmodReq(map[string]interface{}{"path": "public/lnk2", "mode": "0600", "recursive": false}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非递归 chmod 符号链接应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleChmodPoolRootRejected(t *testing.T) {
	setupFakePool(t)
	rec := httptest.NewRecorder()
	handleChmod(rec, chmodReq(map[string]interface{}{"path": "", "mode": "0755", "recursive": false}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("池根 chmod 应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleChmodInvalidMode(t *testing.T) {
	root := setupFakePool(t)
	os.WriteFile(filepath.Join(root, "public", "f2.txt"), []byte("x"), 0644)
	rec := httptest.NewRecorder()
	handleChmod(rec, chmodReq(map[string]interface{}{"path": "public/f2.txt", "mode": "9999", "recursive": false}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 mode 应 400, got %d", rec.Code)
	}
}

func TestHandleChmodRejectsGet(t *testing.T) {
	setupFakePool(t)
	req := httptest.NewRequest("GET", "/api/files/chmod", nil)
	rec := httptest.NewRecorder()
	handleChmod(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET 应 405, got %d", rec.Code)
	}
}

func TestHandleChmodRecursiveOnFileRejected(t *testing.T) {
	root := setupFakePool(t)
	os.WriteFile(filepath.Join(root, "public", "f3.txt"), []byte("x"), 0644)
	rec := httptest.NewRecorder()
	handleChmod(rec, chmodReq(map[string]interface{}{"path": "public/f3.txt", "mode": "0700", "recursive": true}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("recursive=true 对文件应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleChmodNotFound(t *testing.T) {
	setupFakePool(t)
	rec := httptest.NewRecorder()
	handleChmod(rec, chmodReq(map[string]interface{}{"path": "public/nope.txt", "mode": "0644", "recursive": false}))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在应 404, got %d", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// handleChown
// ---------------------------------------------------------------------------

func chownReq(body interface{}) *http.Request {
	b, _ := json.Marshal(body)
	return httptest.NewRequest("POST", "/api/files/chown", bytes.NewReader(b))
}

func TestHandleChownUnknownUserRejected(t *testing.T) {
	root := setupFakePool(t)
	os.WriteFile(filepath.Join(root, "public", "f.txt"), []byte("x"), 0644)
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/f.txt", "owner": "nonexistent-user-xyz-123", "group": "", "recursive": false}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("不存在用户应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleChownUnknownGroupRejected(t *testing.T) {
	root := setupFakePool(t)
	os.WriteFile(filepath.Join(root, "public", "f.txt"), []byte("x"), 0644)
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/f.txt", "owner": "", "group": "nonexistent-group-xyz-123", "recursive": false}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("不存在组应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleChownBothEmptyRejected(t *testing.T) {
	root := setupFakePool(t)
	os.WriteFile(filepath.Join(root, "public", "f.txt"), []byte("x"), 0644)
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/f.txt", "owner": "", "group": "", "recursive": false}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("owner/group 全空应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleChownPoolRootRejected(t *testing.T) {
	setupFakePool(t)
	currentUser, _ := currentUsernameForTest()
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "", "owner": currentUser, "group": "", "recursive": false}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("池根 chown 应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleChownRejectsGet(t *testing.T) {
	setupFakePool(t)
	req := httptest.NewRequest("GET", "/api/files/chown", nil)
	rec := httptest.NewRecorder()
	handleChown(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET 应 405, got %d", rec.Code)
	}
}

func TestHandleChownNotFound(t *testing.T) {
	setupFakePool(t)
	currentUser, _ := currentUsernameForTest()
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/nope.txt", "owner": currentUser, "group": "", "recursive": false}))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在应 404, got %d", rec.Code)
	}
}

func TestHandleChownRecursiveOnFileRejected(t *testing.T) {
	root := setupFakePool(t)
	os.WriteFile(filepath.Join(root, "public", "f4.txt"), []byte("x"), 0644)
	currentUser, _ := currentUsernameForTest()
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/f4.txt", "owner": currentUser, "group": "", "recursive": true}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("recursive=true 对文件应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

// currentUsernameForTest 返回当前进程 euid 对应的用户名,供需要"合法用户名"的
// 测试用例使用(校验分支测试不依赖 root,但仍需传一个 user.Lookup 能成功的名字)。
// Task 13 复审 Minor:仅测试用辅助从生产文件 perms.go 移入本测试文件。
func lookupCurrentUsername() (string, error) {
	u, err := user.LookupId(strconv.Itoa(os.Geteuid()))
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// lookupUIDByName 返回系统用户名对应的数字 uid,供测试断言 chown 生效使用。
func lookupUIDByName(name string) (int, error) {
	u, err := user.Lookup(name)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(u.Uid)
}

func currentUsernameForTest() (string, error) {
	return lookupCurrentUsername()
}

// --- root-gated 测试:只有 euid==0 时断言 chown/chmod 的系统调用生效 ---

func TestHandleChownSingleFileRootOnly(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("非 root 环境: chown 系统调用会 EPERM,跳过生效断言(生产同构机验收必测)")
	}
	root := setupFakePool(t)
	target := filepath.Join(root, "public", "f5.txt")
	os.WriteFile(target, []byte("x"), 0644)
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/f5.txt", "owner": "nobody", "group": "", "recursive": false}))
	if rec.Code != http.StatusOK {
		t.Fatalf("chown 应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	info, err := os.Lstat(target)
	if err != nil {
		t.Fatalf("Lstat 失败: %v", err)
	}
	stat := info.Sys().(*syscall.Stat_t)
	u, _ := lookupUIDByName("nobody")
	if int(stat.Uid) != u {
		t.Fatalf("owner 未生效: uid=%d want=%d", stat.Uid, u)
	}
}

func TestHandleChownRecursiveLchownSemanticsRootOnly(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("非 root 环境: chown 系统调用会 EPERM,跳过生效断言(生产同构机验收必测)")
	}
	root := setupFakePool(t)
	dir := filepath.Join(root, "public", "tree3")
	os.MkdirAll(dir, 0755)
	realFile := filepath.Join(root, "public", "realtarget3.txt")
	os.WriteFile(realFile, []byte("x"), 0644)
	link := filepath.Join(dir, "lnk3")
	os.Symlink(realFile, link)

	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/tree3", "owner": "nobody", "group": "", "recursive": true}))
	if rec.Code != http.StatusOK {
		t.Fatalf("recursive chown 应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	linkInfo, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("Lstat(link) 失败: %v", err)
	}
	linkStat := linkInfo.Sys().(*syscall.Stat_t)
	nobodyUID, _ := lookupUIDByName("nobody")
	if int(linkStat.Uid) != nobodyUID {
		t.Fatalf("链接本身 owner 未变: uid=%d want=%d", linkStat.Uid, nobodyUID)
	}
	// 目标文件 owner 不应被改变(Lchown 不跟随链接)。
	targetInfo, err := os.Lstat(realFile)
	if err != nil {
		t.Fatalf("Lstat(target) 失败: %v", err)
	}
	targetStat := targetInfo.Sys().(*syscall.Stat_t)
	if int(targetStat.Uid) == nobodyUID {
		t.Fatalf("链接目标 owner 被意外修改为 nobody,应保持原值")
	}
}

// Task 13 复审 Minor:非 root 也能覆盖 chown 成功路径——Linux 允许文件属主
// chown 到自身现有 uid/gid(同值无变化),借此验证 handler 的 Lookup→Chown/Lchown
// 分支选择逻辑本身,不等 root 环境。
func TestHandleChownToSelfSucceedsNonRoot(t *testing.T) {
	root := setupFakePool(t)
	target := filepath.Join(root, "public", "selfown.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	currentUser, err := lookupCurrentUsername()
	if err != nil {
		t.Skipf("无法解析当前用户名: %v", err)
	}
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/selfown.txt", "owner": currentUser, "group": "", "recursive": false}))
	if rec.Code != http.StatusOK {
		t.Fatalf("chown 到自身 uid(同值)应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	// 文件仍可读且属主不变
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("文件应仍在: %v", err)
	}
	owner, _ := resolveOwnerGroup(info)
	if owner != currentUser {
		t.Fatalf("owner=%s want %s", owner, currentUser)
	}
}

func TestHandleChownSymlinkToSelfLchownNonRoot(t *testing.T) {
	root := setupFakePool(t)
	target := filepath.Join(root, "public", "real.txt")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
	link := filepath.Join(root, "public", "selflnk")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("建链接失败: %v", err)
	}
	currentUser, err := lookupCurrentUsername()
	if err != nil {
		t.Skipf("无法解析当前用户名: %v", err)
	}
	rec := httptest.NewRecorder()
	handleChown(rec, chownReq(map[string]interface{}{"path": "public/selflnk", "owner": currentUser, "group": "", "recursive": false}))
	if rec.Code != http.StatusOK {
		t.Fatalf("符号链接 chown(Lchown 同值)应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	// 链接本身仍是符号链接(Lchown 不解引用)
	fi, err := os.Lstat(link)
	isLink := err == nil && (fi.Mode()&os.ModeSymlink != 0)
	if !isLink {
		t.Fatalf("目标应仍是符号链接: err=%v", err)
	}
}

// ---------------------------------------------------------------------------
// handleFixHomePerms
// ---------------------------------------------------------------------------

func fixHomeReq(body interface{}) *http.Request {
	b, _ := json.Marshal(body)
	return httptest.NewRequest("POST", "/api/files/fix-home-perms", bytes.NewReader(b))
}

// setupFakeHome 在池根下建 <username> 目录(username=当前运行者,保证
// user.Lookup(username) 在测试环境必然成功),内容:子目录 + 文件 + 符号链接,
// 权限全部故意打乱为 0777/0755 混合。返回 home 绝对路径与链接目标绝对路径
// (用于断言链接目标 mode 不受影响)。
func setupFakeHome(t *testing.T, root, username string) (home, linkTarget string) {
	t.Helper()
	home = filepath.Join(root, username)
	if err := os.MkdirAll(filepath.Join(home, "sub"), 0777); err != nil {
		t.Fatalf("建 home/sub 失败: %v", err)
	}
	if err := os.Chmod(home, 0777); err != nil {
		t.Fatalf("chmod home 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "a.txt"), []byte("x"), 0755); err != nil {
		t.Fatalf("写 a.txt 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "sub", "b.txt"), []byte("y"), 0777); err != nil {
		t.Fatalf("写 sub/b.txt 失败: %v", err)
	}
	// 符号链接目标放在池根下的 public,独立于 home 子树,打乱其 mode 为 0755,
	// 用来断言 Walk 不跟随符号链接、不改目标 mode。
	linkTarget = filepath.Join(root, "public", "home-link-target.txt")
	if err := os.MkdirAll(filepath.Join(root, "public"), 0755); err != nil {
		t.Fatalf("建 public 失败: %v", err)
	}
	if err := os.WriteFile(linkTarget, []byte("z"), 0755); err != nil {
		t.Fatalf("写链接目标失败: %v", err)
	}
	if err := os.Symlink(linkTarget, filepath.Join(home, "lnk")); err != nil {
		t.Fatalf("建符号链接失败: %v", err)
	}
	return home, linkTarget
}

func TestHandleFixHomePermsRecursiveChmod(t *testing.T) {
	root := setupFakePool(t)
	username, err := lookupCurrentUsername()
	if err != nil {
		t.Skipf("无法解析当前用户名: %v", err)
	}
	home, linkTarget := setupFakeHome(t, root, username)

	rec := httptest.NewRecorder()
	handleFixHomePerms(rec, fixHomeReq(map[string]interface{}{"username": username}))
	if rec.Code != http.StatusOK {
		t.Fatalf("fix-home-perms 应 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	for _, p := range []string{home, filepath.Join(home, "sub"), filepath.Join(home, "a.txt"), filepath.Join(home, "sub", "b.txt")} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("Stat(%s) 失败: %v", p, err)
		}
		if info.Mode().Perm() != 0700 {
			t.Fatalf("%s mode=%o want 0700", p, info.Mode().Perm())
		}
	}

	// 符号链接目标的 mode 必须保持原值(0755),Walk 不跟随符号链接。
	targetInfo, err := os.Stat(linkTarget)
	if err != nil {
		t.Fatalf("Stat(linkTarget) 失败: %v", err)
	}
	if targetInfo.Mode().Perm() != 0755 {
		t.Fatalf("符号链接目标 mode 被意外修改: got %o want 0755", targetInfo.Mode().Perm())
	}
}

// root-gated:chown 生效断言。非 root 环境 skip(生产同构机验收必测),
// 与 Task 13 的 TestHandleChownSingleFileRootOnly 同款模式。
func TestHandleFixHomePermsChownRootOnly(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("非 root 环境: chown 系统调用会 EPERM,跳过生效断言(生产同构机验收必测)")
	}
	root := setupFakePool(t)
	username, err := lookupCurrentUsername()
	if err != nil {
		t.Skipf("无法解析当前用户名: %v", err)
	}
	home, _ := setupFakeHome(t, root, username)

	rec := httptest.NewRecorder()
	handleFixHomePerms(rec, fixHomeReq(map[string]interface{}{"username": username}))
	if rec.Code != http.StatusOK {
		t.Fatalf("fix-home-perms 应 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	wantUID, err := lookupUIDByName(username)
	if err != nil {
		t.Fatalf("lookupUIDByName 失败: %v", err)
	}
	u, err := user.Lookup(username)
	if err != nil {
		t.Fatalf("user.Lookup 失败: %v", err)
	}
	wantGID := -1
	if g, gerr := user.LookupGroup(username); gerr == nil {
		wantGID, _ = strconv.Atoi(g.Gid)
	} else {
		wantGID, _ = strconv.Atoi(u.Gid)
	}

	for _, p := range []string{home, filepath.Join(home, "sub"), filepath.Join(home, "a.txt"), filepath.Join(home, "sub", "b.txt")} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("Stat(%s) 失败: %v", p, err)
		}
		stat := info.Sys().(*syscall.Stat_t)
		if int(stat.Uid) != wantUID {
			t.Fatalf("%s uid=%d want=%d", p, stat.Uid, wantUID)
		}
		if int(stat.Gid) != wantGID {
			t.Fatalf("%s gid=%d want=%d", p, stat.Gid, wantGID)
		}
	}
}

func TestHandleFixHomePermsUnknownUserRejected(t *testing.T) {
	setupFakePool(t)
	rec := httptest.NewRecorder()
	handleFixHomePerms(rec, fixHomeReq(map[string]interface{}{"username": "nonexistent-user-xyz-123"}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("不存在用户应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleFixHomePermsNoHomeDirRejected(t *testing.T) {
	// 用不带任何 home 的池根夹具：当前用户名在测试机上是 fm，若夹具预建了同
	// 名 home，"home 不存在"的前提就消失了（已实测：开发机绿、测试机 200）。
	root := setupFakePoolNoHome(t)
	username, err := lookupCurrentUsername()
	if err != nil {
		t.Skipf("无法解析当前用户名: %v", err)
	}
	// 用户存在,但池根下没有对应 home 目录(不建 home,只建 public)。
	os.MkdirAll(filepath.Join(root, "public"), 0755)
	rec := httptest.NewRecorder()
	handleFixHomePerms(rec, fixHomeReq(map[string]interface{}{"username": username}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("无 home 目录应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleFixHomePermsUsernameWithSlashRejected(t *testing.T) {
	setupFakePool(t)
	rec := httptest.NewRecorder()
	handleFixHomePerms(rec, fixHomeReq(map[string]interface{}{"username": "a/b"}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("username 含 / 应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleFixHomePermsUsernameDotDotRejected(t *testing.T) {
	setupFakePool(t)
	rec := httptest.NewRecorder()
	handleFixHomePerms(rec, fixHomeReq(map[string]interface{}{"username": ".."}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf(`username 为 ".." 应 400, got %d body=%s`, rec.Code, rec.Body.String())
	}
}

func TestHandleFixHomePermsRejectsGet(t *testing.T) {
	setupFakePool(t)
	req := httptest.NewRequest("GET", "/api/files/fix-home-perms", nil)
	rec := httptest.NewRecorder()
	handleFixHomePerms(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET 应 405, got %d", rec.Code)
	}
}

// Task 14 复审 Minor-1 回归:home 位置是符号链接时必须 400 拒绝(Lstat 不跟随),
// 否则递归 chmod/chown 会作用到池外目标。
func TestHandleFixHomePermsSymlinkHomeRejected(t *testing.T) {
	// 同 NoHomeDir 用例：池根必须没有预建的同名 home，否则建符号链接时报 file exists。
	root := setupFakePoolNoHome(t)
	currentUser, err := lookupCurrentUsername()
	if err != nil {
		t.Skipf("无法解析当前用户名: %v", err)
	}
	// 池外真实目录 + 池内指向它的符号链接(名字=合法用户名)
	outside := t.TempDir()
	link := filepath.Join(root, currentUser)
	if err := os.Symlink(outside, link); err != nil {
		t.Fatalf("建链接失败: %v", err)
	}
	rec := httptest.NewRecorder()
	handleFixHomePerms(rec, fixHomeReq(map[string]interface{}{"username": currentUser}))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("符号链接 home 应 400, got %d body=%s", rec.Code, rec.Body.String())
	}
	// 池外目标未被改动(0700 递归若跟随链接会把 TempDir 打成 0700)
	probe := filepath.Join(outside, "sub")
	if err := os.Mkdir(probe, 0755); err == nil {
		// Mkdir 成功说明目录仍可写——若已被 chmod 0700 且属主不变这里仍会成功,
		// 直接断言 mode 保持 0755
		info, statErr := os.Stat(probe)
		if statErr != nil || info.Mode().Perm() != 0755 {
			t.Fatalf("池外目录被改动: err=%v", statErr)
		}
	}
}

// 失败即停路径未强行构造,原因(压缩版):非 root 环境下,属主对自己创建的文件
// 总能 chmod(与当前 mode 无关),无法稳定构造"递归中途 chmod 失败";chown 到他
// 人在非 root 必 EPERM,但那是整体 root-gated 语义(TestHandleFixHomePermsChown-
// RootOnly 已覆盖),且"中途失败"断言依赖 Walk 遍历顺序,测试脆弱。按任务约定
// "构造不了就注释说明,不强求"处理;500 带路径逻辑与 Task 13 chmodTree/chownTree
// 共用(该路径已在 Task 13 覆盖)。
