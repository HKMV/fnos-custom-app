package portal

// 门户层（第一层）
//
// 未授权访问 / 时不再直接把管理界面丢给用户，而是给一个图标门户：
// 网格展示所有图标，点一下直达目标应用；右上角「管理」才进第二层。
//
// 第二层是管理界面（Vite 前端 + 网关原生图标接口），靠 cookie 区分：
//
//	GET  /                 门户页（?admin=1 且已授权时出管理界面）
//	GET  /admin/*          管理界面，未授权 -> 302 回门户
//	GET  /assets/*         前端静态资源，未授权放行（门户页自己要加载）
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
	PortalFileName   = "portal.json"
	SessionTTL       = 12 * time.Hour
	portalIter       = 60000
	MinPasswordLen   = 6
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

// Portal 是门户层：管理密码、会话 cookie、失败限流。
type Portal struct {
	mu     sync.Mutex
	dir    string // 存 portal.json 的目录
	webDir string // Vite 前端产物目录（portal.html 在这里）
	acc    *portalAccount
	fails  map[string]*failRec
	prefix string
}

func New(dir, prefix, webDir string) *Portal {
	p := &Portal{dir: dir, prefix: prefix, webDir: webDir, fails: map[string]*failRec{}}
	p.load()
	return p
}

func (p *Portal) Path() string { return filepath.Join(p.dir, PortalFileName) }

func (p *Portal) load() {
	b, err := os.ReadFile(p.Path())
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("读取 %s 失败（按未设置密码处理）: %v", p.Path(), err)
		}
		return
	}
	var acc portalAccount
	if err := json.Unmarshal(b, &acc); err != nil {
		log.Printf("%s 内容损坏（按未设置密码处理，可删掉重设）: %v", p.Path(), err)
		return
	}
	if acc.Salt == "" || acc.Hash == "" || acc.Key == "" {
		log.Printf("%s 字段不全（按未设置密码处理，可删掉重设）", p.Path())
		return
	}
	if acc.Iter <= 0 {
		acc.Iter = portalIter
	}
	p.acc = &acc
}

func (p *Portal) Configured() bool {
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

func (p *Portal) SetPassword(pw string) error {
	if len([]rune(pw)) < MinPasswordLen {
		return fmt.Errorf("密码至少 %d 位", MinPasswordLen)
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
	tmp := p.Path() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.Path()); err != nil {
		return err
	}
	p.mu.Lock()
	p.acc = acc
	p.fails = map[string]*failRec{}
	p.mu.Unlock()
	log.Printf("管理密码已设置（%s）", p.Path())
	return nil
}

func (p *Portal) Verify(pw string) bool {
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

func (p *Portal) sign(payload string) string {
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

func (p *Portal) NewCookieValue() string {
	exp := time.Now().Add(SessionTTL).Unix()
	payload := strconv.FormatInt(exp, 10)
	sig := p.sign(payload)
	if sig == "" {
		return ""
	}
	return payload + "." + sig
}

func (p *Portal) Authed(r *http.Request) bool {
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

func (p *Portal) SetCookie(w http.ResponseWriter, r *http.Request, val string, maxAge int) {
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

func (p *Portal) TooManyFails(ip string) bool {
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

func (p *Portal) NoteFail(ip string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec := p.fails[ip]
	if rec == nil || time.Since(rec.at) > portalFailWindow {
		p.fails[ip] = &failRec{at: time.Now(), count: 1}
		return
	}
	rec.count++
}

func (p *Portal) ClearFails(ip string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.fails, ip)
}

// PortalAllows 是未授权状态下允许直通的路径白名单：
// 门户页自己的前端资源（Vite 产物 /assets、favicon）、只读的图标列表（门户页要用）、
// 图标点击（走 /p/ 代理）。管理界面的页面与接口都不在里面。
func PortalAllows(pathInfo, method string) bool {
	switch {
	case strings.HasPrefix(pathInfo, "/p/"):
		return true
	case pathInfo == "/favicon.ico" || pathInfo == "/favicon.svg" || pathInfo == "/favicon.png":
		return true
	case strings.HasPrefix(pathInfo, "/assets/"):
		return method == http.MethodGet || method == http.MethodHead
	case strings.HasPrefix(pathInfo, "/images/"):
		// 图标文件（ui/images/*），门户未登录时也要能显示图标
		return method == http.MethodGet || method == http.MethodHead
	case method == http.MethodGet && (pathInfo == "/api/icons" || strings.HasPrefix(pathInfo, "/api/icons")):
		return true
	}
	return false
}
