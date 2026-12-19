package api

// PgStore 是 Store 的 fnOS 实现：直接读写 appcenter.app_service（走本机 psql）。
// 原来这张表由 index.cgi 读写，现在网关自己来。

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/HKMV/fnos-custom-app/internal/db"
)

// PgStore 通过 psql 访问 appcenter 库。
type PgStore struct {
	mu       sync.Mutex
	appIDVal int64
}

// NewPgStore 建一个 psql 存储。
func NewPgStore() *PgStore { return &PgStore{} }

const selectCols = `select id, app_id, service_name, coalesce(title, '') as title, ` +
	`coalesce("desc", '') as desc, coalesce(icon, '') as icon, coalesce("type", '') as type, ` +
	`coalesce(url, '') as url, coalesce(default_url, '') as default_url, is_admin, ` +
	`coalesce(control, '') as control, coalesce(full_url, '') as full_url`

type rowJSON struct {
	ID          int64  `json:"id"`
	AppID       int64  `json:"app_id"`
	ServiceName string `json:"service_name"`
	Title       string `json:"title"`
	Desc        string `json:"desc"`
	Icon        string `json:"icon"`
	Type        string `json:"type"`
	URL         string `json:"url"`
	DefaultURL  string `json:"default_url"`
	IsAdmin     bool   `json:"is_admin"`
	Control     string `json:"control"`
	FullURL     string `json:"full_url"`
}

func (j rowJSON) row() Row {
	return Row{
		ID: j.ID, AppID: j.AppID, ServiceName: j.ServiceName, Title: j.Title, Desc: j.Desc,
		Icon: j.Icon, Type: j.Type, URL: j.URL, DefaultURL: j.DefaultURL, FullURL: j.FullURL,
		IsAdmin: j.IsAdmin, Control: j.Control,
	}
}

func (s *PgStore) appID() (int64, error) {
	s.mu.Lock()
	cached := s.appIDVal
	s.mu.Unlock()
	if cached > 0 {
		return cached, nil
	}
	raw, err := db.Run("-d", "appcenter", "-tAc", `select id from app where app_name = '`+AppName+`'`)
	if err != nil {
		return 0, fmt.Errorf("查 app id 失败: %w", err)
	}
	id := int64(db.AtoiOrZero(raw))
	if id <= 0 {
		return 0, fmt.Errorf("appcenter.app 里没有 %s", AppName)
	}
	s.mu.Lock()
	s.appIDVal = id
	s.mu.Unlock()
	return id, nil
}

// likeLit 把用户输入包成 ILIKE 的 %...%，转义通配符（不然搜个下划线就是通配）。
func likeLit(v string) string {
	v = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(v)
	return db.SQLLit("%" + v + "%")
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// List 返回一页图标行与总数。只认本应用自己的行（排除 ui/config 声明的 Application）。
func (s *PgStore) List(f Filter, page, size int) ([]Row, int, error) {
	appID, err := s.appID()
	if err != nil {
		return nil, 0, err
	}
	where := `app_id = ` + itoa(appID) + ` and service_name like '` + AppName + `.%'` +
		` and service_name <> '` + AppName + `.Application'`
	if v := strings.TrimSpace(f.ServiceName); v != "" {
		where += ` and service_name ilike ` + likeLit(v)
	}
	if v := strings.TrimSpace(f.Title); v != "" {
		where += ` and coalesce(title, '') ilike ` + likeLit(v)
	}
	cntRaw, err := db.Run("-d", "appcenter", "-tAc", `select count(*) from app_service where `+where)
	if err != nil {
		return nil, 0, fmt.Errorf("查图标总数失败: %w", err)
	}
	total := db.AtoiOrZero(cntRaw)
	if total == 0 {
		return []Row{}, 0, nil
	}
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 10
	}
	offset := (page - 1) * size
	q := `select coalesce(json_agg(t), '[]'::json) from (` + selectCols +
		` from app_service where ` + where + ` order by id limit ` + itoa(int64(size)) +
		` offset ` + itoa(int64(offset)) + `) t`
	raw, err := db.Run("-d", "appcenter", "-tAc", q)
	if err != nil {
		return nil, 0, fmt.Errorf("查图标列表失败: %w", err)
	}
	var js []rowJSON
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &js); err != nil {
		return nil, 0, fmt.Errorf("解析图标列表失败: %w", err)
	}
	rows := make([]Row, 0, len(js))
	for _, j := range js {
		rows = append(rows, j.row())
	}
	return rows, total, nil
}

