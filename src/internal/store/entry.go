package store

// trim_sac.entry 是 fnOS 桌面 / 手机 App 读的那张表。它的列在不同版本里不一样，
// 还带一堆我们不知道的 NOT NULL 约束 —— 所以插入语句必须先探测表结构再拼。

import (
	"fmt"
	"strings"

	"github.com/HKMV/fnos-custom-app/internal/db"
)

// AppName 是本应用在 fnOS 里的应用名（service_name 前缀、静态图标路由都用它）。
const AppName = "customIcon"

// StaticIconPrefix 是 fnOS 给应用静态资源用的路由前缀：
// /app-center-static/serviceicon/<app>/ 映射到 ${TRIM_APPDEST}/ 下。
func StaticIconPrefix() string {
	return "/app-center-static/serviceicon/" + AppName + "/"
}

// EntryIcon 把各种图标取值归一成 trim_sac.entry.icon 要的形态：
//
//	/app-center-static/serviceicon/customIcon/ui/images/<file>
//
// 真机证据（2026-12-10 的 trim_sac.entry 转储）：原 index.cgi 写进去的就是这个完整
// 静态路径；桌面端把它当 URL 用（桌面 JS：icon: `${e.icon}?size=256`）。
// 3.0.0~3.0.2 的 InstallEntry 直接把库里 app_service 的 "ui/images/x.png" 原样写进
// entry.icon —— 桌面拼出来是 http://<nas>:5666/ui/images/x.png → 404，
// 于是「关掉再打开『显示在 NAS 桌面』」后桌面上的图标不对。这里统一补齐前缀。
func EntryIcon(icon string) string {
	ic := strings.TrimSpace(icon)
	if ic == "" {
		return ""
	}
	pre := StaticIconPrefix()
	switch {
	case strings.HasPrefix(ic, pre), strings.HasPrefix(ic, "/app-center-static/"):
		return ic
	case strings.HasPrefix(ic, "ui/"):
		return pre + ic
	case strings.HasPrefix(ic, "/ui/"):
		return pre + strings.TrimPrefix(ic, "/")
	case strings.HasPrefix(ic, "images/"):
		return pre + "ui/" + ic
	case strings.HasPrefix(ic, "/images/"):
		return pre + "ui/" + strings.TrimPrefix(ic, "/")
	default:
		return ic
	}
}

// entryInsertSQL 拼「装一条系统图标」的 insert。
//
// 真实 fnOS 的 entry 表比已知的列多得多（source / state / gateway_* …），而且有
// NOT NULL 且无默认值的列。只按已知列 insert 会直接踩约束，实测：
//
//	ERROR: null value in column "source" of relation "entry" violates not-null constraint
//
// 所以有参考行时「整行照抄再覆盖已知列」，未知列自动继承，任何 NOT NULL / 外键都满足；
// 只有表完全空（没有可抄的行）时才退回按已知列插入。
func (s *Store) EntryInsertSQL(name, title, icon, full string) (string, error) {
	over := map[string]string{
		"service_name":   db.SQLLit(name),
		"title":          EntryTitleSQL(title),
		"icon":           db.SQLLit(EntryIcon(icon)),
		"url":            "jsonb_build_object('path', " + db.SQLLit(full) + ")",
		"open_type":      db.SQLLit("iframe"),
		"is_admin":       "false",
		"display_order":  "coalesce((select max(display_order) from entry), 0) + 1",
		"full_url":       db.SQLLit(full),
		"update_time":    "now()",
		"state":          db.SQLLit("running"), // 装完就得是 running，否则桌面/App 不显示
		"gateway_prefix": db.SQLLit(s.cfg.Prefix),
		"gateway_socket": db.SQLLit(s.cfg.Socket),
	}
	return s.EntryInsertRowsSQL([]map[string]string{over})
}

