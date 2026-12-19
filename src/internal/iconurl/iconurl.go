// Package iconurl 是「图标地址形态」的规则本身：库里存的 url / default_url / full_url
// 长什么样、怎么从里面抠出端口和访问路径、怎么拼回规范形态。全是纯函数，不碰 IO。
//
// 前端的表单靠正则从 url 里解析端口与访问路径，所以库里的 url 必须是
// http://${host}:端口/路径 或带 /p/端口 的形态，否则编辑页打开就是「端口丢了、
// 访问路径变成 /」，再保存一次就把端口彻底写没。
package iconurl

import (
	"net/url"
	"regexp"
	"strings"
)

// fnosHostPlaceholder 是库里保存「这台 NAS 本机地址」用的占位主机名。
const fnosHostPlaceholder = "${host}"

// FnosHostPlaceholder 是对外导出的占位主机名（接口层判断本机默认端口地址时要用）。
const FnosHostPlaceholder = fnosHostPlaceholder

var (
	// http(s)://host:port/rest
	hostPortRe = regexp.MustCompile(`^https?://([^/:]+):(\d{1,5})(/.*)?$`)
	// <prefix>/p/<port><rest> 里的端口和剩余路径
	relayTailRe = regexp.MustCompile(`/p/(\d{1,5})(/.*)?$`)
	// 172.16-31.x 这类私有网段的第二段
	priv172Re = regexp.MustCompile(`^172\.(1[6-9]|2[0-9]|3[01])\.`)
	// 表单里的裸端口（"8096"）
	portOnlyRe = regexp.MustCompile(`^\d{1,5}$`)
)

// RelayPrefixOf 是前缀对应的中继地址前缀：/app/customIcon → /app/customIcon/p/。
func RelayPrefixOf(prefix string) string {
	return strings.TrimSuffix(strings.TrimSpace(prefix), "/") + "/p/"
}

// IsPort 判断字符串是不是一个裸端口号（"8096"）。
func IsPort(s string) bool {
	return portOnlyRe.MatchString(strings.TrimSpace(s))
}

// OrSlash 把访问路径补成以 / 开头（空串当 "/"）。
func OrSlash(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "/"
	}
	if !strings.HasPrefix(s, "/") {
		return "/" + s
	}
	return s
}

// IsLanHost 判断 url 里的主机是不是「这台 NAS 上的服务」。
// 公网域名带端口的地址属于外链，不能改写成 ${host}。
func IsLanHost(h string) bool {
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

// ToURLTarget 取出旧版中继形态 `<prefix>/?toURL=<目标地址>` 里的目标地址。
// 2.4.x 把中继地址直接写进了「访问路径」，目标地址可能被 URL 编码过。
// 取不出来就返回空串。
func ToURLTarget(u string) string {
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

// IconEndpoint 从一条图标数据里还原「端口 + 访问路径」。
// 兼容库里出现过的各种形态；返回 ok=false 表示看不出端口（比如外链）。
func IconEndpoint(urlStr, fullURL, relayPrefix string) (port, path string, ok bool) {
	u := strings.TrimSpace(urlStr)
	lower := strings.ToLower(u)

	// 0) 旧版中继形态 <prefix>/?toURL=<目标地址>：把目标地址本身当 url 重新解析。
	//    不处理这个分支的话，下面「纯路径」那条会把整条中继地址当成访问路径返回，
	//    编辑页就显示成 /app/customIcon/?toURL=http://${host}:3430/ 这种串味的值。
	if t := ToURLTarget(u); t != "" && t != u {
		if p, pth, ok := IconEndpoint(t, fullURL, relayPrefix); ok {
			return p, pth, true
		}
	}

	// 1) http(s)://host:port/rest
	if m := hostPortRe.FindStringSubmatch(u); m != nil && IsLanHost(m[1]) {
		return m[2], OrSlash(m[3]), true
	}

	// 2) 绝对地址但里面带中继前缀（历史坏数据，url 被写成了中继地址）
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if i := strings.Index(u, relayPrefix); i >= 0 {
			if m := relayTailRe.FindStringSubmatch(u[i:]); m != nil {
				return m[1], OrSlash(m[2]), true
			}
		}
		return "", "", false // 外链，不动
	}

	// 3) 相对的中继地址 /app/customIcon/p/8096/web/index.html
	if strings.HasPrefix(u, "/") {
		if strings.HasPrefix(u, relayPrefix) {
			if m := relayTailRe.FindStringSubmatch(u[len(relayPrefix)-len("/p/"):]); m != nil {
				return m[1], OrSlash(m[2]), true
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
			return sub[1], OrSlash(sub[2]), true
		}
	}
	return "", "", false
}

// CanonicalURLs 生成库里的规范形态：url = http://${host}:端口路径，full_url = 前缀/p/端口路径。
func CanonicalURLs(port, path, prefix string) (urlStr, fullURL string) {
	p := OrSlash(path)
	return "http://" + fnosHostPlaceholder + ":" + port + p,
		RelayPrefixOf(prefix) + port + p
}
