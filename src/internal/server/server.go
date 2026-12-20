// Package server 是网关的 HTTP 门面：路由、健康检查、诊断接口、门户 API，
// 以及进程入口 Main。真正的活都在 internal/{api,proxy,portal,heal,store,iconurl,db} 里。
package server

import (
	"log"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/HKMV/fnos-custom-app/internal/api"
	"github.com/HKMV/fnos-custom-app/internal/config"
	"github.com/HKMV/fnos-custom-app/internal/heal"
	"github.com/HKMV/fnos-custom-app/internal/portal"
	"github.com/HKMV/fnos-custom-app/internal/proxy"
	"github.com/HKMV/fnos-custom-app/internal/safe"
	"github.com/HKMV/fnos-custom-app/internal/store"
	"github.com/HKMV/fnos-custom-app/internal/version"
)

// Server 持有网关的全部子系统。一个进程一个实例，并发安全。
type Server struct {
	cfg    config.Config
	portal *portal.Portal // 门户层：未授权给图标入口，授权后才放行管理界面
	proxy  *proxy.Proxy
	heal   *heal.Healer
	store  *store.Store
	api    *api.API // 图标接口（原生实现，不再调 index.cgi）

	reqCount atomic.Int64
}

// New 按配置把各子系统装配起来（图标接口走 psql）。
func New(cfg config.Config) *Server {
	return NewWithStore(cfg, api.NewPgStore())
}

// NewWithStore 允许测试注入内存 Store，其余装配与 New 完全一致。
func NewWithStore(cfg config.Config, st api.Store) *Server {
	stStore := store.New(cfg, version.Version)
	s := &Server{
		cfg:   cfg,
		store: stStore,
		heal:  heal.New(cfg, stStore),
		proxy: proxy.New(cfg),
	}
	s.api = api.New(cfg, st, api.Hooks{
		AfterList:  s.store.MaybeSave,
		AfterWrite: func(info api.WriteInfo) { safe.Go("afterWrite", func() { s.afterWrite(info) }) },
		AfterDelete: func(name string) {
			// 删图标：全部同步做完再回 200。
			//   1) 记墓碑 —— 仓只合并不缩水，没墓碑的话紧接着一次合并写/自愈对账
			//      会拿旧仓把这条刚删的图标连同 entry 一起补回来（实测 clash-party 复活）；
			//   2) 先摘 entry，再重建图标仓 —— 反过来的话 Rebuild 会把刚删的 entry 行
			//      一起写进快照，后续 restoreMissing 又照它补回来。
			s.store.MarkDeleted(name)
			s.uninstallEntry(name)
			if err := s.store.Rebuild(); err != nil {
				log.Printf("删图标后重建图标仓失败: %v", err)
			} else {
				log.Printf("删图标后重建图标仓: %s", name)
			}
		},
		FillIcon: proxy.FillIcon,
		Restart:  func() { safe.Go("reload", s.reload) },
	})
	return s
}

// ---------------------------------------------------------------- HTTP

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.reqCount.Add(1)

	pathInfo := r.URL.Path
	if strings.HasPrefix(pathInfo, s.cfg.Prefix) {
		pathInfo = pathInfo[len(s.cfg.Prefix):]
	}
	if pathInfo == "" {
		pathInfo = "/"
	}
	if !strings.HasPrefix(pathInfo, "/") {
		pathInfo = "/" + pathInfo
	}

	if pathInfo == "/__gateway/health" {
		s.serveHealth(w)
		return
	}

	// 第一层：门户。未授权只放行「看图标」相关的只读请求（以及门户页自己的前端资源），
	// 管理界面要密码。
	if s.portal != nil {
		if strings.HasPrefix(pathInfo, "/__portal") {
			s.servePortalAPI(w, r, pathInfo)
			return
		}
		// 首页永远是门户层，登录了也一样；管理界面挂在 /admin/* 上（历史入口 ?admin=1 也认），
		// 且必须已登录。未登录时 ?admin=1 也回门户，由门户里的「管理」按钮走密码流程。
		if pathInfo == "/" || pathInfo == "/index.html" || pathInfo == "/portal.html" {
			if !s.serveWeb(w, r, pathInfo) {
				s.portal.RenderPage(w, r)
			}
			return
		}
		if !s.portal.Authed(r) {
			if !portal.PortalAllows(pathInfo, r.Method) {
				// 接口级请求一律 401 JSON（别让 SPA 拿到半截 HTML 或 302），页面级请求导回门户
				if strings.HasPrefix(pathInfo, "/api/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
					writeJSON(w, http.StatusUnauthorized, map[string]any{
						"ok": false, "error": "需要管理密码", "portal": s.cfg.Prefix + "/",
					})
					return
				}
				http.Redirect(w, r, s.cfg.Prefix+"/", http.StatusFound)
				return
			}
		}
	}

	// 图标指向的裸端口服务（http://host:3430 这类）中继到不了，由网关在服务端代理进来
	if proxy.IsProxyPath(pathInfo) {
		s.proxy.Serve(w, r, pathInfo)
		return
	}

	if proxy.HasDotDot(pathInfo) {
		http.Error(w, "gateway: 非法路径", http.StatusBadRequest)
		return
	}

	// 前端出盘：管理 SPA 的深链（/admin/add、/admin/edit/1）、/assets/* 静态资源、
	// /images/* 图标文件、favicon。
	if s.serveWeb(w, r, pathInfo) {
		return
	}

	// 图标接口：原生实现（internal/api），与前端契约保持不变
	if strings.HasPrefix(pathInfo, "/api/") {
		if s.api.Serve(w, r, pathInfo) {
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "未知接口"})
		return
	}

	http.NotFound(w, r)
}

