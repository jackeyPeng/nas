// api.go 提供 SSO 验签的 REST API，是浏览器唯一能访问到的业务入口：
// 所有 handler 把 aria2 JSON-RPC 方法归一化为简单的 JSON 请求/响应，
// aria2 的 rpc-secret 绝不出现在任何响应、日志或前端资源里。
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// nasAuthSkew 是 SSO 验签允许的时间戳容差（秒），与
// examples/nas-photos/auth.go 的同名常量逐字一致（独立 module，不共享
// 代码，纯靠规范文档对齐）。
const nasAuthSkew = 60

// verifyNASAuth 复刻核心 web/modules/apps/proxy.go 的 VerifyNASAuth 算法
// （与 examples/nas-photos/auth.go 完全同算法）：
// sig = hex(hmac-sha256(secret, user + "\n" + unix_time))，ts 与 now
// 差值须在 ±60s 内。
func verifyNASAuth(secret, user, ts, sig string, now int64) bool {
	if secret == "" || user == "" || ts == "" || sig == "" {
		return false
	}
	tsNum, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return false
	}
	delta := now - tsNum
	if delta < 0 {
		delta = -delta
	}
	if delta > nasAuthSkew {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(user + "\n" + ts))
	want := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(want), []byte(sig)) == 1
}

// requireAuth 校验请求的 SSO 头（X-NAS-User/X-NAS-Auth/X-NAS-Time），
// 验签失败写 401 并返回 ok=false（与 nas-photos 一致：本应用操作真实
// 下载任务与磁盘文件，验签失败必须 401，不走「演示姿态」）。
func requireAuth(w http.ResponseWriter, r *http.Request, secret string) (string, bool) {
	user := r.Header.Get("X-NAS-User")
	sig := r.Header.Get("X-NAS-Auth")
	ts := r.Header.Get("X-NAS-Time")
	now := time.Now().Unix()

	if !verifyNASAuth(secret, user, ts, sig, now) {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized")
		return "", false
	}
	return user, true
}

// --- aria2 归一化模型 ---

// globalStat 对应 GET /api/state 的 globalStat 字段。
type globalStat struct {
	DownloadSpeed int64 `json:"downloadSpeed"`
	UploadSpeed   int64 `json:"uploadSpeed"`
	NumActive     int   `json:"numActive"`
	NumWaiting    int   `json:"numWaiting"`
	NumStopped    int   `json:"numStopped"`
}

// task 对应 GET /api/tasks 的单条任务，字段与设计文档 §REST API 一致。
type task struct {
	GID             string   `json:"gid"`
	Status          string   `json:"status"`
	TotalLength     int64    `json:"totalLength"`
	CompletedLength int64    `json:"completedLength"`
	DownloadSpeed   int64    `json:"downloadSpeed"`
	UploadSpeed     int64    `json:"uploadSpeed"`
	Connections     int      `json:"connections"`
	NumSeeders      int      `json:"numSeeders"`
	Ratio           *float64 `json:"ratio"`
	ETA             int64    `json:"eta"`
	Dir             string   `json:"dir"`
	FileName        string   `json:"fileName"`
	ErrorMessage    string   `json:"errorMessage"`
}

// aria2Backend 是 handler 依赖的全部 aria2 能力，供单测注入 fake 实现；
// 生产环境由 aria2ClientBackend（包装 *aria2Client）实现。
type aria2Backend interface {
	state(ctx context.Context) (globalStat, error)
	tasks(ctx context.Context, status string) ([]task, error)
	addURI(ctx context.Context, uri string, dir string, seedOpts map[string]string) (string, error)
	addTorrent(ctx context.Context, b64 string, dir string, seedOpts map[string]string) (string, error)
	taskOp(ctx context.Context, gid string, op string) error
	bulk(ctx context.Context, op string) error
	applyLimits(ctx context.Context, downKiB, upKiB int) error
	healthy(ctx context.Context) bool
	version(ctx context.Context) (string, error)
}

// aria2ClientBackend 用生产的 *aria2Client 实现 aria2Backend，把
// JSON-RPC 方法映射为归一化的 Go 类型。
type aria2ClientBackend struct {
	client *aria2Client
}

func (b *aria2ClientBackend) version(ctx context.Context) (string, error) {
	return b.client.version(ctx)
}

func (b *aria2ClientBackend) healthy(ctx context.Context) bool {
	hctx, cancel := context.WithTimeout(ctx, 1*time.Second)
	defer cancel()
	_, err := b.client.version(hctx)
	return err == nil
}

