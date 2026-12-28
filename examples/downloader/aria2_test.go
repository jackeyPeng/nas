package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestBuildAria2ConfRequiredLines(t *testing.T) {
	dataDir := t.TempDir()
	c := aria2Config{
		RpcPort:    6800,
		RpcSecret:  "abc123",
		DataDir:    dataDir,
		StorageDir: "/data/nas1/downloads",
		Settings:   Settings{SeedRatio: 1.5, SeedTimeMin: 30},
	}
	conf := buildAria2Conf(c)

	required := []string{
		"enable-rpc=true",
		"rpc-listen-all=false",
		"rpc-listen-port=6800",
		"rpc-secret=abc123",
		"rpc-allow-origin-all=false",
		"dir=/data/nas1/downloads",
		"continue=true",
		"save-session=" + filepath.Join(dataDir, "aria2.session"),
		"save-session-interval=30",
		"max-concurrent-downloads=5",
		"file-allocation=none",
		"disk-cache=16M",
		"listen-port=6881-6999",
		"dht-listen-port=6881-6999",
		"bt-enable-lpd=false",
		"enable-peer-exchange=true",
		"seed-ratio=1.5",
		"seed-time=30",
		"log=" + filepath.Join(dataDir, "aria2.log"),
		"log-level=notice",
	}
	for _, line := range required {
		if !strings.Contains(conf, line) {
			t.Errorf("conf 缺少必需行: %q\n完整内容:\n%s", line, conf)
		}
	}

	if strings.Contains(conf, "input-file=") {
		t.Errorf("session 文件不存在时不应出现 input-file")
	}
}

func TestBuildAria2ConfInputFileWhenSessionExists(t *testing.T) {
	dataDir := t.TempDir()
	sessionPath := filepath.Join(dataDir, "aria2.session")
	if err := os.WriteFile(sessionPath, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}

	conf := buildAria2Conf(aria2Config{DataDir: dataDir, StorageDir: "/tmp/x"})
	if !strings.Contains(conf, "input-file="+sessionPath) {
		t.Errorf("session 文件存在时应出现 input-file，conf:\n%s", conf)
	}
}

func TestBuildAria2ConfOmitsSeedWhenZero(t *testing.T) {
	dataDir := t.TempDir()
	conf := buildAria2Conf(aria2Config{DataDir: dataDir, StorageDir: "/tmp/x", Settings: Settings{}})
	if strings.Contains(conf, "seed-ratio=") {
		t.Errorf("SeedRatio=0 不应出现 seed-ratio")
	}
	if strings.Contains(conf, "seed-time=") {
		t.Errorf("SeedTimeMin=0 不应出现 seed-time")
	}
}

func TestEnsureExtracted(t *testing.T) {
	dataDir := t.TempDir()
	content := []byte("fake-aria2c-binary-content-v1")

	path, err := ensureExtracted(dataDir, content)
	if err != nil {
		t.Fatalf("首次提取失败: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat 失败: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Fatalf("权限应为 0700, got %o", perm)
	}

	// 内容相同：复用，不重写（用 mtime 变化间接验证)。
	mtimeBefore := info.ModTime()
	time.Sleep(10 * time.Millisecond)
	path2, err := ensureExtracted(dataDir, content)
	if err != nil {
		t.Fatalf("二次调用失败: %v", err)
	}
	if path2 != path {
		t.Fatalf("路径应一致")
	}
	info2, _ := os.Stat(path2)
	if !info2.ModTime().Equal(mtimeBefore) {
		t.Errorf("内容未变时不应重写文件 (mtime 变化)")
	}

	// 内容变更：重写。
	newContent := []byte("fake-aria2c-binary-content-v2-longer")
	path3, err := ensureExtracted(dataDir, newContent)
	if err != nil {
		t.Fatalf("内容变更后提取失败: %v", err)
	}
	got, err := os.ReadFile(path3)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, newContent) {
		t.Errorf("内容变更后应重写为新内容")
	}
}

