package main

import (
	"fmt"
	"log"
	"strings"
	"time"
)

// appcenter 在安装/升级时会按 app 的 ui/config 重建 app_service，只保留 config 里
// 声明过的条目（本应用只有 customIcon.Application）。用户自建的图标行被清掉，
// 页面列表查的就是 app_service，于是「暂无数据」；图标本体还留在 trim_sac.entry。
//
// 所以这里做自愈：按 entry 把 app_service 缺的行补回来，并给路径型条目补上网关映射
// （gateway_prefix / gateway_socket）。只在缺行时写库，幂等。
const healControlJSON = `{"show":0,"showRoute":0,"auth":0,"port":1,"path":1,"fullUrl":1,` +
	`"accessPerm":"editable","portPerm":"readonly","pathPerm":"readonly","fullUrlPerm":"editable"}`

// 桌面/App 解析路径型条目要用的网关 socket（对外的稳定路径，不是 target 的真实路径）
const healGatewaySocket = "/var/apps/customIcon/target/customIcon.sock"

// healJSONExpr 安全地把 entry.url 当 JSON 用：
// 真正的坑是这首——entry.url 可能是 NULL，也可能是非 JSON 文本，
// 直接 url::jsonb 会整条 SQL 抛错（heal 全挂），而 NULL 会让派生表达式变 NULL，
// 插进 app_service 就是 NULL，index.cgi 用 string 扫这一列立刻 500。
func healJSONExpr(alias string) string {
	// 必须走 ::text：entry.url 在真机上是 jsonb，coalesce(url, '') 会让 Postgres
	// 试图把 '' 转成 jsonb 直接报错。转 text 之后两边都安全，再按需转回 jsonb。
	t := alias + `.url::text`
	return `case when coalesce(` + t + `, '') ~ '^[[:space:]]*\{' then ` + t + `::jsonb else '{}'::jsonb end`
}

// healPathExpr 返回「中继访问路径」表达式，也就是写进 full_url（自定义URL）的值：
// 有 port 的按 port 拼；已经是 /p/<port>/ 的直接沿用；两样都没有就留空
// （空表示「这条没有中继地址」，绝不能写成半截地址或 NULL）。
func healPathExpr(prefix, alias string) string {
	j := healJSONExpr(alias)
	port := `(` + j + ` ->> 'port')`
	path := `coalesce(` + j + ` ->> 'path', '/')`
	relayPort := `substring(` + j + ` ->> 'path' from '/p/([0-9]+)')`
	relayRest := `coalesce(substring(` + j + ` ->> 'path' from '/p/[0-9]+(.*)$'), '/')`
	return `coalesce(case` +
		` when ` + j + ` ? 'port' then '` + prefix + `/p/' || ` + port + ` || ` + path +
		` when ` + j + ` ->> 'path' ~ '/p/[0-9]+' then '` + prefix + `/p/' || ` + relayPort + ` || ` + relayRest +
		` else '' end, '')`
}

// healURLExpr 返回「访问路径」表达式，保持应用原本的语义：http://${host}:端口+路径。
// 用户维护的就是这两个字段（端口腔、路径），不能把代理地址塞这里，否则编辑表单
// 校验不过（路径必须以 / 或 http(s) 开头）、表格列宽也会被撑坏。
func healURLExpr(alias string) string {
	j := healJSONExpr(alias)
	port := `(` + j + ` ->> 'port')`
	path := `coalesce(` + j + ` ->> 'path', '/')`
	relayPort := `substring(` + j + ` ->> 'path' from '/p/([0-9]+)')`
	relayRest := `coalesce(substring(` + j + ` ->> 'path' from '/p/[0-9]+(.*)$'), '/')`
	return `coalesce(case` +
		` when ` + j + ` ? 'port' then 'http://${host}:' || ` + port + ` || ` + path +
		` when ` + j + ` ->> 'path' ~ '/p/[0-9]+' then 'http://${host}:' || ` + relayPort + ` || ` + relayRest +
		` else '' end, '')`
}

// healTitleExpr 清掉标题里被存成 JSON 字符串的引号和反斜杠（库里存的是 \"magpie\"）。
func healTitleExpr(alias string) string {
	return `trim(both '"' from replace(coalesce(` + alias + `.title, ` + alias + `.service_name), '\', ''))`
}

