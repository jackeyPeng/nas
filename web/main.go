package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"nas-panel/common"
	"nas-panel/modules/ai"
	"nas-panel/modules/apps"
	"nas-panel/modules/backup"
	"nas-panel/modules/base"
	"nas-panel/modules/config"
	"nas-panel/modules/dashboard"
	"nas-panel/modules/diagnostics"
	"nas-panel/modules/diskmgmt"
	"nas-panel/modules/events"
	"nas-panel/modules/examplemodule"
	"nas-panel/modules/filemgmt"
	"nas-panel/modules/firewall"
	"nas-panel/modules/hardware"
	"nas-panel/modules/health"
	"nas-panel/modules/logs"
	"nas-panel/modules/monitor"
	"nas-panel/modules/notifications"
	"nas-panel/modules/rclone"
	"nas-panel/modules/services"
	"nas-panel/modules/storage"
	"nas-panel/modules/system"
	"nas-panel/modules/tasks"
	"nas-panel/modules/triggers"
	"nas-panel/modules/update"
	"nas-panel/modules/users"
	"nas-panel/modules/vault"
	"nas-panel/modules/version"
)

//go:embed frontend/*
var frontendFS embed.FS

var (
	nasUser    string
	listenAddr = ":8090"
)

// loginLimiter 对 /api/login（含 TOTP 校验）做按 IP 的失败锁定，缓解暴力破解。
// 5 次连续失败锁定 15 分钟。
var loginLimiter = common.NewLoginLimiter(5, 15*time.Minute, nil)

// loginRequestIP 提取客户端 IP 用于登录限流判定。
// 复用 common.RequestIP 同一套"仅可信代理网段才采信 X-Forwarded-For"口径——
// 经反代部署时，若限流只认 RemoteAddr（反代自身地址），所有用户会共享同一限流桶；
// 反代地址落在可信网段时才采信其转发的 XFF，公网直连客户端仍无法伪造绕过限流。
func loginRequestIP(r *http.Request) string {
	return common.RequestIP(r)
}

// 出厂默认账号与初始密码（首次登录后强制修改）
const (
	defaultUser = "fm"
	defaultPass = common.DefaultPass
)

// parseVersionFlag 判断命令行参数是否请求打印版本号（--version 或 -v）。
// 独立抽出便于单测，且保证 main() 在任何初始化之前就能做出早退判断。
func parseVersionFlag(args []string) bool {
	if len(args) < 2 {
		return false
	}
	for _, a := range args[1:] {
		if a == "--version" || a == "-v" {
			return true
		}
	}
	return false
}

// printVersion 输出单行版本信息，不触碰任何文件/DB/网络/journal。
func printVersion() {
	fmt.Printf("nas-panel %s (commit %s, built %s)\n", version.DisplayVersion, version.GitCommit, version.BuildTime)
}

// registerHubRoutes 仅在家庭数字中心版（EditionHub）档位注册
// apps/base 模块路由（/api/apps*、/apps/*、/api/base*）；纯NAS版
// （EditionNAS）不调用这三个 RegisterRoutes/RegisterProxyRoutes，对应
// 路径在 mux 上根本不存在（404），不是"API 照常、前端隐藏"（版本身份
// 拍板，见 common/edition.go）。
//
// 独立抽成函数是为了能在 main_test.go 里按档位构造 mux 断言路由是否
// 注册，不需要跑整个 main()。
func registerHubRoutes(mux *http.ServeMux, edition common.Edition) {
	if edition != common.EditionHub {
		return
	}
	apps.RegisterRoutes(mux)
	apps.RegisterProxyRoutes(mux)
	base.RegisterRoutes(mux)
}

// registerExampleModuleSDK 接入 Module SDK（common.LifecycleModule）：
// 示例模块经 common.Registry 接入，与现有裸函数模块在同一个 mux 上
// 共存。Phase 1 不提供生产态 ServiceExecutor，示例服务永远走
// examplemodule.NewNoopExecutor()（见 examplemodule/service.go 顶部
// 说明），不依赖、不改动任何系统状态。
//
// 独立抽成函数是为了能在 main_test.go 里对真实接线路径做烟雾测试，
// 不需要跑整个 main()。
// registerExampleModuleSDK 保留给现有测试与调用方的兼容入口；生产接线使用
// buildModuleRegistry，把首批 LifecycleModule 统一放进同一个 Registry。
func registerExampleModuleSDK(mux *http.ServeMux, dataDir string) error {
	moduleRegistry := common.NewRegistry()
	moduleRegistry.Register(examplemodule.New(examplemodule.NewNoopExecutor()))
	return initAndRouteModuleSDK(moduleRegistry, mux, dataDir)
}

