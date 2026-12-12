package main

// 门户层（第一层）
//
// 未授权访问 / 时不再直接把管理界面丢给用户，而是给一个图标门户：
// 网格展示所有图标，点一下直达目标应用；右上角「管理」才进第二层。
//
// 第二层就是原来的 SPA（index.cgi + dist/index.html），靠 cookie 区分：
//
//	GET  /                 未授权 -> 门户页；已授权 -> CGI（管理界面）
//	GET  /api/icons        未授权放行（门户页要读列表，只读）
//	GET  /p/<port>/...     未授权放行（图标点击走这里）
//	其它路径                未授权一律拦下，避免绕过门户直接摸写接口
//
// 密码不存在配置里，也不预置默认值：第一次点「管理」时设置，哈希与
// 会话密钥写在 <datadir>/portal.json（升级覆盖 app 目录不会丢）。

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	portalCookieName = "customicon_admin"
	portalFileName   = "portal.json"
	portalSessionTTL = 12 * time.Hour
	portalIter       = 60000
	portalMinPwd     = 6
	portalMaxFail    = 5
	portalFailWindow = 60 * time.Second
)

type portalAccount struct {
	Version int    `json:"v"`
	Salt    string `json:"salt"`
	Hash    string `json:"hash"`
	Iter    int    `json:"iter"`
	Key     string `json:"key"` // 会话签名密钥，独立于密码
	SetAt   int64  `json:"set_at"`
}

type failRec struct {
	at    time.Time
	count int
}

type portal struct {
	mu     sync.Mutex
	dir    string // 存 portal.json 的目录
	acc    *portalAccount
	fails  map[string]*failRec
	prefix string
}

func newPortal(dir, prefix string) *portal {
	p := &portal{dir: dir, prefix: prefix, fails: map[string]*failRec{}}
	p.load()
	return p
}

func (p *portal) path() string { return filepath.Join(p.dir, portalFileName) }

func (p *portal) load() {
	b, err := os.ReadFile(p.path())
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("读取 %s 失败（按未设置密码处理）: %v", p.path(), err)
		}
		return
	}
	var acc portalAccount
	if err := json.Unmarshal(b, &acc); err != nil {
		log.Printf("%s 内容损坏（按未设置密码处理，可删掉重设）: %v", p.path(), err)
		return
	}
	if acc.Salt == "" || acc.Hash == "" || acc.Key == "" {
		log.Printf("%s 字段不全（按未设置密码处理，可删掉重设）", p.path())
		return
	}
	if acc.Iter <= 0 {
		acc.Iter = portalIter
	}
	p.acc = &acc
}

func (p *portal) configured() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.acc != nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// rand 失败是系统级问题，退化成时间戳也能跑，但要留痕
		log.Printf("crypto/rand 不可用，密码派生改用时序熵: %v", err)
		now := time.Now().UnixNano()
		for i := range b {
			b[i] = byte(now >> (uint(i%8) * 8))
		}
	}
	return hex.EncodeToString(b)
}

// derive 用 sha256 反复迭代做密钥派生，不引额外依赖。
func derive(pw string, salt []byte, iter int) []byte {
	sum := sha256.Sum256(append(append([]byte{}, salt...), []byte(pw)...))
	out := sum[:]
	for i := 1; i < iter; i++ {
		next := sha256.Sum256(out)
		out = next[:]
	}
	return out
}

func (p *portal) setPassword(pw string) error {
	if len([]rune(pw)) < portalMinPwd {
		return fmt.Errorf("密码至少 %d 位", portalMinPwd)
	}
	salt := randomHex(16)
	sb, _ := hex.DecodeString(salt)
	acc := &portalAccount{
		Version: 1,
		Salt:    salt,
		Hash:    hex.EncodeToString(derive(pw, sb, portalIter)),
		Iter:    portalIter,
		Key:     randomHex(32),
		SetAt:   time.Now().Unix(),
	}
	b, err := json.MarshalIndent(acc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return err
	}
	tmp := p.path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.path()); err != nil {
		return err
	}
	p.mu.Lock()
	p.acc = acc
	p.fails = map[string]*failRec{}
	p.mu.Unlock()
	log.Printf("管理密码已设置（%s）", p.path())
	return nil
}

