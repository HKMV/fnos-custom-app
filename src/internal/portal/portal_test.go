package portal

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// 门户页脚要标出这次是内网直连还是 FN Connect 中继，
// 判定必须和管理界面 overlay/ui.js 的 MODE 一致。
func TestAccessModeLabel(t *testing.T) {
	cases := []struct {
		host string
		want string
	}{
		{"192.168.10.10", "内网直连"},
		{"192.168.10.10:8080", "内网直连"},
		{"10.0.0.5", "内网直连"},
		{"172.16.3.9", "内网直连"},
		{"172.31.0.1", "内网直连"},
		{"127.0.0.1:18080", "内网直连"},
		{"localhost:18080", "内网直连"},
		{"nas.local", "内网直连"},
		{"[::1]:18080", "内网直连"},
		{"mu6shu.fnos.net", "外网中继"},
		{"mu6shu.fnos.net:443", "外网中继"},
		{"172.32.0.1", "外网中继"},
		{"8.8.8.8", "外网中继"},
		{"example.com", "外网中继"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "http://"+c.host+"/app/customIcon/", nil)
		r.Host = c.host
		if got := AccessModeLabel(r); got != c.want {
			t.Errorf("Host=%q 得到 %q，期望 %q", c.host, got, c.want)
		}
	}
}

// 空 Host 不该 panic，也不该被判成外网
func TestAccessModeLabelEmptyHost(t *testing.T) {
	r := httptest.NewRequest("GET", "http://placeholder/", nil)
	r.Host = ""
	r.URL.Host = ""
	if got := AccessModeLabel(r); got != "内网直连" {
		t.Errorf("空 Host 得到 %q，期望 内网直连", got)
	}
}

const portalHref = "/app/customIcon/"

func TestInjectPortalBackIntoHead(t *testing.T) {
	body := []byte(`<!doctype html><html><head><title>x</title></head><body><h1>hi</h1></body></html>`)
	out := string(InjectBack(body, portalHref))
	if !strings.Contains(out, "ci-portal-back") {
		t.Fatal("没注入返回入口")
	}
	if iHead, iSnip := strings.Index(out, "</head>"), strings.Index(out, "ci-portal-back-style"); iSnip > iHead {
		t.Fatalf("应该插在 </head> 之前（head=%d 注入=%d）", iHead, iSnip)
	}
	if !strings.Contains(out, `createElement("button")`) {
		t.Fatal("应该用 button + location.assign，避免被代理 shim 改写 href")
	}
	if !strings.Contains(out, `location.assign`) {
		t.Fatal("缺少跳转逻辑")
	}
	if strings.Contains(out, `a.href=href`) {
		t.Fatal("不要再用 a[href]，代理 shim 会给它加中继前缀")
	}
	if !strings.Contains(out, `"/app/customIcon/"`) {
		t.Fatalf("返回地址不对：%s", first(out, 300))
	}
}

func TestInjectPortalBackWithoutHead(t *testing.T) {
	out := string(InjectBack([]byte(`<body>hi</body>`), portalHref))
	if !strings.HasPrefix(out, `<style id="ci-portal-back-style">`) {
		t.Fatalf("没有 head 时应插到最前面：%s", first(out, 120))
	}
}

func TestInjectPortalBackIdempotent(t *testing.T) {
	body := []byte(`<html><head></head><body></body></html>`)
	once := InjectBack(body, portalHref)
	twice := InjectBack(once, portalHref)
	if len(once) != len(twice) {
		t.Fatalf("重复注入会叠加（%d → %d）", len(once), len(twice))
	}
}

func TestInjectPortalBackTopDocumentOnly(t *testing.T) {
	out := string(InjectBack([]byte(`<html><head></head><body></body></html>`), portalHref))
	if !strings.Contains(out, "window.top!==window.self") {
		t.Fatal("缺少顶层文档判断，应用内 iframe 会长出多个返回入口")
	}
}

func TestInjectPortalBackEmptyInputs(t *testing.T) {
	if got := InjectBack(nil, portalHref); got != nil {
		t.Fatal("空 body 应原样返回")
	}
	body := []byte(`<html></html>`)
	if got := string(InjectBack(body, "")); got != string(body) {
		t.Fatal("空 href 不该注入")
	}
}

func TestInjectPortalBackEscapesQuotes(t *testing.T) {
	out := string(InjectBack([]byte(`<html><head></head></html>`), `/a" onload="x`))
	if strings.Contains(out, `href="/a" onload="x"`) {
		t.Fatalf("href 没转义：%s", first(out, 200))
	}
}

func first(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
