package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const prefix = "/app/customIcon"

// 编辑页实际提交的 body（实测 PUT /api/services/1）
const editBody = `{"service_name":"customIcon.jellyfin","title":"Jellyfin","icon":"","iconBase64":"",` +
	`"type":"url","url":"/web/index.html","full_url":"/app/customIcon/p/8096/web/index.html",` +
	`"if_admin":"f","url_type":"1","id":1,"permission":"all","port":"8096"}`

func parse(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	return m
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

/* ------------------------------- 写侧 ------------------------------- */

func TestNormalizeServiceURLsPathForm(t *testing.T) {
	m := parse(t, editBody)
	if !normalizeServiceURLs(m, prefix) {
		t.Fatal("应该改动")
	}
	if got, want := str(m, "url"), "http://${host}:8096/web/index.html"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
	if got, want := str(m, "default_url"), "http://${host}:8096/web/index.html"; got != want {
		t.Fatalf("default_url = %v, want %v", got, want)
	}
	if got, want := str(m, "full_url"), "/app/customIcon/p/8096/web/index.html"; got != want {
		t.Fatalf("full_url = %v, want %v", got, want)
	}
	if normalizeServiceURLs(m, prefix) {
		t.Fatal("第二次不该改动（幂等）")
	}
}

func TestNormalizeServiceURLsDirectoryPath(t *testing.T) {
	m := parse(t, `{"url":"/","port":"8080","full_url":"/app/customIcon/p/8080/"}`)
	if !normalizeServiceURLs(m, prefix) {
		t.Fatal("应该改动")
	}
	if got, want := str(m, "url"), "http://${host}:8080/"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
	if got, want := str(m, "full_url"), "/app/customIcon/p/8080/"; got != want {
		t.Fatalf("full_url = %v, want %v", got, want)
	}
}

func TestNormalizeServiceURLsNoLeadingSlash(t *testing.T) {
	m := parse(t, `{"url":"admin","port":"5244"}`)
	normalizeServiceURLs(m, prefix)
	if got, want := str(m, "url"), "http://${host}:5244/admin"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
}

func TestNormalizeServiceURLsExternalLinkUntouched(t *testing.T) {
	m := parse(t, `{"url":"https://example.com/x","port":"","full_url":"","url_type":"2"}`)
	if normalizeServiceURLs(m, prefix) {
		t.Fatal("外部链接不该改动")
	}
	if str(m, "url") != "https://example.com/x" {
		t.Fatalf("url 被改了: %v", str(m, "url"))
	}
}

func TestNormalizeServiceURLsExternalHostUntouched(t *testing.T) {
	// 公网域名 + 端口：是外链，不能改成 ${host}
	m := parse(t, `{"url":"https://example.com:8443/x","port":"8443"}`)
	if normalizeServiceURLs(m, prefix) {
		t.Fatal("外链不该改动")
	}
}

func TestNormalizeServiceURLsRelayPollutedForm(t *testing.T) {
	// 库里 url 被历史版本写成了中继地址，表单带回来时要把端口和路径剥干净
	m := parse(t, `{"url":"/app/customIcon/p/8096/web/index.html","port":"8096","full_url":"/app/customIcon/p/8096/web/index.html"}`)
	if !normalizeServiceURLs(m, prefix) {
		t.Fatal("应该改动")
	}
	if got, want := str(m, "url"), "http://${host}:8096/web/index.html"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
}

func TestNormalizeServiceURLsPortFromRelay(t *testing.T) {
	m := parse(t, `{"url":"/admin","full_url":"/app/customIcon/p/5244/"}`)
	if !normalizeServiceURLs(m, prefix) {
		t.Fatal("应该改动")
	}
	if got, want := str(m, "url"), "http://${host}:5244/admin"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
}

func TestNormalizeServiceURLsNoPort(t *testing.T) {
	m := parse(t, `{"url":"/x"}`)
	if normalizeServiceURLs(m, prefix) {
		t.Fatal("没有端口不该改动")
	}
}

/* ------------------------------- 读侧 ------------------------------- */

func listBody(row string) []byte {
	return []byte(`{"data":[` + row + `],"total":1}`)
}

func decodeList(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var top map[string]any
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatalf("bad json: %v", err)
	}
	data := top["data"].([]any)
	return data[0].(map[string]any)
}

