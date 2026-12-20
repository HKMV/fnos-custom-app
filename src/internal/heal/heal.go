// Package heal 是「库坏了能自己长回来」的那一层：
// 规整 app_service 的图标地址（Normalize）、按 trim_sac.entry 自愈图标行与网关映射（Run）、
// 备份/还原 ui/images 里的图标图片（SyncImages）、把图标装到 / 从系统图标摘掉。
//
// 自愈只在需要时写库，全部 SQL 都是幂等的；每次跑之前先跟图标仓对账（store.Reconcile）。
package heal

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HKMV/fnos-custom-app/internal/config"
	"github.com/HKMV/fnos-custom-app/internal/db"
	"github.com/HKMV/fnos-custom-app/internal/iconurl"
	"github.com/HKMV/fnos-custom-app/internal/safe"
	"github.com/HKMV/fnos-custom-app/internal/store"
)

// Healer 持有自愈的全部状态。一个进程一个实例。
type Healer struct {
	cfg   config.Config
	store *store.Store

	healCount atomic.Int64

	mu           sync.Mutex
	lastNormAt   time.Time
	lastNormOut  string
	lastNormErr  string
	lastHealAt   time.Time
	lastHealOut  string
	lastHealErr  string
	lastImageAt  time.Time
	lastImageOut string
	lastImageErr string
}

// New 建一个自愈器。
func New(cfg config.Config, st *store.Store) *Healer {
	return &Healer{cfg: cfg, store: st}
}

// normalizeSQL 把库里遗留的 http(s)://<host>/cgi/ThirdParty/customIcon/index.cgi 前缀
// 抹成网关相对路径 /app/customIcon。
const normalizeSQL = `UPDATE app_service SET ` +
	`url = regexp_replace(url, '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/'), ` +
	`default_url = regexp_replace(default_url, '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/'), ` +
	`full_url = regexp_replace(full_url, '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/') ` +
	`WHERE (url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi' ` +
	`OR default_url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi' ` +
	`OR full_url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi') ` +
	`RETURNING id, service_name, url;`

// Normalize 跑一遍上面的规整，返回 psql 的输出（没改动就是空串）。
func (h *Healer) Normalize() (string, error) {
	dbName := config.FirstNonEmpty(os.Getenv("CUSTOMICON_DB"), "appcenter")

	// db.Run 内部两种方式都试过：sudo -u postgres psql → 直连同机 socket
	out, err := db.Run(`-d`, dbName, `-c`, normalizeSQL)
	if err != nil {
		h.mu.Lock()
		h.lastNormAt = time.Now()
		h.lastNormErr = err.Error()
		h.mu.Unlock()
		return "", err
	}

	out = strings.TrimSpace(out)
	h.mu.Lock()
	h.lastNormAt = time.Now()
	h.lastNormOut = out
	h.lastNormErr = ""
	h.mu.Unlock()
	if out == "" {
		return "", nil
	}
	return out, nil
}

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

// healEntryStateSQL 把被 fnOS 升级打成 upgrading 的条目置回 running。
//
// fnOS 装/升级应用时会把「非 config 声明」的桌面条目（就是本应用创建的那些）的
// state 改成 upgrading，之后不会自己恢复；桌面只渲染 running 的条目 → 图标全没了。
// 原来只有 cmd/install_callback、cmd/upgrade_callback 事后置回，但回调跑在
// appcenter 的环境里（PATH 里未必有 psql、sudo 也未必能用），失败了还静默 ——
// 网关这边 psql 是通的（自愈一直在跑），所以这里再兜一层，每次自愈都做，幂等。
func healEntryStateSQL(appName string) string {
	return `update entry set state = 'running', update_time = now() ` +
		`where service_name like '` + appName + `.%' ` +
		`  and service_name <> '` + appName + `.Application' ` +
		`  and state is distinct from 'running'`
}

// healEntryTitleSQL 把条目的 title 补成 JSON 字符串形态（"名称"）。
//
// 真机证据（2026-12-19）：trim_sac.entry.title 在 fnOS 里是 JSON 编码的字符串 ——
// docker 条目存的是 `"uzn-host:666"`（带引号）。sac 的 getEntryList / getUserDesktop
// 会把它当 JSON 反序列化；我们早先的 healTitleExpr 把引号 trim 掉、存成了 magpie，
// 结果整个接口返回 errno 10000001 `invalid character 'm' looking for beginning of value`，
// 前端 catch 后回退成 9 个内置图标（appStoreList 容错，所以看着一切正常）。
func healEntryTitleSQL(appName string) string {
	return `update entry set title = to_json(coalesce(title, service_name))::text, update_time = now() ` +
		`where service_name like '` + appName + `.%' ` +
		`  and coalesce(left(title, 1), '') not in ('"', '{', '[')`
}

