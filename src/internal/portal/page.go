package portal

import (
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// accessModeKey 说清楚这次是怎么访问到 NAS 的：内网直连（lan），还是 FN Connect 中继（wan）。
// 判定规则和前端 src/shared/urls.js 的 isLan 保持一致，两层的页脚才不会互相打架。
func accessModeKey(r *http.Request) string {
	host := r.Host
	if host == "" {
		host = r.URL.Host
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "" || host == "localhost" || host == "::1" || strings.HasSuffix(host, ".local") {
		return "lan"
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() {
			return "lan"
		}
	}
	return "wan"
}

// AccessModeKey 给接口/前端用的访问方式：lan / wan。
func AccessModeKey(r *http.Request) string { return accessModeKey(r) }

// AccessModeLabel 给页脚用的人话：内网直连 / 外网中继。
func AccessModeLabel(r *http.Request) string {
	if accessModeKey(r) == "lan" {
		return "内网直连"
	}
	return "外网中继"
}

// RenderPage 输出第一层门户页：Vite 构建出来的 web/portal.html（静态页，
// 版本号与访问方式由 /__portal/state 给，网关这里不做模板替换）。
func (p *Portal) RenderPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "gateway: 门户页只支持 GET", http.StatusMethodNotAllowed)
		return
	}
	file := filepath.Join(p.webDir, "portal.html")
	body, err := os.ReadFile(file)
	if err != nil {
		log.Printf("读不到门户页 %s: %v（前端产物没打进去？先跑 tools/build/build-frontend.ps1）", file, err)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("gateway: 前端产物缺失（web/portal.html）\n"))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(body)
}
