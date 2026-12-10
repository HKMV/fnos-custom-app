package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ---------------------------------------------------------------- 纯逻辑

func TestCGITarget(t *testing.T) {
	g := &gateway{cfg: config{Prefix: "/app/customIcon"}}
	req := httptest.NewRequest("GET", "http://nas:5666/app/customIcon/api/icons?forward=x", nil)

	cases := []struct{ mode, uri, script, pathInfo string }{
		{uriModeLegacy, "/cgi/ThirdParty/customIcon/index.cgi/api/icons?forward=x", "/cgi/ThirdParty/customIcon/index.cgi", "/api/icons"},
		{uriModeStripped, "/api/icons?forward=x", "/app/customIcon", "/api/icons"},
		{uriModeNative, "/app/customIcon/api/icons?forward=x", "/app/customIcon", "/api/icons"},
	}
	for _, c := range cases {
		g.cfg.URIMode = c.mode
		uri, script, pi := g.cgiTarget(req, "/api/icons")
		if uri != c.uri || script != c.script || pi != c.pathInfo {
			t.Fatalf("mode=%s: got (%q,%q,%q) want (%q,%q,%q)", c.mode, uri, script, pi, c.uri, c.script, c.pathInfo)
		}
	}

	// 根路径：老世界里必须是 legacy/index.cgi 加一个尾斜杠，否则 index.cgi 会 302 自己
	g.cfg.URIMode = uriModeLegacy
	uri, _, pi := g.cgiTarget(httptest.NewRequest("GET", "http://nas:5666/app/customIcon", nil), "/")
	if uri != "/cgi/ThirdParty/customIcon/index.cgi/" || pi != "/" {
		t.Fatalf("根路径: got (%q,%q)", uri, pi)
	}
}

func TestRewriteURL(t *testing.T) {
	cases := map[string]string{
		"/cgi/ThirdParty/customIcon/index.cgi/":                                  "/app/customIcon/",
		"/cgi/ThirdParty/customIcon/index.cgi/?toURL=https%3A%2F%2Fexample.com":  "/app/customIcon/?toURL=https%3A%2F%2Fexample.com",
		"http://192.168.10.10:5666/cgi/ThirdParty/customIcon/index.cgi/x?a=b":    "/app/customIcon/x?a=b",
		"https://nas.example.com/cgi/ThirdParty/customIcon/index.cgi":            "/app/customIcon",
		"/app/customIcon/":                                                       "/app/customIcon/",
		"https://example.com/":                                                   "https://example.com/",
	}
	for in, want := range cases {
		if got := rewriteURL(in, "/app/customIcon"); got != want {
			t.Fatalf("rewriteURL(%q)=%q want %q", in, got, want)
		}
	}
}

func TestSameTarget(t *testing.T) {
	// 入参语义：改写后的 Location  vs  浏览器刚请求的地址
	if !sameTarget("/app/customIcon/", "/app/customIcon/") {
		t.Fatal("同一地址应判定为自重定向")
	}
	if !sameTarget("/app/customIcon/?a=b", "/app/customIcon/?a=b") {
		t.Fatal("同路径同查询串应判定为自重定向")
	}
	if !sameTarget("/app/customIcon/", "/app/customIcon") {
		t.Fatal("只差尾斜杠也算同一地址")
	}
	if sameTarget("/app/customIcon/?a=b", "/app/customIcon/?a=c") {
		t.Fatal("查询串不同不应判定为循环")
	}
	if sameTarget("/app/customIcon/x", "/app/customIcon/abs") {
		t.Fatal("路径不同不应判定为循环")
	}
}

func TestHasDotDot(t *testing.T) {
	if !hasDotDot("/../etc/passwd") || !hasDotDot("/a/../../b") {
		t.Fatal("应识别路径穿越")
	}
	if hasDotDot("/assets/app.js") || hasDotDot("/..foo/bar") || hasDotDot("/") {
		t.Fatal("正常路径误判")
	}
}

func TestParseCGI(t *testing.T) {
	// index.cgi 的 302 就是这种原始输出（长度 70，带 CRLF）
	raw := []byte("Status: 302 Found\r\nLocation: /cgi/ThirdParty/customIcon/index.cgi/\r\n\r\n")
	status, hdr, body, err := parseCGI(raw)
	if err != nil {
		t.Fatal(err)
	}
	if status != 302 || hdr.Get("Location") != "/cgi/ThirdParty/customIcon/index.cgi/" || len(body) != 0 {
		t.Fatalf("got %d %q %q", status, hdr.Get("Location"), body)
	}

	// LF 结尾也要认
	status, hdr, body, err = parseCGI([]byte("Status: 200 OK\nContent-Type: text/html\n\nhello"))
	if err != nil || status != 200 || string(body) != "hello" {
		t.Fatalf("LF 解析失败: %d %v %q", status, err, body)
	}

	if _, _, _, err := parseCGI([]byte("no header separator")); err == nil {
		t.Fatal("缺头部结束标记应当报错")
	}
}

