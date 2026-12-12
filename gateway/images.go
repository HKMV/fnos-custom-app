package main

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 图标图片为什么会「每次升级都丢」：
//
//	用户新增/编辑图标时，index.cgi 的 createService/updateService 把上传的 PNG 写到
//	app/ui/images/<名字>.png（os.Create 写盘），而 app_service.icon / entry.icon 只存相对路径
//	ui/images/<名字>.png。升级安装是整包覆盖 app 目录 —— 行能靠 healIcons 从 trim_sac.entry
//	补回来，图片文件补不回来，于是列表裂图、桌面图标变默认图。
//
// 这里的做法：把图片字节快照进 trim_sac.customicon_image_bak（库里存，不受安装覆盖影响），
// 文件不见了（缺失或 0 字节）就按快照写回。快照只在字节变化时写，幂等。
const (
	imageBakTable  = "customicon_image_bak"
	imageDirName   = "images"
	imageBakDBName = "trim_sac"
)

// 安装包自带的图，不参与快照/还原（它们本来就在包里，升级会被正确覆盖）
var builtinImageNames = map[string]bool{
	"icon_256.png": true,
	"icon_64.png":  true,
	"logo.png":     true,
}

func isBuiltinImage(name string) bool {
	return builtinImageNames[strings.ToLower(name)]
}

// imageFileNameOK 只接受「纯文件名 + .png」：快照表用文件名做键，绝不允许 ../ 之类混进来。
func imageFileNameOK(name string) bool {
	if name == "" || name != filepath.Base(name) {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	if !strings.EqualFold(filepath.Ext(name), ".png") {
		return false
	}
	if strings.TrimSpace(strings.TrimSuffix(name, filepath.Ext(name))) == "" {
		return false
	}
	return !isBuiltinImage(name)
}

// imagesDir 是 CGI 写图标的目录：它跟 index.cgi 同级的 images/（WorkDir 就是 ui 目录）。
func (g *gateway) imagesDir() string {
	if g.cfg.WorkDir == "" {
		return imageDirName
	}
	return filepath.Join(g.cfg.WorkDir, imageDirName)
}

func pgQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// imageBakTableSQL 建快照表，幂等。
func imageBakTableSQL() string {
	return `create table if not exists ` + imageBakTable + ` (` +
		`file_name text primary key, ` +
		`data bytea not null, ` +
		`size bigint not null, ` +
		`update_time timestamptz not null default now())`
}

// imageSnapshotSQL 生成快照脚本：known 是库里现有的「文件名 → md5(data)」，
// 只对新增或内容变化过的图发 INSERT ... ON CONFLICT，返回脚本与写入条数。
func imageSnapshotSQL(files map[string][]byte, known map[string]string) (string, int) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	var b strings.Builder
	b.WriteString(imageBakTableSQL() + ";\n")
	n := 0
	for _, name := range names {
		data := files[name]
		if len(data) == 0 {
			continue
		}
		if known[name] == fmt.Sprintf("%x", md5.Sum(data)) {
			continue
		}
		b.WriteString(fmt.Sprintf(
			"insert into %s (file_name, data, size, update_time) values (%s, decode('%s','hex'), %d, now()) "+
				"on conflict (file_name) do update set data = excluded.data, size = excluded.size, update_time = now();\n",
			imageBakTable, pgQuote(name), hex.EncodeToString(data), len(data)))
		n++
	}
	return b.String(), n
}

// parseImageHashes 解析 `select file_name || ':' || md5(data)` 的输出。
func parseImageHashes(out string) map[string]string {
	known := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		i := strings.LastIndex(line, ":")
		if i <= 0 || i == len(line)-1 {
			continue
		}
		known[line[:i]] = strings.ToLower(line[i+1:])
	}
	return known
}

// parseImageDump 解析 `select file_name || E'\t' || encode(data,'base64')` 的输出。
func parseImageDump(out string) map[string][]byte {
	files := map[string][]byte{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		if !imageFileNameOK(name) {
			continue
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(parts[1]))
		if err != nil || len(data) == 0 {
			continue
		}
		files[name] = data
	}
	return files
}

func (g *gateway) knownImageHashes() map[string]string {
	out, err := g.runPSQL("-d", imageBakDBName, "-tAc",
		`select file_name || ':' || md5(data) from `+imageBakTable)
	if err != nil {
		// 表还没建（第一次跑）或库连不上：当没有快照，不拦主流程
		return map[string]string{}
	}
	return parseImageHashes(out)
}

// snapshotImages 把 images/ 里用户上传的 PNG 快照进库，只写变化的。
func (g *gateway) snapshotImages() (string, error) {
	dir := g.imagesDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}

	files := map[string][]byte{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !imageFileNameOK(name) {
			continue
		}
		info, err := e.Info()
		if err != nil || info.Size() == 0 {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || len(data) == 0 {
			continue
		}
		files[name] = data
	}
	if len(files) == 0 {
		return "", nil
	}

	script, n := imageSnapshotSQL(files, g.knownImageHashes())
	if n == 0 {
		return "", nil
	}
	if _, err := g.runPSQLInput(script, "-d", imageBakDBName); err != nil {
		return "", err
	}
	return fmt.Sprintf("快照 %d 张图标", n), nil
}

// restoreImages 把库里快照的图写回 images/：文件缺失或 0 字节才写。
func (g *gateway) restoreImages() (string, error) {
	out, err := g.runPSQL("-d", imageBakDBName, "-tA", "-c",
		`select file_name || E'\t' || encode(data,'base64') from `+imageBakTable+` order by file_name`)
	if err != nil {
		// 表还没建（首次安装就是这情况）：静默
		return "", nil
	}
	dump := parseImageDump(out)
	if len(dump) == 0 {
		return "", nil
	}

	dir := g.imagesDir()
	names := make([]string, 0, len(dump))
	for name := range dump {
		names = append(names, name)
	}
	sort.Strings(names)

	var restored []string
	for _, name := range names {
		target := filepath.Join(dir, name)
		if st, err := os.Stat(target); err == nil && st.Size() > 0 {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(target, dump[name], 0o644); err != nil {
			return "", err
		}
		restored = append(restored, name)
	}
	if len(restored) == 0 {
		return "", nil
	}
	return fmt.Sprintf("按快照还原 %d 张图标: %s", len(restored), strings.Join(restored, " ")), nil
}

// syncImages 先还原再快照：升级后启动时文件是空的，还原；用户刚上传时先补洞再记账。
func (g *gateway) syncImages(tag string) {
	var parts []string
	restored, rerr := g.restoreImages()
	if restored != "" {
		parts = append(parts, restored)
	}
	snapped, serr := g.snapshotImages()
	if snapped != "" {
		parts = append(parts, snapped)
	}

	merged := firstErr(rerr, serr)
	g.mu.Lock()
	g.lastImageAt = time.Now()
	g.lastImageOut = strings.Join(parts, " | ")
	if merged != nil {
		g.lastImageErr = merged.Error()
	} else {
		g.lastImageErr = ""
	}
	out := g.lastImageOut
	g.mu.Unlock()

	if merged != nil {
		log.Printf("%s图标快照/还原失败（不影响运行）: %v", tag, merged)
		return
	}
	if out != "" {
		log.Printf("%s图标快照/还原: %s", tag, out)
	}
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
