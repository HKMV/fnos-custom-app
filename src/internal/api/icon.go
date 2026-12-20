package api

// 图标文件的落盘与读回：库里存 "ui/images/<file>"，接口里给 "images/<file>" +
// iconBase64（data URL）。文件写在 <appdest>/ui/images 下（cfg.ImagesDir）。

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// maxIconWrite 是写入图标文件的大小上限（前端已经把图压到 256×256，这里只防离谱输入）。
const maxIconWrite = 8 << 20

// iconForAPI 把库里出现过的各种 icon 形态统一成接口/前端要的 "images/<file>"：
//
//	ui/images/x.png                                         （本应用自己写的）
//	images/x.png                                            （老 index.cgi 留下的）
//	/app-center-static/serviceicon/customIcon/ui/images/x.png（fnOS 自己的形态）
//
// 只保留文件名再拼 images/：老行带完整静态路径时，前端/门户拿去配 /images/* 路由
// 会 404，iconBase64 也读不到文件 —— 编辑页因此变成「没图标」，再保存一次就把用户的
// 图标覆盖成默认图（真机复现：开关「显示在 NAS 桌面」保存后图标变 default）。
func iconForAPI(icon string) string {
	ic := strings.TrimSpace(icon)
	if ic == "" {
		return ""
	}
	lower := strings.ToLower(ic)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "data:") {
		return ic
	}
	if i := strings.LastIndexByte(ic, '/'); i >= 0 {
		ic = ic[i+1:]
	}
	if ic == "" || ic == "." || ic == ".." {
		return ""
	}
	return "images/" + ic
}

// iconDataURL 把 "images/<file>" 读成 data URL；文件不在就回空串（前端会退回占位首字母）。
func (a *API) iconDataURL(icon string) string {
	name := strings.TrimPrefix(strings.TrimSpace(icon), "images/")
	if name == "" || name != filepath.Base(name) || strings.Contains(name, "..") {
		return ""
	}
	if a.cfg.ImagesDir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(a.cfg.ImagesDir, name))
	if err != nil || len(b) == 0 {
		return ""
	}
	return "data:" + mimeForName(name) + ";base64," + base64.StdEncoding.EncodeToString(b)
}

// iconForWrite 决定这次保存写进库里的 icon 值。
//   - 请求带了非空 iconBase64：解码后写文件，返回 "ui/images/<name><ext>"
//   - 请求带了 iconBase64 但是空串（用户点了「删除」）：回退默认图标
//   - 请求里根本没有 iconBase64 字段：沿用原有图标（没有就给默认图标）
func (a *API) iconForWrite(bare string, m map[string]any, existing string) (string, error) {
	raw, has := m["iconBase64"]
	if has {
		if s, _ := raw.(string); strings.TrimSpace(s) != "" {
			return a.writeIconDataURL(bare, s)
		}
		return DefaultIcon, nil
	}
	if strings.TrimSpace(existing) != "" {
		return existing, nil
	}
	if ic := strings.TrimSpace(getStr(m, "icon")); ic != "" {
		if stored := storedIconPath(ic); stored != "" {
			return stored, nil
		}
	}
	return DefaultIcon, nil
}

// storedIconPath 把接口形态的 icon（images/x.png）转回库里形态（ui/images/x.png）。
func storedIconPath(icon string) string {
	ic := strings.TrimPrefix(strings.TrimSpace(icon), "/")
	if ic == "" || strings.Contains(ic, "..") {
		return ""
	}
	if strings.HasPrefix(ic, "ui/") {
		return ic
	}
	if strings.HasPrefix(ic, "images/") {
		return "ui/" + ic
	}
	return ""
}

// writeIconDataURL 解码 data URL 并写到 ImagesDir/<bare><ext>，返回库里形态的 icon。
func (a *API) writeIconDataURL(bare, dataURL string) (string, error) {
	mime, raw, err := decodeDataURL(dataURL)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("图标内容为空")
	}
	if len(raw) > maxIconWrite {
		return "", fmt.Errorf("图标太大（最大 %d MB）", maxIconWrite>>20)
	}
	if a.cfg.ImagesDir == "" {
		return "", fmt.Errorf("图标目录未配置")
	}
	name := bare + extForMime(mime)
	full := filepath.Join(a.cfg.ImagesDir, name)
	if err := os.MkdirAll(a.cfg.ImagesDir, 0o755); err != nil {
		return "", fmt.Errorf("建图标目录失败: %w", err)
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return "", fmt.Errorf("写图标失败: %w", err)
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("写图标失败: %w", err)
	}
	return "ui/images/" + name, nil
}

// decodeDataURL 解 "data:<mime>;base64,<b64>"；不带前缀的裸 base64 按 PNG 处理。
func decodeDataURL(s string) (mime string, raw []byte, err error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "data:") {
		b, derr := base64.StdEncoding.DecodeString(s)
		if derr != nil {
			return "", nil, fmt.Errorf("图标数据格式不对")
		}
		return "image/png", b, nil
	}
	comma := strings.IndexByte(s, ',')
	if comma < 0 {
		return "", nil, fmt.Errorf("图标数据格式不对")
	}
	head := s[len("data:"):comma]
	b64 := s[comma+1:]
	mime = head
	if i := strings.IndexByte(head, ';'); i >= 0 {
		mime = head[:i]
		if !strings.Contains(head[i:], "base64") {
			return "", nil, fmt.Errorf("图标数据不是 base64 编码")
		}
	} else {
		return "", nil, fmt.Errorf("图标数据不是 base64 编码")
	}
	b, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if derr != nil {
		return "", nil, fmt.Errorf("图标数据解码失败")
	}
	if mime == "" {
		mime = "image/png"
	}
	return strings.ToLower(mime), b, nil
}

func extForMime(mime string) string {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/svg+xml":
		return ".svg"
	case "image/x-icon", "image/vnd.microsoft.icon":
		return ".ico"
	default:
		return ".png"
	}
}

func mimeForName(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	default:
		return "image/png"
	}
}
