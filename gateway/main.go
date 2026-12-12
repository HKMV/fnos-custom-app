// customIcon 统一网关服务
//
// 背景：本应用的历史实现是「fnOS 老式 index.cgi」（/cgi/ThirdParty/customIcon/index.cgi/），
// 而 FN Connect 中继只转发「已登记的服务」——统一网关路径 /app/{appname} 由网关校验登录态后
// 转发到应用的 unix socket，因此中继/系统域名访问必须走网关。
//
// 本程序做三件事：
//  1. 监听 ${TRIM_APPDEST}/customIcon.sock（gatewaySocket），把网关转发来的 HTTP 请求转交给
//     原有 index.cgi 执行（CGI 协议），业务逻辑与 PG 访问全部保持不变；
//  2. 把响应里所有 /cgi/ThirdParty/customIcon/index.cgi 前缀改写成 /app/customIcon，
//     让 Location 跳转、页面里展示的地址都落在网关前缀内（相对路径）；
//  3. 规整 app_service 表里图标的 url/default_url：把 http(s)://<host>/cgi/ThirdParty/
//     customIcon/index.cgi → /app/customIcon（历史行 + 每次新增/更新后自动兜底）。
//     这是对编译好的 index.cgi 里写死 http://${host} 的规避；正解仍是改 index.go 的 createService。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// appVersion 是给人看的版本号（去掉 -gateway 构建标记），
// 门户页和管理界面底栏都从这里取，保证和二进制一致。
func appVersion() string {
	return strings.TrimSuffix(version, "-gateway")
}

const (
	version = "2.7.10-gateway"

	// legacyPrefix 是历史入口前缀（trim_http_cgi 托管），需要从任何响应里抹掉。
	legacyPrefix = "/cgi/ThirdParty/customIcon/index.cgi"

	// legacyScript 是 index.cgi 自己认的路由根。反汇编确认它的 handleRequest 第一件事是
	// strings.SplitN(r.URL.Path, "index.cgi", 2)：切不出 2 段（或第 2 段为空）就直接
	// fmt.Fprintf(os.Stdout, "Status: 302 Found\r\nLocation: /cgi/ThirdParty/customIcon/index.cgi/\r\n\r\n")。
	// 所以交给 CGI 的 REQUEST_URI 必须始终带上这个前缀，否则浏览器会看到自重定向循环
	// （ERR_TOO_MANY_REDIRECTS）。见 uriModeLegacy。
	legacyScript = legacyPrefix

	socketName = "customIcon.sock"
	binaryName = "customIcon-gateway"

	maxBodyBytes = 32 << 20
	maxCGIWait   = 120 * time.Second

	// uriModeLegacy：默认档。对 CGI 谎报成老世界（REQUEST_URI/SCRIPT_NAME 都带 index.cgi，
	// PATH_INFO 是剥掉网关前缀后的业务路径），出站的 Location 与响应体再改写成网关前缀。
	uriModeLegacy = "legacy"
	// uriModeStripped：让 CGI 只看到 /services 这种业务路径（备档，用于 index.cgi 换成
	// 「按 REQUEST_URI 前缀匹配」的新版本时）。
	uriModeStripped = "stripped"
	// uriModeNative：原样透传网关路径（历史上默认行为，会被上面的 302 分支打成循环）。
	uriModeNative = "native"
)

var (
	legacyInURLRe = regexp.MustCompile(`^https?://[^/]+` + regexp.QuoteMeta(legacyPrefix) + `/?`)
)

type config struct {
	AppDest   string // ${TRIM_APPDEST}，通常是 /var/apps/customIcon/target
	CGIPath   string // index.cgi 的实际位置
	WorkDir   string // CGI 的工作目录（它用 "../dist/..." 这种相对路径找 SPA）
	DistFile  string // 解析后的 dist/index.html 绝对路径（诊断用）
	Prefix    string // /app/customIcon
	Socket    string // unix socket 路径
	Listen    string // 额外监听，如 tcp:127.0.0.1:18080（调试用，可空）
	URIMode   string // 交给 CGI 的 REQUEST_URI 口径：legacy(默认) / stripped / native
	Normalize bool   // 是否规整 app_service 里的图标地址
	Heal      bool   // 是否按 trim_sac.entry 自愈 app_service / 网关映射
	DataDir   string // 网关自己的数据目录（门户密码等），升级覆盖 app 目录不会丢
}

