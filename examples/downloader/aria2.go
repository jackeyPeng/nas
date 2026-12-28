// aria2.go 管理内嵌的静态 aria2c 二进制：提取到 DATA_DIR、生成
// aria2.conf、以子进程方式启动并监管（优雅停止/意外退出重启），以及对其
// JSON-RPC 接口的最小客户端封装。浏览器永远访问不到 aria2 的 RPC 端口
// （只监听 127.0.0.1 的随机临时端口 + 随机 rpc-secret，两者均不进入任何
// HTTP 响应/日志/前端资源）。
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// embeddedAria2c 是 fetch-aria2.sh 下载并校验过的静态 aria2c 二进制
// （musl 静态构建，见 README.md 的许可与来源说明）。构建前必须先执行
// fetch-aria2.sh 把文件落到 assets/aria2c，否则 go build 会因
// //go:embed 找不到文件而失败。
//
//go:embed assets/aria2c
var embeddedAria2c []byte

// aria2Config 是生成 aria2.conf 所需的全部参数。
type aria2Config struct {
	RpcPort    int
	RpcSecret  string
	DataDir    string
	StorageDir string
	Settings   Settings
}

// buildAria2Conf 生成 aria2.conf 的文本内容（每行 key=value）。参数含义
// 与取值见设计文档 §aria2c 参数一节；global 限速不写进 conf（启动后用
// changeGlobalOption 下发，支持运行时热更新），但做种策略是新建任务的
// 默认值，写进 conf 对已知的 seed-ratio/seed-time 有意义。
func buildAria2Conf(c aria2Config) string {
	var b bytes.Buffer

	writeLine := func(format string, args ...any) {
		fmt.Fprintf(&b, format+"\n", args...)
	}

	writeLine("enable-rpc=true")
	writeLine("rpc-listen-all=false")
	writeLine("rpc-listen-port=%d", c.RpcPort)
	writeLine("rpc-secret=%s", c.RpcSecret)
	writeLine("rpc-allow-origin-all=false")
	writeLine("dir=%s", c.StorageDir)
	writeLine("continue=true")

	sessionPath := filepath.Join(c.DataDir, "aria2.session")
	writeLine("save-session=%s", sessionPath)
	writeLine("save-session-interval=30")
	if _, err := os.Stat(sessionPath); err == nil {
		writeLine("input-file=%s", sessionPath)
	}

	writeLine("max-concurrent-downloads=5")
	writeLine("file-allocation=none")
	writeLine("disk-cache=16M")
	writeLine("listen-port=6881-6999")
	writeLine("enable-dht=true")
	writeLine("dht-listen-port=6881-6999")
	writeLine("bt-enable-lpd=false")
	writeLine("enable-peer-exchange=true")

	if c.Settings.SeedRatio > 0 {
		writeLine("seed-ratio=%s", formatFloatTrim(c.Settings.SeedRatio))
	}
	if c.Settings.SeedTimeMin > 0 {
		writeLine("seed-time=%d", c.Settings.SeedTimeMin)
	}

	writeLine("log=%s", filepath.Join(c.DataDir, "aria2.log"))
	writeLine("log-level=notice")

	return b.String()
}

func formatFloatTrim(f float64) string {
	s := fmt.Sprintf("%g", f)
	return s
}

// ensureExtracted 确保 dataDir/aria2c 存在且内容与 bin 一致：已存在且
// 大小+sha256 均匹配则直接返回路径不重写；否则写同目录临时文件（0700）
// 后 rename，避免正在被执行的旧二进制被原地截断覆盖。
func ensureExtracted(dataDir string, bin []byte) (string, error) {
	target := filepath.Join(dataDir, "aria2c")

	if info, err := os.Stat(target); err == nil {
		if info.Size() == int64(len(bin)) {
			existing, err := os.ReadFile(target)
			if err == nil && sha256Equal(existing, bin) {
				return target, nil
			}
		}
	}

	tmp, err := os.CreateTemp(dataDir, ".aria2c-*.tmp")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return "", fmt.Errorf("写入 aria2c 失败: %w", err)
	}
	if err := tmp.Chmod(0o700); err != nil {
		tmp.Close()
		return "", fmt.Errorf("设置 aria2c 权限失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return "", fmt.Errorf("替换 aria2c 失败: %w", err)
	}
	return target, nil
}

