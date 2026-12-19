package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/HKMV/fnos-custom-app/internal/db"
	"github.com/HKMV/fnos-custom-app/internal/version"
)

// 诊断端点：升级后「图标列表空了」这类问题，现场只有两处真相 ——
// 一是图标接口自己返回了什么，二是两张表里还剩几行。
// 不提供这个，只能靠猜（SSH 都没有的环境下更没辙）。
func (s *Server) serveDiag(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"diag_rev":   "diagrev-native-api-78",
		"version":    version.AppVersion(),
		"prefix":     s.cfg.Prefix,
		"api":        "native",
		"datadir":    s.cfg.DataDir,
		"appdest":    s.cfg.AppDest,
		"images_dir": s.cfg.ImagesDir,
		"socket":     s.cfg.Socket,
		"heal":       s.cfg.Heal,
		"normalize":  s.cfg.Normalize,
	}

	healSt := s.heal.HealStatus()
	out["heal_last_at"] = healSt["last_at"]
	out["heal_last_out"] = healSt["last_out"]
	out["heal_last_err"] = healSt["last_err"]
	out["heal_runs"] = healSt["runs"]
	normSt := s.heal.NormStatus()
	out["normalize_last_out"] = normSt["last_out"]
	out["normalize_last_err"] = normSt["last_err"]

	out["requests"] = s.reqCount.Load()

	// 1) 图标接口到底回什么：直接走一遍和前端一样的列表查询
	out["probe"] = s.probeIcons()

	// 2) 库里还剩多少行
	out["db"] = s.probeDB()

	// 3) 图标快照（历史版本没存过就是 null）
	if b, err := os.ReadFile(s.store.Path()); err == nil {
		var s struct {
			At    string           `json:"at"`
			Total int              `json:"total"`
			Rows  []map[string]any `json:"rows"`
		}
		if json.Unmarshal(b, &s) == nil {
			out["snapshot"] = map[string]any{"at": s.At, "count": len(s.Rows), "total": s.Total}
		} else {
			out["snapshot"] = map[string]any{"error": "快照解析失败"}
		}
	} else {
		out["snapshot"] = nil
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}

// probeIcons 走一遍和前端一样的列表查询，把条数和结论带回来。
func (s *Server) probeIcons() map[string]any {
	rows, total, err := s.api.List(1, 5, "", "")
	res := map[string]any{
		"path": "/api/icons?page=1&pageSize=5",
		"api":  "native",
	}
	if err != nil {
		// 走到这里说明库/psql 不可用，和「库里没数据」完全是两回事
		res["error"] = err.Error()
		res["verdict"] = "api_failed"
		return res
	}
	res["rows"] = len(rows)
	res["total"] = total
	if len(rows) == 0 {
		res["verdict"] = "empty_list"
	} else {
		res["verdict"] = "ok"
	}
	return res
}

// probeDB 直接查两张表，看登记行还在不在。
func (s *Server) probeDB() map[string]any {
	res := map[string]any{}
	idRaw, err := db.Run("-d", "appcenter", "-tAc",
		`select id from app where app_name = 'customIcon'`)
	if err != nil {
		res["app_query_error"] = err.Error()
		return res
	}
	appID := strings.TrimSpace(idRaw)
	res["app_id"] = appID
	if appID == "" {
		res["app_row"] = false
		return res
	}
	res["app_row"] = true

	if n, err := db.Run("-d", "appcenter", "-tAc",
		`select count(*) from app_service where app_id = `+appID); err != nil {
		res["app_service_error"] = err.Error()
	} else {
		res["app_service_rows"] = strings.TrimSpace(n)
	}
	if n, err := db.Run("-d", "appcenter", "-tAc",
		`select count(*) from app_service where app_id = `+appID+" and service_name like 'customIcon.%'"); err != nil {
		res["app_service_error"] = err.Error()
	} else {
		res["app_service_custom_rows"] = strings.TrimSpace(n)
	}
	// entry 是自愈的数据源：它空了就补不回来了
	if n, err := db.Run("-d", "trim_sac", "-tAc",
		`select count(*) from entry where service_name like 'customIcon.%'`); err != nil {
		res["entry_error"] = err.Error()
	} else {
		res["entry_rows"] = strings.TrimSpace(n)
	}
	if names, err := db.Run("-d", "trim_sac", "-tAc",
		`select coalesce(string_agg(service_name, ','), '') from entry where service_name like 'customIcon.%'`); err != nil {
		res["entry_error"] = err.Error()
	} else if names = strings.TrimSpace(names); names != "" {
		res["entry_names"] = names
	}
	// 每个条目里还剩什么地址信息：反推不出端口的那种，只能靠用户手动补
	if detail, err := db.Run("-d", "trim_sac", "-tAc",
		`select service_name || E' => ' || coalesce(left(url::text, 160), '<NULL>')`+
			` from entry where service_name like 'customIcon.%' order by service_name`); err == nil {
		if s := strings.TrimSpace(detail); s != "" {
			res["entry_detail"] = strings.Split(s, "\n")
		}
	}
	// app_service 侧的坏行（NULL 列）：这里不列明细，只报数，够判断修没修好
	if n, err := db.Run("-d", "appcenter", "-tAc",
		`select count(*) from app_service where app_id = `+appID+
			` and (url is null or title is null or icon is null or "type" is null or control is null)`); err == nil {
		res["null_rows"] = strings.TrimSpace(n)
	}
	return res
}

// serveRestore 手动触发一次自愈：用户点「恢复」才动库，不偷偷改。
func (s *Server) serveRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "需要 POST"})
		return
	}
	if !s.cfg.Heal {
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok": false, "error": "自愈被 CUSTOMICON_HEAL 关掉了，先在应用设置里打开",
		})
		return
	}
	res, err := s.heal.Run()
	payload := map[string]any{"ok": err == nil, "out": res}
	if err != nil {
		payload["error"] = err.Error()
	}
	// 恢复完立刻再探一次，直接告诉用户「现在还剩几条」
	payload["probe"] = s.probeIcons()
	if b, e := s.exportSnapshot(); e == nil && b {
		payload["snapshot_saved"] = true
	}
	writeJSON(w, http.StatusOK, payload)
}

// exportSnapshot 主动拉一份全量列表存盘（恢复流程里用）。
func (s *Server) exportSnapshot() (bool, error) {
	rows, _, err := s.api.List(1, 500, "", "")
	if err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, nil
	}
	s.store.MarkSaved()
	return true, s.store.Write(rows)
}
