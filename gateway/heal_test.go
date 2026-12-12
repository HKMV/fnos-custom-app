package main

import (
	"strings"
	"testing"
)

func TestMissingInsertsPicksOnlyMissing(t *testing.T) {
	gen := strings.Join([]string{
		"customIcon.magpie\tINSERT INTO app_service ... VALUES (54, 'customIcon.magpie', 'magpie');",
		"customIcon.UZN\tINSERT INTO app_service ... VALUES (54, 'customIcon.UZN', 'UZN');",
		"",
		"没有 TAB 的垃圾行",
	}, "\r\n")

	sql, names := missingInserts(gen, map[string]bool{"customIcon.UZN": true})
	if len(names) != 1 || names[0] != "customIcon.magpie" {
		t.Fatalf("应该只补 magpie，得到 %v", names)
	}
	if !strings.Contains(sql, "'customIcon.magpie'") {
		t.Fatalf("生成的 SQL 不含 magpie：%s", sql)
	}
	if strings.Contains(sql, "customIcon.UZN") {
		t.Fatalf("已存在的 UZN 不该被补：%s", sql)
	}
	if strings.Contains(sql, "垃圾行") {
		t.Fatalf("垃圾行不该被当成 INSERT：%s", sql)
	}

	sql, names = missingInserts(gen, map[string]bool{
		"customIcon.magpie": true,
		"customIcon.UZN":    true,
	})
	if sql != "" || len(names) != 0 {
		t.Fatalf("已齐备时不该有动作，得到 %q %v", sql, names)
	}
}

// 访问路径必须保持应用原本的语义：http://${host}:端口+路径。
// 代理地址只能出现在 full_url（自定义URL），塞进 url 会让编辑表单校验不过。
func TestHealGenSQLKeepsOriginalURLShape(t *testing.T) {
	q := healGenSQL(54, "/app/customIcon", "customIcon")

	for _, want := range []string{
		"from entry e",
		"e.service_name like 'customIcon.%'",
		"e.service_name <> 'customIcon.Application'",
		"INSERT INTO app_service (app_id, service_name, title, icon, \"type\", url, default_url, is_admin, control, full_url)",
		"'http://${host}:'",                     // 访问路径 = 端口形态
		"'/app/customIcon/p/'",                  // 自定义URL = 中继路径
		"replace(coalesce(e.icon, ''), '/app-center-static/serviceicon/customIcon/', '')",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("生成的 SQL 缺少 %q：%s", want, q)
		}
	}
	if !strings.Contains(q, "', 54, e.service_name") {
		t.Fatalf("app_id 不对：%s", q)
	}
	if strings.Contains(q, "'://${host}'") {
		t.Fatalf("url 不该再写成 ://${host} 开头（表单校验不过）：%s", q)
	}
	// 标题要清掉被存成 JSON 字符串的引号和反斜杠
	if !strings.Contains(q, `trim(both '"' from replace(coalesce(e.title, e.service_name), '\', ''))`) {
		t.Fatalf("标题清理表达式不对：%s", q)
	}
}

func TestHealRepairSQL(t *testing.T) {
	q := healRepairSQL(54, "/app/customIcon", "customIcon")
	for _, want := range []string{
		"url         = 'http://${host}:'",
		"substring(url from '/p/([0-9]+)')",
		"full_url    = '/app/customIcon/p/'",
		"title       = trim(both '\"' from replace(title, '\\', ''))",
		"url like '://${host}/app/customIcon/p/%'",
		"app_id = 54",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
}

func TestHealEntryMapSQL(t *testing.T) {
	q := healEntryMapSQL("/app/customIcon", "customIcon", healGatewaySocket)
	for _, want := range []string{
		"gateway_prefix = '/app/customIcon'",
		"gateway_socket = '/var/apps/customIcon/target/customIcon.sock'",
		"coalesce(gateway_prefix, '') = ''",
		"service_name <> 'customIcon.Application'",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
}

func TestURLAndProxyExprsCoverBothShapes(t *testing.T) {
	u := healURLExpr("e")
	if !strings.Contains(u, "then 'http://${host}:'") {
		t.Fatalf("带 port 的行应还原成端口形态：%s", u)
	}
	if !strings.Contains(u, "substring(e.url::jsonb ->> 'path' from '/p/([0-9]+)')") {
		t.Fatalf("已迁过的行应能从 /p/<port> 反推端口：%s", u)
	}

	p := healPathExpr("/app/customIcon", "e")
	if !strings.Contains(p, "then '/app/customIcon/p/'") {
		t.Fatalf("带 port 的行应拼出中继路径：%s", p)
	}
	if !strings.Contains(p, "else coalesce(e.url::jsonb ->> 'path', '/')") {
		t.Fatalf("已迁过的行应直接用自己的 path：%s", p)
	}
}

func TestHealProxyURLSQL(t *testing.T) {
	q := healProxyURLSQL(54, "/app/customIcon", "customIcon")
	for _, want := range []string{
		"full_url = '/app/customIcon/p/' || substring(url from '^https?://[^/:]+:([0-9]+)')",
		"coalesce(substring(url from '^https?://[^/:]+:[0-9]+(/.*)$'), '/')",
		"is distinct from '/app/customIcon/p/'",
		"url ~ '^https?://[^/:]+:[0-9]+'",
		"service_name <> 'customIcon.Application'",
		"app_id = 54",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
}

func TestHealEntryProxyURLSQL(t *testing.T) {
	q := healEntryProxyURLSQL("/app/customIcon", "customIcon")
	for _, want := range []string{
		"full_url = '/app/customIcon/p/' || coalesce(url::jsonb ->> 'port', substring(url::jsonb ->> 'path' from '/p/([0-9]+)'))",
		"url::jsonb ? 'port'",
		"is distinct from '/app/customIcon/p/'",
		"service_name like 'customIcon.%'",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
}

// 手机 App 点图标读的是 entry.url：必须是路径形态，端口形态会被中继当裸端口拒掉。
func TestHealEntryPathURLSQL(t *testing.T) {
	q := healEntryPathURLSQL("/app/customIcon", "customIcon")
	for _, want := range []string{
		"url = json_build_object('path', '/app/customIcon/p/' || (url::jsonb ->> 'port') || coalesce(url::jsonb ->> 'path', '/'))",
		"url::jsonb ? 'port'",
		"coalesce(open_type, 'iframe') = 'iframe'",
		"service_name <> 'customIcon.Application'",
		"update_time = now()",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
}

func TestIsWriteMethod(t *testing.T) {
	for m, want := range map[string]bool{
		"POST": true, "PUT": true, "PATCH": true,
		"GET": false, "HEAD": false, "DELETE": false,
	} {
		if got := isWriteMethod(m); got != want {
			t.Fatalf("%s: 期望 %v，得到 %v", m, want, got)
		}
	}
}

func TestAtoiOrZero(t *testing.T) {
	cases := map[string]int{"54": 54, " 54\n": 54, "": 0, "abc": 0, "5x": 0}
	for in, want := range cases {
		if got := atoiOrZero(in); got != want {
			t.Fatalf("%q: 期望 %d，得到 %d", in, want, got)
		}
	}
}
