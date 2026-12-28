// downloader 是可选托管应用「下载中心」的入口：装配内嵌 aria2c 子进程
// 与 SSO 验签 REST API + 内嵌前端。零第三方依赖，结构、SSO 验签、双前
// 缀路由、健康检查全照 examples/nas-photos 的模式。
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8093" // 裸跑调试默认值；核心托管时 unit.tpl 恒注入 __PORT__。
	}
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "./data" // 裸跑调试默认值。
	}
	storageDir := os.Getenv("STORAGE_DIR")
	if storageDir == "" {
		storageDir = "/data/nas1/downloads" // manifest permissions.storage 声明的约定值。
	}
	secret := os.Getenv("NAS_SECRET")

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatalf("创建 DATA_DIR 失败: %v", err)
	}

	settingsPath := dataDir + "/settings.json"
	settings, err := loadSettings(settingsPath)
	if err != nil {
		log.Printf("读取 settings.json 失败，使用默认值: %v", err)
	}

	secretHex, err := ensureSecret(dataDir)
	if err != nil {
		log.Fatalf("生成 aria2 rpc-secret 失败: %v", err)
	}

	binPath, err := ensureExtracted(dataDir, embeddedAria2c)
	if err != nil {
		log.Fatalf("提取 aria2c 失败: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	proc, err := startAria2(ctx, binPath, dataDir, storageDir, secretHex, settings)
	if err != nil {
		log.Fatalf("启动 aria2c 失败: %v", err)
	}

	backend := &aria2ClientBackend{client: proc.Client()}
	go runLimitScheduler(ctx, backend, settingsPath, 30*time.Second, time.Now)
	apiSrv := newAPIServer(secret, backend, settingsPath, storageDir, uiAssets)

	mux := http.NewServeMux()
	registerAPIRoutes(mux, apiSrv)

	httpSrv := &http.Server{
		Addr:    ":" + port,
		Handler: mux,
	}

	go func() {
		log.Printf("downloader listening on :%s (DATA_DIR=%q STORAGE_DIR=%q)", port, dataDir, storageDir)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP 服务异常退出: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	<-sigCh
	log.Printf("收到停止信号，开始优雅关闭")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("关闭 HTTP 服务出错: %v", err)
	}

	cancel() // 通知 aria2 监管 goroutine 不再重启

	stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer stopCancel()
	if err := proc.Stop(stopCtx); err != nil {
		log.Printf("停止 aria2c 出错: %v", err)
	}

	os.Exit(0)
}
