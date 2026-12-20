package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HKMV/fnos-custom-app/internal/config"
)

const testPrefix = "/app/customIcon"

func newTestAPI(t *testing.T, hooks Hooks) (*API, *MemoryStore) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{Prefix: testPrefix, ImagesDir: filepath.Join(dir, "images")}
	if err := os.MkdirAll(cfg.ImagesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	st := NewMemoryStore()
	return New(cfg, st, hooks), st
}

func call(t *testing.T, a *API, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	if !a.Serve(rec, req, req.URL.Path) {
		t.Fatalf("%s %s 不该落到未知接口", method, path)
	}
	return rec
}

func pngDataURL() string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("PNG-DATA"))
}

// ---------------------------------------------------------------- 纯函数

func TestCanonicalize(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		wantURL  string
		wantFull string
		wantPort string
		wantPath string
	}{
		{
			name:     "内部服务：端口 + 路径",
			in:       `{"url":"/web/index.html","port":"8096","url_type":"1"}`,
			wantURL:  "http://${host}:8096/web/index.html",
			wantFull: "/app/customIcon/p/8096/web/index.html",
			wantPort: "8096", wantPath: "/web/index.html",
		},
		{
			name:     "内部服务：只填了 /",
			in:       `{"url":"/","port":"3430","url_type":"1"}`,
			wantURL:  "http://${host}:3430/",
			wantFull: "/app/customIcon/p/3430/",
			wantPort: "3430", wantPath: "/",
		},
		{
			name:     "路径没写开头的 /",
			in:       `{"url":"panel","port":"7863"}`,
			wantURL:  "http://${host}:7863/panel",
			wantFull: "/app/customIcon/p/7863/panel",
			wantPort: "7863", wantPath: "/panel",
		},
		{
			name:     "外部链接：原样保存",
			in:       `{"url":"https://example.com/x","port":"","url_type":"2"}`,
			wantURL:  "https://example.com/x",
			wantFull: "https://example.com/x",
		},
		{
			name:     "公网域名带端口也算外链",
			in:       `{"url":"https://example.com:8443/x","port":"8443"}`,
			wantURL:  "https://example.com:8443/x",
			wantFull: "https://example.com:8443/x",
		},
		{
			name:     "没有端口：默认端口地址，没有中继地址",
			in:       `{"url":"/panel"}`,
			wantURL:  "http://${host}/panel",
			wantFull: "",
			wantPath: "/panel",
		},
	}
	for _, c := range cases {
		var m map[string]any
		if err := json.Unmarshal([]byte(c.in), &m); err != nil {
			t.Fatalf("%s: bad json: %v", c.name, err)
		}
		port, path := canonicalize(m, testPrefix)
		if m["url"] != c.wantURL || m["full_url"] != c.wantFull || m["default_url"] != c.wantURL {
			t.Fatalf("%s: url=%v default_url=%v full_url=%v，期望 %q / %q", c.name, m["url"], m["default_url"], m["full_url"], c.wantURL, c.wantFull)
		}
		if port != c.wantPort || path != c.wantPath {
			t.Fatalf("%s: port=%q path=%q，期望 %q %q", c.name, port, path, c.wantPort, c.wantPath)
		}
	}
}