type gateway struct {
	cfg config

	portal *portal // 门户层：未授权给图标入口，授权后才放行管理界面

	reqCount     atomic.Int64
	cgiErrors    atomic.Int64
	rewrites     atomic.Int64
	selfRedirect atomic.Int64
	healCount    atomic.Int64

	mu          sync.Mutex
	lastNormAt  time.Time
	lastNormOut string
	lastNormErr string
	lastHealAt  time.Time
	lastHealOut string
	lastHealErr string
	lastImageAt  time.Time
	lastImageOut string
	lastImageErr string
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("customIcon-gateway: ")

	appDest := flag.String("appdest", firstNonEmpty(os.Getenv("TRIM_APPDEST"), ""), "应用 target 目录（默认取 TRIM_APPDEST，回退到可执行文件所在目录）")
	cgiFlag := flag.String("cgi", "", "index.cgi 路径（默认自动探测）")
	prefixFlag := flag.String("prefix", firstNonEmpty(os.Getenv("CUSTOMICON_GATEWAY_PREFIX"), "/app/customIcon"), "网关前缀")
	sockFlag := flag.String("socket", firstNonEmpty(os.Getenv("CUSTOMICON_SOCK"), ""), "unix socket 路径（默认 <appdest>/customIcon.sock）")
	listenFlag := flag.String("listen", firstNonEmpty(os.Getenv("CUSTOMICON_LISTEN"), ""), "额外监听地址，例 tcp:127.0.0.1:18080 或 unix:/tmp/x.sock")
	normalizeOnce := flag.Bool("normalize-once", false, "只执行一次 app_service 地址规整后退出")
	showConfig := flag.Bool("print-config", false, "打印解析后的配置后退出")
	uriMode := flag.String("uri-mode", firstNonEmpty(os.Getenv("CUSTOMICON_URI_MODE"), uriModeLegacy), "交给 CGI 的 REQUEST_URI 口径：legacy(默认) / stripped / native")
	flag.Parse()

	cfg, err := resolveConfig(*appDest, *cgiFlag, *prefixFlag, *sockFlag, *listenFlag)
	if err != nil {
		log.Fatalf("配置解析失败: %v", err)
	}
	cfg.URIMode = normalizeURIMode(*uriMode)

	g := &gateway{cfg: cfg}
	g.cfg.Normalize = envBool("CUSTOMICON_NORMALIZE", true)
	cfg.Normalize = g.cfg.Normalize // print-config 与运行逻辑保持一致
	g.cfg.Heal = envBool("CUSTOMICON_HEAL", true)
	cfg.Heal = g.cfg.Heal
	// 门户密码要活过升级：优先 TRIM_PKGVAR，其次 <appdest 的父目录>/var
	cfg.DataDir = firstNonEmpty(os.Getenv("CUSTOMICON_DATADIR"), os.Getenv("TRIM_PKGVAR"),
		filepath.Join(filepath.Dir(cfg.AppDest), "var"), cfg.AppDest)
	g.cfg.DataDir = cfg.DataDir

	if *showConfig {
		out, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(string(out))
		return
	}

	if *normalizeOnce {
		res, err := g.normalizeURLs()
		fmt.Println(res)
		if err != nil {
			fmt.Fprintln(os.Stderr, "规整失败:", err)
			os.Exit(1)
		}
		return
	}

	log.Printf("version=%s prefix=%s uri_mode=%s appdest=%s cgi=%s workdir=%s dist=%s",
		version, cfg.Prefix, cfg.URIMode, cfg.AppDest, cfg.CGIPath, cfg.WorkDir, cfg.DistFile)

	g.portal = newPortal(cfg.DataDir, cfg.Prefix)
	if g.portal.configured() {
		log.Printf("门户：已启用，管理入口需要密码（%s）", g.portal.path())
	} else {
		log.Printf("门户：已启用，首次点「管理」时设置密码（%s）", g.portal.path())
	}
	if envBool("CUSTOMICON_PORTAL", true) == false {
		g.portal = nil
		log.Printf("门户：CUSTOMICON_PORTAL=0，退化为直接进管理界面")
	}

	// fpk 在 Windows 上构建时文件会落成 666（没有执行位），这里确保 index.cgi 可执行
	if err := os.Chmod(cfg.CGIPath, 0o755); err != nil {
		log.Printf("警告: chmod %s 失败: %v", cfg.CGIPath, err)
	}
	if _, err := os.Stat(cfg.DistFile); err != nil {
		log.Printf("警告: 未找到 %s（CGI 用 ../dist 找 SPA，工作目录可能不对）", cfg.DistFile)
	}

	// 网关转发入口：unix socket（先绑定，规整库放到后面，避免 psql 慢导致启动判失败）
	if err := os.MkdirAll(filepath.Dir(cfg.Socket), 0o755); err != nil {
		log.Fatalf("创建 socket 目录失败: %v", err)
	}
	if err := os.Remove(cfg.Socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Fatalf("清理旧 socket 失败: %v", err)
	}
	ln, err := net.Listen("unix", cfg.Socket)
	if err != nil {
		// Windows 上没有 unix socket：仅当显式给了 -listen 调试地址时才降级继续
		if cfg.Listen == "" {
			log.Fatalf("监听 %s 失败: %v", cfg.Socket, err)
		}
		log.Printf("警告: unix socket 不可用（%v），仅使用调试监听 %s", err, cfg.Listen)
		ln = nil
	}
	if ln != nil {
		if err := os.Chmod(cfg.Socket, 0o666); err != nil {
			log.Printf("警告: chmod socket 失败: %v", err)
		}
		log.Printf("已监听 unix socket: %s", cfg.Socket)
	}

	srv := &http.Server{
		Handler:           g,
		ReadHeaderTimeout: 30 * time.Second,
	}
	if ln != nil {
		go func() {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("socket 服务退出: %v", err)
			}
		}()
	}

	if cfg.Listen != "" {
		network, addr := splitListen(cfg.Listen)
		ln2, err := net.Listen(network, addr)
		if err != nil {
			log.Fatalf("监听 %s 失败: %v", cfg.Listen, err)
		}
		log.Printf("已监听 %s:%s（调试）", network, addr)
		srv2 := &http.Server{Handler: g, ReadHeaderTimeout: 30 * time.Second}
		go func() {
			if err := srv2.Serve(ln2); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("调试监听退出: %v", err)
			}
		}()
	}

	if g.cfg.Normalize {
		go func() {
			if res, err := g.normalizeURLs(); err != nil {
				log.Printf("启动时规整 app_service 失败（不影响运行）: %v", err)
			} else if strings.TrimSpace(res) != "" {
				log.Printf("启动时规整 app_service: %s", strings.ReplaceAll(strings.TrimSpace(res), "\n", " | "))
			}
		}()
	}

	// 自愈：appcenter 升级时会按 ui/config 重建 app_service，用户自建的图标行被清掉，
	// 页面列表就「暂无数据」。这里按 trim_sac.entry 定时补回，并给路径型条目补网关映射。
	if g.cfg.Heal {
		g.startHeal(time.Minute)
	}

	select {}
}