// healGenSQL 在 trim_sac 上跑：每行返回「service_name<TAB>INSERT 语句」。
// 用 format() 生成 INSERT，跟 index.cgi 的 createService 列与拼法一致。
// url/访问路径保持原样（http://${host}:端口+路径），中继规则单独放 full_url。
func healGenSQL(appID int, prefix, appName string) string {
	urlExpr := healURLExpr("e")
	proxyExpr := healPathExpr(prefix, "e")
	return `select e.service_name || E'\t' || format(` +
		`'INSERT INTO app_service (app_id, service_name, title, icon, "type", url, default_url, is_admin, control, full_url) ` +
		`VALUES (%s, %L, %L, %L, %L, %L, %L, %L, %L, %L);', ` +
		fmt.Sprintf("%d, ", appID) +
		`e.service_name, ` +
		healTitleExpr("e") + `, ` +
		`replace(coalesce(e.icon, ''), '/app-center-static/serviceicon/` + appName + `/', ''), ` +
		`coalesce(e.open_type, 'iframe'), ` +
		`(` + urlExpr + `), ` +
		`(` + urlExpr + `), ` +
		`coalesce(e.is_admin, true), ` +
		`'` + healControlJSON + `', ` +
		`(` + proxyExpr + `)) ` +
		`from entry e ` +
		`where e.service_name like '` + appName + `.%' ` +
		`  and e.service_name <> '` + appName + `.Application' ` +
		`order by coalesce(e.display_order, 0), e.service_name`
}

// healEntryMapSQL 给路径型条目补网关映射；桌面和 App 靠它把 /app/<name>/... 解到本网关 socket。
func healEntryMapSQL(prefix, appName, socket string) string {
	return `update entry set gateway_prefix = '` + prefix + `', gateway_socket = '` + socket + `', ` +
		`update_time = now() ` +
		`where service_name like '` + appName + `.%' ` +
		`  and service_name <> '` + appName + `.Application' ` +
		`  and (coalesce(gateway_prefix, '') = '' or coalesce(gateway_socket, '') = '')`
}

// healEntryPathURLSQL 把桌面/App 条目的访问规则固定成中继路径形态：
//   entry.url = {"path":"/app/customIcon/p/<port><rest>"}
// 实测（v2.4.6 真机）：手机 App 点图标读的是 entry.url —— 端口形态（含 port 键）会被
// 中继按裸端口处理，直接回「暂无权限访问该服务」；路径形态才走 5666 上的 /app/customIcon。
// app_service 那套（编辑表单维护的端口+路径）不受影响，仍由 healRepairSQL 保持端口形态。
func healEntryPathURLSQL(prefix, appName string) string {
	j := healJSONExpr("entry")
	portExpr := `(` + j + ` ->> 'port')`
	restExpr := `coalesce(` + j + ` ->> 'path', '/')`
	return `update entry set url = json_build_object('path', '` + prefix + `/p/' || ` + portExpr + ` || ` + restExpr + `), ` +
		`update_time = now() ` +
		`where service_name like '` + appName + `.%' ` +
		`  and service_name <> '` + appName + `.Application' ` +
		`  and coalesce(open_type, 'iframe') = 'iframe' ` +
		`  and ` + j + ` ? 'port' ` +
		`  and ` + portExpr + ` is not null`
}

