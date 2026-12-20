package store

// 「每次升级都丢图标」的根治。
//
// fnOS 装新版 .fpk 时会把 appcenter.app_service 里 ui/config 没声明的行清掉
// （本应用只剩 customIcon.Application），trim_sac.entry 里的自定义条目会被删掉
// 或打成 state='upgrading'，ui/images/*.png 跟着安装目录一起被覆盖。
//
// 图标仓（icons-snapshot.json，见 store.go）+ 图片快照表（internal/heal/images.go）是
// 唯一升级后还在的两份数据。这里负责每次自愈时把「仓里有、库里没有」的行补回去，
// 并把库里的新行并回仓里。幂等：重复跑不会产生重复行。
//
// 老版本的两个坑（本地 docker 复现，见 .openbitfun/tmp/repro-cycles.sh）：
//   - 只认「版本变了」这个一次性条件，恢复失败一次就再也不重试；
//   - 拿 app_service 的行数当「库里还有没有数据」，把 customIcon.Application
//     也算进去 —— 升级后它必然在，于是永远判定「还有数据」，仓里的行一条都不恢复。

import (
	"fmt"
	"strings"

	"github.com/HKMV/fnos-custom-app/internal/db"
)

// appServiceCols / entryCols 是重建时用的列。
// 不带 id：让库自己分配，避免和 sequence 打架。
var (
	appServiceCols = []string{"app_id", "service_name", "title", "icon", "type", "url", "default_url", "is_admin", "control", "full_url"}
)

// appID 取本应用在 appcenter.app 里的主键。
func (s *Store) AppID() (int, error) {
	raw, err := db.Run("-d", "appcenter", "-tAc",
		`select id from app where app_name = 'customIcon'`)
	if err != nil {
		return 0, fmt.Errorf("查 app id 失败: %w", err)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("appcenter.app 里没有 customIcon")
	}
	return db.AtoiOrZero(raw), nil
}

// reconcileStore 让「图标仓」和库对账，返回一句人话摘要（没事做就是空串）。
//
//   - 仓里有、库里没有 → 补回（app_service + entry）
//   - 库里有、仓里没有 → 并进仓（合并写，绝不缩水）
//
// 启动时、每次自愈、每次写操作后都会跑；有 storeMu 串行化，不会并发插重复行。
func (s *Store) Reconcile(tag string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	snap := s.Read()
	if snap == nil || (len(snap.Rows) == 0 && len(snap.Entries) == 0) {
		// 还没有仓（首次安装/老版本升上来）：先按库建一份，下次升级才有东西可恢复
		if err := s.Save(nil, false); err != nil {
			return "", err
		}
		return "", nil
	}

	res, err := s.restoreMissing(snap)
	// 不管补没补，都把库里现有行并回仓：刚补回去的行、用户新加的图标都要进仓
	if werr := s.Save(nil, false); err == nil && werr != nil {
		err = werr
	}
	return res, err
}

// restoreMissing 把仓里有、库里没有的行补回两张表。
func (s *Store) restoreMissing(snap *Snapshot) (string, error) {
	var parts []string
	deadSvc, deadEnt := s.deadCopy()

	haveSvc, err := s.ExistingNames("appcenter",
		`select coalesce(string_agg(service_name, E'\n'), '') from app_service `+
			`where service_name like 'customIcon.%' and service_name <> '`+appSelfService+`'`)
	if err != nil {
		return "", fmt.Errorf("读 app_service 现有行失败: %w", err)
	}

	// app_service
	var rows []map[string]any
	for _, r := range snap.Rows {
		if r == nil {
			continue
		}
		name, _ := r["service_name"].(string)
		name = strings.TrimSpace(name)
		if name == "" || name == appSelfService || haveSvc[name] || deadSvc[name] {
			continue
		}
		rows = append(rows, r)
	}
	if len(rows) > 0 {
		appID, err := s.AppID()
		if err != nil {
			return strings.Join(parts, "；"), err
		}
		sql := insertSQL("app_service", appServiceCols, rows, map[string]string{
			"app_id": fmt.Sprintf("%d", appID),
		})
		if _, err := db.Run("-d", "appcenter", "-c", sql); err != nil {
			return strings.Join(parts, "；"), fmt.Errorf("重建 app_service 失败: %w", err)
		}
		parts = append(parts, fmt.Sprintf("app_service %d 行", len(rows)))
	}

	// trim_sac.entry（桌面/手机 App 上的图标）
	haveEnt, err := s.ExistingNames("trim_sac",
		`select coalesce(string_agg(service_name, E'\n'), '') from entry `+
			`where service_name like 'customIcon.%' and service_name <> '`+appSelfService+`'`)
	if err != nil {
		return strings.Join(parts, "；"), fmt.Errorf("读 entry 现有行失败: %w", err)
	}
	var ents []map[string]any
	for _, r := range snap.Entries {
		if r == nil {
			continue
		}
		name, _ := r["service_name"].(string)
		name = strings.TrimSpace(name)
		if name == "" || name == appSelfService || haveEnt[name] || deadEnt[name] {
			continue
		}
		ents = append(ents, r)
	}
	if len(ents) > 0 {
		// 走和「装系统图标」同一套构造器：真实 entry 表还有 source / state 等
		// NOT NULL 列，按固定列拼 insert 会直接踩约束。url 列是 jsonb，快照存的是文本形态。
		sql, err := s.EntryInsertRowsSQL(entryLits(ents))
		if err != nil {
			return strings.Join(parts, "；"), fmt.Errorf("重建 entry 失败: %w", err)
		}
		if _, err := db.Run("-d", "trim_sac", "-c", sql); err != nil {
			return strings.Join(parts, "；"), fmt.Errorf("重建 entry 失败: %w", err)
		}
		parts = append(parts, fmt.Sprintf("系统图标 %d 行", len(ents)))
	}

	if len(parts) == 0 {
		return "", nil
	}
	return "从图标仓补回 " + strings.Join(parts, " + "), nil
}

