package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/HKMV/fnos-custom-app/internal/config"
	"github.com/HKMV/fnos-custom-app/internal/iconurl"
)

// AppName 是本应用在 fnOS 里的 app 名（service_name 前缀、entry 前缀都用它）。
const AppName = "customIcon"

// AppSelfService 是 ui/config 里声明的那条「应用自己」，不是用户图标。
const AppSelfService = AppName + ".Application"

// DefaultIcon 是没有自定义图标时用的默认图（相对 ui/ 的路径，库里也是这个形态）。
const DefaultIcon = "ui/images/icon_256.png"

// DefaultControlJSON 与 index.cgi / heal 写进 control 列的值一致。
const DefaultControlJSON = `{"show":0,"showRoute":0,"auth":0,"port":1,"path":1,"fullUrl":1,` +
	`"accessPerm":"editable","portPerm":"readonly","pathPerm":"readonly","fullUrlPerm":"editable"}`

// maxBodyBytes 是写接口请求体上限（图标 base64 最大 8MB，留足余量）。
const maxBodyBytes = 24 << 20

// WriteInfo 是一次保存（新增/更新）之后要同步出去的信息：
// 规整/自愈、装/卸系统图标（trim_sac.entry）都靠它。
type WriteInfo struct {
	ID      int64
	Name    string // customIcon.<name>
	Title   string
	Icon    string // ui/images/<file>
	Port    string
	Path    string
	FullURL string
	Install bool // 显示在 NAS 桌面 / 手机 App
	Touch   bool // 请求里带了 ci_install_system 开关
}

// Hooks 是 API 与网关其余部分的接缝（都不许阻塞请求）。
type Hooks struct {
	AfterList   func(rows []map[string]any) // 列表读成功：顺手存图标快照
	AfterWrite  func(info WriteInfo)        // 保存成功：规整 / 自愈 / 系统图标同步 / 快照
	AfterDelete func(serviceName string)    // 删除成功：摘系统图标 + 重建图标仓
	FillIcon    func(m map[string]any)      // 请求没带图标：按端口+路径去目标站点抓 favicon
	Restart     func()                      // 重载服务
}

// API 是图标接口的处理器。
type API struct {
	cfg   config.Config
	st    Store
	hooks Hooks
}

// New 装配一个 API。
func New(cfg config.Config, st Store, hooks Hooks) *API {
	return &API{cfg: cfg, st: st, hooks: hooks}
}

// Serve 处理 /api/* 下的请求；不是已知接口返回 false（由调用方兜 404）。
func (a *API) Serve(w http.ResponseWriter, r *http.Request, pathInfo string) bool {
	switch {
	case pathInfo == "/api/icons":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "只支持 GET")
			return true
		}
		a.handleList(w, r)
		return true

	case pathInfo == "/api/services" || pathInfo == "/api/services/":
		if r.Method != http.MethodPost {
			writeErr(w, http.StatusMethodNotAllowed, "只支持 POST")
			return true
		}
		a.handleCreate(w, r)
		return true

	case strings.HasPrefix(pathInfo, "/api/services/"):
		idStr := strings.Trim(strings.TrimPrefix(pathInfo, "/api/services/"), "/")
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			a.handleGet(w, idStr)
		case http.MethodPut, http.MethodPatch:
			a.handleUpdate(w, r, idStr)
		case http.MethodDelete:
			a.handleDelete(w, idStr)
		default:
			writeErr(w, http.StatusMethodNotAllowed, "不支持的方法")
		}
		return true

	case strings.HasPrefix(pathInfo, "/api/check/"):
		a.handleCheck(w, strings.TrimPrefix(pathInfo, "/api/check/"))
		return true

	case strings.HasPrefix(pathInfo, "/api/restartService/"):
		a.handleRestart(w, r)
		return true
	}
	return false
}

// ---------------------------------------------------------------- 列表 / 详情

func normPageSize(page, size int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	if size > 500 {
		size = 500
	}
	return page, size
}

