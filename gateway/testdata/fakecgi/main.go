// 本地验证用的假 index.cgi：只实现网关需要关心的协议细节，用来断言
// 前缀剥离、PATH_INFO、查询串、请求体、状态码、Location 改写。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	pathInfo := os.Getenv("PATH_INFO")
	wd, _ := os.Getwd()
	body, _ := io.ReadAll(os.Stdin)

	env := map[string]string{
		"PATH_INFO":      pathInfo,
		"SCRIPT_NAME":    os.Getenv("SCRIPT_NAME"),
		"REQUEST_URI":    os.Getenv("REQUEST_URI"),
		"QUERY_STRING":   os.Getenv("QUERY_STRING"),
		"REQUEST_METHOD": os.Getenv("REQUEST_METHOD"),
		"CONTENT_LENGTH": os.Getenv("CONTENT_LENGTH"),
		"HTTP_HOST":      os.Getenv("HTTP_HOST"),
		"CWD":            wd,
		"BODY":           string(body),
	}
	_, distErr := os.Stat(filepath.Join(wd, "dist", "index.html"))
	env["DIST_IN_CWD"] = fmt.Sprint(distErr == nil)

	switch {
	case pathInfo == "/" || pathInfo == "":
		// 模拟当初的入口行为：Location 指向老 CGI 前缀，页面里也写老前缀
		fmt.Println("Status: 302 Found")
		fmt.Println("Location: /cgi/ThirdParty/customIcon/index.cgi/")
		fmt.Println("Content-Type: text/html; charset=utf-8")
		fmt.Println()
		fmt.Print(`<a href="/cgi/ThirdParty/customIcon/index.cgi/add">add</a>`)

	case pathInfo == "/api/env":
		out, _ := json.MarshalIndent(env, "", "  ")
		fmt.Println("Content-Type: application/json; charset=utf-8")
		fmt.Println()
		fmt.Println(string(out))

	case pathInfo == "/abs":
		// 模拟 index.cgi 里那种带主机名的绝对 Location
		fmt.Println("Status: 302 Found")
		fmt.Println("Location: http://192.168.10.10:5666/cgi/ThirdParty/customIcon/index.cgi/?toURL=https%3A%2F%2Fexample.com")
		fmt.Println("Content-Type: text/plain; charset=utf-8")
		fmt.Println()
		fmt.Println("moved")

	case strings.HasPrefix(pathInfo, "/services"):
		out, _ := json.Marshal(map[string]any{
			"status": 0,
			"msg":    "ok",
			"url":    "http://192.168.10.10/cgi/ThirdParty/customIcon/index.cgi/?toURL=x",
			"env":    env,
		})
		fmt.Println("Content-Type: application/json; charset=utf-8")
		fmt.Println()
		fmt.Println(string(out))

	default:
		fmt.Println("Status: 404 Not Found")
		fmt.Println("Content-Type: text/plain; charset=utf-8")
		fmt.Println()
		fmt.Println("no route:", pathInfo)
	}
}
