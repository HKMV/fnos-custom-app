// Package config 解析网关的运行配置：应用目录、前端产物目录、图标目录、监听地址与前缀。
// 只有纯函数与环境变量读取，不碰网络和数据库。
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// SocketName 是网关在 ${TRIM_APPDEST} 下监听的 unix socket 文件名。
	SocketName = "customIcon.sock"
	// BinaryName 是本进程的名字。
	BinaryName = "customIcon-gateway"
)

// Config 是解析后的运行配置。字段名与命令行/环境变量一一对应。
type Config struct {
	AppDest   string // ${TRIM_APPDEST}，通常是 /var/apps/customIcon/target
	WebDir    string // Vite 前端产物目录（portal.html / admin.html / assets），网关直接出盘
	ImagesDir string // 图标静态文件目录（ui/images），网关出 /images/*，图标接口读写它
	Prefix    string // /app/customIcon
	Socket    string // unix socket 路径
	Listen    string // 额外监听，如 tcp:127.0.0.1:18080（调试用，可空）
	Normalize bool   // 是否规整 app_service 里的图标地址
	Heal      bool   // 是否按 trim_sac.entry 自愈 app_service / 网关映射
	DataDir   string // 网关自己的数据目录（门户密码、图标仓等），升级覆盖 app 目录不会丢
}

// Resolve 把命令行参数拼成完整配置：推导前端目录、图标目录与 socket 路径。
func Resolve(appDest, prefix, socket, listen string) (Config, error) {
	cfg := Config{Prefix: strings.TrimRight(prefix, "/"), Listen: listen}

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
	cfg.WebDir = PickWebDir(cfg.AppDest)
	cfg.ImagesDir = PickImagesDir(cfg.AppDest)

	if socket == "" {
		socket = filepath.Join(cfg.AppDest, SocketName)
	}
	cfg.Socket = socket
	return cfg, nil
}

// PickWebDir 定位 Vite 前端产物目录（<appdest>/web，含 portal.html / admin.html）。
// 找不到也返回默认位置，由健康检查与出盘时给出明确缺失提示。
func PickWebDir(appDest string) string {
	return filepath.Join(appDest, "web")
}

// PickImagesDir 定位图标静态目录（安装后是 ${TRIM_APPDEST}/ui/images）。
func PickImagesDir(appDest string) string {
	cands := []string{filepath.Join(appDest, "ui", "images"), filepath.Join(appDest, "images")}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && st.IsDir() {
			return c
		}
	}
	return cands[0]
}

// FileExists 判断路径是不是一个存在的普通文件。
func FileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// SplitListen 拆 "tcp:127.0.0.1:18080" / "unix:/tmp/x.sock" 这种监听地址。
func SplitListen(s string) (network, addr string) {
	if i := strings.Index(s, ":"); i > 0 {
		return s[:i], s[i+1:]
	}
	return "tcp", s
}

// FirstNonEmpty 返回第一个非空（去空白后）的字符串。
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// EnvBool 读布尔型环境变量，认 1/true/yes/on 与 0/false/no/off，其余回退默认值。
func EnvBool(key string, def bool) bool {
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
