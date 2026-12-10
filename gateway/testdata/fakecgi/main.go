// 本地验证用的假 index.cgi。
//
// 行为按真实 ui/index.cgi（Go 1.23.3 ELF，源文件 D:/Desktop/Ui_indexCgi/index.go）反汇编得到：
//  1. r.URL.Path 来自 REQUEST_URI（net/http/cgi.RequestFromMap 的取法），不是 PATH_INFO；
//  2. 先 strings.SplitN(r.URL.Path, "index.cgi", 2)；切不出 2 段或第 2 段为空，
//     就直接 fmt.Fprintf(os.Stdout, "Status: 302 Found\r\nLocation: /cgi/ThirdParty/customIcon/index.cgi/\r\n\r\n")；
//  3. 路由按第 2 段（suffix）匹配：/api/icons、/api/check、/api/services、/api/restartService…；
//  4. 其余按静态文件处理：suffix == "/" 读 "../dist/index.html"，否则读 "../dist" + suffix，
//     读失败 http.Error(..., "File reading error: "+err, 500)。
//
// 这样本地就能复现「装包后 重定向你太多次」那条循环，并断言修好之后的行为。
package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
)

const legacyScript = "/cgi/ThirdParty/customIcon/index.cgi"

func main() {
	body, _ := io.ReadAll(os.Stdin)
	wd, _ := os.Getwd()

	env := map[string]string{
		"PATH_INFO":      os.Getenv("PATH_INFO"),
		"SCRIPT_NAME":    os.Getenv("SCRIPT_NAME"),
		"REQUEST_URI":    os.Getenv("REQUEST_URI"),
		"QUERY_STRING":   os.Getenv("QUERY_STRING"),
		"REQUEST_METHOD": os.Getenv("REQUEST_METHOD"),
		"CONTENT_LENGTH": os.Getenv("CONTENT_LENGTH"),
		"HTTP_HOST":      os.Getenv("HTTP_HOST"),
		"X_TRIM_USERID":  os.Getenv("HTTP_X_TRIM_USERID"),
		"CWD":            wd,
		"DIST_IN_CWD":    fmt.Sprint(fileExists(filepath.Join(wd, "dist", "index.html"))),
		"DIST_IN_PARENT": fmt.Sprint(fileExists(filepath.Join(wd, "..", "dist", "index.html"))),
		"BODY":           string(body),
	}

	// 复刻 net/http/cgi.RequestFromMap：路径优先取 REQUEST_URI，没有才用 SCRIPT_NAME+PATH_INFO
	p := os.Getenv("REQUEST_URI")
	if p == "" {
		p = os.Getenv("SCRIPT_NAME") + os.Getenv("PATH_INFO")
	}
	if i := strings.Index(p, "://"); i >= 0 {
		rest := p[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			p = rest[j:]
		} else {
			p = "/"
		}
	}
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}

	parts := strings.SplitN(p, "index.cgi", 2)
	if len(parts) != 2 || parts[1] == "" {
		// 真实实现就是这一句原始 Fprintf（长度 70，含 \r\n）
		fmt.Fprint(os.Stdout, "Status: 302 Found\r\nLocation: "+legacyScript+"/\r\n\r\n")
		return
	}
	suffix := parts[1]

	switch {
	case suffix == "/api/env":
		// 网关会把响应体里的老前缀改写成网关前缀，所以另给一份 base64 供断言原始值
		raw, _ := json.Marshal(env)
		writeJSON(map[string]any{"env": env, "env_b64": base64.StdEncoding.EncodeToString(raw)})

	case suffix == "/abs":
		// 模拟 index.cgi 里那种带主机名的绝对 Location
		fmt.Fprint(os.Stdout, "Status: 302 Found\r\n")
		fmt.Fprintf(os.Stdout, "Location: http://192.168.10.10:5666%s/?toURL=https%%3A%%2F%%2Fexample.com\r\n", legacyScript)
		fmt.Fprint(os.Stdout, "Content-Type: text/plain; charset=utf-8\r\n\r\n")
		fmt.Fprint(os.Stdout, "moved")

	case strings.HasPrefix(suffix, "/services"), suffix == "/api/icons":
		writeJSON(map[string]any{
			"status": 0,
			"msg":    "ok",
			"url":    "http://192.168.10.10" + legacyScript + "/?toURL=x",
			"path":   suffix,
			"method": os.Getenv("REQUEST_METHOD"),
			"env":    env,
		})

	default:
		// 静态文件分支：../dist/index.html 或 ../dist + suffix
		file := "../dist/index.html"
		if suffix != "/" {
			file = "../dist" + suffix
		}
		data, err := os.ReadFile(filepath.FromSlash(file))
		if err != nil {
			// 复刻 http.Error(err, 500)
			fmt.Fprint(os.Stdout, "Status: 500 Internal Server Error\r\n")
			fmt.Fprint(os.Stdout, "Content-Type: text/plain; charset=utf-8\r\n")
			fmt.Fprint(os.Stdout, "X-Content-Type-Options: nosniff\r\n\r\n")
			fmt.Fprint(os.Stdout, "File reading error: "+err.Error()+"\n")
			return
		}
		ct := mime.TypeByExtension(filepath.Ext(file))
		if ct == "" {
			ct = "text/plain; charset=utf-8"
		}
		fmt.Fprintf(os.Stdout, "Content-Type: %s\r\n", ct)
		fmt.Fprint(os.Stdout, "\r\n")
		os.Stdout.Write(data)
	}
}

func writeJSON(v any) {
	out, _ := json.MarshalIndent(v, "", "  ")
	fmt.Fprint(os.Stdout, "Content-Type: application/json; charset=utf-8\r\n\r\n")
	fmt.Fprintln(os.Stdout, string(out))
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
