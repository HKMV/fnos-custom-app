package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/HKMV/fnos-custom-app/internal/portal"
)

func newPortalGateway(t *testing.T) (*Server, string) {
	t.Helper()
	g := newTestGateway(t)
	dir := t.TempDir()
	g.portal = portal.New(dir, g.cfg.Prefix, g.cfg.WebDir)
	return g, dir
}

func do(t *testing.T, g *Server, method, target string, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var rd *strings.Reader
	if body == "" {
		rd = strings.NewReader("")
	} else {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, req)
	return rec
}

// 未授权时：门户页可见，管理界面与写接口都拿不到。
func TestPortalGateBeforeLogin(t *testing.T) {
	g, _ := newPortalGateway(t)
	base := g.cfg.Prefix

	rec := do(t, g, http.MethodGet, base+"/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("门户页应 200，得到 %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "PORTAL-ROOT") {
		t.Fatalf("未授权时 / 应该是门户页，实际正文：%s", first(body, 200))
	}
	if strings.Contains(body, "ADMIN-ROOT") {
		t.Fatal("未授权时不该把管理界面吐出去")
	}

	// 门户页自己的前端资源放行（未登录也要能加载 JS/CSS/favicon）
	rec = do(t, g, http.MethodGet, base+"/assets/app.js", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("未授权时 /assets/* 应放行，得到 %d", rec.Code)
	}

	// 管理界面（含深链）未授权一律导回门户
	for _, p := range []string{"/admin/", "/admin/add", "/admin/edit/1"} {
		rec = do(t, g, http.MethodGet, base+p, "")
		if rec.Code != http.StatusFound {
			t.Fatalf("未授权访问 %s 应 302，得到 %d", p, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != base+"/" {
			t.Fatalf("未授权访问 %s 应导回门户 %s/，得到 %q", p, base, loc)
		}
	}

	// 只读列表放行（门户页要读）
	rec = do(t, g, http.MethodGet, base+"/api/icons?page=1&pageSize=500", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("未授权时 /api/icons 应放行，得到 %d", rec.Code)
	}

	// 写接口拦住
	rec = do(t, g, http.MethodPost, base+"/api/delete", `{"id":1}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未授权时写接口应 401，得到 %d", rec.Code)
	}
	var j map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
		t.Fatalf("401 应该回 JSON：%s", rec.Body.String())
	}
	if j["ok"] != false {
		t.Fatalf("401 里 ok 应为 false：%v", j)
	}

	// 其它页面请求导回门户
	rec = do(t, g, http.MethodGet, base+"/some/page", "")
	if rec.Code != http.StatusFound {
		t.Fatalf("未授权访问内部页面应 302，得到 %d", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != base+"/" {
		t.Fatalf("应导回门户 %s/，得到 %q", base, loc)
	}

	// 图标点击（/p/ 代理）不拦
	rec = do(t, g, http.MethodGet, base+"/p/abc/", "")
	if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusFound {
		t.Fatalf("/p/ 不该被门户拦下，得到 %d", rec.Code)
	}
}

// 首次进入设置密码 -> 直接登录 -> 管理界面 -> 登出 -> 回到门户。
func TestPortalSetupLoginLogout(t *testing.T) {
	g, dir := newPortalGateway(t)
	base := g.cfg.Prefix

	if g.portal.Configured() {
		t.Fatal("初始状态不应已配置")
	}

	// 密码太短要被拒
	rec := do(t, g, http.MethodPost, base+"/__portal/password", `{"password":"123"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("短密码应 400，得到 %d", rec.Code)
	}

	rec = do(t, g, http.MethodPost, base+"/__portal/password", `{"password":"abcdef"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("设置密码应 200，得到 %d：%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("设置完应该直接下发会话 cookie")
	}

	// 密码文件落在数据目录，且只有本人可读
	fp := filepath.Join(dir, portal.PortalFileName)
	st, err := os.Stat(fp)
	if err != nil {
		t.Fatalf("密码文件没写出来：%v", err)
	}
	// 密码文件落在数据目录，且只有本人可读（Windows 不走 POSIX 权限位，跳过这项）
	if runtime.GOOS != "windows" {
		if mode := st.Mode().Perm(); mode != 0o600 {
			t.Fatalf("密码文件权限应为 0600，得到 %o", mode)
		}
	}
	raw, _ := os.ReadFile(fp)
	if strings.Contains(string(raw), "abcdef") {
		t.Fatal("密码不能明文落盘")
	}

	// 首页永远门户，登录了也一样
	rec = do(t, g, http.MethodGet, base+"/", "", cookies...)
	if rec.Code != http.StatusOK {
		t.Fatalf("已登录访问 / 应 200，得到 %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "PORTAL-ROOT") {
		t.Fatal("首页应始终是门户层")
	}

	// 管理界面挂在 /admin/* 上
	for _, p := range []string{"/admin/", "/admin/add", "/admin/edit/1"} {
		rec = do(t, g, http.MethodGet, base+p, "", cookies...)
		if rec.Code != http.StatusOK {
			t.Fatalf("已登录访问 %s 应 200，得到 %d", p, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "ADMIN-ROOT") {
			t.Fatalf("已登录访问 %s 应出管理界面", p)
		}
	}

	// 历史入口 ?admin=1 也认
	rec = do(t, g, http.MethodGet, base+"/?admin=1", "", cookies...)
	if rec.Code != http.StatusOK {
		t.Fatalf("已登录访问 ?admin=1 应 200，得到 %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "ADMIN-ROOT") {
		t.Fatal("?admin=1 应放行给管理界面，而不是门户")
	}

	// 未登录访问 ?admin=1 也要回门户
	rec = do(t, g, http.MethodGet, base+"/?admin=1", "")
	if !strings.Contains(rec.Body.String(), "PORTAL-ROOT") {
		t.Fatal("未登录访问 ?admin=1 应回到门户")
	}

	// 登出后回到门户
	rec = do(t, g, http.MethodPost, base+"/__portal/logout", `{}`, cookies...)
	if rec.Code != http.StatusOK {
		t.Fatalf("登出应 200，得到 %d", rec.Code)
	}
	rec = do(t, g, http.MethodGet, base+"/", "")
	if !strings.Contains(rec.Body.String(), "PORTAL-ROOT") {
		t.Fatal("登出后应回到门户页")
	}
}

// 密码校验与 cookie 防篡改。
func TestPortalPasswordAndCookie(t *testing.T) {
	g, _ := newPortalGateway(t)
	base := g.cfg.Prefix

	if rec := do(t, g, http.MethodPost, base+"/__portal/password", `{"password":"hunter2"}`); rec.Code != http.StatusOK {
		t.Fatalf("设置密码失败：%d", rec.Code)
	}

	rec := do(t, g, http.MethodPost, base+"/__portal/login", `{"password":"wrong"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("错误密码应 401，得到 %d", rec.Code)
	}

	rec = do(t, g, http.MethodPost, base+"/__portal/login", `{"password":"hunter2"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("正确密码应 200，得到 %d", rec.Code)
	}
	cs := rec.Result().Cookies()
	if len(cs) == 0 {
		t.Fatal("登录成功应下发 cookie")
	}

	// 改掉签名：必须失效
	bad := *cs[0]
	bad.Value = strings.Replace(bad.Value, cs[0].Value[:6], "ffffff", 1)
	rec = do(t, g, http.MethodGet, base+"/", "", &bad)
	if !strings.Contains(rec.Body.String(), "PORTAL-ROOT") {
		t.Fatal("签名被改的 cookie 不该放行")
	}

	// 有效期伪造（签名同时改）：也不该放行
	forged := *cs[0]
	forged.Value = "9999999999.deadbeef"
	rec = do(t, g, http.MethodGet, base+"/admin/", "", &forged)
	if rec.Code != http.StatusFound {
		t.Fatalf("伪造的 cookie 访问管理界面应 302 回门户，得到 %d", rec.Code)
	}
}

// 改密码必须已登录且旧密码正确。
func TestPortalChangePassword(t *testing.T) {
	g, _ := newPortalGateway(t)
	base := g.cfg.Prefix

	do(t, g, http.MethodPost, base+"/__portal/password", `{"password":"first1"}`)

	rec := do(t, g, http.MethodPost, base+"/__portal/login", `{"password":"first1"}`)
	cs := rec.Result().Cookies()

	// 未登录改密码
	rec = do(t, g, http.MethodPost, base+"/__portal/password", `{"old":"first1","password":"second2"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("未登录改密码应 401，得到 %d", rec.Code)
	}

	// 旧密码错
	rec = do(t, g, http.MethodPost, base+"/__portal/password", `{"old":"nope","password":"second2"}`, cs...)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("旧密码错应 401，得到 %d", rec.Code)
	}

	// 正常改
	rec = do(t, g, http.MethodPost, base+"/__portal/password", `{"old":"first1","password":"second2"}`, cs...)
	if rec.Code != http.StatusOK {
		t.Fatalf("改密码应 200，得到 %d：%s", rec.Code, rec.Body.String())
	}
	// 新密码可用、旧密码失效
	if rec := do(t, g, http.MethodPost, base+"/__portal/login", `{"password":"second2"}`); rec.Code != http.StatusOK {
		t.Fatalf("新密码应可登录，得到 %d", rec.Code)
	}
	if rec := do(t, g, http.MethodPost, base+"/__portal/login", `{"password":"first1"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("旧密码应失效，得到 %d", rec.Code)
	}
}

// 状态接口告诉门户页该显示「设密码」还是「输密码」。
func TestPortalState(t *testing.T) {
	g, _ := newPortalGateway(t)
	base := g.cfg.Prefix

	var j map[string]any
	rec := do(t, g, http.MethodGet, base+"/__portal/state", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil {
		t.Fatalf("state 应回 JSON：%s", rec.Body.String())
	}
	if j["configured"] != false || j["authed"] != false {
		t.Fatalf("初始状态不对：%v", j)
	}
	// 页脚要用的访问方式与版本号前缀：httptest 的 Host 是 example.com，算外网中继
	if j["mode"] != "wan" {
		t.Fatalf("mode 应为 wan，得到 %v", j["mode"])
	}
	if j["prefix"] != base {
		t.Fatalf("prefix 应为 %s，得到 %v", base, j["prefix"])
	}

	do(t, g, http.MethodPost, base+"/__portal/password", `{"password":"abcdef"}`)
	rec = do(t, g, http.MethodGet, base+"/__portal/state", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &j)
	if j["configured"] != true || j["authed"] != false {
		t.Fatalf("设置后应为已配置未登录：%v", j)
	}
}

// 未登录访问 /api/* 里不放行的接口（check / restartService / 未知路径）一律 401 JSON，
// 不能 302 回门户（SPA 拿到半截 HTML 会当成「网络错误」）。
func TestPortalAPIAlways401BeforeLogin(t *testing.T) {
	g, _ := newPortalGateway(t)
	base := g.cfg.Prefix
	for _, p := range []string{"/api/check/demo", "/api/restartService/0", "/api/nope", "/api/services/1"} {
		rec := do(t, g, http.MethodGet, base+p, "")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("未登录 GET %s 应 401，得到 %d %q", p, rec.Code, trim(rec.Body.String()))
		}
		var j map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil || j["ok"] != false {
			t.Fatalf("未登录 GET %s 应回 JSON {ok:false}，得到 %q", p, trim(rec.Body.String()))
		}
	}
}

func first(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
