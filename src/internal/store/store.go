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

	// 墓碑：用户删掉的图标名字。仓的规矩是「只合并不缩水」，光靠合并就会把刚删掉
	// 的名字从旧仓里复活（真机复现：删掉的 clash-party 又回到 entry 和列表里，
	// 因为删完之后一次滞后的合并写/自愈对账把旧仓整份并了回来）。
	// 所以删图标时记个墓碑，合并与补回都跳过它；用户重新建同名图标（Revive）再解除。
	deadMu  sync.Mutex
	deadSvc map[string]bool // app_service 行
	deadEnt map[string]bool // trim_sac.entry 行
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
	ents, entsOK := s.DumpEntries()

	old := s.Read()
	deadSvc, deadEnt := s.deadCopy()
	if old != nil && replace {
		// 替换模式（用户删图标）后，旧仓里这次没了的名字记成墓碑：
		// 之后任何一次合并写/自愈对账都别再把它们并回来。
		noteRemoved(deadSvc, old.Rows, rows)
		if entsOK {
			noteRemoved(deadEnt, old.Entries, ents)
		}
		s.rememberDead(deadSvc, deadEnt)
	}
	rows, ents = mergeSnapshot(old, rows, ents, replace, entsOK, deadSvc, deadEnt)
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
//   - 合并模式：旧行保留，同名行用新行覆盖；entry 这次读不到（entsOK=false）就沿用旧的
//   - 替换模式：完全按新数据来（只有「用户删图标」走这条）
//   - 两种模式都先剔除墓碑里的名字（用户删掉的图标不许被旧仓复活）
func mergeSnapshot(old *Snapshot, rows, ents []map[string]any, replace, entsOK bool, deadSvc, deadEnt map[string]bool) ([]map[string]any, []map[string]any) {
	rows = dropDead(rows, deadSvc)
	ents = dropDead(ents, deadEnt)
	if replace {
		if !entsOK {
			// entry 读不到（表不在/查询失败）：沿用旧的那份，别把好快照的 entry 抹掉
			var oldEnts []map[string]any
			if old != nil {
				oldEnts = dropDead(old.Entries, deadEnt)
			}
			return mergeRows(nil, rows), mergeRows(nil, oldEnts)
		}
		return mergeRows(nil, rows), mergeRows(nil, ents)
	}
	if old == nil {
		return mergeRows(nil, rows), mergeRows(nil, ents)
	}
	oldRows := dropDead(old.Rows, deadSvc)
	oldEnts := dropDead(old.Entries, deadEnt)
	if !entsOK || len(ents) == 0 {
		// entry 没读到（表不在/查询失败）或读到了是空的：一律沿用旧仓里没被墓碑挡掉的
		// entry。升级时 fnOS 会把 entry 整表清空，这正是不该缩水的场景；
		// 「用户主动摘掉系统图标」靠墓碑区分，那一条已经在上面的 dropDead 里被剔掉了。
		return mergeRows(oldRows, rows), mergeRows(nil, oldEnts)
	}
	return mergeRows(oldRows, rows), mergeRows(oldEnts, ents)
}

// dropDead 把墓碑里的名字从行集合里剔掉。
func dropDead(rows []map[string]any, dead map[string]bool) []map[string]any {
	if len(dead) == 0 || len(rows) == 0 {
		return rows
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			continue
		}
		if name, _ := r["service_name"].(string); dead[strings.TrimSpace(name)] {
			continue
		}
		out = append(out, r)
	}
	return out
}

// noteRemoved 把「旧仓里有、这次新数据里没有」的名字记进墓碑。
func noteRemoved(dead map[string]bool, oldRows, newRows []map[string]any) {
	have := map[string]bool{}
	for _, r := range newRows {
		if r == nil {
			continue
		}
		if name, _ := r["service_name"].(string); strings.TrimSpace(name) != "" {
			have[strings.TrimSpace(name)] = true
		}
	}
	for _, r := range oldRows {
		if r == nil {
			continue
		}
		name, _ := r["service_name"].(string)
		name = strings.TrimSpace(name)
		if name != "" && !have[name] {
			dead[name] = true
		}
	}
}

// MarkDeleted 记下「用户删了这个图标」：app_service 行和系统图标都算删了。
func (s *Store) MarkDeleted(name string) {
	s.markDead(name, true, true)
}

// MarkEntryRemoved 记下「用户把这条从系统图标里摘掉了」（开关关掉），只挡 entry 行。
func (s *Store) MarkEntryRemoved(name string) {
	s.markDead(name, false, true)
}

func (s *Store) markDead(name string, svc, ent bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	s.deadMu.Lock()
	defer s.deadMu.Unlock()
	if svc {
		if s.deadSvc == nil {
			s.deadSvc = map[string]bool{}
		}
		s.deadSvc[name] = true
	}
	if ent {
		if s.deadEnt == nil {
			s.deadEnt = map[string]bool{}
		}
		s.deadEnt[name] = true
	}
}

// Revive 用户重新写了这个名字（新增/保存成功）：解除墓碑，让新数据能进仓。
func (s *Store) Revive(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	s.deadMu.Lock()
	defer s.deadMu.Unlock()
	delete(s.deadSvc, name)
	delete(s.deadEnt, name)
}

func (s *Store) deadCopy() (map[string]bool, map[string]bool) {
	s.deadMu.Lock()
	defer s.deadMu.Unlock()
	cp := func(m map[string]bool) map[string]bool {
		out := make(map[string]bool, len(m))
		for k := range m {
			out[k] = true
		}
		return out
	}
	return cp(s.deadSvc), cp(s.deadEnt)
}

func (s *Store) rememberDead(svc, ent map[string]bool) {
	s.deadMu.Lock()
	defer s.deadMu.Unlock()
	for k := range svc {
		if s.deadSvc == nil {
			s.deadSvc = map[string]bool{}
		}
		s.deadSvc[k] = true
	}
	for k := range ent {
		if s.deadEnt == nil {
			s.deadEnt = map[string]bool{}
		}
		s.deadEnt[k] = true
	}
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

// DumpEntries 把 trim_sac.entry 里本应用的行整批取出来（url 是 jsonb，转成文本存）。
// 第二个返回值区分「读失败」和「读到了、就是空的」：读失败时仓要沿用旧 entry，
// 读成功且为空则是真的没有（用户把系统图标都摘了），仓里也得跟着清掉。
func (s *Store) DumpEntries() ([]map[string]any, bool) {
	// 整行取（去掉 id 交给序列重分配）：真实 entry 表还有 source / state 等
	// NOT NULL 列，只存我们认识的 8 列，升级重建时补不出这些值。
	out, err := db.Run("-d", "trim_sac", "-tAc",
		`select coalesce(json_agg(to_jsonb(t) - 'id'), '[]'::json) from (`+
			`select * from entry where service_name like 'customIcon.%' and service_name <> '`+appSelfService+`' `+
			`order by service_name`+
			`) t`)
	if err != nil {
		log.Printf("读系统图标快照失败: %v", err)
		return nil, false
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &rows); err != nil {
		log.Printf("系统图标快照解析失败: %v", err)
		return nil, false
	}
	if len(rows) == 0 {
		return nil, true
	}
	return rows, true
}

// MarkSaved 把节流时间戳刷新成现在（主动存盘之后调用，免得紧接着又存一遍）。
func (s *Store) MarkSaved() {
	s.snapMu.Lock()
	s.snapLast = time.Now()
	s.snapMu.Unlock()
}
