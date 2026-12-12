package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// 从「配置的访问地址」自动取图标。
//
// 编辑界面是编译产物，图标只能经 el-upload 上传，脚本没法往 Vue 的表单模型里塞文件
// （实测 DataTransfer + change 事件后请求体里 iconBase64 仍是空串）。
// 所以改成在网关侧补：保存/更新时如果请求体没带图标，就按端口和路径去目标站点抓一个。

const (
	maxPageBytes = 512 << 10
	maxIconBytes = 256 << 10
	iconTimeout  = 6 * time.Second
)

var (
	portOnlyRe   = regexp.MustCompile(`^\d{1,5}$`)
	relayPortRe  = regexp.MustCompile(`/p/(\d{1,5})`)
	linkTagRe    = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	relAttrRe    = regexp.MustCompile(`(?is)\brel\s*=\s*["']?([^"'>]+)`)
	hrefAttrRe   = regexp.MustCompile(`(?is)\bhref\s*=\s*["']([^"']+)["']`)
	iconRelWords = []string{"icon", "apple-touch-icon", "apple-touch-icon-precomposed"}
)

// maybeFillIcon 是 callCGI 之前的钩子：写图标接口没带图标就补一个，其余原样返回。
func (g *gateway) maybeFillIcon(r *http.Request, pathInfo string, body []byte) []byte {
	if len(body) == 0 {
		return body
	}
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		return body
	}
	if pathInfo != "/api/services" && !strings.HasPrefix(pathInfo, "/api/services/") {
		return body
	}

	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	if s, _ := m["iconBase64"].(string); strings.TrimSpace(s) != "" {
		return body // 用户自己传了图，不动
	}
	target := iconTarget(m)
	if target == "" {
		return body
	}
	dataURL, err := fetchIconDataURL(target)
	if err != nil {
		log.Printf("取图标失败（%s）：%v", target, err)
		return body
	}
	m["iconBase64"] = dataURL
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	log.Printf("已从 %s 取到图标：%s，base64 %d 字节", target, mimeOfDataURL(dataURL), len(dataURL))
	return out
}

// iconTarget 把表单里的字段还原成可以请求的地址。
func iconTarget(m map[string]any) string {
	get := func(k string) string {
		s, _ := m[k].(string)
		return strings.TrimSpace(s)
	}

	// 外部链接：url 本身就是完整地址
	if u := get("url"); strings.HasPrefix(strings.ToLower(u), "http://") || strings.HasPrefix(strings.ToLower(u), "https://") {
		return u
	}

	port := get("port")
	if !portOnlyRe.MatchString(port) {
		if sub := relayPortRe.FindStringSubmatch(get("full_url")); len(sub) == 2 {
			port = sub[1]
		}
	}
	if !portOnlyRe.MatchString(port) {
		return ""
	}

	path := get("path")
	if path == "" {
		// 内部链接有时把相对路径写在 url 上
		if u := get("url"); strings.HasPrefix(u, "/") && u != "/" {
			path = u
		}
	}
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	// 目标是本机：NAS 上的服务与网关同一台机器
	return "http://127.0.0.1:" + port + path
}

func mimeOfDataURL(s string) string {
	if i := strings.IndexByte(s, ';'); i > 5 {
		return s[5:i]
	}
	return "?"
}

// fetchIconDataURL 依次试：页面里声明的 icon → 常见的几个默认位置。
func fetchIconDataURL(target string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), iconTimeout)
	defer cancel()

	cands := make([]string, 0, 8)
	if pageURL, html, err := fetchPage(ctx, target); err == nil {
		cands = append(cands, extractIconLinks(pageURL, html)...)
	}
	base := originOf(target)
	cands = append(cands, base+"/favicon.ico", base+"/favicon.png", base+"/apple-touch-icon.png")

	seen := make(map[string]bool, len(cands))
	var lastErr error
	for _, c := range cands {
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		data, mime, err := fetchImage(ctx, c)
		if err != nil {
			lastErr = err
			continue
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("没有可用的图标候选地址")
	}
	return "", lastErr
}

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return strings.TrimRight(raw, "/")
	}
	return u.Scheme + "://" + u.Host
}

func fetchPage(ctx context.Context, target string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", binaryName+"/"+version+" icon-fetch")
	resp, err := iconHTTPClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if resp.StatusCode >= 400 || !strings.Contains(ct, "html") {
		return "", "", fmt.Errorf("不是 HTML 页面（%d %s）", resp.StatusCode, ct)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return "", "", err
	}
	return resp.Request.URL.String(), string(raw), nil
}

func fetchImage(ctx context.Context, target string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", binaryName+"/"+version+" icon-fetch")
	resp, err := iconHTTPClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("%s -> %d", target, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxIconBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(raw) == 0 {
		return nil, "", fmt.Errorf("%s 返回空内容", target)
	}
	if len(raw) > maxIconBytes {
		return nil, "", fmt.Errorf("%s 超过 %d 字节", target, maxIconBytes)
	}
	mime := sniffImage(raw)
	if mime == "" {
		return nil, "", fmt.Errorf("%s 不是图片（%s）", target, resp.Header.Get("Content-Type"))
	}
	return raw, mime, nil
}

// 只看魔数，不信 Content-Type：不少内部服务会把它写成 application/octet-stream。
func sniffImage(b []byte) string {
	switch {
	case len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg"
	case len(b) >= 4 && string(b[:4]) == "GIF8":
		return "image/gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	case len(b) >= 4 && b[0] == 0 && b[1] == 0 && b[2] == 1 && b[3] == 0:
		return "image/x-icon"
	}
	head := strings.ToLower(strings.TrimLeft(string(b[:min(len(b), 256)]), " \t\r\n"))
	if strings.HasPrefix(head, "<svg") || (strings.HasPrefix(head, "<?xml") && strings.Contains(head, "<svg")) {
		return "image/svg+xml"
	}
	return ""
}

// 从 <link rel="icon" href="..."> 里挑，apple-touch-icon 优先（尺寸大、方图）
func extractIconLinks(pageURL, html string) []string {
	var apple, plain []string
	for _, tag := range linkTagRe.FindAllString(html, -1) {
		relM := relAttrRe.FindStringSubmatch(tag)
		hrefM := hrefAttrRe.FindStringSubmatch(tag)
		if relM == nil || hrefM == nil {
			continue
		}
		rel := strings.ToLower(relM[1])
		hit := false
		for _, w := range iconRelWords {
			if strings.Contains(rel, w) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		abs := hrefM[1]
		if base, err := url.Parse(pageURL); err == nil {
			if ref, err := url.Parse(abs); err == nil {
				abs = base.ResolveReference(ref).String()
			}
		}
		if !strings.HasPrefix(abs, "http://") && !strings.HasPrefix(abs, "https://") {
			continue
		}
		if strings.Contains(rel, "apple-touch-icon") {
			apple = append(apple, abs)
		} else {
			plain = append(plain, abs)
		}
	}
	return append(apple, plain...)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var iconHTTPClient = &http.Client{
	Timeout: iconTimeout,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return http.ErrUseLastResponse
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return http.ErrUseLastResponse
		}
		return nil
	},
}