// ---------------------------------------------------------------- 写后置动作（都在 goroutine 里跑）

// afterWrite 是保存（新增/更新）成功后的后置规整：库里的地址抹成规范形态、
// 自愈 + 图标图片快照、按需同步系统图标（trim_sac.entry）、最后按库重存图标仓。
func (s *Server) afterWrite(info api.WriteInfo) {
	// 用户主动写了这个名字（新增/改名/保存）：解除墓碑，新数据才能进仓
	s.store.Revive(info.Name)
	if s.cfg.Normalize {
		if res, err := s.heal.Normalize(); err != nil {
			log.Printf("后置规整 app_service 失败: %v", err)
		} else if strings.TrimSpace(res) != "" {
			log.Printf("后置规整 app_service: %s", strings.ReplaceAll(strings.TrimSpace(res), "\n", " | "))
		}
	}
	// Healer.Run 里包含：访问路径还原 + 中继地址生成 + 补缺失行 + 补网关映射
	if s.cfg.Heal {
		if res, err := s.heal.Run(); err != nil {
			log.Printf("后置自愈失败: %v", err)
		} else if res != "" {
			log.Printf("后置自愈: %s", res)
		}
		// 刚上传的图存进快照表；升级覆盖掉的文件按快照写回
		s.heal.SyncImages("后置")
	}
	// 放在规整/自愈之后：能拿到生成好的 full_url 就直接用；
	// 拿不到（两项都关掉）InstallEntry 会自己按端口拼一个
	if info.Touch {
		s.heal.ApplyInstall(heal.InstallRequest{
			Name: info.Name, Title: info.Title, Icon: info.Icon,
			Port: info.Port, Path: info.Path, FullURL: info.FullURL, Install: info.Install,
		})
	}
	// 快照跟着数据走：写完就按库重存一份，别让升级前留下的是旧快照
	if err := s.store.Write(nil); err != nil {
		log.Printf("写图标快照失败: %v", err)
	}
}

// uninstallEntry 是用户主动删图标后的收尾：把桌面/手机 App 的 entry 条目一起摘掉。
// （图标仓的缩水在 DELETE 返回前已经同步做完，见 NewWithStore 的 AfterDelete。）
func (s *Server) uninstallEntry(serviceName string) {
	if res, err := s.heal.UninstallEntry(serviceName); err != nil {
		log.Printf("删图标后移除系统图标失败: %v", err)
	} else if res != "" {
		log.Printf("%s", res)
	}
}

// reload 是「重载服务」：规整 + 自愈 + 图片快照 + 图标仓对账。
func (s *Server) reload() {
	if s.cfg.Normalize {
		if res, err := s.heal.Normalize(); err != nil {
			log.Printf("重载规整 app_service 失败: %v", err)
		} else if strings.TrimSpace(res) != "" {
			log.Printf("重载规整 app_service: %s", strings.ReplaceAll(strings.TrimSpace(res), "\n", " | "))
		}
	}
	if s.cfg.Heal {
		if res, err := s.heal.Run(); err != nil {
			log.Printf("重载自愈失败: %v", err)
		} else if res != "" {
			log.Printf("重载自愈: %s", res)
		}
		s.heal.SyncImages("重载")
	}
	if res, err := s.store.Reconcile("重载"); err != nil {
		log.Printf("重载对账图标仓失败: %v", err)
	} else if res != "" {
		log.Printf("重载对账图标仓: %s", res)
	}
}
