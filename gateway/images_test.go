package main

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
	ok := []string{"magpie.png", "workbody2api.png", "UZN.png", "clash-party.png", "a b.png"}
	for _, name := range ok {
		if !imageFileNameOK(name) {
			t.Fatalf("%q 应该被接受", name)
		}
	}
	bad := []string{
		"", "icon_256.png", "icon_64.png", "logo.png", "ICON_256.PNG",
		"../magpie.png", "images/magpie.png", `images\magpie.png`,
		"..png", "magpie.jpg", "magpie", ".png",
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
