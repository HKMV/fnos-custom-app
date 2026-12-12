package main

import (
	"strings"
	"testing"
)

// 2.4.x 把中继地址写进了「访问路径」，编辑页就显示成
// /app/customIcon/?toURL=http://${host}:3430/ 这种串味的值。
// 这种形态必须能被还原成「端口 + 路径」，否则再保存一次端口就彻底写没了。
func TestIconEndpointLegacyToURL(t *testing.T) {
	prefix := "/app/customIcon"
	relay := relayPrefixOf(prefix)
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
		port, path, ok := iconEndpoint(c.url, c.full, relay)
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

// 读侧规整必须把这种行改成前端能解析的形态，否则编辑页又显示串味地址。
func TestNormalizeIconRowFixesLegacyToURL(t *testing.T) {
	row := map[string]any{
		"url":      `/app/customIcon/?toURL=http://${host}:3430/`,
		"full_url": "",
	}
	if !normalizeIconRow(row, "/app/customIcon") {
		t.Fatal("老形态应该被判为需要规整")
	}
	if got := row["url"]; got != "http://${host}:3430/" {
		t.Fatalf("url 没归位：%v", got)
	}
	if got := row["full_url"]; got != "/app/customIcon/p/3430/" {
		t.Fatalf("full_url 没生成：%v", got)
	}
}

func TestHealLegacyToURLSQL(t *testing.T) {
	rows := [][3]string{
		{"7", `/app/customIcon/?toURL=http://${host}:3430/`, ""},
		{"8", `/app/customIcon/?toURL=https://example.com/`, ""}, // 外链，跳过
		{"9", `http://${host}:9090/`, "/app/customIcon/p/9090/"}, // 已规范，跳过
	}
	q, names := healLegacyToURLSQL(rows, "/app/customIcon")
	if len(names) != 1 {
		t.Fatalf("只应修 1 条，得到 %d：%v", len(names), names)
	}
	for _, want := range []string{
		`url = 'http://${host}:3430/'`,
		`default_url = 'http://${host}:3430/'`,
		`full_url = '/app/customIcon/p/3430/'`,
		`where id = 7`,
	} {
		if !strings.Contains(q, want) {
			t.Fatalf("缺少 %q：%s", want, q)
		}
	}
	if strings.Contains(q, "id = 8") || strings.Contains(q, "id = 9") {
		t.Fatalf("不该动外链或已规范的行：%s", q)
	}
}
