// ui.go 提供内嵌的静态前端页面：单文件 index.html（内联 CSS/JS，无第三
// 方 CDN），通过 go:embed 打进二进制，挂载在裸路径 `/` 与核心反代前缀
// `/apps/downloader/` 下。
package main

import (
	"embed"
	"net/http"
	"path"
	"strings"
)

//go:embed assets/ui
var uiAssets embed.FS

const uiIndexPath = "assets/ui/index.html"

// registerUIRoutes 把静态页面挂到裸路径与 /apps/downloader 前缀下。
func registerUIRoutes(mux *http.ServeMux, s *apiServer) {
	for _, prefix := range []string{"", "/apps/downloader"} {
		mux.HandleFunc(prefix+"/", s.serveUI(prefix))
	}
}

// serveUI 返回处理静态资源请求的 handler：index.html 走内联根路径，其
// 它文件尝试按同名文件映射到 assets/ui/ 下，找不到则回落 index（保险，
// 当前前端是单文件无需要但预留扩展空间）。统一关闭缓存，避免更新后浏览
// 器拿到旧版本前端。
func (s *apiServer) serveUI(prefix string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(r.URL.Path, prefix)
		rel = strings.TrimPrefix(rel, "/")

		w.Header().Set("Cache-Control", "no-store")

		if rel == "" {
			serveEmbeddedFile(w, r, uiIndexPath)
			return
		}

		clean := path.Clean(rel)
		if strings.HasPrefix(clean, "..") {
			serveEmbeddedFile(w, r, uiIndexPath)
			return
		}

		candidate := "assets/ui/" + clean
		if data, err := uiAssets.ReadFile(candidate); err == nil {
			w.Header().Set("Content-Type", contentTypeFor(candidate))
			w.Write(data)
			return
		}
		serveEmbeddedFile(w, r, uiIndexPath)
	}
}

func serveEmbeddedFile(w http.ResponseWriter, r *http.Request, name string) {
	data, err := uiAssets.ReadFile(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentTypeFor(name))
	w.Write(data)
}

func contentTypeFor(name string) string {
	switch {
	case strings.HasSuffix(name, ".html"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(name, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(name, ".js"):
		return "application/javascript; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}
