package proxy

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/HKMV/fnos-custom-app/internal/config"
	"github.com/HKMV/fnos-custom-app/internal/portal"
)

// Proxy 持有转发相关的配置。一个进程一个实例，并发安全。
type Proxy struct {
	cfg config.Config
}

// New 建一个转发器。
func New(cfg config.Config) *Proxy { return &Proxy{cfg: cfg} }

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

// HasDotDot 判断路径里有没有 .. 穿越。
func HasDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

type proxyTarget struct {
	Port int
	Rest string // 始终以 / 开头
}

// IsProxyPath ??????? /p/<??>/ ?????
func IsProxyPath(pathInfo string) bool {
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

func (p *Proxy) proxyBase(port int) string {
	return strings.TrimSuffix(p.cfg.Prefix, "/") + proxyPathPrefix + strconv.Itoa(port)
}

func (p *Proxy) Serve(w http.ResponseWriter, r *http.Request, pathInfo string) {
	tgt, err := parseProxyPath(pathInfo)
	if err != nil {
		http.Error(w, "gateway proxy: "+err.Error(), http.StatusBadRequest)
		return
	}

	base := p.proxyBase(tgt.Port)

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

	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = upstream
			pr.Out.URL.Path = tgt.Rest
			pr.Out.URL.RawPath = ""
			// 保留原始 Host：不少面板据此拼绝对地址，改成 127.0.0.1 反而更糟
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			// 关键：不能让上游压缩。ReverseProxy 会原样转达浏览器的 Accept-Encoding，
			// 上游回 gzip/br 之后，下面的字节级路径重写跑在压缩流上等于什么也没改。
			// 删掉它，transport 才会自己加 gzip 并透明解压，拿到的永远是明文。
			pr.Out.Header.Del("Accept-Encoding")
			pr.Out.Header.Set("X-Forwarded-Prefix", base)
		},
		ModifyResponse: func(resp *http.Response) error {
			rewriteLocation(resp.Header, base, tgt.Port, r.Host)
			rewriteCookies(resp.Header, base)
			// 被代理的面板常带一份只允许自己 origin 的 CSP，套在我们的前缀下会被拦
			resp.Header.Del("Content-Security-Policy")
			resp.Header.Del("Content-Security-Policy-Report-Only")

			rewriteHTMLType, rewriteCSSType := rewriteTarget(resp.Header.Get("Content-Type"))
			// 页面里的 shim 管不到 Worker/Service Worker 脚本内部，也管不到动态 import 出来的模块。
			// 浏览器请求 Worker 脚本时 Sec-Fetch-Dest 并不可靠（实测拿不到 worker），
			// 所以对经过代理的 JS 响应一律前置同一套前缀函数，脚本里第一件事就把地址补全。
			jsScript := isScriptType(resp.Header.Get("Content-Type"))
			if !rewriteHTMLType && !rewriteCSSType && !jsScript {
				return nil
			}
			body, decoded, err := decodeBody(resp)
			if err != nil {
				log.Printf("反向代理 127.0.0.1:%d 响应体读取失败，原样透传: %v", tgt.Port, err)
				return nil
			}
			if !decoded {
				// br/zstd 之类解不开的编码：原样退回，宁可没重写也不要把内容弄坏
				resp.Body = io.NopCloser(bytes.NewReader(body))
				resp.ContentLength = int64(len(body))
				return nil
			}
			if len(body) > proxyMaxBody {
				log.Printf("反向代理 127.0.0.1:%d 的响应超过 %d 字节，原样透传", tgt.Port, proxyMaxBody)
				resp.Body = io.NopCloser(bytes.NewReader(body))
				resp.ContentLength = int64(len(body))
				resp.Header.Del("Content-Encoding")
				resp.Header.Del("ETag")
				return nil
			}
			out := body
			switch {
			case rewriteHTMLType:
				out = rewriteHTML(body, base)
				// 从门户点开的程序，页面里要有一个回门户的入口
				out = portal.InjectBack(out, strings.TrimSuffix(p.cfg.Prefix, "/")+"/")
			case rewriteCSSType:
				out = prefixRootAbsolute(body, base)
			case jsScript:
				out = injectShimScript(body, base)
			}
			resp.Body = io.NopCloser(bytes.NewReader(out))
			resp.ContentLength = int64(len(out))
			resp.Header.Del("Content-Length")
			resp.Header.Del("Content-Encoding")
			// 内容变了，上游 ETag 必须失效，否则浏览器拿到改写前的缓存副本
			resp.Header.Del("ETag")
			resp.Header.Del("Last-Modified")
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
	rp.ServeHTTP(w, r)
}

// rewriteTarget：只有 HTML 和 CSS 需要改路径。JS/JSON/字体/图片原样透传
// （JS 里的绝对路径由注入的运行期 shim 兜）。
func rewriteTarget(contentType string) (html, css bool) {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "text/html") || strings.Contains(ct, "application/xhtml+xml"),
		strings.Contains(ct, "text/css")
}