// ---------------------------------------------------------------- 配置

func resolveConfig(appDest, cgiPath, prefix, socket, listen string) (config, error) {
	cfg := config{Prefix: strings.TrimRight(prefix, "/"), Listen: listen}

	if cfg.Prefix == "" || !strings.HasPrefix(cfg.Prefix, "/") {
		return cfg, fmt.Errorf("网关前缀非法: %q", prefix)
	}

	if appDest == "" {
		exe, err := os.Executable()
		if err == nil {
			appDest = filepath.Dir(exe)
		}
	}
	if appDest == "" {
		wd, err := os.Getwd()
		if err != nil {
			return cfg, err
		}
		appDest = wd
	}
	abs, err := filepath.Abs(appDest)
	if err != nil {
		return cfg, err
	}
	cfg.AppDest = abs

	if cgiPath != "" {
		cfg.CGIPath = cgiPath
	} else {
		// fpk 安装后 app/* 会落到 target/*，但历史版本 index.cgi 也曾在 target 根目录，
		// 这里按候选顺序探测，避免依赖猜测。
		for _, cand := range []string{"index.cgi", "ui/index.cgi", "server/index.cgi"} {
			p := filepath.Join(cfg.AppDest, filepath.FromSlash(cand))
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				cfg.CGIPath = p
				break
			}
		}
	}
	if cfg.CGIPath == "" {
		return cfg, fmt.Errorf("在 %s 下找不到 index.cgi（试过 index.cgi、ui/index.cgi、server/index.cgi）", cfg.AppDest)
	}
	absCGI, err := filepath.Abs(cfg.CGIPath)
	if err != nil {
		return cfg, err
	}
	cfg.CGIPath = absCGI
	cfg.WorkDir, cfg.DistFile = pickWorkDir(cfg.AppDest, cfg.CGIPath)

	if socket == "" {
		socket = filepath.Join(cfg.AppDest, socketName)
	}
	cfg.Socket = socket
	return cfg, nil
}

