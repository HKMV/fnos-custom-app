package main

import (
	"strings"
	"testing"
)

const portalHref = "/app/customIcon/"

func TestInjectPortalBackIntoHead(t *testing.T) {
	body := []byte(`<!doctype html><html><head><title>x</title></head><body><h1>hi</h1></body></html>`)
	out := string(injectPortalBack(body, portalHref))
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
	out := string(injectPortalBack([]byte(`<body>hi</body>`), portalHref))
	if !strings.HasPrefix(out, `<style id="ci-portal-back-style">`) {
		t.Fatalf("没有 head 时应插到最前面：%s", first(out, 120))
	}
}

func TestInjectPortalBackIdempotent(t *testing.T) {
	body := []byte(`<html><head></head><body></body></html>`)
	once := injectPortalBack(body, portalHref)
	twice := injectPortalBack(once, portalHref)
	if len(once) != len(twice) {
		t.Fatalf("重复注入会叠加（%d → %d）", len(once), len(twice))
	}
}

func TestInjectPortalBackTopDocumentOnly(t *testing.T) {
	out := string(injectPortalBack([]byte(`<html><head></head><body></body></html>`), portalHref))
	if !strings.Contains(out, "window.top!==window.self") {
		t.Fatal("缺少顶层文档判断，应用内 iframe 会长出多个返回入口")
	}
}

func TestInjectPortalBackEmptyInputs(t *testing.T) {
	if got := injectPortalBack(nil, portalHref); got != nil {
		t.Fatal("空 body 应原样返回")
	}
	body := []byte(`<html></html>`)
	if got := string(injectPortalBack(body, "")); got != string(body) {
		t.Fatal("空 href 不该注入")
	}
}

func TestInjectPortalBackEscapesQuotes(t *testing.T) {
	out := string(injectPortalBack([]byte(`<html><head></head></html>`), `/a" onload="x`))
	if strings.Contains(out, `href="/a" onload="x"`) {
		t.Fatalf("href 没转义：%s", first(out, 200))
	}
}