func TestDecodeRowURL(t *testing.T) {
	cases := []struct {
		name                         string
		raw, full                    string
		wantURL, wantFull, port, typ string
	}{
		{
			name: "规范内部地址",
			raw:  "http://${host}:3430/", full: "/app/customIcon/p/3430/",
			wantURL: "http://${host}:3430/", wantFull: "/app/customIcon/p/3430/", port: "3430", typ: "1",
		},
		{
			name: "真实内网 IP 归一成 ${host}",
			raw:  "http://192.168.10.10:8080/web/", full: "",
			wantURL: "http://${host}:8080/web/", wantFull: "/app/customIcon/p/8080/web/", port: "8080", typ: "1",
		},
		{
			name: "老形态 toURL 归位",
			raw:  "/app/customIcon/?toURL=http://${host}:3430/", full: "",
			wantURL: "http://${host}:3430/", wantFull: "/app/customIcon/p/3430/", port: "3430", typ: "1",
		},
		{
			name: "老形态 toURL 指向外链：还原成用户填的地址",
			raw:  "/app/customIcon/?toURL=https://example.com/a?b=1", full: "https://example.com/a?b=1",
			wantURL: "https://example.com/a?b=1", wantFull: "https://example.com/a?b=1", port: "", typ: "2",
		},
		{
			name: "只存了路径：端口从 full_url 里找",
			raw:  "/panel", full: "/app/customIcon/p/7863/panel",
			wantURL: "http://${host}:7863/panel", wantFull: "/app/customIcon/p/7863/panel", port: "7863", typ: "1",
		},
		{
			name: "外部链接",
			raw:  "https://example.com/x", full: "https://example.com/x",
			wantURL: "https://example.com/x", wantFull: "https://example.com/x", port: "", typ: "2",
		},
		{
			name: "本机默认端口",
			raw:  "http://${host}/panel", full: "",
			wantURL: "http://${host}/panel", wantFull: "", port: "", typ: "1",
		},
	}
	for _, c := range cases {
		u, f, port, typ := decodeRowURL(c.raw, c.full, testPrefix)
		if u != c.wantURL || f != c.wantFull || port != c.port || typ != c.typ {
			t.Fatalf("%s: got url=%q full=%q port=%q type=%q，期望 %q %q %q %q",
				c.name, u, f, port, typ, c.wantURL, c.wantFull, c.port, c.typ)
		}
	}
}