func (p *portal) verify(pw string) bool {
	p.mu.Lock()
	acc := p.acc
	p.mu.Unlock()
	if acc == nil {
		return false
	}
	sb, err := hex.DecodeString(acc.Salt)
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(acc.Hash)
	if err != nil {
		return false
	}
	got := derive(pw, sb, acc.Iter)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// ---- 会话

func (p *portal) sign(payload string) string {
	p.mu.Lock()
	acc := p.acc
	p.mu.Unlock()
	if acc == nil {
		return ""
	}
	key, err := hex.DecodeString(acc.Key)
	if err != nil {
		return ""
	}
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return hex.EncodeToString(m.Sum(nil))
}

func (p *portal) newCookieValue() string {
	exp := time.Now().Add(portalSessionTTL).Unix()
	payload := strconv.FormatInt(exp, 10)
	sig := p.sign(payload)
	if sig == "" {
		return ""
	}
	return payload + "." + sig
}

func (p *portal) authed(r *http.Request) bool {
	c, err := r.Cookie(portalCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	want := p.sign(parts[0])
	return want != "" && hmac.Equal([]byte(want), []byte(parts[1]))
}

func (p *portal) setCookie(w http.ResponseWriter, r *http.Request, val string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     portalCookieName,
		Value:    val,
		Path:     p.prefix,
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
	})
}

// ---- 限流

func (p *portal) tooManyFails(ip string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec := p.fails[ip]
	if rec == nil {
		return false
	}
	if time.Since(rec.at) > portalFailWindow {
		delete(p.fails, ip)
		return false
	}
	return rec.count >= portalMaxFail
}

func (p *portal) noteFail(ip string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec := p.fails[ip]
	if rec == nil || time.Since(rec.at) > portalFailWindow {
		p.fails[ip] = &failRec{at: time.Now(), count: 1}
		return
	}
	rec.count++
}

func (p *portal) clearFails(ip string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.fails, ip)
}

func clientIP(r *http.Request) string {
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		return strings.TrimSpace(strings.Split(v, ",")[0])
	}
	if v := r.Header.Get("X-Real-IP"); v != "" {
		return strings.TrimSpace(v)
	}
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		return host[:i]
	}
	return host
}

