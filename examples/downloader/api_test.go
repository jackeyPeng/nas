package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeBackend 实现 aria2Backend，记录每次调用的参数供断言，不触网络、
// 不启真实 aria2c。
type fakeBackend struct {
	healthyVal bool
	stateVal   globalStat
	stateErr   error
	tasksVal   map[string][]task
	tasksErr   error

	addURICalls     []addURICall
	addTorrentCalls []addTorrentCall
	opCalls         []opCall
	bulkCalls       []string
	limitsCalls     []limitsCall

	addURIErr     error
	addTorrentErr error
	opErr         error
	bulkErr       error
	limitsErr     error
}

type addURICall struct {
	uri      string
	dir      string
	seedOpts map[string]string
}

type addTorrentCall struct {
	b64      string
	dir      string
	seedOpts map[string]string
}

type opCall struct {
	gid string
	op  string
}

type limitsCall struct {
	downKiB int
	upKiB   int
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{healthyVal: true, tasksVal: map[string][]task{}}
}

func (f *fakeBackend) state(ctx context.Context) (globalStat, error) {
	return f.stateVal, f.stateErr
}

func (f *fakeBackend) tasks(ctx context.Context, status string) ([]task, error) {
	if f.tasksErr != nil {
		return nil, f.tasksErr
	}
	return f.tasksVal[status], nil
}

func (f *fakeBackend) addURI(ctx context.Context, uri, dir string, seedOpts map[string]string) (string, error) {
	f.addURICalls = append(f.addURICalls, addURICall{uri: uri, dir: dir, seedOpts: seedOpts})
	if f.addURIErr != nil {
		return "", f.addURIErr
	}
	return "aaaaaaaaaaaaaaaa", nil
}

func (f *fakeBackend) addTorrent(ctx context.Context, b64, dir string, seedOpts map[string]string) (string, error) {
	f.addTorrentCalls = append(f.addTorrentCalls, addTorrentCall{b64: b64, dir: dir, seedOpts: seedOpts})
	if f.addTorrentErr != nil {
		return "", f.addTorrentErr
	}
	return "bbbbbbbbbbbbbbbb", nil
}

func (f *fakeBackend) taskOp(ctx context.Context, gid, op string) error {
	f.opCalls = append(f.opCalls, opCall{gid: gid, op: op})
	return f.opErr
}

func (f *fakeBackend) bulk(ctx context.Context, op string) error {
	f.bulkCalls = append(f.bulkCalls, op)
	return f.bulkErr
}

func (f *fakeBackend) applyLimits(ctx context.Context, downKiB, upKiB int) error {
	f.limitsCalls = append(f.limitsCalls, limitsCall{downKiB: downKiB, upKiB: upKiB})
	return f.limitsErr
}

func (f *fakeBackend) healthy(ctx context.Context) bool {
	return f.healthyVal
}

func (f *fakeBackend) version(ctx context.Context) (string, error) {
	return "1.37.0", nil
}

// --- 测试装配 ---

const testSecret = "test-secret-for-downloader"

func newTestServer(t *testing.T, backend *fakeBackend) (*apiServer, *http.ServeMux) {
	t.Helper()
	dir := t.TempDir()
	storageDir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	s := newAPIServer(testSecret, backend, settingsPath, storageDir, uiAssets)
	mux := http.NewServeMux()
	registerAPIRoutes(mux, s)
	return s, mux
}

