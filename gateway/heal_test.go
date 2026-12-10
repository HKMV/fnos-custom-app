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

	// 全都在库里 → 什么都不补
	sql, names = missingInserts(gen, map[string]bool{
		"customIcon.magpie": true,
		"customIcon.UZN":    true,
	})
	if sql != "" || len(names) != 0 {
		t.Fatalf("已齐备时不该有动作，得到 %q %v", sql, names)
	}
}

func TestHealGenSQLShape(t *testing.T) {
	q := healGenSQL(54, "/app/customIcon", "customIcon")

	for _, want := range []string{
		"from entry e",
		"e.service_name like 'customIcon.%'",
		"e.service_name <> 'customIcon.Application'",
		"e.url::jsonb ? 'port'",                 // 裸端口行顺手迁代理路径
		"'/app/customIcon/p/'",                  // 代理前缀
		"INSERT INTO app_service (app_id, service_name, title, icon, \"type\", url, default_url, is_admin, control, full_url)",
		"trim(both '\"' from coalesce(e.title, e.service_name))", // title 里带着 JSON 引号
		"replace(coalesce(e.icon, ''), '/app-center-static/serviceicon/customIcon/', '')",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("生成的 SQL 缺少 %q：%s", want, q)
		}
	}
	if !strings.Contains(q, "', 54, e.service_name") {
		t.Fatalf("app_id 不对：%s", q)
	}
	if strings.Contains(q, "http://${host}:") {
		t.Fatalf("不该再拼裸端口：%s", q)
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

func TestHealPathExprCoversBothShapes(t *testing.T) {
	e := healPathExpr("/app/customIcon", "e")
	if !strings.Contains(e, "then '/app/customIcon/p/'") {
		t.Fatalf("带 port 的行应走代理路径：%s", e)
	}
	if !strings.Contains(e, "else coalesce(e.url::jsonb ->> 'path', '/')") {
		t.Fatalf("已迁过的行应直接用 path：%s", e)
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