func TestEnsureSecret(t *testing.T) {
	dataDir := t.TempDir()

	secret, err := ensureSecret(dataDir)
	if err != nil {
		t.Fatalf("首次生成失败: %v", err)
	}
	if len(secret) != 64 {
		t.Fatalf("secret 应为 64 位 hex, got len=%d: %q", len(secret), secret)
	}
	for _, c := range secret {
		if !strings.ContainsRune("0123456789abcdef", c) {
			t.Fatalf("secret 含非 hex 字符: %q", secret)
		}
	}

	info, err := os.Stat(filepath.Join(dataDir, "aria2-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("aria2-secret 权限应为 0600, got %o", perm)
	}

	secret2, err := ensureSecret(dataDir)
	if err != nil {
		t.Fatalf("二次调用失败: %v", err)
	}
	if secret2 != secret {
		t.Fatalf("二次调用应幂等返回同一密钥: %q vs %q", secret, secret2)
	}
}

func TestPickFreePort(t *testing.T) {
	port, err := pickFreePort()
	if err != nil {
		t.Fatalf("pickFreePort 失败: %v", err)
	}
	if port < 1 || port > 65535 {
		t.Fatalf("端口超出范围: %d", port)
	}
}

func TestAria2ClientCallSuccess(t *testing.T) {
	var gotMethod string
	var gotFirstParam string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req jsonrpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		gotMethod = req.Method
		if len(req.Params) > 0 {
			gotFirstParam, _ = req.Params[0].(string)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":"downloader","result":{"version":"1.37.0"}}`))
	}))
	defer srv.Close()

	c := newClientForTest(srv, "sekrit")
	result, err := c.call(context.Background(), "aria2.getVersion")
	if err != nil {
		t.Fatalf("call 失败: %v", err)
	}
	if gotMethod != "aria2.getVersion" {
		t.Errorf("method: want aria2.getVersion, got %s", gotMethod)
	}
	if gotFirstParam != "token:sekrit" {
		t.Errorf("首参应为 token:sekrit, got %s", gotFirstParam)
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(result, &v); err != nil {
		t.Fatal(err)
	}
	if v.Version != "1.37.0" {
		t.Errorf("version: want 1.37.0, got %s", v.Version)
	}
}

func TestAria2ClientCallError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":"downloader","error":{"code":1,"message":"boom"}}`))
	}))
	defer srv.Close()

	c := newClientForTest(srv, "sekrit")
	_, err := c.call(context.Background(), "aria2.tellStatus", "deadbeefdeadbeef")
	if err == nil {
		t.Fatalf("应返回错误")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("错误信息应包含 aria2 的 message, got: %v", err)
	}
}

func TestAria2ClientVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":"downloader","result":{"version":"1.37.0","enabledFeatures":[]}}`))
	}))
	defer srv.Close()

	c := newClientForTest(srv, "sekrit")
	v, err := c.version(context.Background())
	if err != nil {
		t.Fatalf("version 失败: %v", err)
	}
	if v != "1.37.0" {
		t.Errorf("version: want 1.37.0, got %s", v)
	}
}

// newClientForTest 构造一个指向 httptest.Server 的 aria2Client（baseURL
// 直接指向测试服务器根路径，而不是真实 aria2 的 127.0.0.1:<port>/jsonrpc，
// 因为我们只验证 call/version 的请求构造与响应解析逻辑，不依赖真实端口）。
func newClientForTest(srv *httptest.Server, secret string) *aria2Client {
	return &aria2Client{
		baseURL: srv.URL,
		secret:  secret,
		hc:      srv.Client(),
	}
}

// TestStartAria2WithFakeBinary 用临时目录里的 shell 脚本替身验证
// startAria2 的子进程管理：conf 落盘权限正确、子进程确实被启动、
// ctx 取消/Stop 后子进程退出。替身脚本只是一个长时间睡眠的进程，不监听
// 任何端口（不需要真实 aria2 协议，startAria2 本身不等待 RPC 就绪）。
func TestStartAria2WithFakeBinary(t *testing.T) {
	dataDir := t.TempDir()
	storageDir := t.TempDir()

	fakeBin := filepath.Join(dataDir, "fake-aria2c.sh")
	script := "#!/bin/sh\ntrap 'exit 0' TERM\nwhile true; do sleep 0.05; done\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p, err := startAria2(ctx, fakeBin, dataDir, storageDir, "sekrit", defaultSettings())
	if err != nil {
		t.Fatalf("startAria2 失败: %v", err)
	}

	confPath := filepath.Join(dataDir, "aria2.conf")
	info, err := os.Stat(confPath)
	if err != nil {
		t.Fatalf("aria2.conf 未落盘: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("aria2.conf 权限应为 0600, got %o", perm)
	}

	p.mu.Lock()
	cmd := p.cmd
	p.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		t.Fatalf("子进程未启动")
	}

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer stopCancel()
	if err := p.Stop(stopCtx); err != nil {
		t.Fatalf("Stop 失败: %v", err)
	}

	// 子进程应已退出：再次 Signal 应报错（进程不存在）。
	if err := cmd.Process.Signal(syscall.Signal(0)); err == nil {
		t.Errorf("Stop 之后子进程应已退出")
	}
}