// 列表与详情只有 service_name 不同；if_admin 两种形态都统一成 t/f。
func TestPresentSingleVsList(t *testing.T) {
	a, st := newTestAPI(t, Hooks{})
	id, err := st.Insert(Row{
		ServiceName: "customIcon.demo", Title: "演示", Icon: "ui/images/demo.png",
		Type: "url", URL: "http://${host}:7863/panel", FullURL: "/app/customIcon/p/7863/panel", IsAdmin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	row, _, _ := st.Get(id)

	list := a.present(row, false)
	single := a.present(row, true)
	if list["service_name"] != "customIcon.demo" || single["service_name"] != "demo" {
		t.Fatalf("service_name 口径不对: list=%v single=%v", list["service_name"], single["service_name"])
	}
	for _, m := range []map[string]any{list, single} {
		if m["if_admin"] != "t" || m["url_type"] != "1" || m["port"] != "7863" || m["icon"] != "images/demo.png" {
			t.Fatalf("present 字段不对: %v", m)
		}
	}
}

// ---------------------------------------------------------------- HTTP 契约

func TestCRUDAndHooks(t *testing.T) {
	var writes []WriteInfo
	var filled []map[string]any
	var deletes []string
	restarted := false
	a, st := newTestAPI(t, Hooks{
		AfterWrite:  func(info WriteInfo) { writes = append(writes, info) },
		AfterDelete: func(name string) { deletes = append(deletes, name) },
		FillIcon:    func(m map[string]any) { filled = append(filled, m) },
		Restart:     func() { restarted = true },
	})

	// 新增（带图标 + ci_install_system）
	body := `{"service_name":"demo","title":"演示服务","iconBase64":"` + pngDataURL() + `","type":"url",` +
		`"url":"/panel","port":"7863","if_admin":"f","url_type":"1","ci_install_system":true}`
	rec := call(t, a, http.MethodPost, "/api/services", body)
	if rec.Code != http.StatusCreated || rec.Body.Len() != 0 {
		t.Fatalf("新增 -> %d %q", rec.Code, rec.Body.String())
	}
	if len(filled) != 0 {
		t.Fatalf("请求自己带了图标，不该去抓 favicon: %v", filled)
	}
	if len(writes) != 1 {
		t.Fatalf("AfterWrite 应调用 1 次，得到 %d", len(writes))
	}
	w := writes[0]
	if !w.Touch || !w.Install || w.Name != "customIcon.demo" || w.Port != "7863" || w.Path != "/panel" ||
		w.FullURL != "/app/customIcon/p/7863/panel" || w.Icon != "ui/images/demo.png" {
		t.Fatalf("WriteInfo 不对: %+v", w)
	}
	if _, err := os.Stat(filepath.Join(a.cfg.ImagesDir, "demo.png")); err != nil {
		t.Fatalf("图标没写盘: %v", err)
	}

	// 列表
	rec = call(t, a, http.MethodGet, "/api/icons?page=1&pageSize=10", "")
	if rec.Code != 200 {
		t.Fatalf("列表 -> %d", rec.Code)
	}
	var list struct {
		Data  []map[string]any `json:"data"`
		Total int              `json:"total"`
		Page  int              `json:"page"`
		Size  int              `json:"size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("列表不是 JSON: %v", err)
	}
	if list.Total != 1 || len(list.Data) != 1 || list.Data[0]["service_name"] != "customIcon.demo" {
		t.Fatalf("列表不对: %+v", list)
	}
	// 过滤：按 title / service_name（带不带前缀）
	for _, q := range []string{"title=演示", "service_name=demo", "service_name=customIcon.demo"} {
		rec = call(t, a, http.MethodGet, "/api/icons?"+q, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || list.Total != 1 {
			t.Fatalf("过滤 %s 应命中 1 条: %+v (%v)", q, list, err)
		}
	}

	// 重名：409
	rec = call(t, a, http.MethodPost, "/api/services", body)
	if rec.Code != http.StatusConflict {
		t.Fatalf("重名应 409，得到 %d", rec.Code)
	}

	// 详情
	rec = call(t, a, http.MethodGet, "/api/services/1", "")
	var one map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatalf("详情不是 JSON: %v", err)
	}
	if one["service_name"] != "demo" || one["port"] != "7863" || one["url"] != "http://${host}:7863/panel" {
		t.Fatalf("详情不对: %v", one)
	}
	if b64, _ := one["iconBase64"].(string); !strings.HasPrefix(b64, "data:image/png;base64,") {
		t.Fatalf("iconBase64 不对: %q", b64)
	}

	// 更新：图标留空 → 回退默认图标；请求没带 ci_install_system → Touch=false
	upd := `{"service_name":"demo","title":"改了","iconBase64":"","type":"url","url":"/","port":"9000","if_admin":"t","url_type":"1"}`
	rec = call(t, a, http.MethodPut, "/api/services/1", upd)
	if rec.Code != http.StatusOK {
		t.Fatalf("更新 -> %d %q", rec.Code, rec.Body.String())
	}
	if len(filled) != 1 {
		t.Fatalf("图标留空时应触发一次 FillIcon，得到 %d 次", len(filled))
	}
	if len(writes) != 2 {
		t.Fatalf("AfterWrite 应调用 2 次，得到 %d", len(writes))
	}
	w = writes[1]
	if w.Touch || w.Icon != DefaultIcon || w.Port != "9000" || w.Path != "/" {
		t.Fatalf("更新后 WriteInfo 不对: %+v", w)
	}
	row, _, _ := st.Get(1)
	if row.Title != "改了" || row.URL != "http://${host}:9000/" || row.FullURL != "/app/customIcon/p/9000/" || !row.IsAdmin {
		t.Fatalf("库里的行不对: %+v", row)
	}

	// 改成已存在的另一个名字：409
	call(t, a, http.MethodPost, "/api/services", `{"service_name":"other","iconBase64":"`+pngDataURL()+`","url":"/","port":"1"}`)
	rec = call(t, a, http.MethodPut, "/api/services/1", `{"service_name":"other","iconBase64":"`+pngDataURL()+`","url":"/","port":"9000"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("改成重名应 409，得到 %d", rec.Code)
	}

	// 检查重名
	rec = call(t, a, http.MethodGet, "/api/check/demo", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Fatalf("check -> %d %q", rec.Code, rec.Body.String())
	}
	rec = call(t, a, http.MethodGet, "/api/check/nope", "")
	if !strings.Contains(rec.Body.String(), `"count":0`) {
		t.Fatalf("check 不存在的名字 -> %q", rec.Body.String())
	}

	// 重载
	rec = call(t, a, http.MethodGet, "/api/restartService/0", "")
	if rec.Code != 200 || !restarted || rec.Body.String() != "Server restarted successfully" {
		t.Fatalf("restart -> %d restarted=%v %q", rec.Code, restarted, rec.Body.String())
	}

	// 删除：200 空 body，幂等；AfterDelete 只对真删掉的那次触发
	for i := 0; i < 2; i++ {
		rec = call(t, a, http.MethodDelete, "/api/services/1", "")
		if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
			t.Fatalf("第 %d 次删除 -> %d %q", i+1, rec.Code, rec.Body.String())
		}
	}
	if len(deletes) != 1 || deletes[0] != "customIcon.demo" {
		t.Fatalf("AfterDelete 不对: %v", deletes)
	}

	// 不存在的详情 / 非法 id：404
	for _, p := range []string{"/api/services/999", "/api/services/abc"} {
		rec = call(t, a, http.MethodGet, p, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s 应 404，得到 %d", p, rec.Code)
		}
	}

	// 方法不对：405
	rec = call(t, a, http.MethodPost, "/api/icons", `{}`)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/icons 应 405，得到 %d", rec.Code)
	}
}

// psql -tAc 在 INSERT ... returning id 后还会跟一行命令标签，只认第一行。
func TestFirstLine(t *testing.T) {
	cases := map[string]string{
		"15\nINSERT 0 1\n": "15",
		"7\r\nINSERT 0 1":  "7",
		" 42 ":             "42",
		"":                 "",
	}
	for in, want := range cases {
		if got := firstLine(in); got != want {
			t.Fatalf("firstLine(%q)=%q want %q", in, got, want)
		}
	}
}

func TestValidateName(t *testing.T) {
	for _, ok := range []string{"demo", "my_app", "App2", "clash-party", "a-b_c"} {
		if err := validateName(ok); err != nil {
			t.Fatalf("%q 应通过: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "a.b", "中文", "a b", "a/b", strings.Repeat("x", 65)} {
		if err := validateName(bad); err == nil {
			t.Fatalf("%q 应被拒绝", bad)
		}
	}
}

// 老数据里的 icon 有三种形态（ui/images/x.png / images/x.png /
// /app-center-static/serviceicon/customIcon/ui/images/x.png），接口一律给 images/x.png；
// 否则前端配 /images/* 路由会 404，编辑页 iconBase64 也是空的，保存一次就把图标冲掉。
func TestPresentLegacyIconPaths(t *testing.T) {
	a, _ := newTestAPI(t, Hooks{})
	if err := os.WriteFile(filepath.Join(a.cfg.ImagesDir, "demo.png"), []byte("PNG-DATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"ui/images/demo.png",
		"images/demo.png",
		"/app-center-static/serviceicon/customIcon/ui/images/demo.png",
	} {
		if got := iconForAPI(raw); got != "images/demo.png" {
			t.Fatalf("iconForAPI(%q)=%q，期望 images/demo.png", raw, got)
		}
		m := a.present(Row{ServiceName: "customIcon.demo", Title: "演示", Icon: raw}, false)
		if m["icon"] != "images/demo.png" {
			t.Fatalf("present(%q) icon=%v，期望 images/demo.png", raw, m["icon"])
		}
		if b64, _ := m["iconBase64"].(string); !strings.HasPrefix(b64, "data:image/png;base64,") {
			t.Fatalf("present(%q) iconBase64=%q，应能读到图片文件", raw, b64)
		}
	}
	if got := iconForAPI("  "); got != "" {
		t.Fatalf("空 icon 应返回空串，得到 %q", got)
	}
}
