package main

import (
	"bytes"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 图标指向的是别的服务的裸端口（http://host:3430/ 这种）。FN Connect 只把
// 5666 上的 /app/customIcon 一个入口放出去，裸端口到不了手机 —— trim-connect
// 会直接回「暂无权限访问该服务」。所以由网关在服务端把目标代理进来，手机始终
// 只跟中继通信：
//
//	/app/customIcon/p/3430/...   ->   http://127.0.0.1:3430/...
//
// 只连回环地址，端口来自路径，不能指定 host，避免变成任意地址的开放代理。
const proxyPathPrefix = "/p/"

// 超过这个大小的 HTML 不再重写，原样透传，免得把内存吃满。
const proxyMaxBody = 16 << 20

type proxyTarget struct {
	Port int
	Rest string // 始终以 / 开头
}

func isProxyPath(pathInfo string) bool {
	return strings.HasPrefix(pathInfo, proxyPathPrefix)
}

func parseProxyPath(pathInfo string) (proxyTarget, error) {
	s := strings.TrimPrefix(pathInfo, proxyPathPrefix)
	// 万一调用方把 query 带进来了，这里也兜住
	if i := strings.IndexByte(s, '?'); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return proxyTarget{}, errors.New("缺少目标端口，形如 /p/3430/")
	}
	portStr, rest := s, ""
	if i := strings.IndexByte(s, '/'); i >= 0 {
		portStr, rest = s[:i], s[i:]
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return proxyTarget{}, errors.New("端口非法：" + portStr)
	}
	if rest == "" {
		rest = "/"
	}
	return proxyTarget{Port: port, Rest: rest}, nil
}

func (g *gateway) proxyBase(port int) string {
	return strings.TrimSuffix(g.cfg.Prefix, "/") + proxyPathPrefix + strconv.Itoa(port)
}

func (g *gateway) serveProxy(w http.ResponseWriter, r *http.Request, pathInfo string) {
	tgt, err := parseProxyPath(pathInfo)
	if err != nil {
		http.Error(w, "gateway proxy: "+err.Error(), http.StatusBadRequest)
		return
	}

	base := g.proxyBase(tgt.Port)

	// /p/3430 补成 /p/3430/，否则浏览器按“文件”解析页面里的相对链接
	if !strings.HasSuffix(r.URL.Path, "/") && pathInfo == proxyPathPrefix+strconv.Itoa(tgt.Port) {
		to := r.URL.Path + "/"
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusMovedPermanently)
		return
	}

	upstream := net.JoinHostPort("127.0.0.1", strconv.Itoa(tgt.Port))

	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = upstream
			pr.Out.URL.Path = tgt.Rest
			pr.Out.URL.RawPath = ""
			// 保留原始 Host：不少面板据此拼绝对地址，改成 127.0.0.1 反而更糟
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			pr.Out.Header.Set("X-Forwarded-Prefix", base)
		},
		ModifyResponse: func(resp *http.Response) error {
			rewriteLocation(resp.Header, base)
			rewriteCookies(resp.Header, base)
			if !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
				return nil
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, proxyMaxBody+1))
			if err != nil {
				return err
			}
			_ = resp.Body.Close()
			if len(body) > proxyMaxBody {
				log.Printf("反向代理 127.0.0.1:%d 的 HTML 超过 %d 字节，原样透传", tgt.Port, proxyMaxBody)
				resp.Body = io.NopCloser(bytes.NewReader(body))
				resp.ContentLength = int64(len(body))
				return nil
			}
			out := rewriteHTML(body, base)
			resp.Body = io.NopCloser(bytes.NewReader(out))
			resp.ContentLength = int64(len(out))
			resp.Header.Del("Content-Length")
			// 被代理的面板常带一份只允许自己 origin 的 CSP，套在我们的前缀下会被拦
			resp.Header.Del("Content-Security-Policy")
			return nil
		},
		ErrorHandler: func(rw http.ResponseWriter, req *http.Request, e error) {
			log.Printf("反向代理 %s 失败 %s -> %s%s: %v", req.Method, req.URL.Path, upstream, tgt.Rest, e)
			rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
			rw.Header().Set("Cache-Control", "no-store")
			rw.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(rw, "gateway proxy: "+upstream+" 不可达\n"+e.Error()+"\n")
		},
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			ResponseHeaderTimeout: 60 * time.Second,
			MaxIdleConnsPerHost:   8,
			IdleConnTimeout:       90 * time.Second,
		},
		FlushInterval: 100 * time.Millisecond, // 日志/SSE 面板能流式吐
	}

	log.Printf("反向代理 %s %s -> %s%s", r.Method, r.URL.Path, upstream, tgt.Rest)
	proxy.ServeHTTP(w, r)
}

