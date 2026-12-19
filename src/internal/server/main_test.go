package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HKMV/fnos-custom-app/internal/api"
	"github.com/HKMV/fnos-custom-app/internal/config"
)

func TestServeRootAndAssets(t *testing.T) {
	g := newTestGateway(t)
	srv := httptest.NewServer(g)
	defer srv.Close()

	// 首页永远是门户页（前端出盘）
	for _, p := range []string{"/app/customIcon", "/app/customIcon/"} {
		code, body := get(t, srv.URL+p)
		if code != 200 || !strings.Contains(body, "PORTAL-ROOT") {
			t.Fatalf("GET %s -> %d %q（首页应出门户页）", p, code, trim(body))
		}
	}
	// 前端静态资源由网关从 web/ 出盘
	code, body := get(t, srv.URL+"/app/customIcon/assets/app.js")
	if code != 200 || !strings.Contains(body, "web-asset-ok") {
		t.Fatalf("静态资源 -> %d %q（web/assets 没出盘）", code, trim(body))
	}
	// 图标文件由网关从 ui/images 出盘
	code, body = get(t, srv.URL+"/app/customIcon/images/icon_256.png")
	if code != 200 || body != "PNG-ICON-256" {
		t.Fatalf("图标出盘 -> %d %q（images 没出盘）", code, trim(body))
	}
	// 管理 SPA 挂在 /admin/* 上，深链也回 admin.html（前端路由接管）
	for _, p := range []string{"/app/customIcon/admin/", "/app/customIcon/admin/add", "/app/customIcon/admin/edit/1"} {
		code, body := get(t, srv.URL+p)
		if code != 200 || !strings.Contains(body, "ADMIN-ROOT") {
			t.Fatalf("GET %s -> %d %q（管理 SPA 应出 admin.html）", p, code, trim(body))
		}
	}
}

func TestServeRejectsTraversal(t *testing.T) {
	g := newTestGateway(t)
	rec := do(t, g, http.MethodGet, "/app/customIcon/../etc/passwd", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("路径穿越应 400，实际 %d %q", rec.Code, trim(rec.Body.String()))
	}
	// images 出盘也不能被 .. 穿到同级的其它文件
	rec = do(t, g, http.MethodGet, "/app/customIcon/images/../secret.txt", "")
	if rec.Code == 200 && strings.Contains(rec.Body.String(), "SECRET") {
		t.Fatalf("images 路径穿越没挡住: %d %q", rec.Code, trim(rec.Body.String()))
	}
}

// 原生图标接口：列表/新增/详情/重名/更新/检查/删除/重载，全部走 MemoryStore。
func TestNativeAPICRUD(t *testing.T) {
	g := newTestGateway(t)
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("PNG-DATA"))

	// 空列表：data 是 [] 而不是 null
	rec := do(t, g, http.MethodGet, "/app/customIcon/api/icons", "")
	if rec.Code != 200 {
		t.Fatalf("列表 -> %d %q", rec.Code, trim(rec.Body.String()))
	}
	var list struct {
		Data  []map[string]any `json:"data"`
		Total int              `json:"total"`
		Page  int              `json:"page"`
		Size  int              `json:"size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("列表不是 JSON: %v %q", err, trim(rec.Body.String()))
	}
	if list.Data == nil || len(list.Data) != 0 || list.Total != 0 || list.Page != 1 || list.Size != 10 {
		t.Fatalf("空列表形态不对: %+v", list)
	}

	// 新增：内部服务（端口 + 访问路径）→ 201 空 body
	create := `{"service_name":"demo","title":"演示服务","iconBase64":"` + png + `","type":"url",` +
		`"url":"/panel","port":"7863","if_admin":"f","url_type":"1"}`
	rec = do(t, g, http.MethodPost, "/app/customIcon/api/services", create)
	if rec.Code != http.StatusCreated {
		t.Fatalf("新增 -> %d %q", rec.Code, trim(rec.Body.String()))
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("新增应回空 body，得到 %q", trim(rec.Body.String()))
	}

	// 图标文件落盘
	if _, err := os.Stat(filepath.Join(g.cfg.ImagesDir, "demo.png")); err != nil {
		t.Fatalf("图标没写盘: %v", err)
	}

	// 列表：service_name 带前缀，url 是规范形态，full_url 是网关中继地址
	rec = do(t, g, http.MethodGet, "/app/customIcon/api/icons?page=1&pageSize=10", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("列表不是 JSON: %v", err)
	}
	if list.Total != 1 || len(list.Data) != 1 {
		t.Fatalf("列表应有 1 条: %+v", list)
	}
	row := list.Data[0]
	wants := map[string]string{
		"service_name": "customIcon.demo",
		"title":        "演示服务",
		"icon":         "images/demo.png",
		"url":          "http://${host}:7863/panel",
		"full_url":     "/app/customIcon/p/7863/panel",
		"port":         "7863",
		"url_type":     "1",
	}
	for k, want := range wants {
		if got, _ := row[k].(string); got != want {
			t.Fatalf("列表 %s = %q，期望 %q（整行 %v）", k, got, want, row)
		}
	}
	if b64, _ := row["iconBase64"].(string); !strings.HasPrefix(b64, "data:image/png;base64,") {
		t.Fatalf("列表 iconBase64 不对: %q", b64)
	}

	// 重名：409
	rec = do(t, g, http.MethodPost, "/app/customIcon/api/services", create)
	if rec.Code != http.StatusConflict {
		t.Fatalf("重名应 409，得到 %d %q", rec.Code, trim(rec.Body.String()))
	}

	// 重名检查：带不带前缀都认
	for _, p := range []string{"/app/customIcon/api/check/demo", "/app/customIcon/api/check/customIcon.demo"} {
		rec = do(t, g, http.MethodGet, p, "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"count":1`) {
			t.Fatalf("%s -> %d %q", p, rec.Code, trim(rec.Body.String()))
		}
	}

	// 详情：service_name 不带前缀（编辑页直接回填）
	rec = do(t, g, http.MethodGet, "/app/customIcon/api/services/1", "")
	if rec.Code != 200 {
		t.Fatalf("详情 -> %d %q", rec.Code, trim(rec.Body.String()))
	}
	var one map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatalf("详情不是 JSON: %v", err)
	}
	if one["service_name"] != "demo" || one["port"] != "7863" || one["url_type"] != "1" || one["if_admin"] != "f" {
		t.Fatalf("详情字段不对: %v", one)
	}

	// 更新：换端口和路径 → 200；改完后 url/full_url 跟着变
	update := `{"service_name":"demo","title":"改了","iconBase64":"` + png + `","type":"url",` +
		`"url":"/","port":"9000","if_admin":"f","url_type":"1"}`
	rec = do(t, g, http.MethodPut, "/app/customIcon/api/services/1", update)
	if rec.Code != http.StatusOK {
		t.Fatalf("更新 -> %d %q", rec.Code, trim(rec.Body.String()))
	}
	rec = do(t, g, http.MethodGet, "/app/customIcon/api/services/1", "")
	one = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatalf("更新后详情不是 JSON: %v", err)
	}
	if one["url"] != "http://${host}:9000/" || one["full_url"] != "/app/customIcon/p/9000/" || one["title"] != "改了" {
		t.Fatalf("更新后字段不对: %v", one)
	}

	// 更新不存在的 id：404
	rec = do(t, g, http.MethodPut, "/app/customIcon/api/services/99", update)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("更新不存在的 id 应 404，得到 %d", rec.Code)
	}

	// 重载：200 text/plain
	rec = do(t, g, http.MethodGet, "/app/customIcon/api/restartService/0", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Server restarted successfully") {
		t.Fatalf("重载 -> %d %q", rec.Code, trim(rec.Body.String()))
	}

	// 删除：200 空 body，且幂等
	for i := 0; i < 2; i++ {
		rec = do(t, g, http.MethodDelete, "/app/customIcon/api/services/1", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 次删除 -> %d %q", i+1, rec.Code, trim(rec.Body.String()))
		}
	}
	rec = do(t, g, http.MethodGet, "/app/customIcon/api/icons", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("删除后列表不是 JSON: %v", err)
	}
	if list.Total != 0 || len(list.Data) != 0 {
		t.Fatalf("删除后应没有数据: %+v", list)
	}

	// 未知接口：404 JSON
	rec = do(t, g, http.MethodGet, "/app/customIcon/api/nope", "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("未知接口应 404 JSON，得到 %d %q", rec.Code, trim(rec.Body.String()))
	}
}

