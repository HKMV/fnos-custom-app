// Package api 是网关自带的图标接口（原生 Go 实现）：原来这层是打包产物 index.cgi，
// 没有源码、返回形态还自相矛盾（同一个字段单条和列表两种口径、外链 url 被写成
// /app/customIcon/?toURL=...）。这里按前端真正需要的契约重新实现：
//
//	GET    /api/icons?page=&pageSize=&service_name=&title=   列表（分页 + 过滤）
//	GET    /api/services/<id>                                单条
//	POST   /api/services                                     新增
//	PUT    /api/services/<id>                                更新
//	DELETE /api/services/<id>                                删除
//	GET    /api/check/<service_name>                         重名检查
//	GET    /api/restartService/<id>                          重载（触发规整/自愈/对账）
//
// 存储仍是 fnOS 的 appcenter.app_service（见 pgsql.go），Row 就是那张表的一行。
package api

import (
	"sort"
	"strings"
	"sync"
)

// Row 是 app_service 里本应用的一条图标。
type Row struct {
	ID          int64
	AppID       int64
	ServiceName string // customIcon.<name>
	Title       string
	Desc        string
	Icon        string // ui/images/<file>（对外暴露时去掉 ui/ 前缀）
	Type        string // iframe / url
	URL         string
	DefaultURL  string
	FullURL     string
	IsAdmin     bool
	Control     string
}

// Filter 是列表接口的过滤条件（对应前端的两个搜索框）。
type Filter struct {
	ServiceName string
	Title       string
}

// Store 是 app_service 的读写口。生产用 PgStore（psql），单测用 MemoryStore。
type Store interface {
	List(f Filter, page, size int) ([]Row, int, error)
	Get(id int64) (Row, bool, error)
	Count(serviceName string) (int, error)
	Insert(r Row) (int64, error)
	Update(id int64, r Row) error
	Delete(id int64) error
}

// MemoryStore 是 Store 的内存实现：单测与无数据库的本地调试用。
type MemoryStore struct {
	mu   sync.Mutex
	rows []Row
	next int64
}

// NewMemoryStore 建一个空的内存库。
func NewMemoryStore() *MemoryStore { return &MemoryStore{next: 1} }

func (m *MemoryStore) match(r Row, f Filter) bool {
	if strings.HasPrefix(r.ServiceName, AppName+".Application") {
		return false
	}
	if !strings.HasPrefix(r.ServiceName, AppName+".") {
		return false
	}
	if s := strings.TrimSpace(f.ServiceName); s != "" && !strings.Contains(strings.ToLower(r.ServiceName), strings.ToLower(s)) {
		return false
	}
	if s := strings.TrimSpace(f.Title); s != "" && !strings.Contains(strings.ToLower(r.Title), strings.ToLower(s)) {
		return false
	}
	return true
}

func (m *MemoryStore) List(f Filter, page, size int) ([]Row, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var hit []Row
	for _, r := range m.rows {
		if m.match(r, f) {
			hit = append(hit, r)
		}
	}
	sort.SliceStable(hit, func(i, j int) bool { return hit[i].ID < hit[j].ID })
	total := len(hit)
	start := (page - 1) * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	out := append([]Row{}, hit[start:end]...)
	return out, total, nil
}

func (m *MemoryStore) Get(id int64) (Row, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rows {
		if r.ID == id {
			return r, true, nil
		}
	}
	return Row{}, false, nil
}

func (m *MemoryStore) Count(serviceName string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.rows {
		if r.ServiceName == serviceName {
			n++
		}
	}
	return n, nil
}

func (m *MemoryStore) Insert(r Row) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.ID = m.next
	m.next++
	if r.AppID == 0 {
		r.AppID = 1
	}
	m.rows = append(m.rows, r)
	return r.ID, nil
}

func (m *MemoryStore) Update(id int64, r Row) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.rows {
		if m.rows[i].ID == id {
			r.ID = id
			if r.AppID == 0 {
				r.AppID = m.rows[i].AppID
			}
			m.rows[i] = r
			return nil
		}
	}
	return nil
}

func (m *MemoryStore) Delete(id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.rows[:0]
	for _, r := range m.rows {
		if r.ID != id {
			out = append(out, r)
		}
	}
	m.rows = out
	return nil
}
