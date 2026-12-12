package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// 「访问路径」这一列的形态统一。
//
// 前端表单（dist 里的 IconForm）是这么解析 url 的：
//
//	G(e): t = e.url
//	      /^https?:\/\/[^\/:]+:(\d+)(\/.*)?$/  → e.port = $1, e.url = $2
//	      /^:?\/{0,2}.*\/p\/(\d+)(\/.*)?$/    → 同上（从 /p/ 里抠）
//	if 都不匹配 → e.url = "/"，端口空着
//
// 也就是说：库里 url 必须是 `http://host:端口/路径` 或带 /p/端口 的形态，
// 否则编辑页打开就是「端口丢了、访问路径变成 /」，再保存一次就把端口彻底写没。
// 反过来，如果 url 被写成了中继地址（/app/customIcon/p/8096/web/index.html），
// 那「自动生成的访问路径」和用户填的路径就串在一起。
//
// 所以两头都管：
//   写：保存接口的 body 里 url/default_url 补成 http://${host}:端口路径，full_url 用前缀拼
//   读：图标列表/详情返回的 url 补成同一形态，前端怎么都能解析出端口

const fnosHostPlaceholder = "${host}"

var (
	// http(s)://host:port/rest
	hostPortRe = regexp.MustCompile(`^https?://([^/:]+):(\d{1,5})(/.*)?$`)
	// <prefix>/p/<port><rest> 里的端口和剩余路径
	relayTailRe = regexp.MustCompile(`/p/(\d{1,5})(/.*)?$`)
	// 172.16-31.x 这类私有网段的第二段
	priv172Re = regexp.MustCompile(`^172\.(1[6-9]|2[0-9]|3[01])\.`)
)

func relayPrefixOf(prefix string) string {
	return strings.TrimSuffix(strings.TrimSpace(prefix), "/") + "/p/"
}

func orSlash(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "/"
	}
	if !strings.HasPrefix(s, "/") {
		return "/" + s
	}
	return s
}

// isLanHost 判断 url 里的主机是不是「这台 NAS 上的服务」。
// 公网域名带端口的地址属于外链，不能改写成 ${host}。
func isLanHost(h string) bool {
	h = strings.TrimSpace(h)
	if h == "" {
		return false
	}
	if h == fnosHostPlaceholder || strings.EqualFold(h, "localhost") ||
		h == "127.0.0.1" || h == "::1" {
		return true
	}
	if strings.HasPrefix(h, "10.") || strings.HasPrefix(h, "192.168.") || strings.HasPrefix(h, "127.") {
		return true
	}
	return priv172Re.MatchString(h)
}

