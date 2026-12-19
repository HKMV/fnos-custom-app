// Package store 管「图标仓」：用户图标在升级后唯一还活着的副本。
//
//	fnOS 升级 .fpk 时会把 appcenter.app_service 里「ui/config 没声明」的行整批清掉
//	（本应用只声明了 customIcon.Application），trim_sac.entry 里的自定义条目会被
//	删掉或打成 state='upgrading'，ui/images/*.png 跟着整包覆盖一起消失。
//	也就是说：库里那两张表 + 安装目录里的图片，全都不是「用户的图标」的安全副本。
//
// 所以真正持久的那一份放在网关自己的数据目录（TRIM_PKGVAR，升级不覆盖）：
//
//	<DataDir>/icons-snapshot.json   —— 图标清单（app_service 行 + entry 行）
//	trim_sac.customicon_image_bak   —— 图标图片字节（见 internal/heal/images.go）
//
// 两张表 + images/ 文件都只是「派生视图」，任何时候都可以从仓里重建。
//
// 关键约束：**后台写仓只许合并、不许缩水**。早期版本每次启动都会照库重存一份，
// 升级后库里只剩 customIcon.Application 一行，于是「好快照」被这份残废状态覆盖掉，
// 下一次升级就真的什么都恢复不出来了（本地复现：rows 4 → 1）。
// 只有用户在界面上删图标（DELETE /api/services/<id> 成功）才走 Rebuild()，
// 那时才允许把仓缩到和库一致。
package store

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HKMV/fnos-custom-app/internal/config"
	"github.com/HKMV/fnos-custom-app/internal/db"
)

// Store 是图标仓的读写入口。一个进程一个实例，所有方法并发安全。
type Store struct {
	cfg     config.Config
	version string

	// mu 串行化「图标仓 ↔ 库」对账：启动 goroutine 和自愈 goroutine 会同时调，
	// 没有它就会各自插一遍，行重复（本地复现：一次升级后 entry 6 行、app_service 7 行）。
	mu sync.Mutex

	snapMu   sync.Mutex
	snapLast time.Time
}

// New 建一个图标仓读写器；version 写进仓里，现场能看出这份仓是哪个版本写的。
func New(cfg config.Config, version string) *Store {
	return &Store{cfg: cfg, version: version}
}

// Snapshot 是 icons-snapshot.json 的形态。
type Snapshot struct {
	Schema  int              `json:"schema,omitempty"`
	At      string           `json:"at"`
	Version string           `json:"version"`
	Total   int              `json:"total"`
	Rows    []map[string]any `json:"rows"`
	// 桌面/手机 App 上的图标在 trim_sac.entry 里，单独存一份，否则重建出来只有门户
	Entries []map[string]any `json:"entries,omitempty"`
}

const (
	snapshotSchema = 2
	// appSelfService 是 ui/config 里唯一声明的那条（应用中心自己维护），
	// 不是用户图标：既不进仓，也不参与「库里还有没有数据」的判断。
	appSelfService = "customIcon.Application"
)

func (s *Store) Path() string {
	return filepath.Join(s.cfg.DataDir, "icons-snapshot.json")
}

// Read 读回仓；没有或读不动返回 nil。
func (s *Store) Read() *Snapshot {
	b, err := os.ReadFile(s.Path())
	if err != nil {
		return nil
	}
	var snap Snapshot
	if err := json.Unmarshal(b, &snap); err != nil {
		log.Printf("图标仓解析失败: %v", err)
		return nil
	}
	return &snap
}

// Write 合并写：库里的行并进仓（新的覆盖旧的），仓里已有但库里没有的行保留。
// 行数据以库为准（dumpServices）：调用方传进来的可能是 /api/icons 的响应，
// 字段是 if_admin/iconBase64 这种接口形态，照它重建会跟列名对不上。
func (s *Store) Write(rows []map[string]any) error {
	return s.Save(rows, false)
}

// Rebuild 用库里的现状整体替换仓 —— 只给「用户主动删图标」用。
func (s *Store) Rebuild() error {
	return s.Save(nil, true)
}

