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

const (
	version = "2.4.0-gateway"

	// legacyPrefix 是历史入口前缀（trim_http_cgi 托管），需要从任何响应里抹掉。
	legacyPrefix = "/cgi/ThirdParty/customIcon/index.cgi"

	socketName = "customIcon.sock"
	binaryName = "customIcon-gateway"

	maxBodyBytes = 32 << 20
	maxCGIWait   = 120 * time.Second
)

var (
	legacyInURLRe = regexp.MustCompile(`^https?://[^/]+` + regexp.QuoteMeta(legacyPrefix) + `/?`)
)

type config struct {
	AppDest   string // ${TRIM_APPDEST}，通常是 /var/apps/customIcon/target
	CGIPath   string // index.cgi 的实际位置
	WorkDir   string // CGI 的工作目录（dist/、images/ 的相对根）
	Prefix    string // /app/customIcon
	Socket    string // unix socket 路径
	Listen    string // 额外监听，如 tcp:127.0.0.1:18080（调试用，可空）
	Normalize bool   // 是否规整 app_service 里的图标地址
}

type gateway struct {
	cfg config

	reqCount   atomic.Int64
	cgiErrors  atomic.Int64
	rewrites   atomic.Int64

	mu          sync.Mutex
	lastNormAt  time.Time
	lastNormOut string
	lastNormErr string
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
	flag.Parse()

	cfg, err := resolveConfig(*appDest, *cgiFlag, *prefixFlag, *sockFlag, *listenFlag)
	if err != nil {
		log.Fatalf("配置解析失败: %v", err)
	}

	g := &gateway{cfg: cfg}
	g.cfg.Normalize = envBool("CUSTOMICON_NORMALIZE", true)
	cfg.Normalize = g.cfg.Normalize // print-config 与运行逻辑保持一致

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

	log.Printf("version=%s prefix=%s appdest=%s cgi=%s workdir=%s", version, cfg.Prefix, cfg.AppDest, cfg.CGIPath, cfg.WorkDir)

	// fpk 在 Windows 上构建时文件会落成 666（没有执行位），这里确保 index.cgi 可执行
	if err := os.Chmod(cfg.CGIPath, 0o755); err != nil {
		log.Printf("警告: chmod %s 失败: %v", cfg.CGIPath, err)
	}
	if _, err := os.Stat(filepath.Join(cfg.WorkDir, "dist", "index.html")); err != nil {
		log.Printf("警告: 未找到 %s（SPA 可能不在预期目录）", filepath.Join(cfg.WorkDir, "dist", "index.html"))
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
		log.Fatalf("监听 %s 失败: %v", cfg.Socket, err)
	}
	if err := os.Chmod(cfg.Socket, 0o666); err != nil {
		log.Printf("警告: chmod socket 失败: %v", err)
	}
	log.Printf("已监听 unix socket: %s", cfg.Socket)

	srv := &http.Server{
		Handler:           g,
		ReadHeaderTimeout: 30 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("socket 服务退出: %v", err)
		}
	}()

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
	cfg.WorkDir = pickWorkDir(cfg.AppDest, cfg.CGIPath)

	if socket == "" {
		socket = filepath.Join(cfg.AppDest, socketName)
	}
	cfg.Socket = socket
	return cfg, nil
}

