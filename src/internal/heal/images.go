package heal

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

	"github.com/HKMV/fnos-custom-app/internal/db"
)

// 图标图片为什么会「每次升级都丢」：
//
//	用户新增/编辑图标时，index.cgi 的 createService/updateService 把上传的 PNG 写到
//	app/ui/images/<名字>.png（os.Create 写盘），而 app_service.icon / entry.icon 只存相对路径
//	ui/images/<名字>.png。升级安装是整包覆盖 app 目录 —— 行能靠 Healer.Run 从 trim_sac.entry
//	补回来，图片文件补不回来，于是列表裂图、桌面图标变默认图。
//
// 这里的做法：把图片字节快照进 trim_sac.customicon_image_bak（库里存，不受安装覆盖影响），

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

// imageExts 是图标接口会写进 images/ 的扩展名（与 api.extForMime 同一套）。
// 前端上传的图会被 canvas 压成 PNG，但「保存时按访问地址取图标」抓到的 favicon
// 可能是 .ico / .svg / .jpg / .gif / .webp —— 这些同样必须进快照/还原，
// 否则升级整包覆盖 ui/images 后，非 PNG 的图标就再也补不回来（真机复现：
// 用本站 favicon.ico 建的图标，升级后 images/fnosreal.ico 没了）。
var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true,
	".webp": true, ".svg": true, ".ico": true,
}

// imageFileNameOK 只接受「纯文件名 + 图标扩展名」：快照表用文件名做键，绝不允许 ../ 之类混进来。
func imageFileNameOK(name string) bool {
	if name == "" || name != filepath.Base(name) {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	if !imageExts[strings.ToLower(filepath.Ext(name))] {
		return false
	}
	if strings.TrimSpace(strings.TrimSuffix(name, filepath.Ext(name))) == "" {
		return false
	}
	return !isBuiltinImage(name)
}

// ImagesDir 是图标文件的落盘目录（<appdest>/ui/images，由 config.PickImagesDir 定位）。
func (h *Healer) ImagesDir() string {
	if h.cfg.ImagesDir == "" {
		return imageDirName
	}
	return h.cfg.ImagesDir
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
			imageBakTable, db.SQLLit(name), hex.EncodeToString(data), len(data)))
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
//
// 坑：Postgres 的 encode(bytea,'base64') 会按 76 字符折行（MIME 规矩），大一点的图
// 就是「第一行 file_name<TAB>前 76 个字符，后面每行一个续行」。只按行取第一段的话，
// 还原出来的图被截成 57 字节（真机复现：67646 字节的 favicon.ico 还原成 57 字节的
// 坏图，升级后所有稍大的用户图标都裂）。所以这里把续行拼回去再解码；
// restoreImages 的 SQL 也顺手 replace 掉换行，双保险。
func parseImageDump(out string) map[string][]byte {
	files := map[string][]byte{}
	name := ""
	var b64 strings.Builder
	flush := func() {
		if name == "" {
			return
		}
		data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64.String()))
		if err == nil && len(data) > 0 {
			files[name] = data
		}
		name = ""
		b64.Reset()
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if parts := strings.SplitN(line, "\t", 2); len(parts) == 2 {
			flush()
			n := strings.TrimSpace(parts[0])
			if !imageFileNameOK(n) {
				continue // 坏名字：跳过这一条（续行也一起丢，直到下一个带 TAB 的行）
			}
			name = n
			b64.WriteString(strings.Join(strings.Fields(parts[1]), ""))
			continue
		}
		if name != "" {
			b64.WriteString(strings.Join(strings.Fields(line), ""))
		}
	}
	flush()
	return files
}

func (h *Healer) knownImageHashes() map[string]string {
	out, err := db.Run("-d", imageBakDBName, "-tAc",
		`select file_name || ':' || md5(data) from `+imageBakTable)
	if err != nil {
		// 表还没建（第一次跑）或库连不上：当没有快照，不拦主流程
		return map[string]string{}
	}
	return parseImageHashes(out)
}

// snapshotImages 把 images/ 里用户上传的 PNG 快照进库，只写变化的。
func (h *Healer) snapshotImages() (string, error) {
	dir := h.ImagesDir()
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

	script, n := imageSnapshotSQL(files, h.knownImageHashes())
	if n == 0 {
		return "", nil
	}
	if _, err := db.RunInput(script, "-d", imageBakDBName); err != nil {
		return "", err
	}
	return fmt.Sprintf("快照 %d 张图标", n), nil
}

// restoreImages 把库里快照的图写回 images/：文件缺失或 0 字节才写。
func (h *Healer) restoreImages() (string, error) {
	out, err := db.Run("-d", imageBakDBName, "-tA", "-c",
		`select file_name || E'\t' || replace(encode(data,'base64'), E'\n', '') from `+imageBakTable+` order by file_name`)
	if err != nil {
		// 表还没建（首次安装就是这情况）：静默
		return "", nil
	}
	dump := parseImageDump(out)
	if len(dump) == 0 {
		return "", nil
	}

	dir := h.ImagesDir()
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
func (h *Healer) SyncImages(tag string) {
	var parts []string
	restored, rerr := h.restoreImages()
	if restored != "" {
		parts = append(parts, restored)
	}
	snapped, serr := h.snapshotImages()
	if snapped != "" {
		parts = append(parts, snapped)
	}

	merged := firstErr(rerr, serr)
	h.mu.Lock()
	h.lastImageAt = time.Now()
	h.lastImageOut = strings.Join(parts, " | ")
	if merged != nil {
		h.lastImageErr = merged.Error()
	} else {
		h.lastImageErr = ""
	}
	out := h.lastImageOut
	h.mu.Unlock()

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