func TestPickWorkDir(t *testing.T) {
	// 真实安装布局：target/ui/index.cgi + target/dist/index.html → CWD 取 ui（CGI 用 ../dist）
	root := t.TempDir()
	ui := filepath.Join(root, "ui")
	dist := filepath.Join(root, "dist")
	mustMkdir(t, ui)
	mustMkdir(t, dist)
	mustWrite(t, filepath.Join(ui, "index.cgi"), "#!/bin/true\n")
	mustWrite(t, filepath.Join(dist, "index.html"), "<html/>")

	wd, df := pickWorkDir(root, filepath.Join(ui, "index.cgi"))
	if filepath.Clean(wd) != filepath.Clean(ui) {
		t.Fatalf("workdir=%q want %q", wd, ui)
	}
	if filepath.Clean(df) != filepath.Clean(filepath.Join(dist, "index.html")) {
		t.Fatalf("distfile=%q", df)
	}
}

// ---------------------------------------------------------------- 端到端（真 CGI 子进程 + httptest）

func fakeCGIPath(t *testing.T) string {
	t.Helper()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		goBin += ".exe"
	}
	if _, err := os.Stat(goBin); err != nil {
		goBin = "go"
	}
	out := filepath.Join(t.TempDir(), "index.cgi")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	build := exec.Command(goBin, "build", "-o", out, "./testdata/fakecgi")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if msg, err := build.CombinedOutput(); err != nil {
		t.Skipf("无法构建假 index.cgi（%v）: %s", err, msg)
	}
	return out
}

// newTestGateway 造出与安装后一致的布局：<root>/target/ui/index.cgi + <root>/target/dist/*
func newTestGateway(t *testing.T, mode string) *gateway {
	t.Helper()
	root := t.TempDir()
	target := filepath.Join(root, "target")
	ui := filepath.Join(target, "ui")
	dist := filepath.Join(target, "dist")
	mustMkdir(t, ui)
	mustMkdir(t, filepath.Join(dist, "assets"))

	src := fakeCGIPath(t)
	dst := filepath.Join(ui, "index.cgi")
	if runtime.GOOS == "windows" {
		dst += ".exe"
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dist, "index.html"), "<html>SPA-ROOT</html>")
	mustWrite(t, filepath.Join(dist, "assets", "app.js"), "console.log('asset-ok')")

	wd, df := pickWorkDir(target, dst)
	return &gateway{cfg: config{
		AppDest:   target,
		CGIPath:   dst,
		WorkDir:   wd,
		DistFile:  df,
		Prefix:    "/app/customIcon",
		URIMode:   normalizeURIMode(mode),
		Normalize: false,
	}}
}

func TestServeRootAndAssets(t *testing.T) {
	g := newTestGateway(t, uriModeLegacy)
	srv := httptest.NewServer(g)
	defer srv.Close()

	for _, p := range []string{"/app/customIcon", "/app/customIcon/"} {
		code, body := get(t, srv.URL+p)
		if code != 200 || !strings.Contains(body, "SPA-ROOT") {
			t.Fatalf("GET %s -> %d %q（必须直接 200，不能 302，否则浏览器会 ERR_TOO_MANY_REDIRECTS）", p, code, trim(body))
		}
	}
	code, body := get(t, srv.URL+"/app/customIcon/assets/app.js")
	if code != 200 || !strings.Contains(body, "asset-ok") {
		t.Fatalf("静态资源 -> %d %q（说明 CGI 工作目录不对，../dist 找不到）", code, trim(body))
	}
}