func (b *aria2ClientBackend) state(ctx context.Context) (globalStat, error) {
	raw, err := b.client.call(ctx, "aria2.getGlobalStat")
	if err != nil {
		return globalStat{}, err
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return globalStat{}, fmt.Errorf("解析 getGlobalStat 失败: %w", err)
	}
	return globalStat{
		DownloadSpeed: parseInt64OrZero(m["downloadSpeed"]),
		UploadSpeed:   parseInt64OrZero(m["uploadSpeed"]),
		NumActive:     int(parseInt64OrZero(m["numActive"])),
		NumWaiting:    int(parseInt64OrZero(m["numWaiting"])),
		NumStopped:    int(parseInt64OrZero(m["numStopped"])),
	}, nil
}

func (b *aria2ClientBackend) tasks(ctx context.Context, status string) ([]task, error) {
	var raw json.RawMessage
	var err error
	switch status {
	case "active":
		raw, err = b.client.call(ctx, "aria2.tellActive")
	case "waiting":
		raw, err = b.client.call(ctx, "aria2.tellWaiting", 0, 100)
	case "stopped":
		raw, err = b.client.call(ctx, "aria2.tellStopped", 0, 100)
	default:
		return nil, fmt.Errorf("未知 status: %s", status)
	}
	if err != nil {
		// tellStopped/tellWaiting 队列为空时部分 aria2 版本会报错，按空列表处理。
		if status == "stopped" || status == "waiting" {
			return []task{}, nil
		}
		return nil, err
	}
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("解析任务列表失败: %w", err)
	}
	out := make([]task, 0, len(items))
	for _, it := range items {
		out = append(out, normalizeTask(it))
	}
	return out, nil
}

func normalizeTask(m map[string]any) task {
	t := task{
		GID:          asString(m["gid"]),
		Status:       asString(m["status"]),
		Dir:          asString(m["dir"]),
		ErrorMessage: asString(m["errorMessage"]),
	}
	t.TotalLength = parseInt64OrZero(asString(m["totalLength"]))
	t.CompletedLength = parseInt64OrZero(asString(m["completedLength"]))
	t.DownloadSpeed = parseInt64OrZero(asString(m["downloadSpeed"]))
	t.UploadSpeed = parseInt64OrZero(asString(m["uploadSpeed"]))
	t.Connections = int(parseInt64OrZero(asString(m["connections"])))
	t.NumSeeders = int(parseInt64OrZero(asString(m["numSeeders"])))
	uploadLength := parseInt64OrZero(asString(m["uploadLength"]))

	if t.CompletedLength > 0 {
		r := float64(uploadLength) / float64(t.CompletedLength)
		r = roundTo2(r)
		t.Ratio = &r
	}

	if t.DownloadSpeed > 0 {
		t.ETA = (t.TotalLength - t.CompletedLength) / t.DownloadSpeed
	} else {
		t.ETA = -1
	}

	t.FileName = extractFileName(m)
	return t
}

