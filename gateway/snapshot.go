package main

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 图标清单快照：fnOS 升级/重装应用时会把 appcenter.app_service 和 trim_sac.entry
// 里的登记行一起重置，两张表都空了就没有任何数据源能把图标补回来。
// 所以每次成功读到非空列表就留一份备份，将来至少能照着它重建。
type snapshotFile struct {
	At    string           `json:"at"`
	Total int              `json:"total"`
	Rows  []map[string]any `json:"rows"`
}

var (
	snapMu   sync.Mutex
	snapLast time.Time
)

func (g *gateway) snapshotPath() string {
	return filepath.Join(g.cfg.DataDir, "icons-snapshot.json")
}

// writeSnapshot 原子写：先写临时文件再 rename，避免写一半掉电留下半截 JSON。
func (g *gateway) writeSnapshot(rows []map[string]any) error {
	if len(rows) == 0 {
		return nil
	}
	if err := os.MkdirAll(g.cfg.DataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(snapshotFile{
		At:    time.Now().Format(time.RFC3339),
		Total: len(rows),
		Rows:  rows,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := g.snapshotPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, g.snapshotPath())
}

// maybeSaveSnapshot 在列表接口拿到非空结果时顺手存一份，节流 5 分钟，
// 免得每个翻页请求都写盘。
func (g *gateway) maybeSaveSnapshot(rows []map[string]any) {
	snapMu.Lock()
	if time.Since(snapLast) < 5*time.Minute {
		snapMu.Unlock()
		return
	}
	snapLast = time.Now()
	snapMu.Unlock()
	if err := g.writeSnapshot(rows); err != nil {
		log.Printf("图标快照写入失败: %v", err)
	}
}

// exportSnapshot 主动拉一份全量列表存盘（恢复流程里用）。
func (g *gateway) exportSnapshot() (bool, error) {
	q := url.Values{}
	q.Set("page", "1")
	q.Set("pageSize", "500")
	path := "/api/icons"
	req := &http.Request{
		Method: http.MethodGet,
		URL:    &url.URL{Path: path, RawQuery: q.Encode()},
		Host:   "127.0.0.1",
		Header: http.Header{},
	}
	status, _, body, err := g.callCGI(req, path)
	if err != nil {
		return false, err
	}
	if status != http.StatusOK {
		return false, nil
	}
	var top struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &top); err != nil {
		return false, err
	}
	if len(top.Data) == 0 {
		return false, nil
	}
	snapMu.Lock()
	snapLast = time.Now()
	snapMu.Unlock()
	return true, g.writeSnapshot(top.Data)
}