// List 是列表接口的实现本体（诊断接口也直接用它，免得绕一圈 HTTP）。
func (a *API) List(page, size int, serviceName, title string) ([]map[string]any, int, error) {
	page, size = normPageSize(page, size)
	rows, total, err := a.st.List(Filter{ServiceName: serviceName, Title: title}, page, size)
	if err != nil {
		return nil, 0, err
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, a.present(row, false))
	}
	if a.hooks.AfterList != nil && len(out) > 0 {
		a.hooks.AfterList(out)
	}
	return out, total, nil
}

func (a *API) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, size := normPageSize(atoiOr(q.Get("page"), 1), atoiOr(q.Get("pageSize"), 10))
	data, total, err := a.List(page, size, q.Get("service_name"), q.Get("title"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data, "page": page, "size": size, "total": total})
}

func (a *API) handleGet(w http.ResponseWriter, idStr string) {
	id, ok := parseID(idStr)
	if !ok {
		writeErr(w, http.StatusNotFound, "服务不存在")
		return
	}
	row, found, err := a.st.Get(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, "服务不存在")
		return
	}
	writeJSON(w, http.StatusOK, a.present(row, true))
}

// ---------------------------------------------------------------- 新增 / 更新 / 删除

func (a *API) handleCreate(w http.ResponseWriter, r *http.Request) {
	m, err := decodeBody(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不对")
		return
	}
	bare := bareServiceName(m)
	if err := validateName(bare); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	full := AppName + "." + bare
	n, err := a.st.Count(full)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if n > 0 {
		writeErr(w, http.StatusConflict, "服务名称已存在")
		return
	}

	if strings.TrimSpace(getStr(m, "iconBase64")) == "" && a.hooks.FillIcon != nil {
		a.hooks.FillIcon(m)
	}
	port, path := canonicalize(m, a.cfg.Prefix)
	icon, err := a.iconForWrite(bare, m, "")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	row := Row{
		ServiceName: full,
		Title:       firstNonEmpty(strings.TrimSpace(getStr(m, "title")), bare),
		Desc:        getStr(m, "desc"),
		Icon:        icon,
		Type:        firstNonEmpty(strings.TrimSpace(getStr(m, "type")), "iframe"),
		URL:         getStr(m, "url"),
		DefaultURL:  getStr(m, "default_url"),
		FullURL:     getStr(m, "full_url"),
		IsAdmin:     parseIfAdmin(m, true),
		Control:     DefaultControlJSON,
	}
	id, err := a.st.Insert(row)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.afterWrite(m, WriteInfo{ID: id, Name: full, Title: row.Title, Icon: row.Icon, Port: port, Path: path, FullURL: row.FullURL})
	w.WriteHeader(http.StatusCreated)
}

func (a *API) handleUpdate(w http.ResponseWriter, r *http.Request, idStr string) {
	id, ok := parseID(idStr)
	if !ok {
		writeErr(w, http.StatusNotFound, "服务不存在")
		return
	}
	row, found, err := a.st.Get(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !found {
		writeErr(w, http.StatusNotFound, "服务不存在")
		return
	}
	m, err := decodeBody(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "请求格式不对")
		return
	}
	bare := bareServiceName(m)
	if bare == "" {
		bare = strings.TrimPrefix(row.ServiceName, AppName+".")
	}
	if err := validateName(bare); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	full := AppName + "." + bare
	if full != row.ServiceName {
		n, err := a.st.Count(full)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if n > 0 {
			writeErr(w, http.StatusConflict, "服务名称已存在")
			return
		}
	}

	if strings.TrimSpace(getStr(m, "iconBase64")) == "" && a.hooks.FillIcon != nil {
		a.hooks.FillIcon(m)
	}
	port, path := canonicalize(m, a.cfg.Prefix)
	icon, err := a.iconForWrite(bare, m, row.Icon)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	row.ServiceName = full
	row.Title = firstNonEmpty(strings.TrimSpace(getStr(m, "title")), row.Title)
	row.Icon = icon
	row.Type = firstNonEmpty(strings.TrimSpace(getStr(m, "type")), firstNonEmpty(row.Type, "iframe"))
	row.URL = getStr(m, "url")
	row.DefaultURL = getStr(m, "default_url")
	row.FullURL = getStr(m, "full_url")
	row.IsAdmin = parseIfAdmin(m, row.IsAdmin)
	if strings.TrimSpace(row.Control) == "" {
		row.Control = DefaultControlJSON
	}
	if err := a.st.Update(id, row); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.afterWrite(m, WriteInfo{ID: id, Name: full, Title: row.Title, Icon: row.Icon, Port: port, Path: path, FullURL: row.FullURL})
	w.WriteHeader(http.StatusOK)
}