func signedRequest(t *testing.T, mux *http.ServeMux, method, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	user := "alice"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(testSecret))
	mac.Write([]byte(user + "\n" + ts))
	sig := hex.EncodeToString(mac.Sum(nil))

	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, path, bytes.NewReader(body))
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	req.Header.Set("X-NAS-User", user)
	req.Header.Set("X-NAS-Auth", sig)
	req.Header.Set("X-NAS-Time", ts)
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func unsignedRequest(mux *http.ServeMux, method, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, path, bytes.NewReader(body))
	} else {
		req = httptest.NewRequest(method, path, nil)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// --- SSO 验签 ---

func TestSSOMissingHeaders(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	rec := unsignedRequest(mux, http.MethodGet, "/api/state", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("无头应 401, got %d", rec.Code)
	}
}

func TestSSOBadSignature(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	rec := unsignedRequest(mux, http.MethodGet, "/api/state", nil, map[string]string{
		"X-NAS-User": "alice",
		"X-NAS-Auth": "deadbeef",
		"X-NAS-Time": ts,
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("错签名应 401, got %d", rec.Code)
	}
}

func TestSSOExpiredTimestamp(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	user := "alice"
	ts := strconv.FormatInt(time.Now().Unix()-120, 10)
	mac := hmac.New(sha256.New, []byte(testSecret))
	mac.Write([]byte(user + "\n" + ts))
	sig := hex.EncodeToString(mac.Sum(nil))
	rec := unsignedRequest(mux, http.MethodGet, "/api/state", nil, map[string]string{
		"X-NAS-User": user,
		"X-NAS-Auth": sig,
		"X-NAS-Time": ts,
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("超过 ±60s 应 401, got %d", rec.Code)
	}
}

func TestSSOValidSignature(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	rec := signedRequest(t, mux, http.MethodGet, "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("正确签名应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
}

// --- /api/state ---

func TestHandleState(t *testing.T) {
	fb := newFakeBackend()
	fb.stateVal = globalStat{DownloadSpeed: 100, NumActive: 1}
	_, mux := newTestServer(t, fb)
	rec := signedRequest(t, mux, http.MethodGet, "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d", rec.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["settings"] == nil {
		t.Errorf("响应缺少 settings")
	}
	if resp["globalStat"] == nil {
		t.Errorf("响应缺少 globalStat")
	}
	if _, ok := resp["dirWritable"].(bool); !ok {
		t.Errorf("dirWritable 应为 bool")
	}
	effective, ok := resp["effective"].(map[string]any)
	if !ok || effective["downloadKiB"] != float64(0) || effective["uploadKiB"] != float64(0) || effective["scheduleActive"] != false {
		t.Errorf("effective 应回显当前基础限速，got %#v", resp["effective"])
	}
}

// --- /api/tasks ---

func TestHandleTasksBadStatus(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	rec := signedRequest(t, mux, http.MethodGet, "/api/tasks?status=bogus", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 status 应 400, got %d", rec.Code)
	}
}

func TestHandleTasksValidStatuses(t *testing.T) {
	fb := newFakeBackend()
	fb.tasksVal["active"] = []task{{GID: "aaaaaaaaaaaaaaaa", Status: "active"}}
	fb.tasksVal["waiting"] = []task{{GID: "bbbbbbbbbbbbbbbb", Status: "waiting"}}
	fb.tasksVal["stopped"] = []task{{GID: "cccccccccccccccc", Status: "complete"}}
	_, mux := newTestServer(t, fb)

	for _, status := range []string{"active", "waiting", "stopped"} {
		rec := signedRequest(t, mux, http.MethodGet, "/api/tasks?status="+status, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%s 应 200, got %d", status, rec.Code)
		}
		var resp struct {
			Tasks []task `json:"tasks"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if len(resp.Tasks) != 1 {
			t.Errorf("status=%s 应返回 1 条任务, got %d", status, len(resp.Tasks))
		}
	}

	// 默认 status=active
	rec := signedRequest(t, mux, http.MethodGet, "/api/tasks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("默认 status 应 200, got %d", rec.Code)
	}
}

// --- /api/tasks/add ---

func TestHandleTasksAddValid(t *testing.T) {
	for _, uri := range []string{"magnet:?xt=urn:btih:abc", "http://example.com/a.iso", "https://example.com/a.iso"} {
		fb := newFakeBackend()
		_, mux := newTestServer(t, fb)
		body, _ := json.Marshal(map[string]string{"uri": uri})
		rec := signedRequest(t, mux, http.MethodPost, "/api/tasks/add", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("合法 uri=%s 应 200, got %d body=%s", uri, rec.Code, rec.Body.String())
		}
		if len(fb.addURICalls) != 1 {
			t.Fatalf("应记录一次 addURI 调用, got %d", len(fb.addURICalls))
		}
		if fb.addURICalls[0].uri != uri {
			t.Errorf("addURI uri: want %s, got %s", uri, fb.addURICalls[0].uri)
		}
		if fb.addURICalls[0].seedOpts == nil {
			t.Errorf("addURI 应传入 seedOpts（即便为空 map）")
		}
	}
}

func TestHandleTasksAddRejects(t *testing.T) {
	cases := []struct {
		name string
		uri  string
	}{
		{"ftp scheme", "ftp://example.com/a"},
		{"file scheme", "file:///etc/passwd"},
		{"empty", ""},
		{"too long", "http://example.com/" + strings.Repeat("a", 9000)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, mux := newTestServer(t, newFakeBackend())
			body, _ := json.Marshal(map[string]string{"uri": c.uri})
			rec := signedRequest(t, mux, http.MethodPost, "/api/tasks/add", body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s 应 400, got %d", c.name, rec.Code)
			}
		})
	}
}

// --- /api/tasks/upload ---

func buildMultipart(fieldName, fileName string, content []byte) (*bytes.Buffer, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile(fieldName, fileName)
	part.Write(content)
	w.Close()
	return &buf, w.FormDataContentType()
}

func signedMultipartRequest(t *testing.T, mux *http.ServeMux, path string, body *bytes.Buffer, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	user := "alice"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(testSecret))
	mac.Write([]byte(user + "\n" + ts))
	sig := hex.EncodeToString(mac.Sum(nil))

	req := httptest.NewRequest(http.MethodPost, path, body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("X-NAS-User", user)
	req.Header.Set("X-NAS-Auth", sig)
	req.Header.Set("X-NAS-Time", ts)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestHandleTasksUploadValid(t *testing.T) {
	fb := newFakeBackend()
	_, mux := newTestServer(t, fb)
	body, ct := buildMultipart("torrent", "test.torrent", []byte("fake-torrent-bytes"))
	rec := signedMultipartRequest(t, mux, "/api/tasks/upload", body, ct)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法 .torrent 应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if len(fb.addTorrentCalls) != 1 {
		t.Fatalf("应记录一次 addTorrent 调用, got %d", len(fb.addTorrentCalls))
	}
}

func TestHandleTasksUploadRejectsBadName(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	body, ct := buildMultipart("torrent", "test.txt", []byte("not-a-torrent"))
	rec := signedMultipartRequest(t, mux, "/api/tasks/upload", body, ct)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非 .torrent 文件名应 400, got %d", rec.Code)
	}
}

func TestHandleTasksUploadRejectsOversize(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	big := bytes.Repeat([]byte("a"), maxUploadBytes+1024)
	body, ct := buildMultipart("torrent", "test.torrent", big)
	rec := signedMultipartRequest(t, mux, "/api/tasks/upload", body, ct)
	if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超限应 400/413, got %d", rec.Code)
	}
}

// --- /api/tasks/op ---

func TestHandleTasksOpBadGID(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	body, _ := json.Marshal(map[string]string{"gid": "not-hex", "op": "pause"})
	rec := signedRequest(t, mux, http.MethodPost, "/api/tasks/op", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 gid 应 400, got %d", rec.Code)
	}
}

func TestHandleTasksOpValid(t *testing.T) {
	for _, op := range []string{"pause", "resume", "remove"} {
		fb := newFakeBackend()
		_, mux := newTestServer(t, fb)
		gid := "0123456789abcdef"
		body, _ := json.Marshal(map[string]string{"gid": gid, "op": op})
		rec := signedRequest(t, mux, http.MethodPost, "/api/tasks/op", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("op=%s 应 200, got %d body=%s", op, rec.Code, rec.Body.String())
		}
		if len(fb.opCalls) != 1 || fb.opCalls[0].op != op || fb.opCalls[0].gid != gid {
			t.Fatalf("op=%s 未正确映射到 fake: %+v", op, fb.opCalls)
		}
	}
}

// --- /api/tasks/bulk ---

func TestHandleTasksBulkValid(t *testing.T) {
	for _, op := range []string{"pauseAll", "unpauseAll", "clearStopped"} {
		fb := newFakeBackend()
		_, mux := newTestServer(t, fb)
		body, _ := json.Marshal(map[string]string{"op": op})
		rec := signedRequest(t, mux, http.MethodPost, "/api/tasks/bulk", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("op=%s 应 200, got %d", op, rec.Code)
		}
		if len(fb.bulkCalls) != 1 || fb.bulkCalls[0] != op {
			t.Fatalf("op=%s 未正确映射到 fake: %v", op, fb.bulkCalls)
		}
	}
}

func TestHandleTasksBulkInvalid(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	body, _ := json.Marshal(map[string]string{"op": "bogus"})
	rec := signedRequest(t, mux, http.MethodPost, "/api/tasks/bulk", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("非法 op 应 400, got %d", rec.Code)
	}
}

// --- /api/settings ---

func TestHandleSettingsRejectsNegative(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	body, _ := json.Marshal(Settings{MaxDownloadKiB: -1})
	rec := signedRequest(t, mux, http.MethodPost, "/api/settings", body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("负数应 400, got %d", rec.Code)
	}
}

func TestHandleSettingsValid(t *testing.T) {
	fb := newFakeBackend()
	s, mux := newTestServer(t, fb)
	newSettings := Settings{MaxDownloadKiB: 100, MaxUploadKiB: 50, SeedRatio: 2.0, SeedTimeMin: 10}
	body, _ := json.Marshal(newSettings)
	rec := signedRequest(t, mux, http.MethodPost, "/api/settings", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法设置应 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	saved, err := loadSettings(s.settingsPath)
	if err != nil {
		t.Fatalf("读取落盘设置失败: %v", err)
	}
	if saved != newSettings {
		t.Errorf("落盘设置不一致: want %+v, got %+v", newSettings, saved)
	}

	if len(fb.limitsCalls) != 1 {
		t.Fatalf("应调用一次 applyLimits, got %d", len(fb.limitsCalls))
	}
	if fb.limitsCalls[0] != (limitsCall{downKiB: 100, upKiB: 50}) {
		t.Errorf("applyLimits 参数不一致: %+v", fb.limitsCalls[0])
	}

	var resp struct {
		Settings Settings `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Settings != newSettings {
		t.Errorf("响应 settings 不一致: %+v", resp.Settings)
	}
}

func TestHandleSettingsAppliesEffectiveScheduledLimits(t *testing.T) {
	fb := newFakeBackend()
	_, mux := newTestServer(t, fb)
	now := time.Now()
	newSettings := Settings{MaxDownloadKiB: 100, MaxUploadKiB: 50, ScheduleEnabled: true, ScheduleStart: now.Format("15:04"), ScheduleEnd: now.Add(2 * time.Minute).Format("15:04"), ScheduleDownloadKiB: 20, ScheduleUploadKiB: 10}
	body, _ := json.Marshal(newSettings)
	rec := signedRequest(t, mux, http.MethodPost, "/api/settings", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法时段设置应 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	if len(fb.limitsCalls) != 1 {
		t.Fatalf("应调用一次 applyLimits, got %d", len(fb.limitsCalls))
	}
	if got := fb.limitsCalls[0]; got != (limitsCall{downKiB: 20, upKiB: 10}) {
		t.Errorf("applyLimits 应使用时段生效值, got %+v", got)
	}
}

// --- 双前缀与静态页 ---

func TestDualPrefixAPI(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	for _, path := range []string{"/api/state", "/apps/downloader/api/state"} {
		rec := signedRequest(t, mux, http.MethodGet, path, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 应 200, got %d", path, rec.Code)
		}
	}
}

func TestDualPrefixStaticPage(t *testing.T) {
	_, mux := newTestServer(t, newFakeBackend())
	for _, path := range []string{"/", "/apps/downloader/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 应 200, got %d", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "<html") {
			t.Fatalf("%s 响应应包含 <html, got: %s", path, rec.Body.String()[:minInt(200, rec.Body.Len())])
		}
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestHealthz(t *testing.T) {
	fb := newFakeBackend()
	fb.healthyVal = true
	_, mux := newTestServer(t, fb)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthy=true 应 200, got %d", rec.Code)
	}

	fb.healthyVal = false
	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("healthy=false 应 503, got %d", rec.Code)
	}
}