// initAndRouteModuleSDK 按 migrate → init → routes 的固定顺序编排一个
// common.Registry：先跑 RunMigrationsAll，再跑 InitAll，最后才
// RoutesAll。任一阶段对某个模块失败，该模块的后续阶段都不会执行——
// 迁移失败的模块不会进入 Init，Init 失败的模块不会进入 Routes，绝不能
// 一个模块初始化/迁移失败、却让它的路由装作可用（沉默地提供一个实际
// 未初始化成功的接口，比完全不注册更危险）。调用方拿到的 error 只用于
// 日志/告警，不是 fatal 信号（对齐 main() 里 tasks/notifications/apps
// 等现有模块的 WARNING 且继续运行的既定策略）。
//
// 独立抽出便于单测：不需要一个真的会失败的 LifecycleModule 实现就能
// 验证"失败阻止 RoutesAll"这条规则本身。
func initAndRouteModuleSDK(moduleRegistry *common.Registry, mux *http.ServeMux, dataDir string) error {
	ctx := common.InitContext{DataDir: dataDir, Logger: log.Default()}

	migResults := moduleRegistry.RunMigrationsAll(ctx)
	migFailedModules := map[string]bool{}
	for _, res := range migResults {
		if res.Err != nil {
			log.Printf("ERROR: module %q migration %q failed, Init/Routes will NOT run for it: %v", res.ModuleName, res.MigrationID, res.Err)
			migFailedModules[res.ModuleName] = true
		}
	}

	// 迁移失败的模块必须连 Init 都不调用——不只是不注册路由。拿已注册
	// 模块的子集重新建一个 Registry，而不是对 moduleRegistry 直接跑
	// InitAll（那会无条件 Init 每一个模块，包括迁移已失败的）。
	var failed []string
	runnable := common.NewRegistry()
	for _, m := range moduleRegistry.Modules() {
		if migFailedModules[m.Name()] {
			failed = append(failed, m.Name())
			continue
		}
		runnable.Register(m)
	}

	// Init 阶段：按模块隔离——某个模块 Init 失败，只跳过该模块的 Routes，
	// 不影响其他模块继续 Init 与 Routes（对齐 main() 里 tasks/notifications
	// 等现有模块的既定启动策略：WARNING 且继续运行）。
	initFailedModules := map[string]bool{}
	for _, m := range runnable.Modules() {
		if err := m.Init(ctx); err != nil {
			log.Printf("ERROR: module %q init failed, its routes will NOT be registered: %v", m.Name(), err)
			failed = append(failed, m.Name())
			initFailedModules[m.Name()] = true
		}
	}

	// Routes 阶段：只注册 Init 成功的模块。
	for _, m := range runnable.Modules() {
		if !initFailedModules[m.Name()] {
			m.Routes(mux)
		}
	}

	if len(failed) > 0 {
		return fmt.Errorf("module SDK init failed for %v, routes not registered", failed)
	}
	return nil
}

// buildModuleRegistry 构造包含首批 5 个 LifecycleModule 的 Registry：
// version、hardware、health、vault 和 examplemodule。这个 Registry 既
// 用于统一 migrate→init→routes 编排，也驱动 GET /api/modules 的响应。
func buildModuleRegistry() *common.Registry {
	reg := common.NewRegistry()
	reg.Register(version.New())
	reg.Register(hardware.New())
	reg.Register(health.New())
	reg.Register(vault.New())
	reg.Register(examplemodule.New(examplemodule.NewNoopExecutor()))
	return reg
}