// toURLTarget 取出旧版中继形态 `<prefix>/?toURL=<目标地址>` 里的目标地址。
// 2.4.x 把中继地址直接写进了「访问路径」，目标地址可能被 URL 编码过。
// 取不出来就返回空串。
func toURLTarget(u string) string {
	i := strings.IndexByte(u, '?')
	if i < 0 {
		return ""
	}
	for _, kv := range strings.Split(u[i+1:], "&") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "toURL") {
			continue
		}
		if dec, err := url.QueryUnescape(v); err == nil {
			v = dec
		}
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// iconEndpoint 从一条图标数据里还原「端口 + 访问路径」。
// 兼容库里出现过的各种形态；返回 ok=false 表示看不出端口（比如外链）。
func iconEndpoint(urlStr, fullURL, relayPrefix string) (port, path string, ok bool) {
	u := strings.TrimSpace(urlStr)
	lower := strings.ToLower(u)

	// 0) 旧版中继形态 <prefix>/?toURL=<目标地址>：把目标地址本身当 url 重新解析。
	//    不处理这个分支的话，下面「纯路径」那条会把整条中继地址当成访问路径返回，
	//    编辑页就显示成 /app/customIcon/?toURL=http://${host}:3430/ 这种串味的值。
	if t := toURLTarget(u); t != "" && t != u {
		if p, pth, ok := iconEndpoint(t, fullURL, relayPrefix); ok {
			return p, pth, true
		}
	}

	// 1) http(s)://host:port/rest
	if m := hostPortRe.FindStringSubmatch(u); m != nil && isLanHost(m[1]) {
		return m[2], orSlash(m[3]), true
	}

	// 2) 绝对地址但里面带中继前缀（历史坏数据，url 被写成了中继地址）
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if i := strings.Index(u, relayPrefix); i >= 0 {
			if m := relayTailRe.FindStringSubmatch(u[i:]); m != nil {
				return m[1], orSlash(m[2]), true
			}
		}
		return "", "", false // 外链，不动
	}

	// 3) 相对的中继地址 /app/customIcon/p/8096/web/index.html
	if strings.HasPrefix(u, "/") {
		if strings.HasPrefix(u, relayPrefix) {
			if m := relayTailRe.FindStringSubmatch(u[len(relayPrefix)-len("/p/"):]); m != nil {
				return m[1], orSlash(m[2]), true
			}
		}
		// 4) 纯路径，端口从 full_url 里找
		if sub := relayTailRe.FindStringSubmatch(strings.TrimSpace(fullURL)); sub != nil {
			return sub[1], u, true
		}
		return "", "", false
	}

	if u == "" {
		// 只有 full_url 的情况
		if sub := relayTailRe.FindStringSubmatch(strings.TrimSpace(fullURL)); sub != nil {
			return sub[1], orSlash(sub[2]), true
		}
	}
	return "", "", false
}

// canonicalURLs 生成库里的规范形态。
func canonicalURLs(port, path, prefix string) (urlStr, fullURL string) {
	p := orSlash(path)
	return "http://" + fnosHostPlaceholder + ":" + port + p,
		relayPrefixOf(prefix) + port + p
}

// ---------------------------------------------------------------- 写侧

// maybeNormalizeServiceBody 是 callCGI 之前的钩子：保存接口的 body 补成规范形态。
func (g *gateway) maybeNormalizeServiceBody(r *http.Request, pathInfo string, body []byte) []byte {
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
	if mm, ok := decodeJSONObject(body); ok {
		m = mm
	} else {
		return body
	}
	if !normalizeServiceURLs(m, g.cfg.Prefix) {
		return body
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	log.Printf("保存接口 url 已补成完整形态：url=%v full_url=%v", m["url"], m["full_url"])
	return out
}

// normalizeServiceURLs 把表单语义（端口 + 访问路径）写成库语义。返回是否改动过。
func normalizeServiceURLs(m map[string]any, prefix string) bool {
	get := func(k string) string {
		s, _ := m[k].(string)
		return strings.TrimSpace(s)
	}
	set := func(k, v string) {
		m[k] = v
	}

	raw := get("url")
	lower := strings.ToLower(raw)
	if get("url_type") == "2" {
		return false // 外部链接类型，地址是用户填的完整 URL
	}
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return false
	}

	relayPrefix := relayPrefixOf(prefix)
	port, path := "", ""

	// 表单万一带回了中继地址（历史数据），先把端口和截断路径抠出来
	if strings.HasPrefix(raw, relayPrefix) {
		if p, pth, ok := iconEndpoint(raw, get("full_url"), relayPrefix); ok {
			port, path = p, pth
		}
	}

	if port == "" {
		p := get("port")
		if portOnlyRe.MatchString(p) {
			port, path = p, orSlash(raw)
		} else if p2, pth, ok := iconEndpoint(raw, get("full_url"), relayPrefix); ok {
			port, path = p2, pth
		} else {
			return false // 端口都不知道，拼不出访问地址
		}
	}
	if path == "" {
		path = orSlash(raw)
	}

	wantURL, wantRelay := canonicalURLs(port, path, prefix)

	changed := false
	for _, k := range []string{"url", "default_url"} {
		if get(k) != wantURL {
			set(k, wantURL)
			changed = true
		}
	}
	if get("full_url") != wantRelay {
		set("full_url", wantRelay)
		changed = true
	}
	return changed
}

// ---------------------------------------------------------------- 读侧