// entryInsertRowsSQL 把若干行写进 entry。rows 的键是列名、值是已转义的 SQL 字面量。
//
// 两条策略，都为了绕开「真实表有我们不知道的 NOT NULL 列」：
//   - 表里还有别的行（系统自带应用图标）→ 整行照抄一条再覆盖已知列，未知列自动继承；
//   - 表是空的（升级后被清空）→ 按列插入，NOT NULL 又没有默认值的未知列补类型零值。
func (s *Store) EntryInsertRowsSQL(rows []map[string]string) (string, error) {
	if len(rows) == 0 {
		return "", nil
	}
	infos, err := s.EntryColInfo()
	if err != nil {
		return "", err
	}
	usable := make([]string, 0, len(infos))
	for _, c := range infos {
		if c.Name != "id" {
			usable = append(usable, c.Name)
		}
	}
	if len(usable) == 0 {
		return "", fmt.Errorf("entry 表没有可写的列")
	}
	// 列名一律加引号：真实表里有 "desc" 这种保留字列，裸写会直接语法错误
	quoted := make([]string, 0, len(usable))
	for _, c := range usable {
		quoted = append(quoted, db.QuoteIdent(c))
	}

	ref := s.EntryHasRefRow()
	// 这几列无论来源是什么都按当前状态覆盖：
	// state 必须是 running（upgrading 的条目桌面/App 不显示），网关映射必须是本机这套。
	forced := map[string]string{
		"state":          db.SQLLit("running"),
		"gateway_prefix": db.SQLLit(s.cfg.Prefix),
		"gateway_socket": db.SQLLit(s.cfg.Socket),
	}
	var sb strings.Builder
	for _, r := range rows {
		if ref {
			exprs := make([]string, 0, len(usable))
			for _, c := range usable {
				if v, ok := forced[c]; ok {
					exprs = append(exprs, v)
					continue
				}
				if v, ok := r[c]; ok {
					exprs = append(exprs, v)
					continue
				}
				exprs = append(exprs, db.QuoteIdent(c)) // 未知列原样继承参考行
			}
			sb.WriteString(`insert into entry (` + strings.Join(quoted, ", ") + `) select ` +
				strings.Join(exprs, ", ") + ` from entry where ctid = (select ctid from entry limit 1);` + "\n")
			continue
		}

		var ic, iv []string
		for _, c := range infos {
			if c.Name == "id" {
				continue
			}
			if v, ok := forced[c.Name]; ok {
				ic = append(ic, db.QuoteIdent(c.Name))
				iv = append(iv, v)
				continue
			}
			if v, ok := r[c.Name]; ok {
				ic = append(ic, db.QuoteIdent(c.Name))
				iv = append(iv, v)
				continue
			}
			if c.Nullable || c.Default != "" {
				continue
			}
			ic = append(ic, db.QuoteIdent(c.Name))
			iv = append(iv, zeroLiteral(c.DataType))
		}
		if len(ic) == 0 {
			return "", fmt.Errorf("entry 表没有可写的列")
		}
		sb.WriteString(`insert into entry (` + strings.Join(ic, ", ") + `) values (` + strings.Join(iv, ", ") + `);` + "\n")
	}
	return sb.String(), nil
}

// EntryTitleSQL 把标题写成 trim_sac.entry.title 要的形态：JSON 字符串字面量（"名称"）。
// fnOS 自己写的 docker 条目就是 `"uzn-host:666"`（带引号），sac 的 getEntryList 会
// json.Unmarshal 这一列；写裸文本会让整个桌面列表接口报 invalid character 'm'。
//
// 字面量必须显式 ::text：to_json() 的入参是 anyelement（多态），
// 直接 to_json('magpie') 在真库上报
// 「could not determine polymorphic type because input has type unknown」。
func EntryTitleSQL(s string) string {
	return "to_json(" + db.SQLLit(s) + "::text)::text"
}

// entryColInfo 是 information_schema 里我们关心的那几项。
type colInfo struct {
	Name     string
	DataType string
	Nullable bool
	Default  string
}

// entryColInfo 按表定义顺序取列名、类型、可空、默认值。
func (s *Store) EntryColInfo() ([]colInfo, error) {
	out, err := db.Run("-d", "trim_sac", "-tAc",
		`select column_name || '|' || data_type || '|' || is_nullable || '|' || coalesce(column_default, '') `+
			`from information_schema.columns `+
			`where table_name = 'entry' and table_schema = 'public' order by ordinal_position`)
	if err != nil {
		return nil, fmt.Errorf("读 entry 列失败: %w", err)
	}
	var cols []colInfo
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.SplitN(line, "|", 4)
		if len(f) < 3 {
			continue
		}
		cols = append(cols, colInfo{
			Name:     f[0],
			DataType: f[1],
			Nullable: f[2] == "YES",
			Default:  strings.TrimSpace(f[3]),
		})
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("trim_sac.entry 不存在")
	}
	return cols, nil
}

// zeroLiteral 给「NOT NULL 又没有默认值」的未知列一个类型对得上的零值。
func zeroLiteral(dataType string) string {
	switch strings.ToLower(dataType) {
	case "boolean":
		return "false"
	case "smallint", "integer", "bigint", "numeric", "real", "double precision":
		return "0"
	case "json", "jsonb":
		return "'{}'::" + strings.ToLower(dataType)
	case "timestamp without time zone", "timestamp with time zone", "date":
		return "now()"
	case "bytea":
		return "''::bytea"
	default:
		return "''"
	}
}

// entryHasRefRow 判断 entry 里有没有可以照抄的整行。
func (s *Store) EntryHasRefRow() bool {
	out, err := db.Run("-d", "trim_sac", "-tAc", `select count(*) from entry`)
	if err != nil {
		return false
	}
	return db.AtoiOrZero(strings.TrimSpace(out)) > 0
}

// entryColumns 探测 entry 实际有哪些列。
func (s *Store) EntryColumns() (map[string]bool, error) {
	out, err := db.Run("-d", "trim_sac", "-tAc",
		`select column_name from information_schema.columns `+
			`where table_name = 'entry' and table_schema = 'public'`)
	if err != nil {
		return nil, fmt.Errorf("读 entry 列失败: %w", err)
	}
	cols := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			cols[s] = true
		}
	}
	if len(cols) == 0 {
		return nil, fmt.Errorf("trim_sac.entry 不存在")
	}
	return cols, nil
}
