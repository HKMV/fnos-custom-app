package config

import (
	"os"
	"path/filepath"
	"testing"
)

// 安装目录形状：<root>/target/ui/images + <root>/target/web
func TestPickDirs(t *testing.T) {
	root := t.TempDir()
	images := filepath.Join(root, "ui", "images")
	web := filepath.Join(root, "web")
	mustMkdir(t, images)
	mustMkdir(t, web)

	if got := PickImagesDir(root); filepath.Clean(got) != filepath.Clean(images) {
		t.Fatalf("images=%q want %q", got, images)
	}
	if got := PickWebDir(root); filepath.Clean(got) != filepath.Clean(web) {
		t.Fatalf("web=%q want %q", got, web)
	}
}

func TestResolveDefaults(t *testing.T) {
	root := t.TempDir()
	mustMkdir(t, filepath.Join(root, "web"))
	mustMkdir(t, filepath.Join(root, "ui", "images"))

	cfg, err := Resolve(root, "/app/customIcon/", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Prefix != "/app/customIcon" {
		t.Fatalf("prefix=%q", cfg.Prefix)
	}
	if cfg.Socket != filepath.Join(cfg.AppDest, SocketName) {
		t.Fatalf("socket=%q", cfg.Socket)
	}
	if cfg.WebDir != filepath.Join(cfg.AppDest, "web") {
		t.Fatalf("web=%q", cfg.WebDir)
	}
	if cfg.ImagesDir != filepath.Join(cfg.AppDest, "ui", "images") {
		t.Fatalf("images=%q", cfg.ImagesDir)
	}
	// 不再依赖 index.cgi：目录里没有它也必须能解析成功
	if _, err := os.Stat(filepath.Join(cfg.AppDest, "index.cgi")); err == nil {
		t.Fatal("测试目录不该有 index.cgi")
	}

	if _, err := Resolve(root, "app/customIcon", "", ""); err == nil {
		t.Fatal("非法前缀应报错")
	}
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}