func main() {
	// --version/-v 必须在任何 config/env/DB/journal 初始化之前早退，
	// 否则 backup-config.sh 等脚本以 root 调用时会以 root 身份初始化全部
	// 面板数据库（属主污染）甚至拉起一个监听 :8090 的 root 权限面板实例。
	if parseVersionFlag(os.Args) {
		printVersion()
		os.Exit(0)
	}

	// Load config
	nasUser = os.Getenv("NAS_USER")
	if nasUser == "" {
		nasUser = defaultUser
	}

	nasPass := os.Getenv("NAS_PASS")
	if nasPass == "" {
		if pass, err := common.ReadEnvFile("/opt/nas/.env", "NAS_PASS"); err == nil && pass != "" {
			nasPass = pass
		}
	}
	if nasPass == "" {
		nasPass = defaultPass
	}
	common.SetNasPass(nasPass)

	// Init JWT — use env var, or generate random secret and persist to .env
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		// Try reading from .env
		if s, err := common.ReadEnvFile("/opt/nas/.env", "JWT_SECRET"); err == nil && s != "" {
			secret = s
		}
	}
	if secret == "" {
		// Generate cryptographically random secret (32 bytes = 64 hex chars)
		b := make([]byte, 32)
		if _, err := rand.Read(b); err == nil {
			secret = hex.EncodeToString(b)
			// Persist to .env so it survives restarts
			envFile := "/opt/nas/.env"
			if data, err := os.ReadFile(envFile); err == nil {
				content := string(data)
				if !strings.Contains(content, "JWT_SECRET=") {
					f, err := os.OpenFile(envFile, os.O_APPEND|os.O_WRONLY, 0600)
					if err == nil {
						fmt.Fprintf(f, "\nJWT_SECRET=%s\n", secret)
						f.Close()
					}
				}
			}
		} else {
			// Fallback: use NAS_PASS as seed (better than hardcoded string)
			secret = "nas-panel-secret-" + nasPass
		}
	}
	common.InitAuth(secret)
	// 应用「打开」票据密钥（M1-7）：从面板 JWT secret 派生（HMAC 加标签，
	// 不直接复用同一把密钥做两种不同用途的签名），避免再单独管理一份密钥
	// 材料/落盘逻辑。
	apps.InitTicketSecret(apps.DeriveTicketSecret(secret))
	// 应用反代会话 Cookie 密钥（修复浏览器应用页后续请求 401，见
	// appsess.go）：同一个面板 JWT secret 来源派生，与票据密钥不同标签、
	// 不同派生密钥，接线时机紧邻 InitTicketSecret。
	apps.InitAppSessSecret(apps.DeriveAppSessSecret(secret))

	// Init audit log
	// 目录分层不变式（APP-SPEC §0）：面板系统数据一律落系统盘
	// /opt/nas/data——绝不放 /data/*（池/共享目录，用户可见可删）。
	// NAS_DATA_DIR 仅供测试注入临时目录，生产 unit 不设置该变量。
	dataDir := "/opt/nas/data"
	if d := os.Getenv("NAS_DATA_DIR"); d != "" {
		dataDir = d
	}
	// 版本档位（纯NAS版 nas / 家庭数字中心版 hub）：先于全部模块初始化解析，
	// 后续 apps/base 的 Init 与路由注册均据此裁剪（见 registerHubRoutes）。
	common.InitEdition(dataDir)
	common.InitAuditLog(dataDir)
	common.InitEventBus(dataDir)
	if err := tasks.InitTasks(dataDir); err != nil {
		log.Printf("WARNING: tasks engine init failed: %v", err)
	} else {
		// worker 生命周期挂 ai enabled 守卫：AI 关断时运行中任务在当前步骤
		// 边界暂停落库，不再消费新任务——零足迹语义（tasks 不 import ai，
		// 这里 main.go 做接线，保持架构边界测试要求的单向依赖）。
		tasks.SetEnabledGuard(ai.IsEnabled)
		tasks.StartWorker()
	}
	if err := notifications.InitNotifications(dataDir); err != nil {
		log.Printf("WARNING: notifications init failed: %v", err)
	} else {
		// 同 tasks 接线模式：notifications 是叶子模块，不 import ai，
		// enabled 守卫由 main.go 注入（零足迹语义，关断时事件不入箱）。
		notifications.SetEnabledGuard(ai.IsEnabled)
		notifications.StartSubscriber()
	}
	// apps/base 涉及 sudo systemctl/useradd/写 unit 的能力面，纯NAS版不初始化
	// （不创建 apps.db/base.db），不是"API 照常、前端隐藏"（见版本身份拍板）。
	if common.CurrentEdition() == common.EditionHub {
		if err := apps.InitApps(dataDir); err != nil {
			log.Printf("WARNING: apps registry init failed: %v", err)
		}
		if err := base.InitBase(dataDir); err != nil {
			log.Printf("WARNING: base registry init failed: %v", err)
		}
	}
	if err := triggers.InitTriggers(dataDir); err != nil {
		log.Printf("WARNING: triggers init failed: %v", err)
	} else {
		// 同 tasks/notifications 接线模式：guard 由 main.go 注入，关断时
		// 后台循环不产生建议/通知/周报（零足迹语义）。
		triggers.SetEnabledGuard(ai.IsEnabled)
		triggers.StartLoops()
	}

	if addr := os.Getenv("LISTEN_ADDR"); addr != "" {
		listenAddr = addr
	}

	// Routes
	mux := http.NewServeMux()

	// Login (no auth required)
	mux.HandleFunc("/api/login", handleLogin)

	// Register module routes
	dashboard.RegisterRoutes(mux)
	services.RegisterRoutes(mux)
	users.RegisterRoutes(mux)
	storage.RegisterRoutes(mux)
	firewall.RegisterRoutes(mux)
	monitor.RegisterRoutes(mux)
	config.RegisterRoutes(mux)
	diskmgmt.RegisterRoutes(mux)
	system.RegisterRoutes(mux)
	backup.RegisterRoutes(mux)
	rclone.RegisterRoutes(mux)
	logs.RegisterRoutes(mux)
	diagnostics.RegisterRoutes(mux)
	update.RegisterRoutes(mux)
	events.RegisterRoutes(mux)
	filemgmt.RegisterRoutes(mux)
	ai.RegisterRoutes(mux)
	registerHubRoutes(mux, common.CurrentEdition())
	tasks.RegisterRoutes(mux, ai.IsEnabled)
	notifications.RegisterRoutes(mux, ai.IsEnabled)
	triggers.RegisterRoutes(mux, ai.IsEnabled)

	// Module SDK 统一接线：首批 LifecycleModule（version/hardware/health/
	// vault/examplemodule）经 buildModuleRegistry 进入同一个 common.Registry，
	// 统一 migrate → init → routes；鉴权后的 /api/modules 暴露模块自描述。
	// 任一模块迁移/Init 失败：只告警并隔离该模块路由，不影响其余模块。
	moduleRegistry := buildModuleRegistry()
	mux.HandleFunc("/api/modules", common.AuthMiddleware(handleModulesAPI(moduleRegistry)))
	if err := initAndRouteModuleSDK(moduleRegistry, mux, dataDir); err != nil {
		log.Printf("WARNING: module SDK registration failed: %v", err)
	}

	// Serve frontend
	frontendRoot, _ := fs.Sub(frontendFS, "frontend")
	mux.Handle("/", http.FileServer(http.FS(frontendRoot)))

	// Start scheduled rclone sync scheduler
	rclone.StartScheduler()

	// Start
	fmt.Printf("NAS Web Panel starting on %s\n", listenAddr)
	fmt.Printf("User: %s\n", nasUser)

	// 面板 HTTPS：TLS_CERT/TLS_KEY 来自 /etc/default/nas-panel-tls（applyPanelTLS 写入并通过
	// systemd EnvironmentFile 注入），两者非空且文件存在时启用 TLS，否则维持 HTTP。
	certFile := os.Getenv("TLS_CERT")
	keyFile := os.Getenv("TLS_KEY")
	if certFile != "" && keyFile != "" {
		if _, certErr := os.Stat(certFile); certErr == nil {
			if _, keyErr := os.Stat(keyFile); keyErr == nil {
				fmt.Printf("TLS: enabled (cert=%s)\n", certFile)
				log.Fatal(http.ListenAndServeTLS(listenAddr, certFile, keyFile, loggingMiddleware(mux)))
			}
		}
	}
	fmt.Println("TLS: disabled, serving HTTP")
	log.Fatal(http.ListenAndServe(listenAddr, loggingMiddleware(mux)))
}