func (s *Store) Save(rows []map[string]any, replace bool) error {
	dbRows, dbErr := s.DumpServices()
	switch {
	case len(dbRows) > 0:
		rows = dbRows
	case len(rows) == 0:
		if dbErr != nil {
			return dbErr // 库读不出来又没有兜底数据，别写一份空仓覆盖掉好的
		}
		if !replace {
			return nil // 合并模式：库是空的（多半刚被升级清过），保留仓里已有的
		}
	}
	ents := s.DumpEntries()

	old := s.Read()
	rows, ents = mergeSnapshot(old, rows, ents, replace)
	if len(rows) == 0 && len(ents) == 0 && !replace {
		return nil
	}

	if err := os.MkdirAll(s.cfg.DataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(Snapshot{
		Schema:  snapshotSchema,
		At:      time.Now().Format(time.RFC3339),
		Version: s.version,
		Total:   len(rows),
		Rows:    rows,
		Entries: ents,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path())
}

// mergeSnapshot 是「仓」的合并规则本身（纯函数，方便单测）：
//   - 合并模式：旧行保留，同名行用新行覆盖；entry 这次读不到（nil）就沿用旧的
//   - 替换模式：完全按新数据来（只有「用户删图标」走这条）
func mergeSnapshot(old *Snapshot, rows, ents []map[string]any, replace bool) ([]map[string]any, []map[string]any) {
	if !replace && old != nil {
		if ents == nil {
			ents = old.Entries
		} else {
			ents = mergeRows(old.Entries, ents)
		}
		return mergeRows(old.Rows, rows), ents
	}
	return mergeRows(nil, rows), mergeRows(nil, ents)
}

// mergeRows 按 service_name 合并两组行：旧行保留，同名的用新行覆盖。
// 顺带把 customIcon.Application 这种「应用自身条目」剔出去。
func mergeRows(oldRows, newRows []map[string]any) []map[string]any {
	idx := map[string]int{}
	out := make([]map[string]any, 0, len(oldRows)+len(newRows))
	put := func(r map[string]any) {
		name, _ := r["service_name"].(string)
		name = strings.TrimSpace(name)
		if name == "" || name == appSelfService {
			return
		}
		if i, ok := idx[name]; ok {
			out[i] = r
			return
		}
		idx[name] = len(out)
		out = append(out, r)
	}
	for _, r := range oldRows {
		if r != nil {
			put(r)
		}
	}
	for _, r := range newRows {
		if r != nil {
			put(r)
		}
	}
	return out
}

// maybeSaveSnapshot 在列表接口拿到非空结果时顺手存一份，节流 5 分钟，
// 免得每个翻页请求都写盘。
func (s *Store) MaybeSave(rows []map[string]any) {
	s.snapMu.Lock()
	if time.Since(s.snapLast) < 5*time.Minute {
		s.snapMu.Unlock()
		return
	}
	s.snapLast = time.Now()
	s.snapMu.Unlock()
	if err := s.Write(rows); err != nil {
		log.Printf("图标快照写入失败: %v", err)
	}
}

// dumpServices 把 app_service 里本应用的用户图标行按库里的列名整批取出来。
func (s *Store) DumpServices() ([]map[string]any, error) {
	out, err := db.Run("-d", "appcenter", "-tAc",
		`select coalesce(json_agg(t), '[]'::json) from (`+
			`select app_id, service_name, title, icon, type, url, default_url, is_admin, control, full_url `+
			`from app_service where service_name like 'customIcon.%' and service_name <> '`+appSelfService+`' `+
			`order by service_name`+
			`) t`)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// dumpEntries 把 trim_sac.entry 里本应用的行整批取出来（url 是 jsonb，转成文本存）。
// 拿不到就返回 nil —— 仓少一半也比写不出来强（合并写会保留旧的那半）。
func (s *Store) DumpEntries() []map[string]any {
	// 整行取（去掉 id 交给序列重分配）：真实 entry 表还有 source / state 等
	// NOT NULL 列，只存我们认识的 8 列，升级重建时补不出这些值。
	out, err := db.Run("-d", "trim_sac", "-tAc",
		`select coalesce(json_agg(to_jsonb(t) - 'id'), '[]'::json) from (`+
			`select * from entry where service_name like 'customIcon.%' and service_name <> '`+appSelfService+`' `+
			`order by service_name`+
			`) t`)
	if err != nil {
		log.Printf("读系统图标快照失败: %v", err)
		return nil
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &rows); err != nil {
		log.Printf("系统图标快照解析失败: %v", err)
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	return rows
}

// MarkSaved 把节流时间戳刷新成现在（主动存盘之后调用，免得紧接着又存一遍）。
func (s *Store) MarkSaved() {
	s.snapMu.Lock()
	s.snapLast = time.Now()
	s.snapMu.Unlock()
}
