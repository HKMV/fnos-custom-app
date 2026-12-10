package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestParseProxyPath(t *testing.T) {
	ok := []struct {
		in   string
		port int
		rest string
	}{
		{"/p/3430", 3430, "/"},
		{"/p/3430/", 3430, "/"},
		{"/p/7863/panel", 7863, "/panel"},
		{"/p/666/api/v1/x?y=1", 666, "/api/v1/x"},
		{"/p/1/", 1, "/"},
		{"/p/65535/a", 65535, "/a"},
	}
	for _, c := range ok {
		got, err := parseProxyPath(c.in)
		if err != nil {
			t.Fatalf("%s: 不该报错，得到 %v", c.in, err)
		}
		if got.Port != c.port || got.Rest != c.rest {
			t.Fatalf("%s: 期望 port=%d rest=%s，得到 port=%d rest=%s", c.in, c.port, c.rest, got.Port, got.Rest)
		}
	}

	bad := []string{"/p/", "/p/abc", "/p/0/", "/p/65536/", "/p/-1/", "/p/34x30/"}
	for _, in := range bad {
		if _, err := parseProxyPath(in); err == nil {
			t.Fatalf("%s: 应该报错", in)
		}
	}
}

func TestRewriteHTMLInjectsBaseAndPrefixesRootPaths(t *testing.T) {
	src := `<!doctype html><html><head><meta charset="utf-8"><title>x</title></head>` +
		`<body><img src="/img/logo.png"><a href="/next">n</a>` +
		`<style>.a{background:url(/bg.png)}</style>` +
		`<script>fetch("/api/list")</script>` +
		`<img src="/app/customIcon/p/3430/already.png"></body></html>`
	base := "/app/customIcon/p/3430"
	out := string(rewriteHTML([]byte(src), base))

	if !strings.Contains(out, `<base href="/app/customIcon/p/3430/">`) {
		t.Fatalf("没有插入 base 标签：%s", out)
	}
	for _, want := range []string{
		`src="/app/customIcon/p/3430/img/logo.png"`,
		`href="/app/customIcon/p/3430/next"`,
		`url(/app/customIcon/p/3430/bg.png)`,
		`fetch("/app/customIcon/p/3430/api/list")`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("缺少重写结果 %q，实际：%s", want, out)
		}
	}
	if strings.Contains(out, "/app/customIcon/p/3430/app/customIcon/p/3430") {
		t.Fatalf("已经带前缀的地址被套了第二层：%s", out)
	}
	if n := strings.Count(out, "<base "); n != 1 {
		t.Fatalf("base 标签插了 %d 次", n)
	}
}

func TestRewriteHTMLWithoutHeadFallsBackToPrefix(t *testing.T) {
	out := string(rewriteHTML([]byte(`<div><img src="/a.png"></div>`), "/app/customIcon/p/80"))
	if !strings.HasPrefix(out, `<base href="/app/customIcon/p/80/">`) {
		t.Fatalf("没有 head 时应该把 base 放最前面：%s", out)
	}
	if !strings.Contains(out, `src="/app/customIcon/p/80/a.png"`) {
		t.Fatalf("根路径没重写：%s", out)
	}
}

func TestRewriteOneCookie(t *testing.T) {
	base := "/app/customIcon/p/3430"
	cases := []struct {
		in   string
		want string
	}{
		{"sid=abc; Path=/; Domain=192.168.10.10; Secure; HttpOnly", "sid=abc; Path=" + base + "/; HttpOnly"},
		{"sid=abc; path=/api; SameSite=None", "sid=abc; Path=" + base + "/api"},
		{"sid=abc", "sid=abc"},
		{"", ""},
	}
	for _, c := range cases {
		if got := rewriteOneCookie(c.in, base); got != c.want {
			t.Fatalf("%q: 期望 %q，得到 %q", c.in, c.want, got)
		}
	}
}

func TestRewriteLocation(t *testing.T) {
	base := "/app/customIcon/p/3430"
	h := http.Header{}
	h.Set("Location", "/login?next=%2F")
	rewriteLocation(h, base)
	if got := h.Get("Location"); got != base+"/login?next=%2F" {
		t.Fatalf("根路径跳转没补前缀：%s", got)
	}

	h = http.Header{}
	h.Set("Location", base+"/login")
	rewriteLocation(h, base)
	if got := h.Get("Location"); got != base+"/login" {
		t.Fatalf("已带前缀的跳转被改坏了：%s", got)
	}

	h = http.Header{}
	h.Set("Location", "//cdn.example.com/x")
	rewriteLocation(h, base)
	if got := h.Get("Location"); got != "//cdn.example.com/x" {
		t.Fatalf("协议相对地址不该动：%s", got)
	}
}

// upstream 起一个真监听的服务，验证转发路径、前缀头、HTML 重写、cookie 重写。
func TestServeProxyEndToEnd(t *testing.T) {
	var gotPath, gotPrefix, gotQuery string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotPrefix, gotQuery = r.URL.Path, r.Header.Get("X-Forwarded-Prefix"), r.URL.RawQuery
		if r.URL.Path == "/login" {
			w.Header().Set("Location", "/login/step2")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Set-Cookie", "sid=abc; Path=/; Domain=x; Secure")
		_, _ = io.WriteString(w, `<html><head></head><body><img src="/static/a.png"></body></html>`)
	}))
	defer up.Close()

	port := up.Listener.Addr().(*net.TCPAddr).Port
	g := &gateway{cfg: config{Prefix: "/app/customIcon"}}
	base := "/app/customIcon/p/" + strconv.Itoa(port)

	// 1) 不带尾斜杠要 301 到带斜杠
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, base, nil))
	if rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != base+"/" {
		t.Fatalf("期望 301 到 %s/，得到 %d %s", base, rec.Code, rec.Header().Get("Location"))
	}

	// 2) 正常请求：转发路径、X-Forwarded-Prefix、HTML 重写、cookie 重写
	rec = httptest.NewRecorder()
	g.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, base+"/?tab=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("期望 200，得到 %d：%s", rec.Code, rec.Body.String())
	}
	if gotPath != "/" || gotQuery != "tab=1" {
		t.Fatalf("上游收到 path=%q query=%q", gotPath, gotQuery)
	}
	if gotPrefix != base {
		t.Fatalf("X-Forwarded-Prefix=%q，期望 %q", gotPrefix, base)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `<base href="`+base+`/">`) {
		t.Fatalf("HTML 没插 base：%s", body)
	}
	if !strings.Contains(body, `src="`+base+`/static/a.png"`) {
		t.Fatalf("HTML 根路径没重写：%s", body)
	}
	ck := rec.Header().Values("Set-Cookie")
	if len(ck) != 1 || !strings.Contains(ck[0], "Path="+base+"/") ||
		strings.Contains(ck[0], "Secure") || strings.Contains(ck[0], "Domain=") {
		t.Fatalf("cookie 没改成我们的前缀：%v", ck)
	}

	// 3) 上游 302 到根路径，Location 要补前缀
	rec = httptest.NewRecorder()
	g.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, base+"/login", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("期望 302，得到 %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != base+"/login/step2" {
		t.Fatalf("Location=%q，期望 %q", loc, base+"/login/step2")
	}
}

func TestServeProxyRejectsBadPort(t *testing.T) {
	g := &gateway{cfg: config{Prefix: "/app/customIcon"}}
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/customIcon/p/abc/", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("期望 400，得到 %d", rec.Code)
	}
}
