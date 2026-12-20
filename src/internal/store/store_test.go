package store

import (
	"strings"
	"testing"

	"github.com/HKMV/fnos-custom-app/internal/config"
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
	rows, _ := mergeSnapshot(old, []map[string]any{{"service_name": "customIcon.a"}}, nil, true, true, nil, nil)
	if len(rows) != 1 {
		t.Fatalf("替换模式应只剩 1 行，实际 %d", len(rows))
	}
	// 合并模式则保留旧行
	rows, _ = mergeSnapshot(old, []map[string]any{{"service_name": "customIcon.a"}}, nil, false, true, nil, nil)
	if len(rows) != 2 {
		t.Fatalf("合并模式应保留 2 行，实际 %d", len(rows))
	}
	// entry 这次没读到（entsOK=false）时沿用旧的那份
	old.Entries = []map[string]any{{"service_name": "customIcon.a"}}
	_, ents := mergeSnapshot(old, nil, nil, false, false, nil, nil)
	if len(ents) != 1 {
		t.Fatalf("entry 读不到时应沿用旧仓，实际 %d", len(ents))
	}
	// 读到了、就是空的（升级时 fnOS 把 entry 清空）：仓里的 entry 仍沿用旧的，等自愈补回
	_, ents = mergeSnapshot(old, nil, nil, false, true, nil, nil)
	if len(ents) != 1 {
		t.Fatalf("entry 为空时应沿用旧仓（升级场景），实际 %d", len(ents))
	}
	// 但被墓碑挡掉的那条（用户主动摘的）不能跟着沿用
	_, ents = mergeSnapshot(old, nil, nil, false, true, nil, map[string]bool{"customIcon.a": true})
	if len(ents) != 0 {
		t.Fatalf("墓碑里的 entry 不该沿用，实际 %d", len(ents))
	}
}

// 墓碑：删掉的图标不许被旧仓/合并写复活；重新建同名（Revive）后又能进仓。

func TestTombstoneBlocksResurrect(t *testing.T) {
	old := &Snapshot{
		Rows:    []map[string]any{{"service_name": "customIcon.a"}, {"service_name": "customIcon.b"}},
		Entries: []map[string]any{{"service_name": "customIcon.a"}, {"service_name": "customIcon.b"}},
	}
	deadSvc := map[string]bool{"customIcon.a": true}
	deadEnt := map[string]bool{"customIcon.a": true}

	// 合并写：库里只剩 b（a 已删），旧仓里的 a 必须被墓碑挡住
	rows, ents := mergeSnapshot(old, []map[string]any{{"service_name": "customIcon.b"}}, nil, false, true, deadSvc, deadEnt)
	for _, r := range rows {
		if r["service_name"] == "customIcon.a" {
			t.Fatalf("墓碑里的行不该被合并回来: %v", rows)
		}
	}
	if len(rows) != 1 || len(ents) != 1 {
		t.Fatalf("应只剩 b，实际 rows=%d ents=%d", len(rows), len(ents))
	}
	for _, e := range ents {
		if e["service_name"] == "customIcon.a" {
			t.Fatalf("墓碑里的 entry 不该被合并回来: %v", ents)
		}
	}
	// 即使库里那条又被谁插回来了（滞后的自愈），墓碑也挡住它进仓
	rows, _ = mergeSnapshot(old, []map[string]any{{"service_name": "customIcon.a"}}, nil, false, true, deadSvc, deadEnt)
	for _, r := range rows {
		if r["service_name"] == "customIcon.a" {
			t.Fatalf("墓碑里的名字不该从库里再进仓: %v", rows)
		}
	}

	// Revive 之后同名重新建：能进仓
	st := New(config.Config{DataDir: t.TempDir()}, "test")
	st.MarkDeleted("customIcon.a")
	st.Revive("customIcon.a")
	svc, ent := st.deadCopy()
	if svc["customIcon.a"] || ent["customIcon.a"] {
		t.Fatalf("Revive 之后不该再有墓碑: svc=%v ent=%v", svc, ent)
	}
	rows, _ = mergeSnapshot(old, []map[string]any{{"service_name": "customIcon.a"}}, nil, false, true, svc, ent)
	if len(rows) != 2 {
		t.Fatalf("Revive 之后同名应能进仓，实际 %d 行", len(rows))
	}
}

// 替换模式自动记墓碑：旧仓里有、这次库里没有的名字，之后合并写不能把它带回来。

func TestNoteRemoved(t *testing.T) {
	dead := map[string]bool{}
	noteRemoved(dead,
		[]map[string]any{{"service_name": "customIcon.a"}, {"service_name": "customIcon.b"}},
		[]map[string]any{{"service_name": "customIcon.b"}})
	if !dead["customIcon.a"] || dead["customIcon.b"] {
		t.Fatalf("只该记 a 的墓碑: %v", dead)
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
	// 桌面端把 entry.icon 直接当 URL，仓里的相对路径补回时要带完整静态前缀
	if m["icon"] != "'/app-center-static/serviceicon/customIcon/ui/images/magpie.png'" {
		t.Fatalf("icon 要补成完整静态路径: %q", m["icon"])
	}
}

// entry.icon 的三种历史形态都要归一成 fnOS 桌面能直接当 URL 的完整静态路径。
func TestEntryIcon(t *testing.T) {
	const want = "/app-center-static/serviceicon/customIcon/ui/images/x.png"
	for _, in := range []string{
		"ui/images/x.png",
		"/ui/images/x.png",
		"images/x.png",
		"/images/x.png",
		want,
	} {
		if got := EntryIcon(in); got != want {
			t.Fatalf("EntryIcon(%q)=%q，期望 %q", in, got, want)
		}
	}
	if got := EntryIcon(""); got != "" {
		t.Fatalf("空值保持空，得到 %q", got)
	}
	if got := EntryIcon("http://example.com/a.png"); got != "http://example.com/a.png" {
		t.Fatalf("外链不动，得到 %q", got)
	}
}