// pickWorkDir 决定 CGI 的工作目录。反汇编确认 index.cgi 读静态资源用的是相对路径
// "../dist/index.html"（根路径）与 "../dist" + 业务路径（其它静态文件），
// 因此工作目录必须是 index.cgi 所在目录（安装后 ${TRIM_APPDEST}/ui），
// 这样 ../dist 才落在 ${TRIM_APPDEST}/dist。
// 不能取 ${TRIM_APPDEST}：那时 ../dist 会指到 ${TRIM_PKGVAR}/dist，SPA 直接 500。
func pickWorkDir(appDest, cgiPath string) (workDir, distFile string) {
	cgiDir := filepath.Dir(cgiPath)
	seen := map[string]bool{}
	var cands []string
	for _, c := range []string{cgiDir, filepath.Dir(cgiDir), appDest} {
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		cands = append(cands, c)
	}
	// 优先选「../dist/index.html 存在」的那一层，这就是 CGI 眼里的相对根
	for _, c := range cands {
		p := filepath.Clean(filepath.Join(c, "..", "dist", "index.html"))
		if fileExists(p) {
			return c, p
		}
	}
	// 退一步：本身就有 dist/ 的目录（历史布局）
	for _, c := range cands {
		p := filepath.Join(c, "dist", "index.html")
		if fileExists(p) {
			return c, p
		}
	}
	return cgiDir, filepath.Clean(filepath.Join(cgiDir, "..", "dist", "index.html"))
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func normalizeURIMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case uriModeStripped:
		return uriModeStripped
	case uriModeNative:
		return uriModeNative
	case "", uriModeLegacy:
		return uriModeLegacy
	}
	log.Printf("未知的 CUSTOMICON_URI_MODE=%q，按 %s 处理", v, uriModeLegacy)
	return uriModeLegacy
}