// entryLits 把仓里的 entry 行（JSON 解出来的 map）转成 entryInsertRowsSQL 要的字面量表。
func entryLits(ents []map[string]any) []map[string]string {
	lit := make([]map[string]string, 0, len(ents))
	for _, r := range ents {
		m := map[string]string{}
		for k, v := range r {
			if k == "id" {
				continue
			}
			if k == "url" {
				if s := db.SQLValue(v); s != "NULL" {
					m[k] = s + "::jsonb"
				}
				continue
			}
			if k == "icon" {
				// 仓里的 icon 可能是 3.0.x 写坏的相对路径（ui/images/x.png）或更老的
				// images/x.png：桌面端把 entry.icon 直接当 URL 用，必须是完整静态路径
				if str, ok := v.(string); ok && strings.TrimSpace(str) != "" {
					m[k] = db.SQLLit(EntryIcon(str))
				}
				continue
			}
			if k == "title" {
				// 老快照里的 title 可能是裸文本（没 JSON 引号），统一补成 "名称"，
				// 否则恢复回去又会把 sac 的 getEntryList 打挂（invalid character 'm'）
				if s := db.SQLValue(v); s != "NULL" {
					if str, ok := v.(string); ok && !strings.HasPrefix(str, `"`) {
						m[k] = EntryTitleSQL(str)
					} else {
						m[k] = s
					}
				}
				continue
			}
			if s := db.SQLValue(v); s != "NULL" {
				m[k] = s
			}
		}
		lit = append(lit, m)
	}
	return lit
}

// existingNames 跑一条「每行一个名字」的查询，返回集合。
func (s *Store) ExistingNames(dbName, query string) (map[string]bool, error) {
	out, err := db.Run("-d", dbName, "-tAc", query)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			names[s] = true
		}
	}
	return names, nil
}

// serviceNameByID 按 app_service 的主键查 service_name（删图标时用）。
func (s *Store) ServiceNameByID(id string) string {
	if id == "" || db.AtoiOrZero(id) <= 0 {
		return ""
	}
	out, err := db.Run("-d", "appcenter", "-tAc",
		`select coalesce(service_name, '') from app_service where id = `+fmt.Sprintf("%d", db.AtoiOrZero(id)))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// insertSQL 按列拼一批 insert。casts 里的列会套一层 ::类型（jsonb 之类）。
// 列名统一加双引号：app_service 有 "type" 这类列，裸写容易踩保留字。
func insertSQL(table string, cols []string, rows []map[string]any, overrides map[string]string) string {
	quoted := make([]string, 0, len(cols))
	for _, c := range cols {
		quoted = append(quoted, db.QuoteIdent(c))
	}
	var sb strings.Builder
	for _, r := range rows {
		vals := make([]string, 0, len(cols))
		for _, c := range cols {
			if ov, ok := overrides[c]; ok && ov != "jsonb" {
				vals = append(vals, ov)
				continue
			}
			v := db.SQLValue(r[c])
			if ov, ok := overrides[c]; ok && ov == "jsonb" {
				if v == "NULL" {
					vals = append(vals, "NULL")
				} else {
					vals = append(vals, v+"::jsonb")
				}
				continue
			}
			vals = append(vals, v)
		}
		sb.WriteString("insert into " + table + " (" + strings.Join(quoted, ", ") +
			") values (" + strings.Join(vals, ", ") + ");\n")
	}
	return sb.String()
}
