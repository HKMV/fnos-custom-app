package store

import (
	"strings"
	"testing"
)

func TestInsertSQL(t *testing.T) {
	rows := []map[string]any{
		{"service_name": "customIcon.a", "title": "A", "url": `{"path": "/p/1/"}`, "is_admin": false},
		{"service_name": "customIcon.b", "title": nil, "url": nil, "is_admin": true},
	}
	sql := insertSQL("app_service", []string{"app_id", "service_name", "title", "url", "is_admin"}, rows,
		map[string]string{"app_id": "7"})
	lines := strings.Split(strings.TrimSpace(sql), "\n")
	if len(lines) != 2 {
		t.Fatalf("应有 2 条 insert，实际 %d: %q", len(lines), sql)
	}
	if !strings.Contains(lines[0], "values (7, 'customIcon.a', 'A', '{\"path\": \"/p/1/\"}', false)") {
		t.Fatalf("第一行拼错: %s", lines[0])
	}
	if !strings.Contains(lines[1], "values (7, 'customIcon.b', NULL, NULL, true)") {
		t.Fatalf("第二行拼错: %s", lines[1])
	}

	// 未知 NOT NULL 列（真实 entry 表有 source / state）靠类型零值兜底
	cases := map[string]string{
		"text": "''", "boolean": "false", "integer": "0",
		"jsonb": "'{}'::jsonb", "timestamp without time zone": "now()",
	}
	for typ, want := range cases {
		if got := zeroLiteral(typ); got != want {
			t.Fatalf("zeroLiteral(%s) = %s, want %s", typ, got, want)
		}
	}
}

// 「图标仓」合并规则：升级把库清成只剩 customIcon.Application 时，仓里的用户行
// 一条都不能丢（老版本就是这里被覆盖掉，下次升级再也恢复不出来）。

func TestMergeRowsKeepsStoreWhenDBWiped(t *testing.T) {
	old := []map[string]any{
		{"service_name": "customIcon.magpie", "icon": "images/magpie.png"},
		{"service_name": "customIcon.UZN", "icon": "images/UZN.png"},
	}
	// 升级后库里只剩 ui/config 声明的那条
	db := []map[string]any{
		{"service_name": appSelfService, "icon": "images/icon_{0}.png"},
	}
	got := mergeRows(old, db)
	if len(got) != 2 {
		t.Fatalf("仓里应保留 2 行用户图标，实际 %d: %v", len(got), got)
	}
	for _, r := range got {
		if r["service_name"] == appSelfService {
			t.Fatalf("customIcon.Application 不该进仓: %v", got)
		}
	}

	// 同名行用新值覆盖（用户在界面上改了标题/图标）
	got = mergeRows(old, []map[string]any{{"service_name": "customIcon.magpie", "icon": "images/new.png"}})
	if len(got) != 2 || got[0]["icon"] != "images/new.png" {
		t.Fatalf("同名行应被新值覆盖: %v", got)
	}
}

// 替换模式（只有用户删图标才走）允许把仓缩小到和库一致。

func TestMergeSnapshotReplaceShrinks(t *testing.T) {
	old := &Snapshot{Rows: []map[string]any{
		{"service_name": "customIcon.a"}, {"service_name": "customIcon.b"},
	}}
	rows, _ := mergeSnapshot(old, []map[string]any{{"service_name": "customIcon.a"}}, nil, true)
	if len(rows) != 1 {
		t.Fatalf("替换模式应只剩 1 行，实际 %d", len(rows))
	}
	// 合并模式则保留旧行
	rows, _ = mergeSnapshot(old, []map[string]any{{"service_name": "customIcon.a"}}, nil, false)
	if len(rows) != 2 {
		t.Fatalf("合并模式应保留 2 行，实际 %d", len(rows))
	}
	// entry 这次没读到（nil）时沿用旧的那份
	old.Entries = []map[string]any{{"service_name": "customIcon.a"}}
	_, ents := mergeSnapshot(old, nil, nil, false)
	if len(ents) != 1 {
		t.Fatalf("entry 读不到时应沿用旧仓，实际 %d", len(ents))
	}
}

// entry 行的字面量转换：title 补 JSON 引号，url 加 ::jsonb。

func TestEntryLits(t *testing.T) {
	lit := entryLits([]map[string]any{{
		"id":           7,
		"service_name": "customIcon.magpie",
		"title":        "magpie",
		"icon":         "images/magpie.png",
		"url":          map[string]any{"path": "/app/customIcon/p/3430/"},
		"state":        "upgrading",
	}})
	if len(lit) != 1 {
		t.Fatalf("应有 1 行，实际 %d", len(lit))
	}
	m := lit[0]
	if _, ok := m["id"]; ok {
		t.Fatalf("id 不该写进去: %v", m)
	}
	if !strings.HasPrefix(m["title"], "to_json(") {
		t.Fatalf("title 要补 JSON 引号: %q", m["title"])
	}
	if !strings.HasSuffix(m["url"], "::jsonb") {
		t.Fatalf("url 要加 ::jsonb: %q", m["url"])
	}
}