func TestServeEnvMirrorLegacy(t *testing.T) {
	g := newTestGateway(t, uriModeLegacy)
	srv := httptest.NewServer(g)
	defer srv.Close()

	code, body := get(t, srv.URL+"/app/customIcon/api/env")
	if code != 200 {
		t.Fatalf("code=%d body=%q", code, trim(body))
	}
	// 网关会把响应体里的老前缀改写成网关前缀，所以要取假 CGI 给的原值（base64）
	var wrapper struct {
		EnvB64 string `json:"env_b64"`
	}
	if err := json.Unmarshal([]byte(body), &wrapper); err != nil {
		t.Fatalf("解析失败: %v (%q)", err, trim(body))
	}
	decoded, err := base64.StdEncoding.DecodeString(wrapper.EnvB64)
	if err != nil {
		t.Fatalf("base64 解码失败: %v (%q)", err, trim(body))
	}
	var env map[string]string
	if err := json.Unmarshal(decoded, &env); err != nil {
		t.Fatalf("解析 env 失败: %v (%q)", err, trim(string(decoded)))
	}
	if want := "/cgi/ThirdParty/customIcon/index.cgi/api/env"; env["REQUEST_URI"] != want {
		t.Fatalf("REQUEST_URI=%q want %q", env["REQUEST_URI"], want)
	}
	if want := "/cgi/ThirdParty/customIcon/index.cgi"; env["SCRIPT_NAME"] != want {
		t.Fatalf("SCRIPT_NAME=%q want %q", env["SCRIPT_NAME"], want)
	}
	if env["PATH_INFO"] != "/api/env" {
		t.Fatalf("PATH_INFO=%q", env["PATH_INFO"])
	}
	if got, want := filepath.Clean(env["CWD"]), filepath.Clean(g.cfg.WorkDir); got != want {
		t.Fatalf("CWD=%q want %q", got, want)
	}
	if env["DIST_IN_PARENT"] != "true" || env["DIST_IN_CWD"] != "false" {
		t.Fatalf("dist 相对位置不对: DIST_IN_PARENT=%q DIST_IN_CWD=%q", env["DIST_IN_PARENT"], env["DIST_IN_CWD"])
	}
}

func TestServeRewritesLocationAndBody(t *testing.T) {
	g := newTestGateway(t, uriModeLegacy)
	srv := httptest.NewServer(g)
	defer srv.Close()

	noFollow := srv.Client()
	noFollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	resp, err := noFollow.Get(srv.URL + "/app/customIcon/abs")
	if err != nil {
		t.Fatal(err)
	}
	loc := resp.Header.Get("Location")
	resp.Body.Close()
	if !strings.HasPrefix(loc, "/app/customIcon/?toURL=") {
		t.Fatalf("Location 未改写成网关前缀: %q", loc)
	}

	resp, err = srv.Client().Post(srv.URL+"/app/customIcon/services", "application/json", strings.NewReader(`{"service_name":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw := readAll(t, resp)
	if strings.Contains(raw, "/cgi/ThirdParty") {
		t.Fatalf("响应体里还有老前缀: %q", trim(raw))
	}
	var js map[string]any
	if err := json.Unmarshal([]byte(raw), &js); err != nil {
		t.Fatalf("解析失败: %v (%q)", err, trim(raw))
	}
	if js["method"] != "POST" {
		t.Fatalf("方法没透传: %v", js["method"])
	}
	if env, ok := js["env"].(map[string]any); !ok || env["BODY"] != `{"service_name":"x"}` {
		t.Fatalf("请求体没透传: %v", js["env"])
	}
}

func TestServeBlocksRedirectLoop(t *testing.T) {
	// native 档等价于改造前的网关：index.cgi 会把请求 302 回同一个地址。
	// 网关必须自己拦下（502 + JSON 诊断），绝不能把循环交给浏览器。
	g := newTestGateway(t, uriModeNative)
	srv := httptest.NewServer(g)
	defer srv.Close()

	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	resp, err := client.Get(srv.URL + "/app/customIcon/")
	if err != nil {
		t.Fatal(err)
	}
	code := resp.StatusCode
	raw := readAll(t, resp)
	if code == 302 {
		t.Fatalf("把 302 抛给了浏览器（就是这次的 bug）: Location=%q", resp.Header.Get("Location"))
	}
	if code != 502 {
		t.Fatalf("code=%d body=%q", code, trim(raw))
	}
	var js map[string]any
	if err := json.Unmarshal([]byte(raw), &js); err != nil {
		t.Fatalf("诊断不是 JSON: %q", trim(raw))
	}
	if js["error"] != "redirect_loop" {
		t.Fatalf("error=%v", js["error"])
	}
	if g.selfRedirect.Load() < 1 {
		t.Fatal("self_redirects 计数没涨")
	}
}

func TestServeRejectsTraversal(t *testing.T) {
	g := newTestGateway(t, uriModeLegacy)
	srv := httptest.NewServer(g)
	defer srv.Close()

	code, body := get(t, srv.URL+"/app/customIcon/../etc/passwd")
	if code != 400 {
		t.Fatalf("路径穿越应 400，实际 %d %q", code, trim(body))
	}
}

// ---------------------------------------------------------------- 小工具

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

var _ = errors.As