// healNullFixSQL 修掉已经落库的坏行：url 等列是 NULL 时 index.cgi 的
// sql.Rows.Scan（string）会直接报错，整个列表接口 500，界面上就是「暂无数据 + 网络错误」。
// 能从 full_url（中继地址里有 /p/端口）反推的就反推，推不出来就补空串 ——
// 空串至少让列表能出来，用户可以在编辑页把端口/路径补回去。
func healNullFixSQL(appID int, prefix, appName string) string {
	relay := strings.TrimSuffix(prefix, "/") + "/p/"
	fromFull := `case when coalesce(full_url, '') ~ '/p/[0-9]+'` +
		` then 'http://${host}:' || substring(full_url from '/p/([0-9]+)')` +
		` || coalesce(substring(full_url from '/p/[0-9]+(.*)$'), '/') else '' end`
	relayFromURL := `case when coalesce(url, '') ~ '://[^/:]+:[0-9]+'` +
		` then '` + relay + `' || substring(url from ':([0-9]+)')` +
		` || coalesce(substring(url from ':[0-9]+(/.*)$'), '/') else '' end`
	return `update app_service set ` +
		`url = coalesce(url, ` + fromFull + `, ''), ` +
		`default_url = coalesce(default_url, url, ` + fromFull + `, ''), ` +
		`title = coalesce(title, service_name), ` +
		`icon = coalesce(icon, ''), ` +
		`"type" = coalesce("type", 'iframe'), ` +
		`control = coalesce(control, '` + healControlJSON + `'), ` +
		`full_url = coalesce(full_url, ` + relayFromURL + `, '') ` +
		`where app_id = ` + fmt.Sprintf("%d", appID) + ` ` +
		`  and (url is null or default_url is null or title is null or icon is null` +
		`       or "type" is null or control is null or full_url is null)`
}

// healRepairSQL 把 v2.4.3 那一版改坏的行改回来：
// url/访问路径 恢复成 http://${host}:端口+路径（用户维护的语义），
// 中继规则挪到 full_url（自定义URL），标题里的转义引号一起清掉。
func healRepairSQL(appID int, prefix, appName string) string {
	// url 里现在是 ://${host}<prefix>/p/<port><rest>，把 port/rest 抠回来
	portExpr := `substring(url from '/p/([0-9]+)')`
	restExpr := `coalesce(substring(url from '/p/[0-9]+(.*)$'), '/')`
	proxyExpr := `'` + prefix + `/p/' || ` + portExpr + ` || ` + restExpr
	return `update app_service set ` +
		`url         = 'http://${host}:' || ` + portExpr + ` || ` + restExpr + `, ` +
		`default_url = 'http://${host}:' || ` + portExpr + ` || ` + restExpr + `, ` +
		`full_url    = ` + proxyExpr + `, ` +
		`title       = trim(both '"' from replace(title, '\', '')) ` +
		`where app_id = ` + fmt.Sprintf("%d", appID) + ` ` +
		`  and service_name like '` + appName + `.%' ` +
		`  and service_name <> '` + appName + `.Application' ` +
		`  and url like '://${host}` + prefix + `/p/%' ` +
		`  and ` + portExpr + ` is not null`
}

// missingInserts 从「service_name<TAB>INSERT」里挑出库里还没有的那些。
// 返回要执行的 SQL 和补回的 service_name 列表；纯函数，便于单测。
func missingInserts(gen string, existing map[string]bool) (string, []string) {
	var sb strings.Builder
	var names []string
	for _, line := range strings.Split(gen, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		tab := strings.IndexByte(line, '\t')
		if tab <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:tab])
		ins := strings.TrimSpace(line[tab+1:])
		if name == "" || ins == "" || existing[name] {
			continue
		}
		sb.WriteString(ins)
		sb.WriteString("\n")
		names = append(names, name)
	}
	return sb.String(), names
}

// healProxyURLSQL 把「自定义URL」列固定成生成的中继地址：
// 端口 + 路径 从 url 里取，拼成 <prefix>/p/<port><rest>。
// 用户不用手填，表单里那栏留空也会被这里写成可用的中继地址；手填了不一致的也按生成的覆盖。
func healProxyURLSQL(appID int, prefix, appName string) string {
	portExpr := `substring(url from '^https?://[^/:]+:([0-9]+)')`
	restExpr := `coalesce(substring(url from '^https?://[^/:]+:[0-9]+(/.*)$'), '/')`
	want := `'` + prefix + `/p/' || ` + portExpr + ` || ` + restExpr
	return `update app_service set full_url = ` + want + ` ` +
		`where app_id = ` + fmt.Sprintf("%d", appID) + ` ` +
		`  and service_name like '` + appName + `.%' ` +
		`  and service_name <> '` + appName + `.Application' ` +
		`  and "type" = 'iframe' ` +
		`  and url ~ '^https?://[^/:]+:[0-9]+' ` +
		`  and coalesce(full_url, '') is distinct from ` + want
}

