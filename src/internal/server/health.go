package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"

	"github.com/HKMV/fnos-custom-app/internal/version"
)

// serveHealth 输出 /__gateway/health：现场排查先看这个。
func (s *Server) serveHealth(w http.ResponseWriter) {
	_, portalErr := os.Stat(filepath.Join(s.cfg.WebDir, "portal.html"))
	_, adminErr := os.Stat(filepath.Join(s.cfg.WebDir, "admin.html"))
	// 图标仓现状：现场排查「升级后图标没了」第一眼要看的就是这个（仓还在不在、几条）
	storeInfo := map[string]any{
		"path":    s.store.Path(),
		"datadir": s.cfg.DataDir,
		"present": false,
	}
	if snap := s.store.Read(); snap != nil {
		storeInfo["present"] = true
		storeInfo["at"] = snap.At
		storeInfo["version"] = snap.Version
		storeInfo["rows"] = len(snap.Rows)
		storeInfo["entries"] = len(snap.Entries)
	}
	payload := map[string]any{
		"version":     version.Version,
		"prefix":      s.cfg.Prefix,
		"api":         "native",
		"appdest":     s.cfg.AppDest,
		"web_dir":     s.cfg.WebDir,
		"images_dir":  s.cfg.ImagesDir,
		"socket":      s.cfg.Socket,
		"web_present": portalErr == nil && adminErr == nil,
		"store":       storeInfo,
		"requests":    s.reqCount.Load(),
		"normalize":   s.heal.NormStatus(),
		"heal":        s.heal.HealStatus(),
		"images":      s.heal.ImageStatus(),
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}
