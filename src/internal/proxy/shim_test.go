package proxy

import (
	"strings"
	"testing"
)

// JS 响应要能直接前置 shim：Worker/Service Worker 脚本里的 fetch 绕开页面 shim，
// 只能靠在脚本本体里塞同一套前缀函数。
func TestInjectShimIntoScript(t *testing.T) {
	base := "/app/customIcon/p/3430"
	src := `fetch('/api/fromworker');self.postMessage(1);`
	out := string(injectShimScript([]byte(src), base))

	if strings.Contains(out, "<script>") || strings.Contains(out, "</script>") {
		t.Fatalf("注入到脚本里不能带 script 标签：%s", out[:120])
	}
	if !strings.HasSuffix(out, src) {
		t.Fatalf("原脚本内容必须完整保留在末尾：%s", out)
	}
	for _, want := range []string{
		`var B="` + base + `"`,
		`typeof window!=="undefined"?window:self`, // worker 里没有 window
		"G.fetch=function",
		"navigator.serviceWorker",
		`typeof document!=="undefined"`, // worker 里没有 document
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("脚本 shim 缺 %q", want)
		}
	}
}