func (a *API) handleDelete(w http.ResponseWriter, idStr string) {
	id, ok := parseID(idStr)
	if !ok {
		w.WriteHeader(http.StatusOK) // 幂等：删不存在的也是成功
		return
	}
	row, found, err := a.st.Get(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if found {
		if err := a.st.Delete(id); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if a.hooks.AfterDelete != nil && strings.TrimSpace(row.ServiceName) != "" {
			a.hooks.AfterDelete(row.ServiceName)
		}
	}
	w.WriteHeader(http.StatusOK)
}

// ---------------------------------------------------------------- 重名检查 / 重载

func (a *API) handleCheck(w http.ResponseWriter, rest string) {
	name := rest
	if dec, err := url.PathUnescape(rest); err == nil {
		name = dec
	}
	name = strings.TrimSpace(name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "缺少服务名称")
		return
	}
	if !strings.HasPrefix(name, AppName+".") {
		name = AppName + "." + name
	}
	n, err := a.st.Count(name)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": n})
}

func (a *API) handleRestart(w http.ResponseWriter, r *http.Request) {
	if a.hooks.Restart != nil {
		a.hooks.Restart()
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, "Server restarted successfully")
	}
}

// ---------------------------------------------------------------- 行 → 接口形态

// present 把库里的行转成接口返回的对象。
// 列表与详情只有 service_name 不同（详情不带 customIcon. 前缀，编辑页直接回填）；
// 其余字段口径完全一致 —— 原来 index.cgi 单条与列表的 if_admin/url_type/port 各不相同。
func (a *API) present(r Row, single bool) map[string]any {
	name := r.ServiceName
	if single {
		name = strings.TrimPrefix(name, AppName+".")
	}
	outURL, outFull, port, urlType := decodeRowURL(r.URL, r.FullURL, a.cfg.Prefix)
	ifAdmin := "f"
	if r.IsAdmin {
		ifAdmin = "t"
	}
	control := r.Control
	if strings.TrimSpace(control) == "" {
		control = DefaultControlJSON
	}
	icon := strings.TrimPrefix(strings.TrimSpace(r.Icon), "ui/")
	return map[string]any{
		"id":           r.ID,
		"app_id":       r.AppID,
		"service_name": name,
		"title":        r.Title,
		"desc":         r.Desc,
		"icon":         icon,
		"iconBase64":   a.iconDataURL(icon),
		"type":         r.Type,
		"url":          outURL,
		"default_url":  outURL,
		"full_url":     outFull,
		"if_admin":     ifAdmin,
		"control":      control,
		"port":         port,
		"url_type":     urlType,
	}
}

// decodeRowURL 把库里的 url / full_url 还原成接口形态（规范 url、中继地址、端口、链接类型）。
//   - 内部服务：url = http://${host}:<端口><路径>，full_url = <prefix>/p/<端口><路径>，url_type = 1
//   - 外部链接：url = 用户填的完整地址，full_url 同 url，url_type = 2
//
// 老数据里的 /app/customIcon/?toURL=... 形态也在这里归位（iconurl.IconEndpoint 负责解析）。
func decodeRowURL(raw, full, prefix string) (outURL, outFull, port, urlType string) {
	relay := iconurl.RelayPrefixOf(prefix)
	if p, path, ok := iconurl.IconEndpoint(raw, full, relay); ok {
		u, f := iconurl.CanonicalURLs(p, path, prefix)
		return u, f, p, "1"
	}
	t := strings.TrimSpace(raw)
	// 旧版 index.cgi 把外部链接写成 <前缀>/?toURL=<目标地址>：还原成用户当初填的地址
	if target := iconurl.ToURLTarget(t); target != "" && strings.HasPrefix(t, "/") {
		return target, target, "", "2"
	}
	lower := strings.ToLower(t)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if strings.HasPrefix(lower, "http://"+strings.ToLower(iconurl.FnosHostPlaceholder)) {
			// 本机默认端口（没有端口号）：http://${host}/panel
			return t, strings.TrimSpace(full), "", "1"
		}
		return t, firstNonEmpty(strings.TrimSpace(full), t), "", "2"
	}
	return t, strings.TrimSpace(full), "", "1"
}