// 外部链接：url 原样保存，不做 ${host} 改写，也没有端口与中继地址。
func TestNativeAPIExternalLink(t *testing.T) {
	g := newTestGateway(t)
	body := `{"service_name":"ext","title":"外链","iconBase64":"data:image/png;base64,` +
		base64.StdEncoding.EncodeToString([]byte("PNG-DATA")) + `","type":"url",` +
		`"url":"https://example.com/x","port":"","url_type":"2","if_admin":"t"}`
	rec := do(t, g, http.MethodPost, "/app/customIcon/api/services", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("新增外链 -> %d %q", rec.Code, trim(rec.Body.String()))
	}
	rec = do(t, g, http.MethodGet, "/app/customIcon/api/services/1", "")
	var one map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatalf("详情不是 JSON: %v", err)
	}
	if one["url"] != "https://example.com/x" || one["full_url"] != "https://example.com/x" ||
		one["url_type"] != "2" || one["port"] != "" || one["if_admin"] != "t" {
		t.Fatalf("外链字段不对: %v", one)
	}
}

// ---------------------------------------------------------------- 小工具

// newTestGateway 造一个假安装目录：<root>/target/{web,ui/images}，图标接口走 MemoryStore。
func newTestGateway(t *testing.T) *Server {
	t.Helper()
	root := t.TempDir()
	target := filepath.Join(root, "target")
	ui := filepath.Join(target, "ui")
	web := filepath.Join(target, "web")
	mustMkdir(t, ui)
	mustMkdir(t, filepath.Join(ui, "images"))
	mustMkdir(t, filepath.Join(web, "assets"))

	mustWrite(t, filepath.Join(web, "portal.html"), "<!doctype html><html><head><title>应用入口</title></head><body>PORTAL-ROOT</body></html>")
	mustWrite(t, filepath.Join(web, "admin.html"), "<!doctype html><html><head><title>扩展图标管理</title></head><body>ADMIN-ROOT</body></html>")
	mustWrite(t, filepath.Join(web, "assets", "app.js"), "console.log('web-asset-ok')")
	mustWrite(t, filepath.Join(ui, "images", "icon_256.png"), "PNG-ICON-256")
	mustWrite(t, filepath.Join(ui, "secret.txt"), "SECRET")

	return NewWithStore(config.Config{
		AppDest:   target,
		WebDir:    config.PickWebDir(target),
		ImagesDir: config.PickImagesDir(target),
		Prefix:    "/app/customIcon",
		DataDir:   t.TempDir(),
	}, api.NewMemoryStore())
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode, readAll(t, resp)
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			sb.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
	return sb.String()
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func trim(s string) string {
	if len(s) > 240 {
		return s[:240] + "..."
	}
	return strings.ReplaceAll(s, "\n", " ")
}