// healEntryProxyURLSQL 桌面/App 条目上的中继地址，规则同 `healProxyURLSQL`。
// 两种 url 形态都吃：带 port 的（端口形态）和已经是 /p/<port>/ 的（路径形态）。
func healEntryProxyURLSQL(prefix, appName string) string {
	j := healJSONExpr("entry")
	portExpr := `coalesce(` + j + ` ->> 'port', substring(` + j + ` ->> 'path' from '/p/([0-9]+)'))`
	restExpr := `case when ` + j + ` ? 'port' then coalesce(` + j + ` ->> 'path', '/') ` +
		`else coalesce(substring(` + j + ` ->> 'path' from '/p/[0-9]+(.*)$'), '/') end`
	want := `'` + prefix + `/p/' || ` + portExpr + ` || ` + restExpr
	return `update entry set full_url = ` + want + `, update_time = now() ` +
		`where service_name like '` + appName + `.%' ` +
		`  and service_name <> '` + appName + `.Application' ` +
		`  and coalesce(open_type, 'iframe') = 'iframe' ` +
		`  and ` + portExpr + ` is not null ` +
		`  and coalesce(full_url, '') is distinct from ` + want
}

// healEntrySyncSQL 用 app_service 的中继地址（full_url）对齐 trim_sac.entry 的
// url / full_url：用户在管理界面改了端口或访问路径，桌面和 App 点图标打开的还是老地址，
// 因为 healEntryPathURLSQL 是拿 entry 自己的 url 拼的，从来不跟 app_service 同步。
// 两个库不能跨库 join，所以先取映射再逐条生成语句（行数很少）。
func healEntrySyncSQL(rows [][2]string, appName string) (string, []string) {
	var sb strings.Builder
	var names []string
	for _, r := range rows {
		name, full := strings.TrimSpace(r[0]), strings.TrimSpace(r[1])
		if name == "" || !strings.HasPrefix(full, "/") ||
			!strings.HasPrefix(name, appName+".") || name == appName+".Application" {
			continue
		}
		lit := "'" + strings.ReplaceAll(full, "'", "''") + "'"
		nameLit := "'" + strings.ReplaceAll(name, "'", "''") + "'"
		sb.WriteString(`update entry set url = jsonb_build_object('path', ` + lit + `), ` +
			`full_url = ` + lit + `, update_time = now() ` +
			`where service_name = ` + nameLit + ` ` +
			`  and coalesce(full_url, '') is distinct from ` + lit + `;` + "\n")
		names = append(names, name)
	}
	return sb.String(), names
}

// healLegacyToURLSQL 修 2.4.x 留下的老形态：url 被写成了
// `/app/customIcon/?toURL=http://${host}:3430/`（中继地址混进了访问路径）。
// 这种行前端解析不出端口，编辑页就显示成串味的地址，再保存一次可能把端口彻底写没。
// 端口和路径在 Go 里用同一套 iconEndpoint 解析（SQL 里解 URL 编码不可靠），再逐条生成 UPDATE。
// rows 每项是 {id, url, full_url}。
func healLegacyToURLSQL(rows [][3]string, prefix string) (string, []string) {
	var sb strings.Builder
	var names []string
	relayPrefix := relayPrefixOf(prefix)
	for _, r := range rows {
		id, raw, full := strings.TrimSpace(r[0]), strings.TrimSpace(r[1]), strings.TrimSpace(r[2])
		if id == "" || raw == "" {
			continue
		}
		port, path, ok := iconEndpoint(raw, full, relayPrefix)
		if !ok || port == "" {
			continue
		}
		wantURL, wantRelay := canonicalURLs(port, path, prefix)
		if wantURL == raw && wantRelay == full {
			continue
		}
		lit := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
		sb.WriteString(`update app_service set url = ` + lit(wantURL) +
			`, default_url = ` + lit(wantURL) +
			`, full_url = ` + lit(wantRelay) +
			` where id = ` + id + `;` + "\n")
		names = append(names, id+"→"+wantURL)
	}
	return sb.String(), names
}