// isScriptType：只认真正的 JS 响应，避免把 JSON/HTML 当脚本注入。
func isScriptType(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.Contains(ct, "javascript") || strings.Contains(ct, "ecmascript")
}

// injectShimScript：把页面 shim 去掉 <script> 外壳后前置到 JS 脚本里。
// worker 里没有 document，shim 里 DOM 部分靠 typeof 守卫自动跳过。
func injectShimScript(body []byte, base string) []byte {
	js := proxyShim(base)
	js = strings.TrimPrefix(js, "<script>")
	js = strings.TrimSuffix(js, "</script>")
	out := make([]byte, 0, len(js)+len(body)+2)
	out = append(out, js...)
	out = append(out, '\n')
	return append(out, body...)
}

// decodeBody 读出响应体并尽量解压。decoded=false 表示这是不认识的压缩编码，
// 调用方必须原样退回，不能拿压缩字节去做字符串替换。
func decodeBody(resp *http.Response) (body []byte, decoded bool, err error) {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, proxyMaxBody+1))
	_ = resp.Body.Close()
	if err != nil {
		return nil, false, err
	}
	switch strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))) {
	case "", "identity":
		return raw, true, nil
	case "gzip", "x-gzip":
		zr, zerr := gzip.NewReader(bytes.NewReader(raw))
		if zerr != nil {
			return raw, false, nil
		}
		defer zr.Close()
		out, rerr := io.ReadAll(zr)
		if rerr != nil {
			return raw, false, nil
		}
		return out, true, nil
	case "deflate":
		fr := flate.NewReader(bytes.NewReader(raw))
		defer fr.Close()
		out, rerr := io.ReadAll(fr)
		if rerr != nil {
			return raw, false, nil
		}
		return out, true, nil
	default:
		return raw, false, nil
	}
}

