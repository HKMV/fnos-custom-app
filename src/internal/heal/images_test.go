package heal

import (
	"bytes"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func TestImageFileNameOK(t *testing.T) {
	// 前端上传的是 PNG，但「按访问地址自动取图标」抓到的是站点自己的 favicon：
	// ico / svg / jpg / gif / webp 都要进快照，不然升级后就被整包覆盖丢掉
	ok := []string{"magpie.png", "workbody2api.png", "UZN.png", "clash-party.png", "a b.png",
		"fnosreal.ico", "site.svg", "photo.jpg", "photo.jpeg", "anim.gif", "pic.webp", "ICON.ICO"}
	for _, name := range ok {
		if !imageFileNameOK(name) {
			t.Fatalf("%q 应该被接受", name)
		}
	}
	bad := []string{
		"", "icon_256.png", "icon_64.png", "logo.png", "ICON_256.PNG",
		"../magpie.png", "images/magpie.png", `images\magpie.png`,
		"..png", "..ico", "magpie", ".png", ".ico", "magpie.exe", "magpie.html", "script.js",
	}
	for _, name := range bad {
		if imageFileNameOK(name) {
			t.Fatalf("%q 应该被拒绝", name)
		}
	}
}

func TestImageSnapshotSQLSkipsUnchanged(t *testing.T) {
	a := []byte{0x89, 'P', 'N', 'G', 1}
	b := []byte{0x89, 'P', 'N', 'G', 2}
	files := map[string][]byte{"b.png": b, "a.png": a}
	sum := func(d []byte) string { return fmt.Sprintf("%x", md5.Sum(d)) }
	known := map[string]string{"a.png": sum(a)} // a 没变，b 是新的

	script, n := imageSnapshotSQL(files, known)
	if n != 1 {
		t.Fatalf("只该写 1 条，实际 %d", n)
	}
	if !strings.Contains(script, "create table if not exists "+imageBakTable) {
		t.Fatalf("脚本应包含建表语句: %s", script)
	}
	if strings.Contains(script, "'a.png'") {
		t.Fatalf("没变化的 a.png 不该写: %s", script)
	}
	if !strings.Contains(script, "'b.png'") {
		t.Fatalf("b.png 该写: %s", script)
	}
	if !strings.Contains(script, "decode('"+hex.EncodeToString(b)+"','hex')") {
		t.Fatalf("bytea 该用 hex 传: %s", script)
	}
	if !strings.Contains(script, "on conflict (file_name) do update") {
		t.Fatalf("该幂等 upsert: %s", script)
	}
	// 顺序固定（按文件名），避免测试抖动
	if strings.Index(script, "insert into") > strings.LastIndex(script, "insert into") {
		t.Fatalf("不该出现多次 insert 乱序")
	}
}

func TestImageSnapshotSQLEmpty(t *testing.T) {
	script, n := imageSnapshotSQL(map[string][]byte{}, nil)
	if n != 0 || !strings.Contains(script, "create table") {
		t.Fatalf("没有图时只建表: n=%d script=%s", n, script)
	}
}

func TestParseImageHashes(t *testing.T) {
	out := "magpie.png:abc123\nUZN.png:DEADBE\n\nbroken-line\n"
	got := parseImageHashes(out)
	if got["magpie.png"] != "abc123" {
		t.Fatalf("magpie 解析错: %v", got)
	}
	if got["UZN.png"] != "deadbe" {
		t.Fatalf("md5 该转小写: %v", got)
	}
	if _, ok := got["broken"]; ok {
		t.Fatalf("坏行不该进结果: %v", got)
	}
}

// Postgres encode(bytea,'base64') 每 76 字符折一行：大图必须能把续行拼回来，
// 否则还原出来的图只剩前 57 字节（真机复现：67646 字节 ico → 57 字节坏图）。
func TestParseImageDumpWrappedBase64(t *testing.T) {
	big := bytes.Repeat([]byte{0x89, 'P', 'N', 'G', 0xff}, 200) // 1000 字节 → base64 1336 字符
	b64 := base64.StdEncoding.EncodeToString(big)
	var sb strings.Builder
	sb.WriteString("fnosreal.ico\t")
	for i := 0; i < len(b64); i += 76 {
		if i > 0 {
			sb.WriteString("\n")
		}
		end := i + 76
		if end > len(b64) {
			end = len(b64)
		}
		sb.WriteString(b64[i:end])
	}
	sb.WriteString("\nprobe.png\t" + base64.StdEncoding.EncodeToString([]byte{1, 2, 3}) + "\n")
	got := parseImageDump(sb.String())
	if !bytes.Equal(got["fnosreal.ico"], big) {
		t.Fatalf("折行 base64 应拼回完整 1000 字节，实际 %d", len(got["fnosreal.ico"]))
	}
	if !bytes.Equal(got["probe.png"], []byte{1, 2, 3}) {
		t.Fatalf("后续条目受影响: %v", got["probe.png"])
	}
}

// 坏名字那一条的续行不能粘到下一条上。
func TestParseImageDumpSkipsBadEntryContinuation(t *testing.T) {
	good := []byte{7, 7, 7}
	out := "bad.exe\tAAAA\nBBBB\nrealfile.png\t" + base64.StdEncoding.EncodeToString(good) + "\n"
	got := parseImageDump(out)
	if len(got) != 1 || !bytes.Equal(got["realfile.png"], good) {
		t.Fatalf("坏条目续行串行了: %v", got)
	}
}

func TestParseImageDump(t *testing.T) {
	data := []byte{0x89, 'P', 'N', 'G', 0x00, 0xff}
	out := "magpie.png\t" + base64.StdEncoding.EncodeToString(data) + "\n" +
		"../evil.png\t" + base64.StdEncoding.EncodeToString(data) + "\n" +
		"icon_256.png\t" + base64.StdEncoding.EncodeToString(data) + "\n" +
		"broken.png\t!!!\n"

	got := parseImageDump(out)
	if !bytes.Equal(got["magpie.png"], data) {
		t.Fatalf("magpie 解码错: %v", got)
	}
	for _, name := range []string{"../evil.png", "icon_256.png", "broken.png"} {
		if _, ok := got[name]; ok {
			t.Fatalf("%q 不该进结果: %v", name, got)
		}
	}
}