func sha256Equal(a, b []byte) bool {
	ha := sha256.Sum256(a)
	hb := sha256.Sum256(b)
	return ha == hb
}

// ensureSecret 返回 dataDir/aria2-secret 的内容：文件存在则读取（去除
// 首尾空白），否则生成 32 字节随机数的十六进制表示（64 位 hex 字符串）
// 并以 0600 权限写入，之后每次启动复用同一密钥。
func ensureSecret(dataDir string) (string, error) {
	path := filepath.Join(dataDir, "aria2-secret")

	if data, err := os.ReadFile(path); err == nil {
		secret := trimSpaceBytes(data)
		if secret != "" {
			return secret, nil
		}
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("生成随机密钥失败: %w", err)
	}
	secret := hex.EncodeToString(raw)

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".aria2-secret-*.tmp")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.WriteString(secret); err != nil {
		tmp.Close()
		return "", fmt.Errorf("写入密钥失败: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", fmt.Errorf("设置密钥文件权限失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", fmt.Errorf("写入密钥文件失败: %w", err)
	}
	return secret, nil
}

func trimSpaceBytes(b []byte) string {
	s := string(b)
	start, end := 0, len(s)
	for start < end && isSpaceByte(s[start]) {
		start++
	}
	for end > start && isSpaceByte(s[end-1]) {
		end--
	}
	return s[start:end]
}

func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// pickFreePort 向操作系统申请一个当前空闲的 127.0.0.1 端口并立即关闭
// 监听，把端口号交给调用方用于启动 aria2 的 RPC 监听。存在极小概率的
// TOCTOU 竞态（端口在关闭后、aria2 启动前被别的进程占用），由调用方的
// 启动失败重试逻辑兜底。
func pickFreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("申请空闲端口失败: %w", err)
	}
	defer l.Close()
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok {
		return 0, fmt.Errorf("无法解析监听地址")
	}
	return addr.Port, nil
}

// aria2Client 是对 aria2 JSON-RPC over HTTP 接口的最小封装：固定
// baseURL（127.0.0.1 的临时端口）与 secret（token 鉴权，见 aria2 文档
// rpc-secret），call 负责拼 JSON-RPC 2.0 请求体、发送、解析结果或错误。
type aria2Client struct {
	baseURL string
	secret  string
	hc      *http.Client
}

func newAria2Client(rpcPort int, secret string) *aria2Client {
	return &aria2Client{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d/jsonrpc", rpcPort),
		secret:  secret,
		hc:      &http.Client{Timeout: 10 * time.Second},
	}
}

type jsonrpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      string `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type jsonrpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type jsonrpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *jsonrpcError   `json:"error"`
}

// call 发送一次 JSON-RPC 请求：固定以 "token:"+secret 作为 params 的第
// 一个元素（aria2 的 token 鉴权约定），其余 params 原样追加在后面。
func (c *aria2Client) call(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	allParams := make([]any, 0, len(params)+1)
	allParams = append(allParams, "token:"+c.secret)
	allParams = append(allParams, params...)

	reqBody := jsonrpcRequest{
		JSONRPC: "2.0",
		ID:      "downloader",
		Method:  method,
		Params:  allParams,
	}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("序列化 JSON-RPC 请求失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用 aria2 RPC 失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取 aria2 RPC 响应失败: %w", err)
	}

	var rpcResp jsonrpcResponse
	if err := json.Unmarshal(respBody, &rpcResp); err != nil {
		return nil, fmt.Errorf("解析 aria2 RPC 响应失败: %w", err)
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("aria2 RPC 错误(%d): %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}

// version 调用 aria2.getVersion 并返回版本号字符串。
func (c *aria2Client) version(ctx context.Context) (string, error) {
	result, err := c.call(ctx, "aria2.getVersion")
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(result, &v); err != nil {
		return "", fmt.Errorf("解析版本信息失败: %w", err)
	}
	return v.Version, nil
}

// aria2Process 管理 aria2c 子进程的完整生命周期：生成配置、启动、监管
// （意外退出重启）、优雅停止。
type aria2Process struct {
	bin        string
	dataDir    string
	storageDir string
	secret     string
	rpcPort    int
	client     *aria2Client

	mu      sync.Mutex
	cmd     *exec.Cmd
	stopped bool
	done    chan struct{} // 监管 goroutine 退出信号，由 Stop 等待
}

// startAria2 生成配置、启动 aria2c 子进程并开始监管：子进程被信号终止
// 或优雅 Stop 之外的任何退出，在 3 秒退避后自动重启；ctx 取消时监管
// goroutine 结束且不再重启。
func startAria2(ctx context.Context, bin, dataDir, storageDir, secret string, s Settings) (*aria2Process, error) {
	port, err := pickFreePort()
	if err != nil {
		return nil, err
	}

	p := &aria2Process{
		bin:        bin,
		dataDir:    dataDir,
		storageDir: storageDir,
		secret:     secret,
		rpcPort:    port,
		client:     newAria2Client(port, secret),
		done:       make(chan struct{}),
	}

	if err := p.writeConf(s); err != nil {
		return nil, err
	}

	if err := p.spawn(); err != nil {
		return nil, err
	}

	go p.supervise(ctx)

	return p, nil
}

func (p *aria2Process) writeConf(s Settings) error {
	conf := buildAria2Conf(aria2Config{
		RpcPort:    p.rpcPort,
		RpcSecret:  p.secret,
		DataDir:    p.dataDir,
		StorageDir: p.storageDir,
		Settings:   s,
	})
	path := filepath.Join(p.dataDir, "aria2.conf")

	tmp, err := os.CreateTemp(p.dataDir, ".aria2-conf-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时配置文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if _, err := tmp.WriteString(conf); err != nil {
		tmp.Close()
		return fmt.Errorf("写入配置失败: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("设置配置文件权限失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("关闭临时文件失败: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("替换配置文件失败: %w", err)
	}
	return nil
}

func (p *aria2Process) spawn() error {
	confPath := filepath.Join(p.dataDir, "aria2.conf")
	cmd := exec.Command(p.bin, "--conf-path="+confPath)
	// aria2 自身按 conf 里的 log=/log-level= 写日志文件，这里不接管
	// stdout/stderr（丢弃即可，避免占用额外文件描述符）。
	cmd.Stdout = nil
	cmd.Stderr = nil

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 aria2c 失败: %w", err)
	}

	p.mu.Lock()
	p.cmd = cmd
	p.mu.Unlock()
	return nil
}

// supervise 在独立 goroutine 中等待子进程退出：若是 Stop 主动触发的
// 停止则结束监管；否则退避 3 秒后重新 spawn，直到 ctx 被取消。
func (p *aria2Process) supervise(ctx context.Context) {
	defer close(p.done)
	for {
		p.mu.Lock()
		cmd := p.cmd
		p.mu.Unlock()
		if cmd == nil {
			return
		}

		waitErr := cmd.Wait()

		p.mu.Lock()
		stopped := p.stopped
		p.mu.Unlock()
		if stopped {
			return
		}
		if waitErr != nil {
			log.Printf("aria2c 退出: %v，3 秒后重启", waitErr)
		} else {
			log.Printf("aria2c 意外退出，3 秒后重启")
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}

		p.mu.Lock()
		stopped = p.stopped
		p.mu.Unlock()
		if stopped {
			return
		}

		if err := p.spawn(); err != nil {
			log.Printf("重启 aria2c 失败: %v", err)
			return
		}
	}
}

// Stop 优雅停止子进程：先发 SIGTERM，等待至多 10 秒；超时则 Kill。
// 幂等，重复调用安全。
func (p *aria2Process) Stop(ctx context.Context) error {
	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil
	}
	p.stopped = true
	cmd := p.cmd
	p.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return nil
	}

	_ = cmd.Process.Signal(syscall.SIGTERM)

	waitCh := make(chan struct{})
	go func() {
		<-p.done
		close(waitCh)
	}()

	select {
	case <-waitCh:
		return nil
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-waitCh
		return nil
	}
}

// Client 返回用于发起业务 JSON-RPC 调用的客户端。
func (p *aria2Process) Client() *aria2Client {
	return p.client
}
