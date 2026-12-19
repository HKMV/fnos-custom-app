package server

// 前端出盘：Vite 构建产物（<appdest>/web）里的 portal.html / admin.html / assets/*，
// 以及 <appdest>/ui/images 下的图标文件。图标接口是网关原生的（internal/api）。

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// serveWeb 处理门户页、管理 SPA 与静态资源。命中返回 true；未命中交回后面的路由。
func (s *Server) serveWeb(w http.ResponseWriter, r *http.Request, pathInfo string) bool {
	webDir := s.cfg.WebDir
	if webDir == "" {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	switch {
	case pathInfo == "/" || pathInfo == "/index.html" || pathInfo == "/portal.html":
		// 首页永远是门户层；?admin=1 且已授权时出管理界面（历史入口，前端会改写到 /admin/）
		wantsAdmin := strings.TrimSpace(r.URL.Query().Get("admin")) == "1"
		if wantsAdmin && (s.portal == nil || s.portal.Authed(r)) {
			return s.serveWebHTML(w, r, filepath.Join(webDir, "admin.html"))
		}
		return s.serveWebHTML(w, r, filepath.Join(webDir, "portal.html"))

	case pathInfo == "/admin" || pathInfo == "/admin.html" || strings.HasPrefix(pathInfo, "/admin/"):
		// 管理 SPA：/admin/、/admin/add、/admin/edit/1 都由前端路由接管
		return s.serveWebHTML(w, r, filepath.Join(webDir, "admin.html"))

	case strings.HasPrefix(pathInfo, "/assets/"):
		return s.serveWebFile(w, r, webDir, pathInfo, "public, max-age=31536000, immutable")

	case strings.HasPrefix(pathInfo, "/images/"):
		// 图标文件（<appdest>/ui/images/*）。老 CGI 读 ../dist/images，dist 去掉后 500，
		// 这里由网关出盘：/images/icon_256.png → ImagesDir/icon_256.png
		if s.cfg.ImagesDir == "" {
			return false
		}
		return s.serveWebFile(w, r, s.cfg.ImagesDir, strings.TrimPrefix(pathInfo, "/images"), "public, max-age=86400")

	case pathInfo == "/favicon.svg" || pathInfo == "/favicon.ico" || pathInfo == "/favicon.png":
		if s.serveWebFile(w, r, webDir, pathInfo, "public, max-age=86400") {
			return true
		}
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}

func (s *Server) serveWebHTML(w http.ResponseWriter, r *http.Request, file string) bool {
	body, err := os.ReadFile(file)
	if err != nil {
		log.Printf("读不到前端页面 %s: %v（先跑 tools/build/build-frontend.ps1 生成 app/web）", file, err)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte("gateway: 前端产物缺失（" + filepath.Base(file) + "）\n"))
		}
		return true
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return true
	}
	_, _ = w.Write(body)
	return true
}

func (s *Server) serveWebFile(w http.ResponseWriter, r *http.Request, webDir, pathInfo, cacheControl string) bool {
	clean := filepath.Clean(filepath.FromSlash(pathInfo))
	if strings.HasPrefix(clean, "..") || strings.Contains(clean, ".."+string(os.PathSeparator)) {
		return false
	}
	root := filepath.Clean(webDir)
	full := filepath.Join(root, clean)
	if !strings.HasPrefix(full, root+string(os.PathSeparator)) {
		return false
	}
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		return false
	}
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, full)
	return true
}