func extractFileName(m map[string]any) string {
	if bt, ok := m["bittorrent"].(map[string]any); ok {
		if info, ok := bt["info"].(map[string]any); ok {
			if name, ok := info["name"].(string); ok && name != "" {
				return name
			}
		}
	}
	if files, ok := m["files"].([]any); ok && len(files) > 0 {
		if f0, ok := files[0].(map[string]any); ok {
			if p, ok := f0["path"].(string); ok && p != "" {
				return filepath.Base(p)
			}
		}
	}
	return ""
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func parseInt64OrZero(s string) int64 {
	if s == "" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func roundTo2(f float64) float64 {
	return float64(int64(f*100+0.5)) / 100
}

func (b *aria2ClientBackend) addURI(ctx context.Context, uri, dir string, seedOpts map[string]string) (string, error) {
	opts := map[string]string{"dir": dir}
	for k, v := range seedOpts {
		opts[k] = v
	}
	raw, err := b.client.call(ctx, "aria2.addUri", []string{uri}, opts)
	if err != nil {
		return "", err
	}
	var gid string
	if err := json.Unmarshal(raw, &gid); err != nil {
		return "", fmt.Errorf("解析 addUri 返回值失败: %w", err)
	}
	return gid, nil
}

func (b *aria2ClientBackend) addTorrent(ctx context.Context, b64, dir string, seedOpts map[string]string) (string, error) {
	opts := map[string]string{"dir": dir}
	for k, v := range seedOpts {
		opts[k] = v
	}
	raw, err := b.client.call(ctx, "aria2.addTorrent", b64, []string{}, opts)
	if err != nil {
		return "", err
	}
	var gid string
	if err := json.Unmarshal(raw, &gid); err != nil {
		return "", fmt.Errorf("解析 addTorrent 返回值失败: %w", err)
	}
	return gid, nil
}

// taskOp：pause→aria2.pause；resume→aria2.unpause；remove→先尝试
// aria2.forceRemove（覆盖活动/等待中任务），失败再尝试
// aria2.removeDownloadResult（覆盖已停止任务的记录清理）。
func (b *aria2ClientBackend) taskOp(ctx context.Context, gid, op string) error {
	switch op {
	case "pause":
		_, err := b.client.call(ctx, "aria2.pause", gid)
		return err
	case "resume":
		_, err := b.client.call(ctx, "aria2.unpause", gid)
		return err
	case "remove":
		if _, err := b.client.call(ctx, "aria2.forceRemove", gid); err == nil {
			return nil
		}
		_, err := b.client.call(ctx, "aria2.removeDownloadResult", gid)
		return err
	default:
		return fmt.Errorf("未知 op: %s", op)
	}
}

func (b *aria2ClientBackend) bulk(ctx context.Context, op string) error {
	switch op {
	case "pauseAll":
		_, err := b.client.call(ctx, "aria2.pauseAll")
		return err
	case "unpauseAll":
		_, err := b.client.call(ctx, "aria2.unpauseAll")
		return err
	case "clearStopped":
		_, err := b.client.call(ctx, "aria2.purgeDownloadResult")
		return err
	default:
		return fmt.Errorf("未知 op: %s", op)
	}
}

func (b *aria2ClientBackend) applyLimits(ctx context.Context, downKiB, upKiB int) error {
	_, err := b.client.call(ctx, "aria2.changeGlobalOption", limitOptionsFor(downKiB, upKiB))
	return err
}

// --- HTTP handler ---

// apiServer 持有 handler 所需的全部依赖：鉴权密钥、业务后端、持久化
// 路径、settings 内存缓存与存储目录。
type apiServer struct {
	secret       string
	backend      aria2Backend
	settingsPath string
	storageDir   string
	uiFiles      embed.FS

	// settings 读写不走并发安全结构，v1 单进程单 HTTP 处理不做复杂锁，
	// 每次请求现读现写（loadSettings/saveSettings 自身原子写文件）。
}

func newAPIServer(secret string, backend aria2Backend, settingsPath, storageDir string, uiFiles embed.FS) *apiServer {
	return &apiServer{
		secret:       secret,
		backend:      backend,
		settingsPath: settingsPath,
		storageDir:   storageDir,
		uiFiles:      uiFiles,
	}
}

const (
	maxBodyBytes   = 64 * 1024
	maxUploadBytes = 4 * 1024 * 1024
	maxURILen      = 8192
)

var gidPattern = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// registerAPIRoutes 把业务路由同时挂到双前缀下（核心反代 + 裸路径调试），
// 并注册 healthz 与静态页。
func registerAPIRoutes(mux *http.ServeMux, s *apiServer) {
	for _, prefix := range []string{"", "/apps/downloader"} {
		mux.HandleFunc(prefix+"/healthz", s.handleHealthz)
		mux.HandleFunc(prefix+"/api/state", s.withAuth(s.handleState))
		mux.HandleFunc(prefix+"/api/tasks", s.withAuth(s.handleTasks))
		mux.HandleFunc(prefix+"/api/tasks/add", s.withAuth(s.handleTasksAdd))
		mux.HandleFunc(prefix+"/api/tasks/upload", s.withAuth(s.handleTasksUpload))
		mux.HandleFunc(prefix+"/api/tasks/op", s.withAuth(s.handleTasksOp))
		mux.HandleFunc(prefix+"/api/tasks/bulk", s.withAuth(s.handleTasksBulk))
		mux.HandleFunc(prefix+"/api/settings", s.withAuth(s.handleSettings))
	}
	registerUIRoutes(mux, s)
}

func (s *apiServer) withAuth(next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAuth(w, r, s.secret); !ok {
			return
		}
		next(w, r)
	}
}

func (s *apiServer) handleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 1*time.Second)
	defer cancel()
	if !s.backend.healthy(ctx) {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *apiServer) dirWritable() bool {
	info, err := os.Stat(s.storageDir)
	if err != nil || !info.IsDir() {
		return false
	}
	f, err := os.CreateTemp(s.storageDir, ".dl-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

func (s *apiServer) handleState(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	ctx := r.Context()

	settings, err := loadSettings(s.settingsPath)
	if err != nil {
		log.Printf("读取 settings.json 失败，使用默认值: %v", err)
	}

	stat, err := s.backend.state(ctx)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "读取 aria2 状态失败: "+err.Error())
		return
	}

	version, _ := s.backend.version(ctx)

	downKiB, upKiB, scheduleActive := effectiveLimits(settings, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"version":     version,
		"dir":         s.storageDir,
		"dirWritable": s.dirWritable(),
		"settings":    settings,
		"globalStat":  stat,
		"effective": map[string]any{
			"downloadKiB":    downKiB,
			"uploadKiB":      upKiB,
			"scheduleActive": scheduleActive,
		},
	})
}