// rewriteLocation：把上游的跳转补上我们的前缀。
//
//	相对路径            -> base + 原路径
//	指向自己端口的绝对地址 -> base + 路径（否则浏览器会跳去 内网IP:端口）
//	指向别的 host 的      -> 不动
func rewriteLocation(h http.Header, base string, port int, inHost string) {
	loc := h.Get("Location")
	if loc == "" {
		return
	}
	if strings.HasPrefix(loc, "//") {
		return // 协议相对地址，指向别的 host，别碰
	}
	if loc == base || strings.HasPrefix(loc, base+"/") {
		return
	}
	if strings.HasPrefix(loc, "/") {
		h.Set("Location", base+loc)
		return
	}
	u, err := url.Parse(loc)
	if err != nil || u.Host == "" {
		return // 相对跳转由 <base> 兜住
	}
	// 端口必须是目标端口：面板常把自己监听端口写进绝对地址，别的端口说明是别的服务，别动
	uPort := u.Port()
	if uPort == "" {
		if strings.EqualFold(u.Scheme, "https") {
			uPort = "443"
		} else {
			uPort = "80"
		}
	}
	if uPort != strconv.Itoa(port) {
		return
	}
	host := u.Hostname()
	myHost := inHost
	if i := strings.LastIndexByte(myHost, ':'); i >= 0 && !strings.HasSuffix(myHost, "]") {
		myHost = myHost[:i]
	}
	if host != "127.0.0.1" && host != "localhost" && host != "0.0.0.0" && !strings.EqualFold(host, myHost) {
		return
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	nl := base + p
	if u.RawQuery != "" {
		nl += "?" + u.RawQuery
	}
	h.Set("Location", nl)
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

// 根路径提示符，逐个对应真实写法：
//
//	="/  '/  -> HTML 属性 href="/x"、src='/x'，CSS @import "/x"
//	( ` /      -> JS 模板字符串 fetch(`/x`)
//	( /        -> CSS url(/x)、JS 里 fetch(/x) 这种不带引号的调用
//	=/        -> 无引号属性 src=/x
//
// 注意第三个和第四个只差一个字符，写错就会漏掉整类资源（CSS url 全 404）。
var rootAbsoluteHints = []string{
	`"/`, `'/`,
	"(" + "`" + "/",
	"(" + "/",
	`=/`,
}

// rewriteHTML 先把正文里的根绝对路径补上前缀，再注入 <base> 和运行期 shim。
// 顺序不能反：注入的 <base>/<shim> 本身含 "/…"，先注入就会被再套一层前缀。
func rewriteHTML(body []byte, base string) []byte {
	body = prefixRootAbsolute(body, base)
	insert := []byte(`<base href="` + base + `/">` + proxyShim(base))
	if loc := headTagRe.FindIndex(body); loc != nil {
		out := make([]byte, 0, len(body)+len(insert))
		out = append(out, body[:loc[1]]...)
		out = append(out, insert...)
		out = append(out, body[loc[1]:]...)
		return out
	}
	return append(insert, body...)
}

// proxyShim 补上静态重写够不着的地方。三类：
//  1. JS 运行时拼出来的请求地址：fetch / XHR / WebSocket / EventSource / Worker
//  2. DOM 上运行时赋值的资源地址：img.src、srcset、懒加载 data-src
//     —— 面板里的图片常用 <img src="/api/proxy?u=外部地址">，不走 fetch，静态文本也可能够不到
//  3. Service Worker：它会按「站点根」注册并接管，套在中继前缀下只会缓存错内容，
//     这里直接让它注册失败（应用走自己的失败分支，比白屏或脏缓存好排查）
//
// 只改「以 / 开头、不是 //协议相对、也不已在前缀里」的地址，其余原样。
const proxyShimTemplate = `<script>(function(){
var G=typeof window!=="undefined"?window:self;
if(G.__ciShim)return;G.__ciShim=1;
var B=__BASE__;
var O=location.origin;
var W1="ws://"+location.host;
var W2="wss://"+location.host;
var ABS=[O,W1,W2,"//"+location.host];
function f(u){
  if(typeof u!=="string")return u;
  // 同源绝对地址：应用爱自己拼 location.origin + "/x" 或 "wss://" + location.host + "/ws"
  for(var i=0;i<ABS.length;i++){
    var p=ABS[i];
    if(u.indexOf(p)===0){
      var rest=u.slice(p.length);
      if(rest.charAt(0)!=="/")return u;
      if(rest===B||rest.indexOf(B+"/")===0)return u;
      return p+B+rest
    }
  }
  // 站内相对绝对路径
  if(u.charAt(0)!=="/"||u.charAt(1)==="/")return u;
  if(u===B||u.indexOf(B+"/")===0)return u;
  return B+u
}
try{
  var F=G.fetch;
  if(F)G.fetch=function(i,o){
    try{
      if(typeof i==="string")i=f(i);
      else if(i&&i.url){var r=f(i.url);if(r!==i.url)i=new Request(r,i)}
    }catch(e){}
    return F.call(this,i,o)
  }
}catch(e){}
try{
  var O=XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open=function(m,u){
    try{if(typeof u==="string")arguments[1]=f(u)}catch(e){}
    return O.apply(this,arguments)
  }
}catch(e){}
function wrapCtor(name,post){
  try{
    var C=G[name];
    if(!C)return;
    var N=function(a,b){var s=f(String(a));if(post)s=post(s);return new C(s,b)};
    N.prototype=C.prototype;
    G[name]=N
  }catch(e){}
}
wrapCtor("WebSocket",function(u){return u.replace(/^http/i,"ws")});
wrapCtor("EventSource",function(u){return u});
wrapCtor("Worker",function(u){return u});
wrapCtor("SharedWorker",function(u){return u});
try{
  if(navigator.serviceWorker&&navigator.serviceWorker.register){
    navigator.serviceWorker.register=function(){
      try{console.info("[customIcon] 中继前缀下已跳过 Service Worker 注册（它按站点根路径工作，会把资源缓存错）")}catch(e){}
      return Promise.reject(new Error("service worker disabled under relay prefix"))
    }
  }
}catch(e){}
if(typeof document!=="undefined"){
try{
  var ATTRS=["src","href","poster","data-src","data-original","data-url","action"];
  function fixAttr(el,a){
    var v;try{v=el.getAttribute&&el.getAttribute(a)}catch(e){return}
    if(v){var nv=f(v);if(nv!==v){try{el.setAttribute(a,nv)}catch(e){}}}
  }
  function fixSrcset(el){
    var v;try{v=el.getAttribute&&el.getAttribute("srcset")}catch(e){return}
    if(!v||v.indexOf("/")<0)return;
    var parts=v.split(","),out=[];
    for(var i=0;i<parts.length;i++){
      var p=parts[i].replace(/^\s+/,"");
      var sp=p.indexOf(" "),u=sp<0?p:p.slice(0,sp),d=sp<0?"":p.slice(sp);
      out.push(f(u)+d)
    }
    var nv=out.join(",");
    if(nv!==v){try{el.setAttribute("srcset",nv)}catch(e){}}
  }
  function scanOne(el){
    if(!el||el.nodeType!==1)return;
    for(var i=0;i<ATTRS.length;i++)fixAttr(el,ATTRS[i]);
    fixSrcset(el)
  }
  function scan(root){
    scanOne(root);
    if(!root.querySelectorAll)return;
    var l=root.querySelectorAll("[src],[href],[srcset],[poster],[data-src],[data-original],[data-url]");
    for(var i=0;i<l.length;i++)scanOne(l[i])
  }
  try{
    new MutationObserver(function(ms){
      for(var i=0;i<ms.length;i++){
        var m=ms[i];
        if(m.type==="attributes")scanOne(m.target);
        else{for(var j=0;j<m.addedNodes.length;j++)scan(m.addedNodes[j])}
      }
    }).observe(document.documentElement,{
      subtree:true,childList:true,attributes:true,
      attributeFilter:["src","href","srcset","poster","data-src","data-original","data-url"]
    })
  }catch(e){}
  if(document.readyState==="loading")document.addEventListener("DOMContentLoaded",function(){try{scan(document.documentElement)}catch(e){}});
  else{try{scan(document.documentElement)}catch(e){}}
}catch(e){}
document.addEventListener("click",function(e){
  var a=e.target;
  while(a&&a.tagName!=="A")a=a.parentNode;
  if(!a)return;
  var h=a.getAttribute("href");
  if(h)a.setAttribute("href",f(h))
},true);
}
})();</script>`

func proxyShim(base string) string {
	b, _ := json.Marshal(base) // 安全转义成 JSON 字面量
	return strings.Replace(proxyShimTemplate, "__BASE__", string(b), 1)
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