func TestReadFixPathOnlyURL(t *testing.T) {
	// 库里 url 只剩路径：编辑页会「端口丢了」
	body := listBody(`{"id":1,"url":"/web/index.html","full_url":"/app/customIcon/p/8096/web/index.html"}`)
	out, changed := normalizeIconResponse(body, prefix)
	if !changed {
		t.Fatal("应该修正")
	}
	row := decodeList(t, out)
	if got, want := str(row, "url"), "http://${host}:8096/web/index.html"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
	if got, want := str(row, "full_url"), "/app/customIcon/p/8096/web/index.html"; got != want {
		t.Fatalf("full_url = %v, want %v", got, want)
	}
}

func TestReadFixPollutedRelayURL(t *testing.T) {
	// 库里 url 就是中继地址：「自动生成的访问路径」和填的路径串了
	body := listBody(`{"id":1,"url":"/app/customIcon/p/8096/web/index.html","full_url":"/app/customIcon/p/8096/web/index.html"}`)
	out, changed := normalizeIconResponse(body, prefix)
	if !changed {
		t.Fatal("应该修正")
	}
	row := decodeList(t, out)
	if got, want := str(row, "url"), "http://${host}:8096/web/index.html"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
}

func TestReadFixAbsoluteHostURL(t *testing.T) {
	// 库里存了真实内网 IP：统一成 ${host}，换网络访问时才不会串
	body := listBody(`{"id":1,"url":"http://192.168.10.10:8096/web/index.html","full_url":""}`)
	out, changed := normalizeIconResponse(body, prefix)
	if !changed {
		t.Fatal("应该修正")
	}
	row := decodeList(t, out)
	if got, want := str(row, "url"), "http://${host}:8096/web/index.html"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
	if got, want := str(row, "full_url"), "/app/customIcon/p/8096/web/index.html"; got != want {
		t.Fatalf("full_url = %v, want %v", got, want)
	}
}

func TestReadFixKeepsExternalLink(t *testing.T) {
	body := listBody(`{"id":2,"url":"https://example.com/x","full_url":""}`)
	out, changed := normalizeIconResponse(body, prefix)
	if changed {
		t.Fatal("外部链接不该被改")
	}
	if !strings.Contains(string(out), "https://example.com/x") {
		t.Fatalf("响应被破坏了：%s", string(out))
	}
}

func TestReadFixIdempotent(t *testing.T) {
	body := listBody(`{"id":1,"url":"http://${host}:8096/web/index.html","full_url":"/app/customIcon/p/8096/web/index.html"}`)
	if _, changed := normalizeIconResponse(body, prefix); changed {
		t.Fatal("规范形态不该再改动")
	}
}