func splitListen(s string) (network, addr string) {
	if i := strings.Index(s, ":"); i > 0 {
		return s[:i], s[i+1:]
	}
	return "tcp", s
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// ---------------------------------------------------------------- HTTP

func (g *gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.reqCount.Add(1)

	pathInfo := r.URL.Path
	if strings.HasPrefix(pathInfo, g.cfg.Prefix) {
		pathInfo = pathInfo[len(g.cfg.Prefix):]
	}
	if pathInfo == "" {
		pathInfo = "/"
	}
	if !strings.HasPrefix(pathInfo, "/") {
		pathInfo = "/" + pathInfo
	}

	if pathInfo == "/__gateway/health" {
		g.serveHealth(w)
		return
	}

	// 第一层：门户。未授权只放行「看图标」相关的只读请求，管理界面要密码。
	if g.portal != nil {
		if strings.HasPrefix(pathInfo, "/__portal") {
			g.servePortalAPI(w, r, pathInfo)
			return
		}
		// 首页永远是门户层，登录了也一样；管理界面挂在 ?admin=1 上，且必须已登录。
		// 未登录时 ?admin=1 也回门户，由门户里的「管理」按钮走密码流程。
		if pathInfo == "/" || pathInfo == "" {
			wantsAdmin := strings.TrimSpace(r.URL.Query().Get("admin")) == "1"
			isPage := r.Method == http.MethodGet || r.Method == http.MethodHead
			if !(isPage && wantsAdmin && g.portal.authed(r)) {
				g.servePortalPage(w, r)
				return
			}
		}
		if !g.portal.authed(r) {
			if pathInfo == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				g.servePortalPage(w, r)
				return
			}
			if !portalAllows(pathInfo, r.Method) {
				// 页面级请求导回门户，接口级请求明说没授权（别让 SPA 拿到半截 HTML）
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					http.Redirect(w, r, g.cfg.Prefix+"/", http.StatusFound)
					return
				}
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"ok": false, "error": "需要管理密码", "portal": g.cfg.Prefix + "/",
				})
				return
			}
		}
	}

	// 图标指向的裸端口服务（http://host:3430 这类）中继到不了，由网关在服务端代理进来
	if isProxyPath(pathInfo) {
		g.serveProxy(w, r, pathInfo)
		return
	}

	// index.cgi 用 "../dist" + 业务路径直接读文件，这里挡住 ../ 穿越（历史实现没挡）
	if hasDotDot(pathInfo) {
		http.Error(w, "gateway: 非法路径", http.StatusBadRequest)
		return
	}

	status, hdr, body, err := g.callCGI(r, pathInfo)
	if err != nil {
		g.cgiErrors.Add(1)
		var loop *redirectLoopError
		if errors.As(err, &loop) {
			// 绝不把循环抛给浏览器：给一份能直接贴出来的诊断
			log.Printf("自重定向已拦下 %s %s（CGI 302 到 %s 后又被改写成 %s）", r.Method, pathInfo, loop.Location, loop.Rewritten)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":        "redirect_loop",
				"message":      "index.cgi 把请求 302 回了同一个地址，网关已拦截（不再让浏览器转圈）",
				"request_path": pathInfo,
				"uri_mode":     g.cfg.URIMode,
				"cgi_uri":      loop.SentURI,
				"cgi_location": loop.Location,
				"rewritten":    loop.Rewritten,
				"hint":         "通常是 REQUEST_URI 少了 index.cgi 前缀或 CGI 工作目录不对；查看 app.log",
			})
			return
		}
		log.Printf("CGI 执行失败 %s %s: %v", r.Method, pathInfo, err)
		http.Error(w, "gateway: "+err.Error(), http.StatusBadGateway)
		return
	}

	// 图标列表/详情里的 url 补成规范形态：前端表单靠它解析端口和访问路径，
	// 形态不对就是「端口丢了」「访问路径串了」
	if fixed, ok := g.maybeFixIconResponse(r, status, body); ok {
		body = fixed
		hdr.Del("Content-Length")
	}

	// 触发一次后置规整：新增/更新图标后把库里的绝对地址抹成网关相对路径，
	// 并把「自定义URL」固定成生成的中继地址（用户不用手填）。
	if (g.cfg.Normalize || g.cfg.Heal) && status < 400 && isWriteMethod(r.Method) {
		go func() {
			if g.cfg.Normalize {
				if res, err := g.normalizeURLs(); err != nil {
					log.Printf("后置规整 app_service 失败: %v", err)
				} else if strings.TrimSpace(res) != "" {
					log.Printf("后置规整 app_service: %s", strings.ReplaceAll(strings.TrimSpace(res), "\n", " | "))
				}
			}
			// healIcons 里包含：访问路径还原 + 中继地址生成 + 补缺失行 + 补网关映射
			if g.cfg.Heal {
				if res, err := g.healIcons(); err != nil {
					log.Printf("后置自愈失败: %v", err)
				} else if res != "" {
					log.Printf("后置自愈: %s", res)
				}
				// 刚上传的图存进快照表；升级覆盖掉的文件按快照写回
				g.syncImages("后置")
			}
		}()
	}

	for k, vs := range hdr {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// isWriteMethod 只认会改动数据的写方法；DELETE 不算 —— 用户删掉的图标不该被自愈再补回来。
func isWriteMethod(m string) bool {
	return m == http.MethodPost || m == http.MethodPut || m == http.MethodPatch
}

func (g *gateway) serveHealth(w http.ResponseWriter) {
	g.mu.Lock()
	norm := map[string]any{
		"enabled":   g.cfg.Normalize,
		"last_at":   g.lastNormAt.Format(time.RFC3339),
		"last_out":  g.lastNormOut,
		"last_err":  g.lastNormErr,
	}
	heal := map[string]any{
		"enabled":   g.cfg.Heal,
		"runs":      g.healCount.Load(),
		"last_at":   g.lastHealAt.Format(time.RFC3339),
		"last_out":  g.lastHealOut,
		"last_err":  g.lastHealErr,
	}
	images := map[string]any{
		"enabled":  g.cfg.Heal,
		"dir":      g.imagesDir(),
		"last_at":  g.lastImageAt.Format(time.RFC3339),
		"last_out": g.lastImageOut,
		"last_err": g.lastImageErr,
	}
	g.mu.Unlock()

	_, distErr := os.Stat(g.cfg.DistFile)
	payload := map[string]any{
		"version":        version,
		"prefix":         g.cfg.Prefix,
		"legacy_prefix":  legacyPrefix,
		"uri_mode":       g.cfg.URIMode,
		"appdest":        g.cfg.AppDest,
		"cgi":            g.cfg.CGIPath,
		"workdir":        g.cfg.WorkDir,
		"dist_file":      g.cfg.DistFile,
		"socket":         g.cfg.Socket,
		"dist_present":   distErr == nil,
		"requests":       g.reqCount.Load(),
		"cgi_errors":     g.cgiErrors.Load(),
		"body_rewrites":  g.rewrites.Load(),
		"self_redirects": g.selfRedirect.Load(),
		"normalize":      norm,
		"heal":           heal,
		"images":         images,
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

// callCGI 以内核 CGI 协议执行 index.cgi，返回状态码/响应头/已改写前缀的响应体。
func (g *gateway) callCGI(r *http.Request, pathInfo string) (int, http.Header, []byte, error) {
	var body []byte
	if r.Body != nil {
		b, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
		if err != nil {
			return 0, nil, nil, err
		}
		body = b
	}

	// 编辑界面没法脚本化填图标（el-upload 是受控组件），改在网关侧补：
	// 保存/更新时请求体没带图标，就按表单里的端口和路径去目标站点抓一个
	body = g.maybeFillIcon(r, pathInfo, body)

	// 表单提交的 url 是「访问路径」，端口在 port 里；库里 url 的语义是
	// http://${host}:端口路径。直接转发写进去的就是半截地址，列表和打开地址都会错。
	body = g.maybeNormalizeServiceBody(r, pathInfo, body)

	// 交给 CGI 的「世界观」：默认按老入口还原，让 index.cgi 走它本来能跑的那条分支
	cgiURI, scriptName, cgiPathInfo := g.cgiTarget(r, pathInfo)

	env := []string{
		"GATEWAY_INTERFACE=CGI/1.1",
		"SERVER_SOFTWARE=" + binaryName + "/" + version,
		"SERVER_PROTOCOL=HTTP/1.1",
		"SERVER_NAME=" + hostOnly(r.Host),
		"SERVER_PORT=80",
		"REMOTE_ADDR=" + hostOnly(r.RemoteAddr),
		"REQUEST_METHOD=" + r.Method,
		"REQUEST_URI=" + cgiURI,
		"QUERY_STRING=" + r.URL.RawQuery,
		"SCRIPT_NAME=" + scriptName,
		"SCRIPT_FILENAME=" + g.cfg.CGIPath,
		"PATH_INFO=" + cgiPathInfo,
		"PATH_TRANSLATED=" + filepath.Join(g.cfg.WorkDir, filepath.FromSlash(strings.TrimPrefix(cgiPathInfo, "/"))),
		"DOCUMENT_ROOT=" + g.cfg.WorkDir,
		"HTTP_HOST=" + r.Host,
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		env = append(env, "CONTENT_TYPE="+ct)
	}
	if len(body) > 0 || r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
		env = append(env, fmt.Sprintf("CONTENT_LENGTH=%d", len(body)))
	}
	for k, vs := range r.Header {
		if len(vs) == 0 || isHopByHop(k) {
			continue
		}
		env = append(env, "HTTP_"+headerEnvName(k)+"="+strings.Join(vs, ", "))
	}

	cmd := exec.Command(g.cfg.CGIPath)
	cmd.Dir = g.cfg.WorkDir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = bytes.NewReader(body)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return 0, nil, nil, err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg != "" {
				return 0, nil, nil, fmt.Errorf("%v: %s", err, truncate(msg, 300))
			}
			return 0, nil, nil, err
		}
	case <-time.After(maxCGIWait):
		_ = cmd.Process.Kill()
		<-done
		return 0, nil, nil, fmt.Errorf("%s 执行超时", filepath.Base(g.cfg.CGIPath))
	}

	if strings.TrimSpace(stderr.String()) != "" {
		log.Printf("CGI stderr: %s", truncate(strings.TrimSpace(stderr.String()), 500))
	}

	status, hdr, respBody, err := parseCGI(stdout.Bytes())
	if err != nil {
		return 0, nil, nil, err
	}

	// 出站 Location 改写 + 自重定向拦截：
	// index.cgi 在「REQUEST_URI 里没有 index.cgi」时会 302 到老入口，改写后就等于当前地址，
	// 浏览器会一直转圈（ERR_TOO_MANY_REDIRECTS）。这里一旦发现就内部拦下，给 502 + 诊断。
	if loc := hdr.Get("Location"); loc != "" {
		newLoc := rewriteURL(loc, g.cfg.Prefix)
		hdr.Set("Location", newLoc)
		reqTarget := g.cfg.Prefix + pathInfo
		if r.URL.RawQuery != "" {
			reqTarget += "?" + r.URL.RawQuery
		}
		if isRedirect(status) && sameTarget(newLoc, reqTarget) {
			g.selfRedirect.Add(1)
			return 0, nil, nil, &redirectLoopError{SentURI: cgiURI, Location: loc, Rewritten: newLoc}
		}
	}
	if isRedirect(status) || envBool("CUSTOMICON_DEBUG", false) {
		log.Printf("%s %s -> %d cgi_uri=%q location=%q", r.Method, pathInfo, status, cgiURI, hdr.Get("Location"))
	}

	if isRewritable(hdr.Get("Content-Type")) && bytes.Contains(respBody, []byte(legacyPrefix)) {
		respBody = bytes.ReplaceAll(respBody, []byte(legacyPrefix), []byte(g.cfg.Prefix))
		hdr.Del("Content-Length")
		hdr.Set("Content-Length", fmt.Sprint(len(respBody)))
		g.rewrites.Add(1)
	}
	return status, hdr, respBody, nil
}

