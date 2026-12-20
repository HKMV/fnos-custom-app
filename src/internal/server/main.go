package server

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HKMV/fnos-custom-app/internal/config"
	"github.com/HKMV/fnos-custom-app/internal/portal"
	"github.com/HKMV/fnos-custom-app/internal/safe"
	"github.com/HKMV/fnos-custom-app/internal/version"
)

// Main 是网关进程入口（cmd/customIcon-gateway 只做一层薄封装）。
func Main() {
	log.SetFlags(0)
	log.SetPrefix("customIcon-gateway: ")

	appDest := flag.String("appdest", config.FirstNonEmpty(os.Getenv("TRIM_APPDEST"), ""), "应用 target 目录（默认取 TRIM_APPDEST，回退到可执行文件所在目录）")
	prefixFlag := flag.String("prefix", config.FirstNonEmpty(os.Getenv("CUSTOMICON_GATEWAY_PREFIX"), "/app/customIcon"), "网关前缀")
	sockFlag := flag.String("socket", config.FirstNonEmpty(os.Getenv("CUSTOMICON_SOCK"), ""), "unix socket 路径（默认 <appdest>/customIcon.sock）")
	listenFlag := flag.String("listen", config.FirstNonEmpty(os.Getenv("CUSTOMICON_LISTEN"), ""), "额外监听地址，例 tcp:127.0.0.1:18080 或 unix:/tmp/x.sock")
	normalizeOnce := flag.Bool("normalize-once", false, "只执行一次 app_service 地址规整后退出")
	showConfig := flag.Bool("print-config", false, "打印解析后的配置后退出")
	flag.Parse()

	cfg, err := config.Resolve(*appDest, *prefixFlag, *sockFlag, *listenFlag)
	if err != nil {
		log.Fatalf("配置解析失败: %v", err)
	}
	cfg.Normalize = config.EnvBool("CUSTOMICON_NORMALIZE", true)
	cfg.Heal = config.EnvBool("CUSTOMICON_HEAL", true)
	// 门户密码要活过升级：优先 TRIM_PKGVAR，其次 <appdest 的父目录>/var
	cfg.DataDir = config.FirstNonEmpty(os.Getenv("CUSTOMICON_DATADIR"), os.Getenv("TRIM_PKGVAR"),
		filepath.Join(filepath.Dir(cfg.AppDest), "var"), cfg.AppDest)

	// 注意：New 会拿 cfg 建 store/heal/proxy，上面几个字段必须先落进 cfg，否则图标仓路径是空的
	s := New(cfg)

	if *showConfig {
		out, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(string(out))
		return
	}

	if *normalizeOnce {
		res, err := s.heal.Normalize()
		fmt.Println(res)
		if err != nil {
			fmt.Fprintln(os.Stderr, "规整失败:", err)
			os.Exit(1)
		}
		return
	}

	log.Printf("version=%s prefix=%s appdest=%s web=%s images=%s",
		version.Version, cfg.Prefix, cfg.AppDest, cfg.WebDir, cfg.ImagesDir)

	s.portal = portal.New(cfg.DataDir, cfg.Prefix, cfg.WebDir)
	if s.portal.Configured() {
		log.Printf("门户：已启用，管理入口需要密码（%s）", s.portal.Path())
	} else {
		log.Printf("门户：已启用，首次点「管理」时设置密码（%s）", s.portal.Path())
	}
	if config.EnvBool("CUSTOMICON_PORTAL", true) == false {
		s.portal = nil
		log.Printf("门户：CUSTOMICON_PORTAL=0，退化为直接进管理界面")
	}

	for _, page := range []string{"portal.html", "admin.html"} {
		if _, err := os.Stat(filepath.Join(cfg.WebDir, page)); err != nil {
			log.Printf("警告: 未找到前端页面 %s（先跑 tools/build/build-frontend.ps1 生成 app/web）", filepath.Join(cfg.WebDir, page))
		}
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
		// Windows 上没有 unix socket：仅当显式给了 -listen 调试地址时才降级继续
		if cfg.Listen == "" {
			log.Fatalf("监听 %s 失败: %v", cfg.Socket, err)
		}
		log.Printf("警告: unix socket 不可用（%v），仅使用调试监听 %s", err, cfg.Listen)
		ln = nil
	}
	if ln != nil {
		if err := os.Chmod(cfg.Socket, 0o666); err != nil {
			log.Printf("警告: chmod socket 失败: %v", err)
		}
		log.Printf("已监听 unix socket: %s", cfg.Socket)
	}

	srv := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 30 * time.Second,
	}
	if ln != nil {
		safe.Go("unix socket 服务", func() {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("socket 服务退出: %v", err)
			}
		})
	}

	if cfg.Listen != "" {
		network, addr := config.SplitListen(cfg.Listen)
		ln2, err := net.Listen(network, addr)
		if err != nil {
			log.Fatalf("监听 %s 失败: %v", cfg.Listen, err)
		}
		log.Printf("已监听 %s:%s（调试）", network, addr)
		srv2 := &http.Server{Handler: s, ReadHeaderTimeout: 30 * time.Second}
		safe.Go("调试监听服务", func() {
			if err := srv2.Serve(ln2); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("调试监听退出: %v", err)
			}
		})
	}

	if s.cfg.Normalize {
		safe.Go("启动时规整", func() {
			if res, err := s.heal.Normalize(); err != nil {
				log.Printf("启动时规整 app_service 失败（不影响运行）: %v", err)
			} else if strings.TrimSpace(res) != "" {
				log.Printf("启动时规整 app_service: %s", strings.ReplaceAll(strings.TrimSpace(res), "\n", " | "))
			}
		})
	}

	// 升级会把 app_service 与 entry 丢成空壳——这是灾备，跟「自愈」开关无关：
	// 每次启动都拿「图标仓」和库对一次账（幂等，缺的补回、新的并进仓）。
	safe.Go("启动时对账", func() {
		if res, err := s.store.Reconcile("启动时"); err != nil {
			log.Printf("启动时对账图标仓失败（不影响运行）: %v", err)
		} else if res != "" {
			log.Printf("启动时对账图标仓: %s", res)
		}
	})

	// 自愈：appcenter 升级时会按 ui/config 重建 app_service，用户自建的图标行被清掉，
	// 页面列表就「暂无数据」。这里按 trim_sac.entry 定时补回，并给路径型条目补网关映射。
	if s.cfg.Heal {
		s.heal.Start(time.Minute)
	}

	select {}
}
