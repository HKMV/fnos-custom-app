package iconurl

import (
	"testing"
)

const prefix = "/app/customIcon"

func TestIconEndpointForms(t *testing.T) {
	cases := []struct {
		url, full, port, path string
		ok                    bool
	}{
		{"http://${host}:8096/web/index.html", "", "8096", "/web/index.html", true},
		{"http://192.168.10.10:8080/", "", "8080", "/", true},
		{"/app/customIcon/p/8096/web/index.html", "", "8096", "/web/index.html", true},
		{"/web/index.html", "/app/customIcon/p/8096/x", "8096", "/web/index.html", true},
		{"https://example.com/x", "", "", "", false},
		{"https://example.com:8443/x", "", "", "", false},
		{"", "", "", "", false},
	}
	for _, c := range cases {
		port, path, ok := IconEndpoint(c.url, c.full, RelayPrefixOf(prefix))
		if ok != c.ok || (ok && (port != c.port || path != c.path)) {
			t.Fatalf("%q → port=%q path=%q ok=%v，期望 port=%q path=%q ok=%v",
				c.url, port, path, ok, c.port, c.path, c.ok)
		}
	}
}

func TestIconEndpointLegacyToURL(t *testing.T) {
	relay := RelayPrefixOf(prefix)
	cases := []struct {
		name   string
		url    string
		full   string
		port   string
		path   string
		wantOK bool
	}{
		{
			name:   "未编码的 toURL 目标（旧版写入的形态）",
			url:    `/app/customIcon/?toURL=http://${host}:3430/`,
			port:   "3430",
			path:   "/",
			wantOK: true,
		},
		{
			name:   "编码过的 toURL 目标",
			url:    `/app/customIcon/?toURL=http%3A%2F%2F192.168.10.10%3A666%2Fweb%2F`,
			port:   "666",
			path:   "/web/",
			wantOK: true,
		},
		{
			name:   "绝对地址里带 toURL",
			url:    `http://192.168.10.10/app/customIcon/?toURL=http://192.168.10.10:8096/web/index.html`,
			port:   "8096",
			path:   "/web/index.html",
			wantOK: true,
		},
		{
			name:   "toURL 指向公网外链，看不出端口就不动",
			url:    `/app/customIcon/?toURL=https://example.com/`,
			wantOK: false,
		},
		{
			name:   "正常形态不受影响",
			url:    `http://${host}:9090/`,
			port:   "9090",
			path:   "/",
			wantOK: true,
		},
	}
	for _, c := range cases {
		port, path, ok := IconEndpoint(c.url, c.full, relay)
		if ok != c.wantOK {
			t.Fatalf("%s：ok=%v want %v（%s）", c.name, ok, c.wantOK, c.url)
		}
		if !ok {
			continue
		}
		if port != c.port || path != c.path {
			t.Fatalf("%s：得到 %s %s，期望 %s %s（%s）", c.name, port, path, c.port, c.path, c.url)
		}
	}
}

func TestCanonicalURLs(t *testing.T) {
	u, f := CanonicalURLs("8080", "", prefix)
	if u != "http://${host}:8080/" || f != "/app/customIcon/p/8080/" {
		t.Fatalf("got %q %q", u, f)
	}
	u, f = CanonicalURLs("8096", "web/index.html", prefix)
	if u != "http://${host}:8096/web/index.html" || f != "/app/customIcon/p/8096/web/index.html" {
		t.Fatalf("got %q %q", u, f)
	}
}

func TestIsLanHost(t *testing.T) {
	for _, h := range []string{"${host}", "localhost", "127.0.0.1", "192.168.10.10", "10.0.0.5", "172.16.3.4"} {
		if !IsLanHost(h) {
			t.Fatalf("%q 应判为本机/内网", h)
		}
	}
	for _, h := range []string{"example.com", "172.32.0.1", ""} {
		if IsLanHost(h) {
			t.Fatalf("%q 不该判为本机/内网", h)
		}
	}
}

func TestToURLTarget(t *testing.T) {
	if got := ToURLTarget("/app/customIcon/?a=1&toURL=http%3A%2F%2Fx%3A80%2F"); got != "http://x:80/" {
		t.Fatalf("got %q", got)
	}
	if got := ToURLTarget("/app/customIcon/?x=1"); got != "" {
		t.Fatalf("got %q", got)
	}
}