// maybeFixIconResponse 是响应回写之前的钩子：图标列表/详情里的 url 补成规范形态，
// 否则编辑页解析不出端口（「端口丢了」），或者把中继地址当成访问路径（「串了」）。
func (g *gateway) maybeFixIconResponse(r *http.Request, status int, body []byte) (out []byte, changed bool) {
	out, changed = body, false
	// 兜底：这是纯展示层修正，任何意外都不能把接口搞成 500 / 断连
	// （前端只会报「网络错误或服务器异常」，比原本的显示问题严重得多）
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("图标接口规整 panic（已忽略，返回原始响应）: %v", rec)
			out, changed = body, false
		}
	}()
	if status >= 400 || len(body) == 0 {
		return body, false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return body, false
	}
	// 列表接口只要能读到非空结果，就留一份快照：升级把登记表重置时这是唯一能照着重来的东西
	if strings.HasSuffix(r.URL.Path, "/api/icons") {
		if rows := extractRows(body); len(rows) > 0 {
			g.maybeSaveSnapshot(rows)
		}
	}
	trimmed := strings.TrimSpace(string(body[:minInt(len(body), 32)]))
	if !strings.HasPrefix(trimmed, "{") {
		return body, false // 不是 JSON 接口，别碰
	}
	fixed, ok := normalizeIconResponse(body, g.cfg.Prefix)
	if !ok {
		return body, false
	}
	// 回写前再校验一次：产物必须是合法 JSON 且比原响应短不了太多，
	// 否则宁可不动（避免把列表接口改坏）
	if !json.Valid(fixed) || len(fixed) < len(body)/2 {
		log.Printf("图标接口规整产物异常，已放弃：%d → %d 字节", len(body), len(fixed))
		return body, false
	}
	log.Printf("图标接口 url 已规范：%s（%d → %d 字节）", r.URL.Path, len(body), len(fixed))
	return fixed, true
}

// decodeJSONObject 用 UseNumber 解码：fnOS 的主键/时间戳是 int64，
// 走 float64 往返会丢精度（超过 2^53 就变成别的数字），等于把行改坏。
func decodeJSONObject(body []byte) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, false
	}
	return m, true
}

// extractRows 从 {data:[...]} 里取出行对象（没有就返回 nil）。
func extractRows(body []byte) []map[string]any {
	top, ok := decodeJSONObject(body)
	if !ok {
		return nil
	}
	list, ok := top["data"].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// normalizeIconResponse 处理两种响应：{data:[...],total:n} 和单条对象。
func normalizeIconResponse(body []byte, prefix string) ([]byte, bool) {
	top, ok := decodeJSONObject(body)
	if !ok {
		return body, false
	}
	changed := false
	if data, ok := top["data"].([]any); ok {
		for _, it := range data {
			if m, ok := it.(map[string]any); ok && normalizeIconRow(m, prefix) {
				changed = true
			}
		}
	} else if normalizeIconRow(top, prefix) {
		changed = true
	}
	if !changed {
		return body, false
	}
	out, err := json.Marshal(top)
	if err != nil {
		return body, false
	}
	return out, true
}

func normalizeIconRow(m map[string]any, prefix string) bool {
	if _, has := m["url"]; !has {
		return false
	}
	get := func(k string) string {
		s, _ := m[k].(string)
		return strings.TrimSpace(s)
	}
	set := func(k, v string) {
		m[k] = v
	}

	port, path, ok := iconEndpoint(get("url"), get("full_url"), relayPrefixOf(prefix))
	if !ok {
		return false
	}
	wantURL, wantRelay := canonicalURLs(port, path, prefix)

	changed := false
	if get("url") != wantURL {
		set("url", wantURL)
		changed = true
	}
	if get("default_url") != "" && get("default_url") != wantURL {
		set("default_url", wantURL)
		changed = true
	}
	if get("full_url") != wantRelay {
		set("full_url", wantRelay)
		changed = true
	}
	return changed
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// atoiOrZero 给端口字符串用，避免 strconv 的分支到处写。
func portOrZero(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