// defaultPassAllowedPaths 默认密码仍生效时，即使未改密也必须保持可达的路径，
// 否则用户会被自己的强制改密门禁锁死。
// changePasswordPath 单独传入（依赖 GetNASUser()，不能是编译期常量）。
func defaultPassAllowedPaths(changePasswordPath string) map[string]bool {
	return map[string]bool{
		"/api/login":       true,
		"/api/version":     true,
		"/api/health":      true,
		changePasswordPath: true,
	}
}

// defaultPassGateAllowed 判定默认密码未改时该请求是否放行。
// 抽成纯函数（不依赖 http.Request 之外的全局状态）便于单测覆盖。
// 规则：
//   - 非 /api/ 路径（静态资源/前端 SPA）一律放行，否则登录页本身加载不出来；
//   - /api/ 路径必须命中白名单（登录、版本、健康检查、本人改密）才放行。
func defaultPassGateAllowed(path, nasUser string) bool {
	if !strings.HasPrefix(path, "/api/") {
		return true
	}
	changePasswordPath := "/api/users/" + nasUser + "/password"
	return defaultPassAllowedPaths(changePasswordPath)[path]
}

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s %s", r.Method, r.URL.Path, r.RemoteAddr)

		// 安全响应头：对全部响应生效（包括 /api/* 和静态资源）。
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-eval' 'unsafe-inline'; "+
				"style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'")

		// 出厂默认密码强制先改密：仅对已登录会话生效——语义是「已认证会话不得在
		// 默认密码未改时使用系统」。未认证请求（无 token / 无效 token）不在此拦截，
		// 交由各路由自身的 AuthMiddleware 回 401；否则未登录访客打开登录页时，
		// 页面上无守卫的 x-init 请求会先撞到这里拿到 403 must_change_password，
		// 被前端 api() 误判成「需要强制改密」弹出不可关闭的改密框，把登录页盖死。
		// 改密成功后 UpdateNasPass 更新内存值，IsDefaultPass() 立即变 false，
		// 后续请求不再受此门禁限制。
		if common.IsDefaultPass() && common.ValidTokenFromRequest(r) && !defaultPassGateAllowed(r.URL.Path, common.GetNASUser()) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			// 带出 username：前端据此拼出 /api/users/{username}/password 改密路径，
			// 否则刷新后前端拿不到该字段，会把改密请求打到 /api/users//password。
			w.Write([]byte(fmt.Sprintf(`{"error":"must_change_password","username":%q}`,
				common.GetNASUser())))
			return
		}

		// 注入审计标记：handler 内 LogAuditRequest 会置位，避免与中间件双写
		req, audited := common.WithAuditFlag(r)

		// 捕获响应状态码，审计记录真实结果
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, req)

		path := r.URL.Path
		if !strings.HasPrefix(path, "/api/") || r.Method == http.MethodGet {
			return
		}

		username := common.RequestUsername(r)
		ip := common.RequestIP(r)

		// 登录接口：成功/失败都要审计（含失败尝试，便于追溯暴力破解）
		if path == "/api/login" {
			user := r.FormValue("username")
			result := "success"
			detail := "user=" + user
			if rec.status != http.StatusOK {
				result = "failed"
			}
			if user != "" {
				username = user
			}
			common.LogAudit(username, "login", r.Method, path, detail, result, ip)
			return
		}

		// handler 已自行审计（带更丰富的 detail）则不重复记录
		if *audited {
			return
		}

		result := "success"
		if rec.status >= 400 {
			result = "failed"
		}
		action := classifyAction(r.Method, path)
		detail := buildLogDetail(r)
		common.LogAudit(username, action, r.Method, path, detail, result, ip)
	})
}