// rewriteLocation：把上游的根路径跳转补上我们的前缀，绝对地址不动。
func rewriteLocation(h http.Header, base string) {
	loc := h.Get("Location")
	if loc == "" {
		return
	}
	if strings.HasPrefix(loc, "//") {
		return // 协议相对地址，指向别的 host，别碰
	}
	if !strings.HasPrefix(loc, "/") {
		return // 相对跳转由 <base> 兜住
	}
	if loc == base || strings.HasPrefix(loc, base+"/") {
		return
	}
	h.Set("Location", base+loc)
}

// rewriteCookies：去 Domain、Path 补前缀、去 Secure/SameSite。
// Secure 必须去掉：局域网是 http，带 Secure 的 cookie 浏览器直接丢，会变成登不上。
func rewriteCookies(h http.Header, base string) {
	vs := h.Values("Set-Cookie")
	if len(vs) == 0 {
		return
	}
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		if nv := rewriteOneCookie(v, base); nv != "" {
			out = append(out, nv)
		}
	}
	h.Del("Set-Cookie")
	for _, v := range out {
		h.Add("Set-Cookie", v)
	}
}

func rewriteOneCookie(c, base string) string {
	parts := strings.Split(c, ";")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" {
		return ""
	}
	kept := []string{strings.TrimSpace(parts[0])}
	for _, p := range parts[1:] {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		low := strings.ToLower(t)
		switch {
		case strings.HasPrefix(low, "domain="):
			continue
		case low == "secure", strings.HasPrefix(low, "samesite="):
			continue
		case strings.HasPrefix(low, "path="):
			pv := strings.TrimSpace(t[len("path="):])
			switch {
			case pv == "" || pv == "/":
				kept = append(kept, "Path="+base+"/")
			case strings.HasPrefix(pv, "/"):
				kept = append(kept, "Path="+base+pv)
			default:
				kept = append(kept, t)
			}
		default:
			kept = append(kept, t)
		}
	}
	return strings.Join(kept, "; ")
}

var headTagRe = regexp.MustCompile(`(?i)<head[^>]*>`)

// 根路径提示符：属性 href="/x"、src="/x"，CSS/JS 里的 url(/x)，以及
// 内联脚本里的 fetch("/x")、open("/x")。
var rootAbsoluteHints = []string{`="/`, `='/`, `url(/`, `url('/`, `url("/`, `src=/`, `href=/`, `("/`}

// rewriteHTML 插 <base> 兜住相对链接，再把根绝对路径补上前缀。
func rewriteHTML(body []byte, base string) []byte {
	insert := []byte(`<base href="` + base + `/">`)
	if loc := headTagRe.FindIndex(body); loc != nil {
		out := make([]byte, 0, len(body)+len(insert))
		out = append(out, body[:loc[1]]...)
		out = append(out, insert...)
		out = append(out, body[loc[1]:]...)
		body = out
	} else {
		body = append(insert, body...)
	}
	return prefixRootAbsolute(body, base)
}

func prefixRootAbsolute(body []byte, base string) []byte {
	already := strings.TrimPrefix(base, "/") // app/customIcon/p/3430
	var out bytes.Buffer
	out.Grow(len(body) + 64)
	for i := 0; i < len(body); {
		matched := ""
		for _, h := range rootAbsoluteHints {
			if bytes.HasPrefix(body[i:], []byte(h)) {
				matched = h
				break
			}
		}
		if matched == "" {
			out.WriteByte(body[i])
			i++
			continue
		}
		out.WriteString(matched)
		i += len(matched)
		// "//cdn.example.com/x" 这种协议相对地址指向别的 host，别套前缀
		if bytes.HasPrefix(body[i:], []byte("/")) {
			continue
		}
		// 已经带过前缀的就别再套一层
		if bytes.HasPrefix(body[i:], []byte(already)) {
			continue
		}
		// 提示符本身以 "/" 结尾（也就是原来那个根斜杠），这里补回前缀 + 分隔斜杠，
		// 否则会把 "/img/a.png" 拼成 ".../3430img/a.png"
		out.WriteString(already)
		out.WriteByte('/')
	}
	return out.Bytes()
}