func TestReadFixSingleObject(t *testing.T) {
	body := []byte(`{"id":1,"service_name":"customIcon.jellyfin","url":"/web/index.html","full_url":"/app/customIcon/p/8096/web/index.html"}`)
	out, changed := normalizeIconResponse(body, prefix)
	if !changed {
		t.Fatal("详情接口也该修正")
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if got, want := m["url"], "http://${host}:8096/web/index.html"; got != want {
		t.Fatalf("url = %v, want %v", got, want)
	}
}

func TestReadFixKeepsBigIntIDs(t *testing.T) {
	// 2^53+1：走 float64 会变成 9007199254740992，等于把行改坏
	body := []byte(`{"data":[{"id":9007199254740993,"url":"/x","full_url":"/app/customIcon/p/8080/"}]}`)
	out, changed := normalizeIconResponse(body, prefix)
	if !changed {
		t.Fatal("应该修正")
	}
	if !strings.Contains(string(out), "9007199254740993") {
		t.Fatalf("id 丢精度了：%s", string(out))
	}
}

func TestReadFixNonJSONUntouched(t *testing.T) {
	body := []byte(`<html>not json</html>`)
	if _, changed := normalizeIconResponse(body, prefix); changed {
		t.Fatal("非 JSON 不该动")
	}
}

func TestIconEndpointForms(t *testing.T) {
	cases := []struct {
		url, full, port, path string
		ok                    bool
	}{
		{"http://${host}:8096/web/index.html", "", "8096", "/web/index.html", true},
		{"http://192.168.10.10:8080/", "", "8080", "/", true},
		{"/app/customIcon/p/8096/web/index.html", "", "8096", "/web/index.html", true},
		{"/web/index.html", "/app/customIcon/p/8096/x", "8096", "/web/index.html", true},
		{"https://example.com/x", "", "", "", false},
		{"https://example.com:8443/x", "", "", "", false},
		{"", "", "", "", false},
	}
	for _, c := range cases {
		port, path, ok := iconEndpoint(c.url, c.full, relayPrefixOf(prefix))
		if ok != c.ok || (ok && (port != c.port || path != c.path)) {
			t.Fatalf("%q → port=%q path=%q ok=%v，期望 port=%q path=%q ok=%v",
				c.url, port, path, ok, c.port, c.path, c.ok)
		}
	}
}

func TestHealNullFixSQL(t *testing.T) {
	sql := healNullFixSQL(54, prefix, "customIcon")
	// 该修的列都在
	for _, col := range []string{"url = coalesce(url,", "default_url = coalesce(default_url, url,",
		`title = coalesce(title, service_name)`, `icon = coalesce(icon, '')`,
		`"type" = coalesce("type", 'iframe')`, "control = coalesce(control,", "full_url = coalesce(full_url,"} {
		if !strings.Contains(sql, col) {
			t.Fatalf("缺少 %q：\n%s", col, sql)
		}
	}
	// 只动这个 app 的坏行
	if !strings.Contains(sql, "where app_id = 54") {
		t.Fatalf("缺少 app_id 限定: %s", sql)
	}
	if !strings.Contains(sql, "url is null") || !strings.Contains(sql, "full_url is null") {
		t.Fatalf("缺少 NULL 判定: %s", sql)
	}
	// 能从 full_url 反推端口
	if !strings.Contains(sql, `substring(full_url from '/p/([0-9]+)')`) {
		t.Fatalf("缺少从 full_url 反推端口: %s", sql)
	}
	// 一句话里不能出现裸的 url::jsonb（对 NULL / 非 JSON 会抛错），只允许 then 后面的那次
	if strings.Count(sql, "url::jsonb") != 0 {
		t.Fatalf("不该直接 url::jsonb: %s", sql)
	}
}

func TestHealExprsNeverYieldNull(t *testing.T) {
	for name, expr := range map[string]string{
		"url":  healURLExpr("e"),
		"path": healPathExpr(prefix, "e"),
	} {
		if !strings.HasPrefix(expr, "coalesce(") {
			t.Fatalf("%s 表达式没有 coalesce 兜底（entry.url 为 NULL 时会插进 NULL）: %s", name, expr)
		}
		if strings.Contains(expr, "url::jsonb") || !strings.Contains(expr, "e.url::text::jsonb") {
			t.Fatalf("%s 必须按 text 处理再转 jsonb: %s", name, expr)
		}
	}
	// 非 JSON 文本要退化成 {}，而不是让整条 SQL 抛错
	if !strings.Contains(healURLExpr("e"), `~ '^[[:space:]]*\{'`) {
		t.Fatalf("缺少 JSON 形态判断: %s", healURLExpr("e"))
	}
}

func TestHealEntryPathURLSQLSafe(t *testing.T) {
	sql := healEntryPathURLSQL(prefix, "customIcon")
	if strings.Contains(sql, "url::jsonb") {
		t.Fatalf("entry 侧有裸的 url::jsonb: %s", sql)
	}
	if !strings.Contains(sql, `? 'port'`) {
		t.Fatalf("缺少 port 判定: %s", sql)
	}
}

func TestHealEntrySyncSQL(t *testing.T) {
	rows := [][2]string{
		{"customIcon.jellyfin", "/app/customIcon/p/8096/web/index.html"},
		{"customIcon.Application", "/app/customIcon/p/1/x"}, // 应用自身，跳过
		{"customIcon.broken", "http://x"},                   // 不是相对路径，跳过
		{"", "/app/customIcon/p/1/x"},                       // 空名，跳过
	}
	sql, names := healEntrySyncSQL(rows, "customIcon")
	if len(names) != 1 || names[0] != "customIcon.jellyfin" {
		t.Fatalf("names = %v", names)
	}
	if !strings.Contains(sql, `jsonb_build_object('path', '/app/customIcon/p/8096/web/index.html')`) {
		t.Fatalf("sql 缺少 path 赋值: %s", sql)
	}
	if !strings.Contains(sql, `where service_name = 'customIcon.jellyfin'`) {
		t.Fatalf("sql 缺少定位条件: %s", sql)
	}
	if !strings.Contains(sql, `is distinct from`) {
		t.Fatalf("sql 缺少幂等条件: %s", sql)
	}
}