// statusRecorder 包装 ResponseWriter 以捕获状态码
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	s.wroteHeader = true
	return s.ResponseWriter.Write(b)
}

// Flush 透传（SSE 流式接口需要 http.Flusher）
func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap 支持 http.ResponseController / httputil.ReverseProxy
func (s *statusRecorder) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}

func classifyAction(method, path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/api/"), "/")
	if len(parts) == 0 {
		return "api"
	}
	module := parts[0]

	switch {
	case path == "/api/login":
		return "login"
	case module == "users":
		return "users"
	case module == "services":
		return "services"
	case module == "disk":
		if len(parts) > 1 && parts[1] == "wizard" {
			if strings.Contains(path, "reset") {
				return "storage_reset"
			}
			return "storage_create"
		}
		if len(parts) > 1 && parts[1] == "pool" {
			if strings.Contains(path, "delete") {
				return "storage_delete"
			}
			if strings.Contains(path, "extend") {
				return "storage_extend"
			}
			return "storage_pool"
		}
		if len(parts) > 1 && parts[1] == "folders" {
			return "storage_folder"
		}
		if len(parts) > 1 && parts[1] == "scrub" {
			return "storage_scrub"
		}
		if len(parts) > 1 && parts[1] == "replace" {
			return "storage_replace"
		}
		if len(parts) > 1 && parts[1] == "smart-scan" {
			return "storage_smart"
		}
		return "storage"
	case module == "firewall":
		return "firewall"
	case module == "monitor":
		return "monitor"
	case module == "system":
		return "system"
	case module == "backup":
		return "backup"
	case module == "rclone":
		return "rclone"
	case module == "config":
		return "config"
	case module == "logs":
		return "logs"
	case module == "dashboard":
		return "dashboard"
	case module == "version":
		return "version"
	default:
		return module
	}
}