// cgiTarget 按 uri_mode 决定 CGI 看到的 REQUEST_URI / SCRIPT_NAME / PATH_INFO。
// legacy（默认）：完全模拟 trim_http_cgi 时代的老入口 —— index.cgi 里的
// strings.SplitN(r.URL.Path, "index.cgi", 2) 才有 2 段，业务分支与静态文件才走得通。
func (g *gateway) cgiTarget(r *http.Request, pathInfo string) (uri, scriptName, cgiPathInfo string) {
	cgiPathInfo = "/" + strings.TrimPrefix(pathInfo, "/")

	switch g.cfg.URIMode {
	case uriModeStripped:
		uri = cgiPathInfo
		scriptName = g.cfg.Prefix
	case uriModeNative:
		return r.URL.RequestURI(), g.cfg.Prefix, cgiPathInfo
	default: // uriModeLegacy
		uri = legacyScript + cgiPathInfo
		scriptName = legacyScript
	}
	if r.URL.RawQuery != "" {
		uri += "?" + r.URL.RawQuery
	}
	return uri, scriptName, cgiPathInfo
}

type redirectLoopError struct {
	SentURI   string
	Location  string
	Rewritten string
}

func (e *redirectLoopError) Error() string {
	return fmt.Sprintf("自重定向循环: 发出去 %q，CGI 又 302 到 %q（改写后 %q）", e.SentURI, e.Location, e.Rewritten)
}

