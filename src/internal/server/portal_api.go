package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/HKMV/fnos-custom-app/internal/heal"
	"github.com/HKMV/fnos-custom-app/internal/portal"
	"github.com/HKMV/fnos-custom-app/internal/version"
)

func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	if v := r.Header.Get("X-Real-IP"); v != "" {
		return strings.TrimSpace(v)
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		return host[:i]
	}
	return host
}

// ---- HTTP

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// servePortalAPI 处理 /__portal/* 下的登录、登出、设置密码与状态查询。
func (s *Server) servePortalAPI(w http.ResponseWriter, r *http.Request, pathInfo string) {
	p := s.portal
	action := strings.TrimPrefix(pathInfo, "/__portal")
	action = strings.Trim(action, "/")
	ip := clientIP(r)

	switch action {
	case "state":
		writeJSON(w, http.StatusOK, map[string]any{
			"configured":   p.Configured(),
			"authed":       p.Authed(r),
			"version":      version.AppVersion(),
			"min_password": portal.MinPasswordLen,
			"mode":         portal.AccessModeKey(r),
			"prefix":       s.cfg.Prefix,
		})
		return
	case "diag":
		if !p.Authed(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "需要先登录管理密码"})
			return
		}
		s.serveDiag(w, r)
		return
	case "restore":
		if !p.Authed(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "需要先登录管理密码"})
			return
		}
		s.serveRestore(w, r)
		return
	case "installed":
		// 哪些条目已经装到系统图标（trim_sac.entry 里有一行）——编辑表单的开关靠它回显
		if !p.Authed(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "需要先登录管理密码"})
			return
		}
		names, err := s.heal.SystemEntryNames("customIcon")
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": false, "error": err.Error(), "names": []string{},
				"last": heal.LastSysEntry(),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "names": names, "last": heal.LastSysEntry()})
		return
	case "login":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "需要 POST"})
			return
		}
		if p.TooManyFails(ip) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "尝试次数过多，请一分钟后再试"})
			return
		}
		if !p.Configured() {
			writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "还没有设置管理密码"})
			return
		}
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式不对"})
			return
		}
		if !p.Verify(body.Password) {
			p.NoteFail(ip)
			log.Printf("管理登录失败（%s）", ip)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "密码不对"})
			return
		}
		p.ClearFails(ip)
		p.SetCookie(w, r, p.NewCookieValue(), int(portal.SessionTTL.Seconds()))
		log.Printf("管理登录成功（%s）", ip)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case "logout":
		p.SetCookie(w, r, "", -1)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case "password":
		// 首次设置：未设置过即可直接设；改密码：必须已登录且旧密码正确
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "需要 POST"})
			return
		}
		var body struct {
			Old      string `json:"old"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式不对"})
			return
		}
		if p.Configured() {
			if !p.Authed(r) {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "请先登录"})
				return
			}
			if !p.Verify(body.Old) {
				p.NoteFail(ip)
				writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "原密码不对"})
				return
			}
		}
		if err := p.SetPassword(body.Password); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		// 设完直接登录，省一次输入
		p.SetCookie(w, r, p.NewCookieValue(), int(portal.SessionTTL.Seconds()))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未知操作"})
	}
}