// buildLogDetail extracts human-readable detail from the request
func buildLogDetail(r *http.Request) string {
	if r.Method == "GET" {
		return ""
	}
	r.ParseForm()
	// Try common field names
	for _, key := range []string{"name", "username", "path", "folder_name", "service", "pool"} {
		if v := r.FormValue(key); v != "" {
			return key + "=" + v
		}
	}
	// Storage-specific detail: mode/disks for wizard, pool_type for delete
	if v := r.FormValue("mode"); v != "" {
		detail := "mode=" + v
		if disks := r.FormValue("disks"); disks != "" {
			detail += " disks=" + disks
		}
		return detail
	}
	if v := r.FormValue("pool_type"); v != "" {
		return "pool_type=" + v + " device=" + r.FormValue("pool_device")
	}
	if v := r.FormValue("vg_name"); v != "" {
		return "vg=" + v + " disk=" + r.FormValue("disk")
	}
	return ""
}

func handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error": "method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	ip := loginRequestIP(r)
	if allowed, retryAfter := loginLimiter.Allow(ip); !allowed {
		http.Error(w, fmt.Sprintf(`{"error": "失败次数过多，请稍后重试", "retry_after": %d}`, retryAfter),
			http.StatusTooManyRequests)
		return
	}

	username := r.FormValue("username")
	password := r.FormValue("password")

	// Constant-time comparison to prevent timing side-channel attacks
	userMatch := subtle.ConstantTimeCompare([]byte(username), []byte(nasUser))
	passMatch := subtle.ConstantTimeCompare([]byte(password), []byte(common.GetNasPass()))
	if userMatch != 1 || passMatch != 1 {
		loginLimiter.Fail(ip)
		http.Error(w, `{"error": "invalid credentials"}`, http.StatusUnauthorized)
		return
	}

	// 两步验证：启用后必须提供 TOTP 验证码
	if system.TOTPEnabled() {
		totp := r.FormValue("totp")
		if totp == "" {
			common.JSONResponse(w, map[string]interface{}{"2fa_required": true})
			return
		}
		if !system.VerifyLoginTOTP(totp) {
			loginLimiter.Fail(ip)
			http.Error(w, `{"error": "验证码错误"}`, http.StatusUnauthorized)
			return
		}
	}

	loginLimiter.Success(ip)

	token, err := common.CreateToken(username)
	if err != nil {
		http.Error(w, `{"error": "token creation failed"}`, http.StatusInternalServerError)
		return
	}

	common.JSONResponse(w, map[string]interface{}{
		"token":    token,
		"username": username,
		// 仍是出厂默认密码时，前端强制进入改密流程
		"must_change_password": subtle.ConstantTimeCompare([]byte(password), []byte(defaultPass)) == 1,
	})
}