// ---------------------------------------------------------------- 写侧：表单语义 → 库语义

// canonicalize 把请求体里的「端口 + 访问路径」补成库里的规范形态，直接改 m。
// 返回解析出来的端口和访问路径（装系统图标、拼 entry.url 时要用）。
//
// 前端提交的是：内部链接 url = 访问路径（"/"、"/panel"）+ port = 端口；
// 外部链接 url = 完整 URL + url_type = "2"。
// 库里存的是：内部链接 url = http://${host}:端口路径、full_url = 前缀 /p/端口路径；
// 外部链接 url = 完整 URL、full_url = 同 url。
func canonicalize(m map[string]any, prefix string) (port, path string) {
	raw := strings.TrimSpace(getStr(m, "url"))
	relay := iconurl.RelayPrefixOf(prefix)

	if isExternal(m, raw) {
		u := raw
		if u == "" {
			u = "/"
		}
		m["url"], m["default_url"], m["full_url"] = u, u, u
		return "", ""
	}

	port = strings.TrimSpace(getStr(m, "port"))
	if !iconurl.IsPort(port) {
		port = ""
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		path = iconurl.OrSlash(raw)
	}
	if p, pth, ok := iconurl.IconEndpoint(raw, getStr(m, "full_url"), relay); ok {
		if port == "" {
			port = p
		}
		if path == "" {
			path = pth
		}
	}
	if path == "" {
		path = iconurl.OrSlash(raw)
	}
	if port != "" {
		u, f := iconurl.CanonicalURLs(port, path, prefix)
		m["url"], m["default_url"], m["full_url"] = u, u, f
	} else {
		// 没有端口：默认端口（http://${host}<路径>），也就没有中继地址
		u := "http://" + iconurl.FnosHostPlaceholder + path
		m["url"], m["default_url"], m["full_url"] = u, u, ""
	}
	return port, path
}

// isExternal 判断这次提交是不是外部链接。
func isExternal(m map[string]any, raw string) bool {
	if strings.TrimSpace(getStr(m, "url_type")) == "2" {
		return true
	}
	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return !iconurl.IsLanHost(u.Hostname())
}

// ---------------------------------------------------------------- 小工具

func (a *API) afterWrite(m map[string]any, info WriteInfo) {
	if a.hooks.AfterWrite == nil {
		return
	}
	if v, ok := m["ci_install_system"]; ok {
		info.Touch = true
		switch t := v.(type) {
		case bool:
			info.Install = t
		case string:
			info.Install = t == "true" || t == "1"
		default:
			info.Install = false
		}
	}
	a.hooks.AfterWrite(info)
}

func decodeBody(r *http.Request) (map[string]any, error) {
	if r.Body == nil {
		return nil, fmt.Errorf("空请求体")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("空请求体")
	}
	return m, nil
}

func bareServiceName(m map[string]any) string {
	s := strings.TrimSpace(getStr(m, "service_name"))
	s = strings.TrimPrefix(s, AppName+".")
	return s
}

// 服务名允许连字符：库里老数据就有 customIcon.clash-party 这类名字，
// 编辑时不能因为校验更严反而改不动（表单提交的原值会被拒）。
var nameRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func validateName(bare string) error {
	if bare == "" {
		return fmt.Errorf("请输入服务名称")
	}
	if !nameRe.MatchString(bare) {
		return fmt.Errorf("服务名称仅支持字母、数字、下划线、连字符组合")
	}
	if len(bare) > 64 {
		return fmt.Errorf("服务名称太长（最多 64 个字符）")
	}
	return nil
}

func parseIfAdmin(m map[string]any, def bool) bool {
	v, ok := m["if_admin"]
	if !ok {
		return def
	}
	switch t := v.(type) {
	case bool:
		return t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "t", "true", "1", "yes":
			return true
		case "f", "false", "0", "no":
			return false
		}
	case json.Number:
		return t.String() != "0"
	}
	return def
}

func getStr(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func parseID(s string) (int64, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func atoiOr(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