// healEntryIconSQL 把已经落库的 entry.icon 补成 fnOS 桌面能直接当 URL 用完整静态路径。
//
//	/app-center-static/serviceicon/customIcon/ui/images/<file>
//
// 3.0.0~3.0.2 的「显示在 NAS 桌面」开关把 app_service 里的 ui/images/x.png 原样写进
// entry.icon，桌面取图拼成 /ui/images/x.png → 404，图标显示不对；更早的 index.cgi
// 还留下过 images/x.png（少 ui/）。这里三种相对形态一起归位，空值保持空（fnOS 会
// 用应用自身图标兜底）。
func healEntryIconSQL(appName string) string {
	pre := "/app-center-static/serviceicon/" + appName + "/"
	return `update entry set icon = case ` +
		`when icon like '` + pre + `%' then icon ` +
		`when icon like 'ui/%' then '` + pre + `' || icon ` +
		`when icon like '/ui/%' then '` + pre + `' || substr(icon, 2) ` +
		`when icon like 'images/%' then '` + pre + `ui/' || icon ` +
		`when icon like '/images/%' then '` + pre + `ui/' || substr(icon, 2) ` +
		`else icon end, ` +
		`update_time = now() ` +
		`where service_name like '` + appName + `.%' ` +
		`  and service_name <> '` + appName + `.Application' ` +
		`  and coalesce(icon, '') <> '' ` +
		`  and icon not like '` + pre + `%'`
}

