package heal

import (
	"github.com/HKMV/fnos-custom-app/internal/store"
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
		"'http://${host}:'",    // 访问路径 = 端口形态
		"'/app/customIcon/p/'", // 自定义URL = 中继路径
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
	// 已迁过的行（url 里只有 /p/<port>）也要能把端口抠回来
	if !strings.Contains(u, "substring(") || !strings.Contains(u, "from '/p/([0-9]+)'") {
		t.Fatalf("已迁过的行应能从 /p/<port> 反推端口：%s", u)
	}
	// entry.url 是 NULL 或非 JSON 时不能变 NULL、也不能让整条 SQL 抛错
	if !strings.HasPrefix(u, "coalesce(") || !strings.Contains(u, `? 'port'`) {
		t.Fatalf("url 表达式要有 coalesce 兜底：%s", u)
	}

	p := healPathExpr("/app/customIcon", "e")
	if !strings.Contains(p, "then '/app/customIcon/p/'") {
		t.Fatalf("带 port 的行应拼出中继路径：%s", p)
	}
	if !strings.Contains(p, "- >> 'path'") && !strings.Contains(p, "->> 'path'") {
		t.Fatalf("已迁过的行应直接用自己的 path：%s", p)
	}
	if !strings.HasPrefix(p, "coalesce(") {
		t.Fatalf("path 表达式也要有 coalesce 兜底：%s", p)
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
		"full_url = '/app/customIcon/p/'",
		"? 'port'",
		"is distinct from '/app/customIcon/p/'",
		"service_name like 'customIcon.%'",
		"is not null",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
	// entry.url 是 jsonb 列：直接 url::jsonb 遇到 NULL/非 JSON 会抛错，必须走 ::text
	if strings.Contains(q, "url::jsonb") || !strings.Contains(q, "entry.url::text::jsonb") {
		t.Fatalf("entry.url 必须按 text 处理再转 jsonb：%s", q)
	}
}

// 手机 App 点图标读的是 entry.url：必须是路径形态，端口形态会被中继当裸端口拒掉。

func TestHealEntryPathURLSQL(t *testing.T) {
	q := healEntryPathURLSQL("/app/customIcon", "customIcon")
	for _, want := range []string{
		"url = json_build_object('path', '/app/customIcon/p/'",
		"? 'port'",
		"coalesce(open_type, 'iframe') = 'iframe'",
		"service_name <> 'customIcon.Application'",
		"update_time = now()",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
}

// 升级把 entry.state 打成 upgrading 后，桌面只渲染 running 的行 → 图标全没了。
// 这条 SQL 是网关侧兜底：只动本应用的条目，且只在 state 不是 running 时改。

func TestHealEntryStateSQL(t *testing.T) {
	q := healEntryStateSQL("customIcon")
	for _, want := range []string{
		"update entry set state = 'running'",
		"service_name like 'customIcon.%'",
		"service_name <> 'customIcon.Application'",
		"state is distinct from 'running'",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
}

// 2026-12-19 真机：trim_sac.entry.title 是 JSON 字符串（docker 条目存 `"uzn-host:666"`），
// sac 的 getEntryList 会 json.Unmarshal 它。我们存成裸文本 magpie → 整个桌面列表接口
// 返回 errno 10000001 `invalid character 'm'`，前端 catch 后回退成 9 个内置图标。

func TestHealEntryTitleSQL(t *testing.T) {
	q := healEntryTitleSQL("customIcon")
	for _, want := range []string{
		`update entry set title = to_json(coalesce(title, service_name))::text`,
		"service_name like 'customIcon.%'",
		`coalesce(left(title, 1), '') not in ('"', '{', '[')`,
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
	// 写入路径同样要带 JSON 引号；字面量必须 ::text（to_json 是 anyelement 多态，
	// 裸字面量在真库上报 could not determine polymorphic type because input has type unknown）
	if got := store.EntryTitleSQL("magpie"); got != `to_json('magpie'::text)::text` {
		t.Fatalf("entryTitleSQL = %s", got)
	}
	if got := store.EntryTitleSQL("a'b"); got != `to_json('a''b'::text)::text` {
		t.Fatalf("entryTitleSQL 转义 = %s", got)
	}
}

// 2026-12-20 真机：桌面端把 trim_sac.entry.icon 直接当图片 URL（`${icon}?size=256`），
// 3.0.0~3.0.2 写的是库里的 ui/images/x.png → 请求 /ui/images/x.png 404 → 桌面图标不对。
func TestHealEntryIconSQL(t *testing.T) {
	q := healEntryIconSQL("customIcon")
	for _, want := range []string{
		"update entry set icon = case",
		"when icon like '/app-center-static/serviceicon/customIcon/%' then icon",
		"when icon like 'ui/%' then '/app-center-static/serviceicon/customIcon/' || icon",
		"when icon like 'images/%' then '/app-center-static/serviceicon/customIcon/ui/' || icon",
		"service_name like 'customIcon.%'",
		"service_name <> 'customIcon.Application'",
		`coalesce(icon, '') <> ''`,
		"icon not like '/app-center-static/serviceicon/customIcon/%'",
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
	// 写入路径（InstallEntry / 快照补回）用同一个口径
	if got := store.EntryIcon("ui/images/x.png"); got != "/app-center-static/serviceicon/customIcon/ui/images/x.png" {
		t.Fatalf("EntryIcon = %s", got)
	}
}

// 2026-12-19 真机：trim_sac.entry 里除了 customIcon.magpie 还有一行 service_name='magpie'
// （title 裸文本、full_url=/app/customIcon/p/3430/），它不合 <app>.<entry> 命名却仍被
// getEntryList 遍历到 → 整个桌面列表接口挂掉。清理条件只认「没有 customIcon. 前缀」且
// 「命中裸后缀 或 full_url 指向本应用 /p/ 前缀」的行。

func TestHealRogueEntrySQL(t *testing.T) {
	names := []string{"customIcon.magpie", "customIcon.workbody2api", "customIcon.Application", "customIcon.a.b"}
	q := healRogueEntrySQL("/app/customIcon", "customIcon", names)
	for _, want := range []string{
		`delete from entry where service_name not like 'customIcon.%'`,
		`coalesce(full_url, '') like '/app/customIcon/p/%'`,
		`service_name in ('magpie', 'workbody2api')`,
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
	// Application 和多段后缀不参与裸名匹配
	if strings.Contains(q, "'Application'") || strings.Contains(q, "'a.b'") {
		t.Fatalf("不该把 Application / 多段后缀当裸名：%s", q)
	}
	// 没有候选名时仍按 full_url 前缀清
	q2 := healRogueEntrySQL("/app/customIcon/", "customIcon", nil)
	if strings.Contains(q2, "service_name in") || !strings.Contains(q2, `like '/app/customIcon/p/%'`) {
		t.Fatalf("空候选名的 SQL 不对：%s", q2)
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

func TestHealLegacyToURLSQL(t *testing.T) {
	rows := [][3]string{
		{"7", `/app/customIcon/?toURL=http://${host}:3430/`, ""},
		{"8", `/app/customIcon/?toURL=https://example.com/`, ""}, // 外链，跳过
		{"9", `http://${host}:9090/`, "/app/customIcon/p/9090/"}, // 已规范，跳过
	}
	q, names := healLegacyToURLSQL(rows, "/app/customIcon")
	if len(names) != 1 {
		t.Fatalf("只应修 1 条，得到 %d：%v", len(names), names)
	}
	for _, want := range []string{
		`url = 'http://${host}:3430/'`,
		`default_url = 'http://${host}:3430/'`,
		`full_url = '/app/customIcon/p/3430/'`,
		`where id = 7`,
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
	if strings.Contains(q, "id = 8") || strings.Contains(q, "id = 9") {
		t.Fatalf("不该动外链或已规范的行：%s", q)
	}
}

const prefix = "/app/customIcon"