func isRedirect(status int) bool { return status >= 300 && status < 400 }

// sameTarget 判断跳转目标是不是就是浏览器刚请求的那一个地址（含查询串，忽略尾斜杠差异）。
func sameTarget(loc, reqTarget string) bool {
	lu, err := url.Parse(loc)
	if err != nil {
		return false
	}
	ru, err := url.Parse(reqTarget)
	if err != nil {
		return false
	}
	if lu.RawQuery != ru.RawQuery {
		return false
	}
	return strings.TrimRight(lu.Path, "/") == strings.TrimRight(ru.Path, "/")
}

func hasDotDot(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func parseCGI(raw []byte) (int, http.Header, []byte, error) {
	sep := bytes.Index(raw, []byte("\r\n\r\n"))
	sepLen := 4
	if sep < 0 {
		sep = bytes.Index(raw, []byte("\n\n"))
		sepLen = 2
	}
	if sep < 0 {
		return 0, nil, nil, fmt.Errorf("CGI 输出没有找到头部结束标记（前 200 字节: %q）", truncate(string(raw), 200))
	}
	head := string(raw[:sep])
	body := raw[sep+sepLen:]

	status := 0
	hdr := make(http.Header)
	for _, line := range strings.Split(strings.ReplaceAll(head, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		i := strings.Index(line, ":")
		if i <= 0 {
			return 0, nil, nil, fmt.Errorf("非法 CGI 头: %q", line)
		}
		k := strings.TrimSpace(line[:i])
		v := strings.TrimSpace(line[i+1:])
		if strings.EqualFold(k, "Status") {
			status = atoiPrefix(v)
			continue
		}
		hdr.Add(k, v)
	}
	if status == 0 {
		status = http.StatusOK
	}
	return status, hdr, body, nil
}

func atoiPrefix(v string) int {
	n, i := 0, 0
	for ; i < len(v) && v[i] >= '0' && v[i] <= '9'; i++ {
		n = n*10 + int(v[i]-'0')
	}
	if i == 0 || n < 100 || n > 599 {
		return 0
	}
	return n
}

func rewriteURL(loc, prefix string) string {
	if strings.HasPrefix(loc, legacyPrefix) {
		return prefix + strings.TrimPrefix(loc, legacyPrefix)
	}
	u, err := url.Parse(loc)
	if err != nil || (!strings.HasPrefix(u.Path, legacyPrefix)) {
		return loc
	}
	rest := strings.TrimPrefix(u.Path, legacyPrefix)
	if u.RawQuery != "" {
		rest += "?" + u.RawQuery
	}
	return prefix + rest
}

func isRewritable(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.Contains(ct, "text/html") || strings.Contains(ct, "application/json") || strings.Contains(ct, "javascript")
}

func isHopByHop(h string) bool {
	switch strings.ToLower(h) {
	case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
		"te", "trailer", "transfer-encoding", "upgrade", "content-length", "content-type":
		return true
	}
	return false
}

func headerEnvName(h string) string {
	return strings.ToUpper(strings.ReplaceAll(h, "-", "_"))
}

func hostOnly(h string) string {
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h[i:], "]") {
		return h[:i]
	}
	return h
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// ---------------------------------------------------------------- app_service 规整

const normalizeSQL = `UPDATE app_service SET ` +
	`url = regexp_replace(url, '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/'), ` +
	`default_url = regexp_replace(default_url, '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/'), ` +
	`full_url = regexp_replace(full_url, '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi/?', '/app/customIcon/') ` +
	`WHERE (url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi' ` +
	`OR default_url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi' ` +
	`OR full_url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi') ` +
	`RETURNING id, service_name, url;`

func (g *gateway) normalizeURLs() (string, error) {
	dbName := firstNonEmpty(os.Getenv("CUSTOMICON_DB"), "appcenter")

	// runPSQL 内部两种方式都试过：sudo -u postgres psql → 直连同机 socket
	out, err := g.runPSQL(`-d`, dbName, `-c`, normalizeSQL)
	if err != nil {
		g.mu.Lock()
		g.lastNormAt = time.Now()
		g.lastNormErr = err.Error()
		g.mu.Unlock()
		return "", err
	}

	out = strings.TrimSpace(out)
	g.mu.Lock()
	g.lastNormAt = time.Now()
	g.lastNormOut = out
	g.lastNormErr = ""
	g.mu.Unlock()
	if out == "" {
		return "", nil
	}
	return out, nil
}

func (g *gateway) runPSQL(args ...string) (string, error) {
	return g.runPSQLInput("", args...)
}

// runPSQLInput 与 runPSQL 相同，但把 input 从 stdin 喂给 psql —— 图标快照要写几十上百 KB
// 的 bytea，塞命令行参数会顶到 ARG_MAX，所以走 stdin。
func (g *gateway) runPSQLInput(input string, args ...string) (string, error) {
	try := [][]string{
		append([]string{"-u", "postgres", "psql"}, args...),
		append([]string{"psql"}, args...),
	}
	var lastErr error
	for i, a := range try {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		var cmd *exec.Cmd
		if i == 0 {
			cmd = exec.CommandContext(ctx, "sudo", a...)
		} else {
			cmd = exec.CommandContext(ctx, a[0], a[1:]...)
			cmd.Env = append(os.Environ(),
				"PGHOST=/var/run/postgresql",
				"PGUSER=postgres",
			)
		}
		if input != "" {
			cmd.Stdin = strings.NewReader(input)
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		cancel()
		if err != nil {
			lastErr = fmt.Errorf("%v: %s", err, truncate(strings.TrimSpace(stderr.String()), 300))
			continue
		}
		return stdout.String(), nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("psql 不可用")
	}
	return "", lastErr
}
