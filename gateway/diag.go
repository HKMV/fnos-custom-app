package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// 诊断端点：升级后「图标列表空了」这类问题，现场只有两处真相 ——
// 一是 CGI 自己返回了什么，二是两张表里还剩几行。
// 不提供这个，只能靠猜（SSH 都没有的环境下更没辙）。
func (g *gateway) serveDiag(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"diag_rev":  "diagrev-snapshot-total-77",
		"version":   appVersion(),
		"prefix":    g.cfg.Prefix,
		"datadir":   g.cfg.DataDir,
		"appdest":   g.cfg.AppDest,
		"cgi":       g.cfg.CGIPath,
		"workdir":   g.cfg.WorkDir,
		"socket":    g.cfg.Socket,
		"uri_mode":  g.cfg.URIMode,
		"heal":      g.cfg.Heal,
		"normalize": g.cfg.Normalize,
	}

	g.mu.Lock()
	out["heal_last_at"] = g.lastHealAt.Format(time.RFC3339)
	out["heal_last_out"] = g.lastHealOut
	out["heal_last_err"] = g.lastHealErr
	out["heal_runs"] = g.healCount.Load()
	out["normalize_last_out"] = g.lastNormOut
	out["normalize_last_err"] = g.lastNormErr
	g.mu.Unlock()

	out["cgi_errors"] = g.cgiErrors.Load()
	out["requests"] = g.reqCount.Load()

	// 1) CGI 到底回什么：内部发一个和前端一样的列表请求
	out["probe"] = g.probeIcons()

	// 2) 库里还剩多少行
	out["db"] = g.probeDB()

	// 3) 图标快照（历史版本没存过就是 null）
	if b, err := os.ReadFile(g.snapshotPath()); err == nil {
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

// probeIcons 走一遍和前端一模一样的通道，把状态码、字节数和正文开头带回来。
func (g *gateway) probeIcons() map[string]any {
	q := url.Values{}
	q.Set("page", "1")
	q.Set("pageSize", "5")
	path := "/api/icons"
	req := &http.Request{
		Method: http.MethodGet,
		URL:    &url.URL{Path: path, RawQuery: q.Encode()},
		Host:   "127.0.0.1",
		Header: http.Header{},
	}
	status, _, body, err := g.callCGI(req, path)
	res := map[string]any{
		"path":   path + "?" + q.Encode(),
		"status": status,
		"bytes":  len(body),
	}
	if err != nil {
		// 走到这里说明网关没能执行 index.cgi，和「库里没数据」完全是两回事
		res["error"] = err.Error()
		res["verdict"] = "cgi_failed"
		return res
	}
	if len(body) > 2000 {
		res["body_head"] = string(body[:2000])
		res["truncated"] = true
	} else {
		res["body_head"] = string(body)
	}
	if status != http.StatusOK {
		res["verdict"] = fmt.Sprintf("cgi_status_%d", status)
		return res
	}
	var top struct {
		Data  []any `json:"data"`
		Total *int  `json:"total"`
	}
	if err := json.Unmarshal(body, &top); err != nil {
		res["verdict"] = "cgi_not_json"
		return res
	}
	res["rows"] = len(top.Data)
	if top.Total != nil {
		res["total"] = *top.Total
	}
	if len(top.Data) == 0 {
		res["verdict"] = "empty_list"
	} else {
		res["verdict"] = "ok"
	}
	return res
}

// probeDB 直接查两张表，看登记行还在不在。
func (g *gateway) probeDB() map[string]any {
	res := map[string]any{}
	idRaw, err := g.runPSQL("-d", "appcenter", "-tAc",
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

	if n, err := g.runPSQL("-d", "appcenter", "-tAc",
		`select count(*) from app_service where app_id = `+appID); err != nil {
		res["app_service_error"] = err.Error()
	} else {
		res["app_service_rows"] = strings.TrimSpace(n)
	}
	if n, err := g.runPSQL("-d", "appcenter", "-tAc",
		`select count(*) from app_service where app_id = `+appID+" and service_name like 'customIcon.%'"); err != nil {
		res["app_service_error"] = err.Error()
	} else {
		res["app_service_custom_rows"] = strings.TrimSpace(n)
	}
	// entry 是自愈的数据源：它空了就补不回来了
	if n, err := g.runPSQL("-d", "trim_sac", "-tAc",
		`select count(*) from entry where service_name like 'customIcon.%'`); err != nil {
		res["entry_error"] = err.Error()
	} else {
		res["entry_rows"] = strings.TrimSpace(n)
	}
	if names, err := g.runPSQL("-d", "trim_sac", "-tAc",
		`select coalesce(string_agg(service_name, ','), '') from entry where service_name like 'customIcon.%'`); err != nil {
		res["entry_error"] = err.Error()
	} else if names = strings.TrimSpace(names); names != "" {
		res["entry_names"] = names
	}
	// 每个条目里还剩什么地址信息：反推不出端口的那种，只能靠用户手动补
	if detail, err := g.runPSQL("-d", "trim_sac", "-tAc",
		`select service_name || E' => ' || coalesce(left(url::text, 160), '<NULL>')`+
			` from entry where service_name like 'customIcon.%' order by service_name`); err == nil {
		if s := strings.TrimSpace(detail); s != "" {
			res["entry_detail"] = strings.Split(s, "\n")
		}
	}
	// app_service 侧的坏行（NULL 列）：这里不列明细，只报数，够判断修没修好
	if n, err := g.runPSQL("-d", "appcenter", "-tAc",
		`select count(*) from app_service where app_id = `+appID+
			` and (url is null or title is null or icon is null or "type" is null or control is null)`); err == nil {
		res["null_rows"] = strings.TrimSpace(n)
	}
	return res
}

// serveRestore 手动触发一次自愈：用户点「恢复」才动库，不偷偷改。
func (g *gateway) serveRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "需要 POST"})
		return
	}
	if !g.cfg.Heal {
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok": false, "error": "自愈被 CUSTOMICON_HEAL 关掉了，先在应用设置里打开",
		})
		return
	}
	res, err := g.healIcons()
	payload := map[string]any{"ok": err == nil, "out": res}
	if err != nil {
		payload["error"] = err.Error()
	}
	// 恢复完立刻再探一次，直接告诉用户「现在还剩几条」
	payload["probe"] = g.probeIcons()
	if b, e := g.exportSnapshot(); e == nil && b {
		payload["snapshot_saved"] = true
	}
	writeJSON(w, http.StatusOK, payload)
}

// 与 platform 无关的小工具，避免 diag 里到处 io.Copy
var _ = io.Discard