// pickWorkDir 决定 CGI 的工作目录：优先 dist/index.html 所在的那一层。
// fpk 安装后的真实布局是 ${TRIM_APPDEST}/ui/index.cgi + ${TRIM_APPDEST}/dist/index.html
// （app/ui/* -> target/ui/*，app/dist -> target/dist），所以不能直接取 CGI 所在目录，
// 否则 SPA 找不到 dist/。
func pickWorkDir(appDest, cgiPath string) string {
	cgiDir := filepath.Dir(cgiPath)
	for _, c := range []string{appDest, filepath.Join(appDest, "ui"), cgiDir, filepath.Dir(cgiDir)} {
		if _, err := os.Stat(filepath.Join(c, "dist", "index.html")); err == nil {
			return c
		}
	}
	return cgiDir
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

	if pathInfo == "/__gateway/health" {
		g.serveHealth(w)
		return
	}

	status, hdr, body, err := g.callCGI(r, pathInfo)
	if err != nil {
		g.cgiErrors.Add(1)
		log.Printf("CGI 执行失败 %s %s: %v", r.Method, pathInfo, err)
		http.Error(w, "gateway: "+err.Error(), http.StatusBadGateway)
		return
	}

	// 触发一次后置规整：新增/更新图标后把库里的绝对地址抹成网关相对路径
	if g.cfg.Normalize && (r.Method == http.MethodPost || r.Method == http.MethodPut) &&
		strings.HasPrefix(pathInfo, "/services") && status < 400 {
		go func() {
			if res, err := g.normalizeURLs(); err != nil {
				log.Printf("后置规整 app_service 失败: %v", err)
			} else if strings.TrimSpace(res) != "" {
				log.Printf("后置规整 app_service: %s", strings.ReplaceAll(strings.TrimSpace(res), "\n", " | "))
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

func (g *gateway) serveHealth(w http.ResponseWriter) {
	g.mu.Lock()
	norm := map[string]any{
		"enabled":   g.cfg.Normalize,
		"last_at":   g.lastNormAt.Format(time.RFC3339),
		"last_out":  g.lastNormOut,
		"last_err":  g.lastNormErr,
	}
	g.mu.Unlock()

	_, distErr := os.Stat(filepath.Join(g.cfg.WorkDir, "dist", "index.html"))
	payload := map[string]any{
		"version":         version,
		"prefix":          g.cfg.Prefix,
		"legacy_prefix":   legacyPrefix,
		"appdest":         g.cfg.AppDest,
		"cgi":             g.cfg.CGIPath,
		"workdir":         g.cfg.WorkDir,
		"socket":          g.cfg.Socket,
		"dist_present":    distErr == nil,
		"requests":        g.reqCount.Load(),
		"cgi_errors":      g.cgiErrors.Load(),
		"body_rewrites":   g.rewrites.Load(),
		"normalize":       norm,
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

	env := []string{
		"GATEWAY_INTERFACE=CGI/1.1",
		"SERVER_SOFTWARE=" + binaryName + "/" + version,
		"SERVER_PROTOCOL=HTTP/1.1",
		"SERVER_NAME=" + hostOnly(r.Host),
		"SERVER_PORT=80",
		"REMOTE_ADDR=" + hostOnly(r.RemoteAddr),
		"REQUEST_METHOD=" + r.Method,
		"REQUEST_URI=" + requestURIFor(r, pathInfo),
		"QUERY_STRING=" + r.URL.RawQuery,
		"SCRIPT_NAME=" + g.cfg.Prefix,
		"SCRIPT_FILENAME=" + g.cfg.CGIPath,
		"PATH_INFO=" + pathInfo,
		"PATH_TRANSLATED=" + filepath.Join(g.cfg.WorkDir, filepath.FromSlash(strings.TrimPrefix(pathInfo, "/"))),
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

	rewriteLocation(hdr, g.cfg.Prefix)
	rewrote := false
	if isRewritable(hdr.Get("Content-Type")) && bytes.Contains(respBody, []byte(legacyPrefix)) {
		respBody = bytes.ReplaceAll(respBody, []byte(legacyPrefix), []byte(g.cfg.Prefix))
		hdr.Del("Content-Length")
		hdr.Set("Content-Length", fmt.Sprint(len(respBody)))
		rewrote = true
		g.rewrites.Add(1)
	}
	_ = rewrote
	return status, hdr, respBody, nil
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

func rewriteLocation(hdr http.Header, prefix string) {
	loc := hdr.Get("Location")
	if loc == "" {
		return
	}
	hdr.Set("Location", rewriteURL(loc, prefix))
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

// requestURIFor 决定交给 CGI 的 REQUEST_URI。
// 默认给完整网关路径（SCRIPT_NAME 同为网关前缀，TrimPrefix 后仍是业务路径）；
// 如果 index.cgi 内部直接用 REQUEST_URI 做路由前缀匹配，可设 CUSTOMICON_URI_MODE=stripped
// 让它只看到 /services 这类业务路径。
func requestURIFor(r *http.Request, pathInfo string) string {
	if strings.EqualFold(os.Getenv("CUSTOMICON_URI_MODE"), "stripped") {
		uri := pathInfo
		if r.URL.RawQuery != "" {
			uri += "?" + r.URL.RawQuery
		}
		return uri
	}
	return r.URL.RequestURI()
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