// ---- HTTP

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// servePortalAPI 处理 /__portal/* 下的登录、登出、设置密码与状态查询。
func (g *gateway) servePortalAPI(w http.ResponseWriter, r *http.Request, pathInfo string) {
	p := g.portal
	action := strings.TrimPrefix(pathInfo, "/__portal")
	action = strings.Trim(action, "/")
	ip := clientIP(r)

	switch action {
	case "state":
		writeJSON(w, http.StatusOK, map[string]any{
			"configured": p.configured(),
			"authed":     p.authed(r),
			"version":    appVersion(),
			"min_password": portalMinPwd,
		})
		return
	case "diag":
		if !p.authed(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "需要先登录管理密码"})
			return
		}
		g.serveDiag(w, r)
		return
	case "restore":
		if !p.authed(r) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "需要先登录管理密码"})
			return
		}
		g.serveRestore(w, r)
		return
	case "login":
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "需要 POST"})
			return
		}
		if p.tooManyFails(ip) {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "尝试次数过多，请一分钟后再试"})
			return
		}
		if !p.configured() {
			writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "还没有设置管理密码"})
			return
		}
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式不对"})
			return
		}
		if !p.verify(body.Password) {
			p.noteFail(ip)
			log.Printf("管理登录失败（%s）", ip)
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "密码不对"})
			return
		}
		p.clearFails(ip)
		p.setCookie(w, r, p.newCookieValue(), int(portalSessionTTL.Seconds()))
		log.Printf("管理登录成功（%s）", ip)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case "logout":
		p.setCookie(w, r, "", -1)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	case "password":
		// 首次设置：未设置过即可直接设；改密码：必须已登录且旧密码正确
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "需要 POST"})
			return
		}
		var body struct {
			Old      string `json:"old"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "请求格式不对"})
			return
		}
		if p.configured() {
			if !p.authed(r) {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "请先登录"})
				return
			}
			if !p.verify(body.Old) {
				p.noteFail(ip)
				writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "原密码不对"})
				return
			}
		}
		if err := p.setPassword(body.Password); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		// 设完直接登录，省一次输入
		p.setCookie(w, r, p.newCookieValue(), int(portalSessionTTL.Seconds()))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "未知操作"})
	}
}

// servePortalPage 输出第一层门户页（单文件，无外部资源）。
func (g *gateway) servePortalPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "gateway: 门户页只支持 GET", http.StatusMethodNotAllowed)
		return
	}
	body := strings.ReplaceAll(portalPageHTML, "__PREFIX__", g.cfg.Prefix)
	body = strings.ReplaceAll(body, "__VERSION__", appVersion())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(body))
}

// portalAllows 是未授权状态下允许直通 CGI 的路径白名单：
// 只读的图标列表（门户页要用）、图标点击（走 /p/ 代理）、favicon。
func portalAllows(pathInfo, method string) bool {
	switch {
	case strings.HasPrefix(pathInfo, "/p/"):
		return true
	case pathInfo == "/favicon.ico":
		return true
	case method == http.MethodGet && (pathInfo == "/api/icons" || strings.HasPrefix(pathInfo, "/api/icons")):
		return true
	}
	return false
}

const portalPageHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<title>应用入口</title>
<style>
:root{
  --bg:#f5f6f8; --card:#fff; --fg:#1f2328; --muted:#6b7280; --line:#e5e7eb;
  --accent:#2f6fed; --accent-fg:#fff; --shadow:0 1px 2px rgba(16,24,40,.06),0 1px 3px rgba(16,24,40,.1);
}
@media (prefers-color-scheme: dark){
  :root{ --bg:#16181d; --card:#1f2228; --fg:#e6e8eb; --muted:#9aa1ab; --line:#2c3038;
    --accent:#4c8dff; --shadow:0 1px 2px rgba(0,0,0,.4); }
}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);
  font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;
  min-height:100vh;min-height:100dvh;display:flex;flex-direction:column;
  /* 顶部不吃 safe-area：刘海机型上会凭空多出 40+px 空白，浏览器地址栏已经在刘海下方了 */
  padding:0 env(safe-area-inset-right) env(safe-area-inset-bottom) env(safe-area-inset-left)}
header{display:flex;align-items:center;gap:10px;padding:20px 20px 8px;max-width:1100px;width:100%;
  margin:0 auto;flex:0 0 auto}
.brand{flex:1;min-width:120px}
h1{font-size:18px;font-weight:650;margin:0;letter-spacing:.2px}
.count{display:block;font-size:12px;font-weight:400;color:var(--muted);margin-top:3px}
button{font:inherit;cursor:pointer;border:0;border-radius:9px;padding:8px 14px;
  background:var(--accent);color:var(--accent-fg);transition:filter .15s}
button:hover{filter:brightness(1.06)}
button:focus-visible,a:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
button.ghost{background:transparent;color:var(--muted);border:1px solid var(--line)}
button.ghost:hover{color:var(--fg)}
.search{position:relative;display:flex;align-items:center;max-width:1100px;width:100%;
  margin:0 auto;padding:6px 20px 12px;flex:0 0 auto}
.search[hidden]{display:none}
.search svg{position:absolute;left:33px;width:15px;height:15px;color:var(--muted);pointer-events:none}
.search input{flex:1;max-width:320px;padding:9px 12px 9px 34px;font:inherit;border-radius:10px;
  border:1px solid var(--line);background:var(--card);color:var(--fg);outline:none;
  transition:border-color .15s,box-shadow .15s}
.search input:focus{border-color:var(--accent);box-shadow:0 0 0 3px rgba(47,111,237,.16)}
.search input::placeholder{color:var(--muted)}
main{max-width:1100px;width:100%;margin:0 auto;padding:4px 20px 40px;flex:1 0 auto}
.grid{display:grid;gap:14px;grid-template-columns:repeat(auto-fill,minmax(148px,1fr))}
a.tile{display:flex;flex-direction:column;align-items:center;gap:10px;padding:18px 12px;
  background:var(--card);border:1px solid var(--line);border-radius:16px;color:inherit;
  text-decoration:none;box-shadow:var(--shadow);
  transition:transform .15s,border-color .15s,box-shadow .15s}
a.tile:hover{transform:translateY(-2px);border-color:var(--accent);
  box-shadow:0 6px 18px rgba(16,24,40,.10)}
a.tile:active{transform:none}
a.tile[hidden]{display:none}
a.tile img{width:56px;height:56px;object-fit:contain;border-radius:12px;background:transparent;
  transition:transform .15s}
a.tile:hover img{transform:scale(1.06)}
a.tile .ph{width:56px;height:56px;border-radius:12px;background:var(--line);
  display:flex;align-items:center;justify-content:center;font-size:22px;font-weight:600;color:var(--muted)}
a.tile span{font-size:13px;text-align:center;line-height:1.35;word-break:break-word;
  display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.empty{padding:56px 0;text-align:center;color:var(--muted)}
.empty svg{width:40px;height:40px;opacity:.45;margin-bottom:10px}
.empty p{margin:4px 0;font-size:14px}
.empty p.hint{font-size:13px;opacity:.8}
footer{max-width:1100px;width:100%;margin:0 auto;padding:0 20px 28px;color:var(--muted);font-size:12px;
  text-align:center;flex:0 0 auto}
footer a{color:inherit}
   footer .ver{opacity:.75;font-variant-numeric:tabular-nums}
dialog{border:0;border-radius:16px;padding:22px;width:min(360px,calc(100vw - 40px));
  background:var(--card);color:var(--fg);box-shadow:0 12px 40px rgba(0,0,0,.3)}
dialog::backdrop{background:rgba(0,0,0,.45)}
dialog h2{margin:0 0 4px;font-size:16px}
dialog p.tip{margin:0 0 14px;color:var(--muted);font-size:13px}
dialog input{width:100%;padding:10px 12px;font:inherit;border-radius:9px;
  border:1px solid var(--line);background:var(--bg);color:var(--fg);margin-bottom:10px}
dialog input:focus{outline:none;border-color:var(--accent);box-shadow:0 0 0 3px rgba(47,111,237,.16)}
dialog .row{display:flex;gap:10px;justify-content:flex-end;margin-top:6px}
.err{color:#d93a3a;font-size:13px;min-height:18px;margin:2px 0 8px}
@media (max-width:420px){
  header{padding:13px 16px 4px}
  .search{padding:4px 16px 10px}
  .search svg{left:29px}
  main{padding:2px 16px 32px}
  footer{padding:0 16px 24px}
  .grid{grid-template-columns:repeat(auto-fill,minmax(104px,1fr));gap:10px}
  a.tile{padding:14px 8px;border-radius:14px;gap:8px}
  a.tile img,a.tile .ph{width:44px;height:44px;border-radius:10px;font-size:19px}
  a.tile span{font-size:12px}
}
@media (prefers-reduced-motion:reduce){*{transition:none!important;animation:none!important}}
</style>
</head>
<body>
<header>
  <div class="brand">
    <h1>应用入口</h1>
    <span class="count" id="count"></span>
  </div>
  <button id="btnExtra" class="ghost" hidden></button>
  <button id="btnAdmin">管理</button>
</header>
<div class="search" id="search" hidden>
  <svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="7" fill="none" stroke="currentColor" stroke-width="2"/><path d="M16.5 16.5L21 21" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>
  <input id="q" type="search" placeholder="搜索图标" aria-label="搜索图标" autocomplete="off">
</div>
<main>
  <div id="grid" class="grid"></div>
  <div id="empty" class="empty" hidden>
    <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3.5" y="3.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/><rect x="13.5" y="3.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/><rect x="3.5" y="13.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/><rect x="13.5" y="13.5" width="7" height="7" rx="2" fill="none" stroke="currentColor" stroke-width="1.8"/></svg>
    <p id="emptyMain">还没有添加任何图标</p>
    <p class="hint" id="emptyHint">进入「管理」新增后，这里会列出来</p>
  </div>
</main>
<footer><a href="https://github.com/HKMV/fnos-custom-app" target="_blank" rel="noreferrer">HKMV/fnos-custom-app</a> · 基于 <a href="https://github.com/FNOSP/App.Bin.customIcon" target="_blank" rel="noreferrer">FNOSP/App.Bin.customIcon</a> 优化 · <span class="ver">v__VERSION__</span></footer>

<dialog id="dlg">
  <h2 id="dlgTitle">进入管理</h2>
  <p class="tip" id="dlgTip">输入管理密码</p>
  <form method="dialog" id="dlgForm">
    <input id="pwOld" type="password" placeholder="原密码" autocomplete="current-password" hidden>
    <input id="pw1" type="password" placeholder="密码" autocomplete="current-password">
    <input id="pw2" type="password" placeholder="再输一次" autocomplete="new-password" hidden>
    <div class="err" id="dlgErr"></div>
    <div class="row">
      <button type="button" class="ghost" id="dlgCancel">取消</button>
      <button type="submit" id="dlgOk">确定</button>
    </div>
  </form>
</dialog>

<script>(function(){
var P="__PREFIX__";
var state={configured:false,authed:false,min:6};
var dlg=document.getElementById("dlg"),dlgForm=document.getElementById("dlgForm");
var dlgTitle=document.getElementById("dlgTitle"),dlgTip=document.getElementById("dlgTip"),dlgErr=document.getElementById("dlgErr");
var pw1=document.getElementById("pw1"),pw2=document.getElementById("pw2"),pwOld=document.getElementById("pwOld");
var btnAdmin=document.getElementById("btnAdmin"),btnExtra=document.getElementById("btnExtra");
var mode="login";
var q=document.getElementById("q");
var searchBox=document.getElementById("search");
var countEl=document.getElementById("count");

// 图标全部一次性拉回前端过滤：图标多时顶部才出搜索框
function applyFilter(){
  var v=String((q&&q.value)||"").trim().toLowerCase();
  var tiles=document.querySelectorAll("#grid .tile");
  var shown=0;
  for(var i=0;i<tiles.length;i++){
    var hit=!v||String(tiles[i].getAttribute("data-name")||"").indexOf(v)>=0;
    tiles[i].hidden=!hit;
    if(hit)shown++;
  }
  document.getElementById("empty").hidden=shown>0;
  document.getElementById("emptyMain").textContent=v?"没有匹配的图标":"还没有添加任何图标";
  document.getElementById("emptyHint").textContent=v?"换个关键词试试":"进入「管理」新增后，这里会列出来";
}
if(q)q.addEventListener("input",applyFilter);

function isLan(){
  var h=location.hostname;
  return /^10\./.test(h)||/^192\.168\./.test(h)||/^172\.(1[6-9]|2[0-9]|3[01])\./.test(h)
    ||h==="127.0.0.1"||h==="localhost"||/\.local$/i.test(h)||/^\[?::1\]?$/.test(h);
}
function parseUrl(raw){
  var t=String(raw||"").trim();
  var m=t.match(/^https?:\/\/[^\/:]+:(\d+)(\/.*)?$/);
  if(m)return{port:m[1],path:m[2]||"/"};
  m=t.match(/^:?\/{0,2}.*\/p\/(\d+)(\/.*)?$/);
  if(m)return{port:m[1],path:m[2]||"/"};
  return null;
}
function target(row){
  var raw=String(row.url||"").trim();
  var p=parseUrl(raw);
  if(p){
    if(isLan())return location.protocol+"//"+location.hostname+":"+p.port+p.path;
    return location.origin+P+"/p/"+p.port+p.path;
  }
  if(/^https?:\/\//i.test(raw))return raw;
  if(row.full_url){
    try{return new URL(row.full_url,location.origin).href}catch(e){return ""}
  }
  return "";
}
function showErr(msg){dlgErr.textContent=msg||""}

function openDialog(m){
  mode=m;showErr("");
  pw1.value="";pw2.value="";pwOld.value="";
  if(m==="login"){
    dlgTitle.textContent="进入管理";dlgTip.textContent="输入管理密码";
    pwOld.hidden=true;pw2.hidden=true;pw1.placeholder="密码";pw1.autocomplete="current-password";
  }else if(m==="setup"){
    dlgTitle.textContent="设置管理密码";dlgTip.textContent="第一次进入，请先设置一个管理密码（至少 "+state.min+" 位）";
    pwOld.hidden=true;pw2.hidden=false;pw1.placeholder="新密码";pw1.autocomplete="new-password";
  }else if(m==="change"){
    dlgTitle.textContent="修改管理密码";dlgTip.textContent="需要先验证原密码";
    pwOld.hidden=false;pw2.hidden=false;pw1.placeholder="新密码";pw1.autocomplete="new-password";
  }
  if(typeof dlg.showModal==="function")dlg.showModal();else dlg.setAttribute("open","");
  setTimeout(function(){ (m==="change"?pwOld:pw1).focus() },50);
}
function closeDialog(){ if(dlg.open)dlg.close(); else dlg.removeAttribute("open") }

function enterAdmin(){
  // 首页永远是门户层，管理界面挂在 ?admin=1 上
  location.href=P+"/?admin=1";
}

function post(url,body){
  return fetch(P+url,{method:"POST",credentials:"same-origin",
    headers:{"Content-Type":"application/json"},body:JSON.stringify(body||{})})
    .then(function(r){return r.json().catch(function(){return{ok:false,error:"HTTP "+r.status}})});
}

dlgForm.addEventListener("submit",function(e){
  e.preventDefault();
  var ok=document.getElementById("dlgOk");ok.disabled=true;
  var done=function(){ok.disabled=false};
  if(mode==="login"){
    post("/__portal/login",{password:pw1.value}).then(function(j){
      done();
      if(j.ok){closeDialog();enterAdmin()}else{showErr(j.error||"登录失败")}
    }).catch(function(){done();showErr("网络错误")});
    return;
  }
  if(pw2.value!==pw1.value){done();showErr("两次输入不一致");return}
  if(String(pw1.value).length<state.min){done();showErr("密码至少 "+state.min+" 位");return}
  var payload=mode==="change"?{old:pwOld.value,password:pw1.value}:{password:pw1.value};
  post("/__portal/password",payload).then(function(j){
    done();
    if(j.ok){closeDialog();enterAdmin()}else{showErr(j.error||"保存失败")}
  }).catch(function(){done();showErr("网络错误")});
});

document.getElementById("dlgCancel").addEventListener("click",closeDialog);

btnAdmin.addEventListener("click",function(){
  if(state.authed){enterAdmin();return}
  openDialog(state.configured?"login":"setup");
});
btnExtra.addEventListener("click",function(){
  if(state.authed)openDialog("change");
});

function render(rows){
  var grid=document.getElementById("grid"),empty=document.getElementById("empty");
  grid.textContent="";
  var shown=0;
  rows.forEach(function(r){
    if(!r||!r.title)return;
    if(String(r.if_admin)==="t"&&!state.authed)return; // 管理员专属图标不对未登录者展示
    var href=target(r);
    if(!href)return;
    var a=document.createElement("a");
    a.className="tile";a.href=href;a.title=href;
    a.setAttribute("data-name",String(r.title).toLowerCase());
    // 和管理列表的「打开」一样：在当前页打开，不再开新标签；
    // 中继打开时网关会往目标页面注入一个悬浮的「返回程序列表」。
    a.rel="noreferrer";
    var img=null;
    var src=r.iconBase64||r.icon||"";
    if(src){
      img=document.createElement("img");
      img.src=src;img.alt="";img.loading="lazy";
      img.onerror=function(){img.replaceWith(placeholder(r.title))};
    }else{
      img=placeholder(r.title);
    }
    a.appendChild(img);
    var s=document.createElement("span");s.textContent=r.title;a.appendChild(s);
    grid.appendChild(a);shown++;
  });
  empty.hidden=shown>0;
  countEl.textContent=shown?shown+" 个图标":"";
  if(searchBox)searchBox.hidden=rows.length<9;
  applyFilter();
}
function placeholder(title){
  var d=document.createElement("div");d.className="ph";
  d.textContent=String(title||"?").trim().charAt(0).toUpperCase();
  return d;
}

function loadState(){
  return fetch(P+"/__portal/state",{credentials:"same-origin"})
    .then(function(r){return r.json()})
    .then(function(j){
      state.configured=!!j.configured;state.authed=!!j.authed;state.min=j.min_password||6;
      if(state.authed){
        btnAdmin.textContent="进入管理";
        btnExtra.textContent="改密码";btnExtra.hidden=false;
      }else{
        btnAdmin.textContent="管理";btnExtra.hidden=true;
      }
    })
    .catch(function(){});
}

loadState()
  .then(function(){return fetch(P+"/api/icons?page=1&pageSize=500",{credentials:"same-origin"})})
  .then(function(r){return r.json()})
  .then(function(j){render((j&&j.data)||[])})
  .catch(function(){
    document.getElementById("empty").hidden=false;
    countEl.textContent="";
    document.getElementById("emptyMain").textContent="读取图标列表失败";
    document.getElementById("emptyHint").textContent="稍后重试，或进「管理」查看服务状态";
  });
})();</script>
</body>
</html>
`