func (s *apiServer) handleTasks(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "waiting" && status != "stopped" {
		writeJSONError(w, http.StatusBadRequest, "非法 status")
		return
	}
	tasks, err := s.backend.tasks(r.Context(), status)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "读取任务列表失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "tasks": tasks})
}

func (s *apiServer) handleTasksAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var body struct {
		URI string `json:"uri"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求体解析失败")
		return
	}
	uri := strings.TrimSpace(body.URI)
	if uri == "" {
		writeJSONError(w, http.StatusBadRequest, "uri 不能为空")
		return
	}
	if len(uri) > maxURILen {
		writeJSONError(w, http.StatusBadRequest, "uri 过长")
		return
	}
	if !hasAllowedScheme(uri) {
		writeJSONError(w, http.StatusBadRequest, "仅支持 magnet:/http:/https: 协议")
		return
	}

	settings, err := loadSettings(s.settingsPath)
	if err != nil {
		log.Printf("读取 settings.json 失败，使用默认值: %v", err)
	}

	gid, err := s.backend.addURI(r.Context(), uri, s.storageDir, settings.taskSeedOptions())
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "添加任务失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "gid": gid})
}

func hasAllowedScheme(uri string) bool {
	lower := strings.ToLower(uri)
	return strings.HasPrefix(lower, "magnet:") || strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:")
}

func (s *apiServer) handleTasksUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		writeJSONError(w, http.StatusBadRequest, "读取上传失败（可能超出大小限制）: "+err.Error())
		return
	}
	file, header, err := r.FormFile("torrent")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "缺少 torrent 文件字段")
		return
	}
	defer file.Close()

	if !strings.HasSuffix(strings.ToLower(header.Filename), ".torrent") {
		writeJSONError(w, http.StatusBadRequest, "仅支持 .torrent 文件")
		return
	}

	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "读取文件失败")
		return
	}
	if len(data) > maxUploadBytes {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "torrent 文件过大")
		return
	}

	settings, err := loadSettings(s.settingsPath)
	if err != nil {
		log.Printf("读取 settings.json 失败，使用默认值: %v", err)
	}

	b64 := base64.StdEncoding.EncodeToString(data)
	gid, err := s.backend.addTorrent(r.Context(), b64, s.storageDir, settings.taskSeedOptions())
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "添加种子任务失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "gid": gid})
}

func (s *apiServer) handleTasksOp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var body struct {
		GID string `json:"gid"`
		Op  string `json:"op"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求体解析失败")
		return
	}
	if !gidPattern.MatchString(body.GID) {
		writeJSONError(w, http.StatusBadRequest, "gid 格式非法")
		return
	}
	if body.Op != "pause" && body.Op != "resume" && body.Op != "remove" {
		writeJSONError(w, http.StatusBadRequest, "op 非法")
		return
	}
	if err := s.backend.taskOp(r.Context(), body.GID, body.Op); err != nil {
		writeJSONError(w, http.StatusBadGateway, "操作失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *apiServer) handleTasksBulk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var body struct {
		Op string `json:"op"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求体解析失败")
		return
	}
	if body.Op != "pauseAll" && body.Op != "unpauseAll" && body.Op != "clearStopped" {
		writeJSONError(w, http.StatusBadRequest, "op 非法")
		return
	}
	if err := s.backend.bulk(r.Context(), body.Op); err != nil {
		writeJSONError(w, http.StatusBadGateway, "操作失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *apiServer) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var newSettings Settings
	if err := json.NewDecoder(r.Body).Decode(&newSettings); err != nil {
		writeJSONError(w, http.StatusBadRequest, "请求体解析失败")
		return
	}
	if err := newSettings.validate(); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := saveSettings(s.settingsPath, newSettings); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "保存设置失败: "+err.Error())
		return
	}
	downKiB, upKiB, _ := effectiveLimits(newSettings, time.Now())
	if err := s.backend.applyLimits(r.Context(), downKiB, upKiB); err != nil {
		writeJSONError(w, http.StatusBadGateway, "应用限速失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "settings": newSettings})
}