// Get 按 id 取一条（限定本应用）。
func (s *PgStore) Get(id int64) (Row, bool, error) {
	appID, err := s.appID()
	if err != nil {
		return Row{}, false, err
	}
	q := `select coalesce(json_agg(t), '[]'::json) from (` + selectCols +
		` from app_service where id = ` + itoa(id) + ` and app_id = ` + itoa(appID) + `) t`
	raw, err := db.Run("-d", "appcenter", "-tAc", q)
	if err != nil {
		return Row{}, false, fmt.Errorf("查图标失败: %w", err)
	}
	var js []rowJSON
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &js); err != nil {
		return Row{}, false, fmt.Errorf("解析图标失败: %w", err)
	}
	if len(js) == 0 {
		return Row{}, false, nil
	}
	return js[0].row(), true, nil
}

// Count 数同名图标有几条（重名检查用）。
func (s *PgStore) Count(serviceName string) (int, error) {
	appID, err := s.appID()
	if err != nil {
		return 0, err
	}
	raw, err := db.Run("-d", "appcenter", "-tAc",
		`select count(*) from app_service where app_id = `+itoa(appID)+
			` and service_name = `+db.SQLLit(serviceName))
	if err != nil {
		return 0, fmt.Errorf("查重名失败: %w", err)
	}
	return db.AtoiOrZero(raw), nil
}

// Insert 新增一行，返回自增 id。
func (s *PgStore) Insert(r Row) (int64, error) {
	appID, err := s.appID()
	if err != nil {
		return 0, err
	}
	q := `insert into app_service ` +
		`(app_id, service_name, title, "desc", icon, "type", url, default_url, is_admin, control, full_url, no_display, created_at, updated_at) values (` +
		itoa(appID) + `, ` + db.SQLLit(r.ServiceName) + `, ` + db.SQLLit(r.Title) + `, ` + db.SQLLit(r.Desc) + `, ` +
		db.SQLLit(r.Icon) + `, ` + db.SQLLit(r.Type) + `, ` + db.SQLLit(r.URL) + `, ` + db.SQLLit(r.DefaultURL) + `, ` +
		boolLit(r.IsAdmin) + `, ` + db.SQLLit(r.Control) + `, ` + db.SQLLit(r.FullURL) + `, false, now(), now()) returning id`
	raw, err := db.Run("-d", "appcenter", "-tAc", q)
	if err != nil {
		return 0, fmt.Errorf("新增图标失败: %w", err)
	}
	// psql 的 -tAc 会把命令标签也打出来：返回的是 "15\nINSERT 0 1"，只认第一行
	id := int64(db.AtoiOrZero(firstLine(raw)))
	if id <= 0 {
		return 0, fmt.Errorf("新增图标没有返回 id: %q", db.Truncate(strings.TrimSpace(raw), 120))
	}
	return id, nil
}

// firstLine 取输出的第一行（psql 的 -tAc 在 INSERT/UPDATE 后还会跟一行命令标签）。
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// Update 按 id 更新一行。
func (s *PgStore) Update(id int64, r Row) error {
	appID, err := s.appID()
	if err != nil {
		return err
	}
	q := `update app_service set ` +
		`service_name = ` + db.SQLLit(r.ServiceName) +
		`, title = ` + db.SQLLit(r.Title) +
		`, icon = ` + db.SQLLit(r.Icon) +
		`, "type" = ` + db.SQLLit(r.Type) +
		`, url = ` + db.SQLLit(r.URL) +
		`, default_url = ` + db.SQLLit(r.DefaultURL) +
		`, is_admin = ` + boolLit(r.IsAdmin) +
		`, control = ` + db.SQLLit(r.Control) +
		`, full_url = ` + db.SQLLit(r.FullURL) +
		`, updated_at = now()` +
		` where id = ` + itoa(id) + ` and app_id = ` + itoa(appID)
	if _, err := db.Run("-d", "appcenter", "-tAc", q); err != nil {
		return fmt.Errorf("更新图标失败: %w", err)
	}
	return nil
}

// Delete 按 id 删除一行（幂等）。
func (s *PgStore) Delete(id int64) error {
	appID, err := s.appID()
	if err != nil {
		return err
	}
	q := `delete from app_service where id = ` + itoa(id) + ` and app_id = ` + itoa(appID)
	if _, err := db.Run("-d", "appcenter", "-tAc", q); err != nil {
		return fmt.Errorf("删除图标失败: %w", err)
	}
	return nil
}

func boolLit(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