// healRogueEntrySQL 清掉没有 app 前缀的重复条目。
//
// 真机证据（2026-12-19）：trim_sac.entry 里除了 customIcon.magpie 还留着一行
// service_name='magpie'（title 是裸文本 magpie、icon 是旧的 images/icon_256.png）。
// 这种行不合 fnOS 的 <app>.<entry> 命名，appStoreList 不列它，但 getEntryList /
// getUserDesktop 会遍历整张表 —— title 裸文本直接让整个桌面列表接口报
// invalid character 'm'，前端回退成 9 个内置图标。它不是有效条目（真正的行是
// customIcon.<name>），删掉即可。两个判据取并集：
//   - service_name 等于本应用某个条目的裸后缀（customIcon.magpie → magpie）
//   - full_url 指向本应用的 /p/ 代理前缀
//
// 都要求 service_name 不以 appName. 开头，别碰正经条目。
func healRogueEntrySQL(prefix, appName string, names []string) string {
	seen := map[string]bool{}
	var lits []string
	for _, n := range names {
		n = strings.TrimSpace(n)
		dot := strings.Index(n, ".")
		if dot <= 0 || !strings.HasPrefix(n, appName+".") {
			continue
		}
		bare := n[dot+1:]
		if bare == "" || bare == "Application" || strings.Contains(bare, ".") || seen[bare] {
			continue
		}
		seen[bare] = true
		lits = append(lits, "'"+strings.ReplaceAll(bare, "'", "''")+"'")
	}
	cond := `coalesce(full_url, '') like '` + strings.TrimSuffix(prefix, "/") + `/p/%'`
	if len(lits) > 0 {
		cond += ` or service_name in (` + strings.Join(lits, ", ") + `)`
	}
	return `delete from entry where service_name not like '` + appName + `.%' and (` + cond + `)`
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
//
//	entry.url = {"path":"/app/customIcon/p/<port><rest>"}
//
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
	relayPrefix := iconurl.RelayPrefixOf(prefix)
	for _, r := range rows {
		id, raw, full := strings.TrimSpace(r[0]), strings.TrimSpace(r[1]), strings.TrimSpace(r[2])
		if id == "" || raw == "" {
			continue
		}
		port, path, ok := iconurl.IconEndpoint(raw, full, relayPrefix)
		if !ok || port == "" {
			continue
		}
		wantURL, wantRelay := iconurl.CanonicalURLs(port, path, prefix)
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

// Run 补齐 app_service，并给条目补网关映射。返回一句话摘要。
func (h *Healer) Run() (string, error) {
	appName := "customIcon"
	prefix := strings.TrimSuffix(h.cfg.Prefix, "/")

	// 升级把两张表一起重置的情况：先跟图标仓对一次账，后面的补齐才有东西可补
	var parts []string
	if res, err := h.store.Reconcile("自愈"); err != nil {
		log.Printf("图标仓对账失败: %v", err)
		parts = append(parts, "图标仓对账失败: "+err.Error())
	} else if res != "" {
		parts = append(parts, res)
	}

	// 升级把条目的 state 打成 upgrading 的话先置回 running：桌面只渲染 running 的行，
	// 不修回来后面那些补齐/同步做得再对，桌面上也看不见。
	if out, err := db.Run("-d", "trim_sac", "-c", healEntryStateSQL(appName)); err != nil {
		parts = append(parts, "条目状态置回 running 失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "条目状态置回 running: "+strings.ReplaceAll(s, "\n", " "))
	}

	// title 必须是 JSON 字符串（"名称"）：sac 的 getEntryList 会 json.Unmarshal 它，
	// 裸文本会让整个桌面列表接口报 invalid character 'm' 并回退 fallback。
	if out, err := db.Run("-d", "trim_sac", "-c", healEntryTitleSQL(appName)); err != nil {
		parts = append(parts, "条目标题补 JSON 引号失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "条目标题补 JSON 引号: "+strings.ReplaceAll(s, "\n", " "))
	}

	// 桌面端把 entry.icon 直接当图片 URL 用（`${icon}?size=256`）：相对路径会被拼成
	// /ui/images/x.png → 404，图标显示不对，这里统一补成完整静态路径。
	if out, err := db.Run("-d", "trim_sac", "-c", healEntryIconSQL(appName)); err != nil {
		parts = append(parts, "条目图标路径归一失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "条目图标路径归一: "+strings.ReplaceAll(s, "\n", " "))
	}

	appIDRaw, err := db.Run("-d", "appcenter", "-tAc",
		`select id from app where app_name = '`+appName+`'`)
	if err != nil {
		return "", fmt.Errorf("查 app id 失败: %w", err)
	}
	appIDRaw = strings.TrimSpace(appIDRaw)
	if appIDRaw == "" {
		return "", fmt.Errorf("appcenter.app 里没有 %s", appName)
	}

	// 先把被 v2.4.3 改坏的访问路径恢复成原形态（端口 + 路径），中继规则挪到 full_url
	appID := db.AtoiOrZero(appIDRaw)
	if out, err := db.Run("-d", "appcenter", "-c", healRepairSQL(appID, prefix, appName)); err != nil {
		parts = append(parts, "恢复访问路径失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "访问路径改回原形态: "+strings.ReplaceAll(s, "\n", " "))
	}

	// 老形态（url 里混着 ?toURL= 中继地址）先归位，后面的生成/同步都基于规范值
	if legacy, err := db.Run("-d", "appcenter", "-tAc",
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
			if out, err := db.Run("-d", "appcenter", "-c", sql); err != nil {
				parts = append(parts, "归位老形态访问路径失败: "+err.Error())
			} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
				parts = append(parts, "归位老形态访问路径: "+strings.ReplaceAll(s, "\n", " ")+
					fmt.Sprintf("（%s）", strings.Join(names, " ")))
			}
		}
	}

	// 已存在的行
	haveRaw, err := db.Run("-d", "appcenter", "-tAc",
		`select service_name from app_service where app_id = `+appIDRaw)
	if err != nil {
		return "", fmt.Errorf("查 app_service 失败: %w", err)
	}
	existing := map[string]bool{}
	var existingNames []string
	for _, s := range strings.Split(haveRaw, "\n") {
		if s = strings.TrimSpace(s); s != "" {
			existing[s] = true
			existingNames = append(existingNames, s)
		}
	}

	// 无前缀的重复条目（service_name=magpie 这种）留着会让整张桌面列表接口挂掉
	if out, err := db.Run("-d", "trim_sac", "-c", healRogueEntrySQL(prefix, appName, existingNames)); err != nil {
		parts = append(parts, "清理无前缀条目失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "DELETE 0") {
		parts = append(parts, "清理无前缀重复条目: "+strings.ReplaceAll(s, "\n", " "))
	}

	// entry 侧应有哪些行
	gen, err := db.Run("-d", "trim_sac", "-tAc", healGenSQL(db.AtoiOrZero(appIDRaw), prefix, appName))
	if err != nil {
		return "", fmt.Errorf("读 trim_sac.entry 失败: %w", err)
	}
	inserts, names := missingInserts(gen, existing)

	if len(names) > 0 {
		if _, err := db.Run("-d", "appcenter", "-c", inserts); err != nil {
			return "", fmt.Errorf("补 app_service 失败: %w", err)
		}
		parts = append(parts, fmt.Sprintf("补回 app_service %d 行: %s", len(names), strings.Join(names, " ")))
	}

	// 补回来的行可能带着 NULL 列（entry 里没有端口信息时表达式就是 NULL）。
	// index.cgi 用 string 扫 url，一遇 NULL 整条列表接口 500 —— 必须抹平。
	if out, err := db.Run("-d", "appcenter", "-c", healNullFixSQL(appID, prefix, appName)); err != nil {
		parts = append(parts, "修复空列失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "修复空列: "+strings.ReplaceAll(s, "\n", " "))
	}

	// 中继地址固定成生成值：用户不用手填自定义URL，列表里直接显示可用的 FN Connect 相对路径
	if out, err := db.Run("-d", "appcenter", "-c", healProxyURLSQL(appID, prefix, appName)); err != nil {
		parts = append(parts, "生成自定义URL失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "生成自定义URL: "+strings.ReplaceAll(s, "\n", " "))
	}
	if out, err := db.Run("-d", "trim_sac", "-c", healEntryProxyURLSQL(prefix, appName)); err != nil {
		parts = append(parts, "生成条目中继地址失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "生成条目中继地址: "+strings.ReplaceAll(s, "\n", " "))
	}
	// 桌面/App 条目的访问规则固定成路径形态：手机 App 读 entry.url，端口形态会被中继当裸端口拒掉
	if out, err := db.Run("-d", "trim_sac", "-c", healEntryPathURLSQL(prefix, appName)); err != nil {
		parts = append(parts, "条目访问规则改路径形态失败: "+err.Error())
	} else if s := strings.TrimSpace(out); s != "" && !strings.HasSuffix(s, "UPDATE 0") {
		parts = append(parts, "条目访问规则改路径形态: "+strings.ReplaceAll(s, "\n", " "))
	}

	// 网关映射（路径型条目没有它，桌面和 App 解析不出来）
	if out, err := db.Run("-d", "trim_sac", "-c",
		healEntryMapSQL(prefix, appName, healGatewaySocket)); err != nil {
		parts = append(parts, "补网关映射失败: "+err.Error())
	} else if strings.Contains(out, "UPDATE 0") || strings.TrimSpace(out) == "" {
		// 已经是我们要的样子
	} else {
		parts = append(parts, "补网关映射: "+strings.TrimSpace(strings.ReplaceAll(out, "\n", " ")))
	}

	// 桌面/App 条目的地址跟管理界面同步：改了端口或访问路径，点图标要打开新地址
	if mapping, err := db.Run("-d", "appcenter", "-tAc",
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
			if out, err := db.Run("-d", "trim_sac", "-c", sql); err != nil {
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

// Start 启动时补一次，之后每 interval 补一次；只在需要时写脏库。
//
// 每轮都套一层 safe.Do：自愈是后台 goroutine，里面 panic 不能把网关进程带崩；
// 也不能让一次 panic 把定时循环带走（所以 recover 放在每轮里，不在整个循环外面）。
func (h *Healer) Start(interval time.Duration) {
	once := func(tag string) {
		h.healCount.Add(1)
		res, err := h.Run()
		h.mu.Lock()
		h.lastHealAt = time.Now()
		if err != nil {
			h.lastHealErr = err.Error()
			h.lastHealOut = ""
		} else {
			h.lastHealErr = ""
			h.lastHealOut = res
		}
		h.mu.Unlock()
		// 图标图片的持久化：升级覆盖掉 app 目录里的 images/*.png 后，按库里的快照写回。
		// 放在自愈报错分支之前，自愈失败也要还原图片。
		h.SyncImages(tag)
		if err != nil {
			log.Printf("%s自愈失败（不影响运行）: %v", tag, err)
			return
		}
		if res != "" {
			log.Printf("%s自愈: %s", tag, res)
		}
	}
	run := func(tag string) { safe.Do(tag+"自愈", func() { once(tag) }) }

	safe.Go("启动时自愈", func() { run("启动时") })
	if interval <= 0 {
		return
	}
	safe.Go("周期自愈", func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for range t.C {
			run("周期")
		}
	})
}

// NormStatus / HealStatus / ImageStatus 给 /__gateway/health 与诊断接口用。
func (h *Healer) NormStatus() map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return map[string]any{
		"enabled":  h.cfg.Normalize,
		"last_at":  h.lastNormAt.Format(time.RFC3339),
		"last_out": h.lastNormOut,
		"last_err": h.lastNormErr,
	}
}

// HealStatus 是自愈的最近一次结果。
func (h *Healer) HealStatus() map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return map[string]any{
		"enabled":  h.cfg.Heal,
		"runs":     h.healCount.Load(),
		"last_at":  h.lastHealAt.Format(time.RFC3339),
		"last_out": h.lastHealOut,
		"last_err": h.lastHealErr,
	}
}

// ImageStatus 是图标图片备份的最近一次结果。
func (h *Healer) ImageStatus() map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return map[string]any{
		"enabled":  h.cfg.Heal,
		"dir":      h.ImagesDir(),
		"last_at":  h.lastImageAt.Format(time.RFC3339),
		"last_out": h.lastImageOut,
		"last_err": h.lastImageErr,
	}
}