// healIcons 补齐 app_service，并给条目补网关映射。返回一句话摘要。
func (g *gateway) healIcons() (string, error) {
	appName := "customIcon"
	prefix := strings.TrimSuffix(g.cfg.Prefix, "/")

	appIDRaw, err := g.runPSQL("-d", "appcenter", "-tAc",
		`select id from app where app_name = '`+appName+`'`)
	if err != nil {
		return "", fmt.Errorf("查 app id 失败: %w", err)
	}
	appIDRaw = strings.TrimSpace(appIDRaw)
	if appIDRaw == "" {
		return "", fmt.Errorf("appcenter.app 里没有 %s", appName)
	}

	// 先把被 v2.4.3 改坏的访问路径恢复成原形态（端口 + 路径），中继规则挪到 full_url
	var parts []string
	appID := atoiOrZero(appIDRaw)
	if out, err := g.runPSQL("-d", "appcenter", "-c", healRepairSQL(appID, prefix, appName)); err != nil {
		parts = append(parts, "恢复访问路径失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "访问路径改回原形态: "+strings.ReplaceAll(s, "\n", " "))
	}

	// 老形态（url 里混着 ?toURL= 中继地址）先归位，后面的生成/同步都基于规范值
	if legacy, err := g.runPSQL("-d", "appcenter", "-tAc",
		`select id || E'\t' || coalesce(url, '') || E'\t' || coalesce(full_url, '') `+
			`from app_service where app_id = `+fmt.Sprintf("%d", appID)+
			` and (coalesce(url, '') like '%toURL=%' `+
			`      or (coalesce(url, '') like '/%' and coalesce(url, '') like '%/p/%'))`); err != nil {
		parts = append(parts, "读老形态访问路径失败: "+err.Error())
	} else {
		var rows [][3]string
		for _, line := range strings.Split(legacy, "\n") {
			if line = strings.TrimRight(line, "\r"); strings.TrimSpace(line) == "" {
				continue
			}
			f := strings.SplitN(line, "\t", 3)
			if len(f) == 3 {
				rows = append(rows, [3]string{f[0], f[1], f[2]})
			}
		}
		if sql, names := healLegacyToURLSQL(rows, prefix); sql != "" {
			if out, err := g.runPSQL("-d", "appcenter", "-c", sql); err != nil {
				parts = append(parts, "归位老形态访问路径失败: "+err.Error())
			} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
				parts = append(parts, "归位老形态访问路径: "+strings.ReplaceAll(s, "\n", " ")+
					fmt.Sprintf("（%s）", strings.Join(names, " ")))
			}
		}
	}

	// 已存在的行
	haveRaw, err := g.runPSQL("-d", "appcenter", "-tAc",
		`select service_name from app_service where app_id = `+appIDRaw)
	if err != nil {
		return "", fmt.Errorf("查 app_service 失败: %w", err)
	}
	existing := map[string]bool{}
	for _, s := range strings.Split(haveRaw, "\n") {
		if s = strings.TrimSpace(s); s != "" {
			existing[s] = true
		}
	}

	// entry 侧应有哪些行
	gen, err := g.runPSQL("-d", "trim_sac", "-tAc", healGenSQL(atoiOrZero(appIDRaw), prefix, appName))
	if err != nil {
		return "", fmt.Errorf("读 trim_sac.entry 失败: %w", err)
	}
	inserts, names := missingInserts(gen, existing)

	if len(names) > 0 {
		if _, err := g.runPSQL("-d", "appcenter", "-c", inserts); err != nil {
			return "", fmt.Errorf("补 app_service 失败: %w", err)
		}
		parts = append(parts, fmt.Sprintf("补回 app_service %d 行: %s", len(names), strings.Join(names, " ")))
	}

	// 补回来的行可能带着 NULL 列（entry 里没有端口信息时表达式就是 NULL）。
	// index.cgi 用 string 扫 url，一遇 NULL 整条列表接口 500 —— 必须抹平。
	if out, err := g.runPSQL("-d", "appcenter", "-c", healNullFixSQL(appID, prefix, appName)); err != nil {
		parts = append(parts, "修复空列失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "修复空列: "+strings.ReplaceAll(s, "\n", " "))
	}

	// 中继地址固定成生成值：用户不用手填自定义URL，列表里直接显示可用的 FN Connect 相对路径
	if out, err := g.runPSQL("-d", "appcenter", "-c", healProxyURLSQL(appID, prefix, appName)); err != nil {
		parts = append(parts, "生成自定义URL失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "生成自定义URL: "+strings.ReplaceAll(s, "\n", " "))
	}
	if out, err := g.runPSQL("-d", "trim_sac", "-c", healEntryProxyURLSQL(prefix, appName)); err != nil {
		parts = append(parts, "生成条目中继地址失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "生成条目中继地址: "+strings.ReplaceAll(s, "\n", " "))
	}
	// 桌面/App 条目的访问规则固定成路径形态：手机 App 读 entry.url，端口形态会被中继当裸端口拒掉
	if out, err := g.runPSQL("-d", "trim_sac", "-c", healEntryPathURLSQL(prefix, appName)); err != nil {
		parts = append(parts, "条目访问规则改路径形态失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "条目访问规则改路径形态: "+strings.ReplaceAll(s, "\n", " "))
	}

	// 网关映射（路径型条目没有它，桌面和 App 解析不出来）
	if out, err := g.runPSQL("-d", "trim_sac", "-c",
		healEntryMapSQL(prefix, appName, healGatewaySocket)); err != nil {
		parts = append(parts, "补网关映射失败: "+err.Error())
	} else if strings.Contains(out, "UPDATE 0") || strings.TrimSpace(out) == "" {
		// 已经是我们要的样子
	} else {
		parts = append(parts, "补网关映射: "+strings.TrimSpace(strings.ReplaceAll(out, "\n", " ")))
	}

	// 桌面/App 条目的地址跟管理界面同步：改了端口或访问路径，点图标要打开新地址
	if mapping, err := g.runPSQL("-d", "appcenter", "-tAc",
		`select service_name || E'\t' || coalesce(full_url, '') from app_service `+
			`where app_id = `+fmt.Sprintf("%d", appID)+` and coalesce(full_url, '') <> ''`); err != nil {
		parts = append(parts, "读中继地址失败: "+err.Error())
	} else {
		var rows [][2]string
		for _, line := range strings.Split(mapping, "\n") {
			if line = strings.TrimRight(line, "\r"); strings.TrimSpace(line) == "" {
				continue
			}
			if i := strings.IndexByte(line, '\t'); i > 0 {
				rows = append(rows, [2]string{line[:i], line[i+1:]})
			}
		}
		if sql, names := healEntrySyncSQL(rows, appName); sql != "" {
			if out, err := g.runPSQL("-d", "trim_sac", "-c", sql); err != nil {
				parts = append(parts, "同步条目地址失败: "+err.Error())
			} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
				parts = append(parts, "同步条目地址: "+strings.TrimSpace(strings.ReplaceAll(out, "\n", " "))+
					fmt.Sprintf("（%d 条候选）", len(names)))
			}
		}
	}

	if len(parts) == 0 {
		return "", nil
	}
	return strings.Join(parts, " | "), nil
}

func atoiOrZero(s string) int {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// startHeal 启动时补一次，之后每 interval 补一次；只在需要时写库。
func (g *gateway) startHeal(interval time.Duration) {
	run := func(tag string) {
		g.healCount.Add(1)
		res, err := g.healIcons()
		g.mu.Lock()
		g.lastHealAt = time.Now()
		if err != nil {
			g.lastHealErr = err.Error()
			g.lastHealOut = ""
		} else {
			g.lastHealErr = ""
			g.lastHealOut = res
		}
		g.mu.Unlock()
		// 图标图片的持久化：升级覆盖掉 app 目录里的 images/*.png 后，按库里的快照写回。
		// 放在自愈报错分支之前，自愈失败也要还原图片。
		g.syncImages(tag)
		if err != nil {
			log.Printf("%s自愈失败（不影响运行）: %v", tag, err)
			return
		}
		if res != "" {
			log.Printf("%s自愈: %s", tag, res)
		}
	}

	go run("启动时")
	if interval <= 0 {
		return
	}
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for range t.C {
			run("周期")
		}
	}()
}
