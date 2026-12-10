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

// healPathExpr 返回「条目的访问路径」表达式：
// 还是裸端口的行顺手迁成代理路径；已经迁过的直接用它的 path。
func healPathExpr(prefix, alias string) string {
	p := `'` + prefix + `/p/'`
	return `case when ` + alias + `.url::jsonb ? 'port'` +
		` then ` + p + ` || (` + alias + `.url::jsonb ->> 'port') || coalesce(` + alias + `.url::jsonb ->> 'path', '/')` +
		` else coalesce(` + alias + `.url::jsonb ->> 'path', '/') end`
}

// healGenSQL 在 trim_sac 上跑：每行返回「service_name<TAB>INSERT 语句」。
// 用 format() 生成 INSERT，跟 index.cgi 的 createService 列与拼法一致。
func healGenSQL(appID int, prefix, appName string) string {
	path := healPathExpr(prefix, "e")
	return `select e.service_name || E'\t' || format(` +
		`'INSERT INTO app_service (app_id, service_name, title, icon, "type", url, default_url, is_admin, control, full_url) ` +
		`VALUES (%s, %L, %L, %L, %L, %L, %L, %L, %L, %L);', ` +
		fmt.Sprintf("%d, ", appID) +
		`e.service_name, ` +
		`trim(both '"' from coalesce(e.title, e.service_name)), ` +
		`replace(coalesce(e.icon, ''), '/app-center-static/serviceicon/` + appName + `/', ''), ` +
		`coalesce(e.open_type, 'iframe'), ` +
		`'://${host}' || (` + path + `), ` +
		`'://${host}' || (` + path + `), ` +
		`coalesce(e.is_admin, true), ` +
		`'` + healControlJSON + `', ` +
		`(` + path + `)) ` +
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

	var parts []string
	if len(names) > 0 {
		if _, err := g.runPSQL("-d", "appcenter", "-c", inserts); err != nil {
			return "", fmt.Errorf("补 app_service 失败: %w", err)
		}
		parts = append(parts, fmt.Sprintf("补回 app_service %d 行: %s", len(names), strings.Join(names, " ")))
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
