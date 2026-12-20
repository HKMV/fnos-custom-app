# customIcon — fnOS 扩展图标管理（增强分支）

![fnOS](https://img.shields.io/badge/fnOS-%3E%3D1.1.3100-008000)
![version](https://img.shields.io/badge/version-3.0.4-green)
![license](https://img.shields.io/badge/license-MIT-purple)

用于自定义生成第三方应用、docker 应用及外部链接的图标快捷方式，兼容 App、http 与 https 访问。

## 这是什么

fnOS 上「扩展图标管理」第三方应用包的**增强分支**。上游 `FNOSP/App.Bin.customIcon` 是一个只有编译产物、没有前端与 CGI 源码的应用包；本仓库在把它真正跑通的过程中补上了三块上游没有的东西：

1. **统一网关**（`src/`，Go 源码）：`/app/customIcon` 入口 + `/p/<端口>/` 子路径反向代理，让图标在 FN Connect 中继下也能打开。
2. **自研前端**（`web/`，Vite + Vue 3 + UnoCSS）：门户 + 管理界面都是自己的源码，网关直接出盘（`app/web/`），不再依赖上游打包产物，也没有注入层。
3. **数据自愈**：`appcenter.app_service` 行被升级清掉时按 `trim_sac.entry` 补回；图标图片快照进数据库，升级不再需要重传。

> 基于 [FNOSP/App.Bin.customIcon](https://github.com/FNOSP/App.Bin.customIcon) 优化。

## 安装

- 目标系统：fnOS ≥ **1.1.3100**（统一网关 `gatewayPrefix` 从此版本开始可用）
- 架构：`x86_64`，包类型 `thirdparty`

安装后布局（`TRIM_APPDEST = /var/apps/customIcon`）：

```
/var/apps/customIcon/
├── customIcon.sock          # 网关监听的 Unix Socket，系统网关转发到此
├── web/                     # 前端产物（网关出盘）：portal.html / admin.html / assets/* / favicon.svg
├── ui/customIcon-gateway    # 网关二进制（门户 / 前端出盘 / 图标接口 / 反代全在这一个进程里）
├── ui/images/*.png          # 图标图片（网关出 /images/*，并快照进库）
└── ui/config                # 应用声明（appcenter 对账 app_service 用）
```

入口：`/app/customIcon`（系统先校验登录态，再转发给 socket，因此内网、系统域名、FN Connect 是同一个地址）。
上游的 `index.cgi` 已移除：图标接口由网关原生实现（`src/internal/api`），包里不再带无源码的编译产物。

## 使用

- **新增**：应用右上角【添加图标】→ 填表保存。多个图标建议先在应用内陆续加完，再前往【应用中心】>【已安装】>【扩展图标管理】>【应用设置】二次保存刷新图标。
- **修改**：同新增。图标不更新时硬刷新（Ctrl + F5）。
- **删除**：列表内删除后，点右上角【重载服务】。

## 保存时自动取图标

编辑界面的图标走「选择图片」（前端 canvas 居中裁成 1:1 再缩到 256×256，统一存 PNG），
也可以不传：**保存 / 更新时如果 `iconBase64` 为空，网关会按表单里配的访问地址去目标站点抓一个**。

- 内部链接：`访问端口` + `访问路径` → `http://127.0.0.1:<端口><路径>`（NAS 上的服务和网关同一台机器）
- 外部链接：`访问路径` 里的完整 URL 原样使用
- 抓取顺序：页面里 `<link rel="icon">` / `apple-touch-icon` → `/favicon.ico` → `/favicon.png` → `/apple-touch-icon.png`
- 只认文件魔数（PNG / JPEG / GIF / WebP / ICO / SVG），不信 `Content-Type`；单文件上限 256 KB，整体超时 6 s
- 自己传了图标就不覆盖；两处都没有（或抓取失败）则存默认图标 `ui/images/icon_256.png`，不影响保存。抓取失败日志里留一行
  `取图标失败（地址）：原因`，成功则是 `已从 <地址> 取到图标：image/png，base64 N 字节`

## 升级不丢图标

fnOS 装新版 `.fpk` 时会把 `appcenter.app_service` 里 `ui/config` 没声明的行清掉（本应用只剩
`customIcon.Application`），`trim_sac.entry` 里的自定义条目会被删掉或打成 `state='upgrading'`，
`ui/images/*.png` 跟着安装目录一起被覆盖。也就是说：**库里那两张表和安装目录里的图片，
都不是用户图标的安全副本。**

真正持久的两份数据放在升级碰不到的地方：

- **图标仓** `var/icons-snapshot.json`（`TRIM_PKGVAR`，和门户密码同目录）：`app_service` 行 + `entry` 行。
  后台写仓**只合并、不缩水** —— 库里只剩 `customIcon.Application` 时，仓里的用户行一条都不动
  （老版本每次启动照库重存，升级后把好快照覆盖成只剩 1 行，下一次升级就真的全没了）。
- **图片快照** `trim_sac.customicon_image_bak`：图标 PNG 字节（`images.go`）。

每次自愈（启动、每 60 秒、每次写操作后）都会做一次对账，幂等：

| 情况 | 处理 |
| --- | --- |
| 仓里有、库里没有 | 补回 `app_service` + `entry`（按 `service_name` 去重，不会插重复行） |
| 库里有、仓里没有 | 并进仓 |
| 用户在界面上删图标（`DELETE /api/services/<id>` 成功） | 摘掉 `entry` 行 + 按库重建仓（唯一允许缩水的路径） |

- 日志留一行 `从图标仓补回 app_service N 行 + 系统图标 M 行`。
- `customIcon.Application` 是 `ui/config` 声明、应用中心自己维护的那条：不进仓，也不参与「库里还有没有数据」的判断。
- `/__gateway/health` 的 `store` 段能看到仓在不在、几条、什么时候写的。

## 两层结构

打开 `/app/customIcon` 现在先落到**第一层门户**，而不是管理界面：

| 层 | 内容 | 怎么进 |
| --- | --- | --- |
| 第一层 门户 | 图标网格（`portal.html`），点一下直达目标应用（内网直连 / 中继前缀自动判定，规则与管理页一致） | 默认就是 `/` |
| 第二层 管理 | 管理界面（`admin.html`，前端路由 `/admin/`、`/admin/add`、`/admin/edit/<id>`）：新增 / 编辑 / 删除图标、重载服务、改密码 | 右上角「管理」，**要密码** |

密码不预置、不写在配置里：**第一次点「管理」时自己设**（至少 6 位，两次输入），之后每次都要输。
哈希与签名密钥存在 `<appdest 的父目录>/var/portal.json`（优先 `TRIM_PKGVAR`），升级覆盖 app 目录不会丢，
文件权限 `0600`，密码不落明文。

- 会话：HMAC 签名的 cookie，12 小时，`HttpOnly` + `SameSite=Lax`；改密码需要已登录且验证旧密码（入口在管理界面右上角「改密码」）。
- 防护：未登录时只放行**只读**的 `api/icons`（门户要渲染列表）、`/assets/`、`/favicon.*`、`/images/` 与 `/p/` 图标代理，写接口一律 401；访问 `/admin/*` 302 回门户。
- 门户（应用入口）不受管理登录控制：所有图标都列出来（`if_admin` 只影响 fnOS 自己的桌面/应用中心口径，不在门户里过滤）。
- 门户顶部显示可见图标数量；图标超过 8 个时出现搜索框（前端过滤，不发请求）。
- 首页 `/<prefix>/` **永远是门户**，登录了也一样；管理界面在 `/admin/` 上（历史入口 `?admin=1` 仍兼容，已授权时直接出管理界面）。
  管理界面右上角「返回入口」回门户。
- 页脚固定一行：`扩展图标管理 · HKMV/fnos-custom-app · 基于 FNOSP/App.Bin.customIcon 优化 · 内网直连/外网中继 · v<版本>`。
- 忘记密码：删掉 `var/portal.json`，下次点「管理」重新设置。
- 不想要门户（恢复成直接进管理界面）：`CUSTOMICON_PORTAL=0`。

验证：`tools/verify/verify-web.mjs` 用真浏览器（puppeteer-core）跑 21 条断言（门户渲染 / 点管理弹密码框 /
列表 / 新增 / 编辑改端口不丢不串 / 保存回列表 / 深链刷新 / 改密码框 / 深色 / 390px 移动端无横向溢出 / 无 4xx / 无 JS 报错）。

## 中继访问与 `/p/` 前缀代理

第三方应用普遍假设自己部署在站点根，而 FN Connect 只放行 `/app/customIcon` 这一个前缀。所以图标在手机上打不开，根因不是权限，而是**地址形态**：

| 形态 | 数据 | 结果 |
| --- | --- | --- |
| 裸端口 | `{"protocol":"http","port":"3430","path":"/"}` | 中继只转发 5666 上的 `/app/customIcon`，裸端口被拒 → 「暂无权限访问该服务」 |
| 路径形态 | `{"path":"/app/customIcon/p/3430/"}` | 走中继子路径，正常 |

两种表各存一份，别混：

| 表 | 用途 | `url` 形态 |
| --- | --- | --- |
| `appcenter.app_service` | Web 编辑表单维护的端口 + 路径 | `http://${host}:<port><path>`，另存生成的 `full_url` |
| `trim_sac.entry` | 桌面与手机 App 读这一列 | `{"path":"/app/customIcon/p/<port><path>"}`，另带 `gateway_prefix` / `gateway_socket` |

### 子路径代理做了什么（v2.5.3）

`/app/customIcon/p/<端口>/<rest>` → `http://127.0.0.1:<端口><rest>`，只连回环，端口来自路径，手机全程只与中继通信。这一版把「只改 HTML 文本」扩到运行时：

- **转发前删掉 `Accept-Encoding`**。否则上游回 gzip，字节级重写跑在压缩流上，内容损坏却仍标着 `Content-Encoding: gzip`，浏览器解压直接报 `Z_DATA_ERROR`（实测页面 `terminated`）。
- **HTML / CSS / JS 三类响应都重写**：注入 `<base>` 和一份运行期 shim；`href` / `src` / `url(/` / `fetch("/` 等根绝对路径补前缀。
- **shim 覆盖静态改不到的部分**：`fetch` / `XHR` / `WebSocket` / `EventSource` / `Worker` / `SharedWorker` 构造器、同源绝对地址（应用自己拼的 `location.origin + "/x"`、`wss://<host>/ws`）、DOM 上运行时赋值的 `src` / `srcset` / `poster` / `data-src`（`MutationObserver` + 初次全量扫描）。
- **每个 JS 响应都前置同一份 shim**：Worker / Service Worker 脚本里的 `fetch` 绕开页面 shim，只能在脚本本体里补；worker 里没有 `window`，shim 绑定 `self`。
- **Service Worker 注册直接拒绝**：它按站点根注册、接管后会把资源缓存错，让它失败比留一份脏缓存好排查。
- 响应头侧：改写 `Location`（同 host 同端口才改）、`Set-Cookie` 的 `Path`（去掉 `Domain` / `Secure`，局域网是 http）、剥 CSP，并把 `ETag` / `Last-Modified` 删掉（内容变了，旧校验器会让浏览器拿改写前的缓存）。

### 覆盖边界（说明清楚，不夸大）

| 场景 | 结果 |
| --- | --- |
| `fetch` / XHR / WebSocket / EventSource / Worker（含 worker 内发起） | ✅ 带前缀 |
| 同源绝对地址（`location.origin + "/x"`、`wss://<host>/ws`） | ✅ 带前缀 |
| DOM 运行时赋值的 `src` / `srcset` / 懒加载 `data-src` | ✅ 带前缀 |
| `import('/x.js')` 这种语法级动态导入 | ❌ 前缀代理拦不到，只能靠 `<base>` |
| 跨源地址 | ➖ 按设计不动，改了才真坏 |
| Service Worker 离线 / PWA 安装 | ➖ 中继下已禁用，功能退化 |
| 目标应用读 `location.origin` 在服务端渲染进 HTML | ✅ 同源绝对地址规则可覆盖，但仍是字符串匹配，不是协议级保证 |

一句话：**前缀代理能救「大多数应用」，救不了「必须在根路径部署」的应用**。这类应用正解是它自己支持 base path（Jellyfin / qBittorrent 那类都有配置项）。

## 前端 `web/`（Vite + Vue 3 + UnoCSS）

界面源码全部在 `web/`，构建产物落到 `app/web/` 并随 fpk 分发；网关自己出盘，不再有上游 `dist/index.html`，也没有注入层。

| 文件 | 内容 |
| --- | --- |
| `web/portal.html` / `web/admin.html` | 两个入口：门户页、管理界面（`vite.config.js` 里配了双入口，`base` 是 `/app/customIcon/`） |
| `web/src/portal/` | 门户：图标网格、搜索（≥9 个才出现）、右上角「管理」（已登录显示「进入管理」） |
| `web/src/admin/` | 管理：自写极简 history 路由（`/admin/`、`/admin/add`、`/admin/edit/<id>`），`api.js` 封接口，`views/ListView.vue`、`views/FormView.vue` |
| `web/src/shared/` | `base.js`（`BASE` / `request()` / `ApiError`）、`urls.js`（内网/中继判定、打开地址）、`state.js`（版本与访问方式）、组件 `PasswordDialog` / `Modal` / `ToastHost` / `AppFooter` |
| `web/src/styles/style.css` | 设计 token（浅/深色）、按钮/输入/表格/卡片/弹窗/页脚、≤860px 表格转卡片、≤720px 与 ≤420px 断点、粗指针放大热区 |
| `web/public/favicon.svg` | 自绘 SVG 图标（蓝色渐变圆角方 + 2×2 方块 + 加号），无上游署名；`ICON.PNG` / `ICON_256.PNG` / `app/ui/images/*.png` 都由它渲染 |
| `web/uno.config.js` | UnoCSS（presetUno + transformerDirectives），颜色映射到 CSS 变量 |

界面约定：访问路径只填内部服务端口后面的路径（`/` 或 `/panel`），「自定义URL」是只读预览（`/app/customIcon/p/<端口><路径>`，和网关 `iconurl` 同口径）；保存时端口和路径分字段提交，不会互相覆盖。已去掉历史上的「批量填端口」。图标删除按钮只在已选图标时出现，不单独占一行。

### 「打开」入口

列表每行（窄屏每张卡片）前有「打开」，门户每个图标本身也是原生 `<a href>`：当前页导航，Ctrl/中键点击由浏览器另开标签，移动端长按走系统链接菜单，`title` 显示完整目标地址。地址按当前访问方式自动切换，页脚显示 `内网直连` / `外网中继`：

| 当前访问方式 | 判定 | 打开地址 |
| --- | --- | --- |
| 内网直连 | `location.hostname` 为 `10.` / `172.16-31.` / `192.168.` / `127.` / `*.local` | `<当前协议>//<当前主机>:<端口><路径>` |
| 外网中继 | 其余（`*.fnos.net` 等） | `<当前站点>/app/customIcon/p/<端口><路径>` |
| 外部链接 | `url` 是完整 URL、解析不出端口 | 原样打开 |

判定只看地址栏，不额外发请求；拼不出地址时按钮置灰。

| 从哪里访问管理页 | 点「打开」跳到 |
| --- | --- |
| `http://192.168.10.10/app/customIcon/` | `http://192.168.10.10:8080/` |
| `https://abc123.fnos.net/app/customIcon/`（FN Connect） | `https://abc123.fnos.net/app/customIcon/p/8080/` |
| `https://nas.example.com/app/customIcon/`（反代域名） | `https://nas.example.com/app/customIcon/p/8080/` |

## 数据自愈

| 机制 | 说明 |
| --- | --- |
| `entry.state` | appcenter 安装/升级会把非 `config` 声明条目置成 `upgrading`，桌面只渲染 `running`。`cmd/install_callback`、`cmd/upgrade_callback` 事后置回，网关自愈再兜一层。 |
| `appcenter.app_service` | appcenter 按 `ui/config` 对账重建这张表，用户自建行被删、行 id 每次都变。`src/internal/heal/heal.go` 启动时、每 60 秒、每次写请求后：先跟图标仓对账补回缺失行，再按 `trim_sac.entry` 补齐（幂等，`CUSTOMICON_HEAL=0` 可关）。 |
| 图标图片 | 图标接口把上传的 png 写在 `ui/images/`，升级整包覆盖就没了。`src/internal/heal/images.go` 快照进 `trim_sac.customicon_image_bak`（`file_name` / `data bytea` / `size`，走 psql stdin），文件缺失或 0 字节时写回。 |

## 图标接口（原生实现，`src/internal/api`）

存储仍是 `appcenter.app_service`（psql 读写，见 `pgsql.go`），HTTP 契约与前端保持不变：

| 接口 | 说明 |
| --- | --- |
| `GET /api/icons?page=&pageSize=&service_name=&title=` | 列表（分页 + ILIKE 过滤），`{data,page,size,total}`，空结果 `data` 是 `[]` |
| `GET /api/services/<id>` | 单条（`service_name` 不带 `customIcon.` 前缀，编辑页直接回填） |
| `POST /api/services` | 新增 → 201 空 body；重名 409、名字不合法 400 |
| `PUT /api/services/<id>` | 更新 → 200 空 body；按 id 更新，可改 `service_name`（重名 409） |
| `DELETE /api/services/<id>` | 删除 → 200 空 body，幂等 |
| `GET /api/check/<name>` | 重名检查 `{count:N}`（名字带不带 `customIcon.` 都认） |
| `GET /api/restartService/<id>` | 重载：规整 + 自愈 + 图片快照 + 图标仓对账（异步） |

写侧口径统一在 `canonicalize` / 读侧在 `present` + `decodeRowURL`（规则在 `internal/iconurl`）：内部服务存
`url=http://${host}:<端口><路径>`、`full_url=<前缀>/p/<端口><路径>`、`url_type=1`；外部链接原样存、`url_type=2`。
请求里 `iconBase64` 非空 → 写文件 `ui/images/<name>.<ext>`；`iconBase64` 为空串 → 回退默认图标；没有这个字段 → 沿用原图。
请求带 `ci_install_system` 时，保存后按它同步 `trim_sac.entry`（装/卸系统图标）。

健康检查 `/__gateway/health` 会输出 `api: native`、`images_dir`、`heal`、`images`、`store` 段；自愈出错不影响请求。

## 代码结构

```
.                                      fnOS 包本体（manifest / cmd/ / config/ / ICON*.PNG）
web/                                   前端源码（Vite + Vue 3 + UnoCSS）
├── portal.html / admin.html           双入口
├── vite.config.js                     base=/app/customIcon/，outDir=../app/web
├── uno.config.js                      UnoCSS 配置
├── public/favicon.svg                 自绘图标
└── src/
    ├── styles/style.css               设计 token / 组件样式 / 响应式 / 深色
    ├── shared/                        base.js（请求）、urls.js（地址判定）、state.js、toast.js、components/*
    ├── portal/                        PortalApp.vue
    └── admin/                         router.js、api.js、AdminApp.vue、views/{ListView,FormView}.vue
src/                                   Go 源码（module github.com/HKMV/fnos-custom-app）
├── go.mod
├── cmd/customIcon-gateway/main.go     进程入口（薄封装，只调 internal/server.Main）
└── internal/
    ├── version/                       版本号（唯一来源）
    ├── config/                        配置解析（appdest / prefix / socket / web / images）
    ├── db/                            psql 调用与 SQL 字面量转义
    ├── iconurl/                       图标 URL 形态规则（端口/路径解析、中继前缀换算、规范形态）
    ├── store/                         图标仓（icons-snapshot.json）读写、合并、与库对账
    ├── heal/                          自愈流水线：entry→app_service 补齐、图片快照表、系统图标增删
    ├── portal/                        门户层：密码、cookie、访问方式判定、返回门户悬浮按钮
    ├── api/                           原生图标接口（store 接口 + PgStore(psql) + MemoryStore、图标文件读写）
    ├── proxy/                         /p/<端口>/ 子路径反向代理、shim 注入、保存时抓图标（FillIcon）
    ├── safe/                          后台 goroutine 的 recover 兜底：panic 只记日志+栈，不带崩网关进程
    └── server/                        HTTP 路由、前端出盘（web.go）、门户接口、健康检查与诊断、写后置动作
app/                                   进包的运行目录（app.tgz 只打 web/ 与 ui/）
├── web/                               前端构建产物（portal.html / admin.html / assets/* / favicon.svg）
└── ui/                                customIcon-gateway（网关）+ images/ + config
cmd/                                   fnOS 生命周期脚本（bash；文件名是 appcenter 的调用协议，必须留在顶层）：
  main                                 start / stop / restart / status / log / fix（进程内还有 __supervise 守护模式，见下）
  install_callback / upgrade_callback  装完、升级后恢复桌面条目状态并修正历史数据形态
  *_init / uninstall_* / config_*      6 个占位钩子（该阶段无动作，统一 no-op）
  lib/common.sh                        install/upgrade 回调共用的连库与条目状态恢复
tools/
├── build/                             产物构建
│   ├── build-frontend.ps1             构建 web/ → app/web（Vite），并校验产物
│   ├── build-gateway.ps1              交叉编译网关 → build/customIcon-gateway，并拷到 app/ui 校验 md5
│   └── pack.py                        校验（版本 / 网关 md5 / 前端产物是否最新）+ 打 build/customIcon_<版本>_x86_64.fpk
├── verify/                            验证脚本（本机 + NAS）
│   ├── verify.sh                      NAS 上逐项断言
│   ├── verify-web.mjs                 真浏览器 21 条：门户 / 管理 / 新增 / 编辑 / 深色 / 移动端
│   └── verify-{open,proxy-dom}.mjs    「打开」与中继前缀代理断言
├── mock/                              验证用的假目标：fakeapp.js（前缀代理断言用）
└── diag/                              只读诊断（NAS 上跑）：diagnose-icons.sh 图标丢失、relay-what.sh 中继取证
```

数据流：`浏览器 → 系统网关 → unix socket → customIcon-gateway →（门户鉴权 / 前端出盘 / 原生图标接口 internal/api）→ PostgreSQL`，
`/p/<端口>/` 走 `src/internal/proxy` 直连应用端口。持久数据只有两处：`TRIM_PKGVAR` 下的图标仓/门户密码，以及库里的图片快照表。

## 进程守护（崩溃自动重启）

`cmd/main start` 先拉起一个 bash 守护循环（`cmd/main __supervise`，`setsid` 脱离调用方的进程组），再由它反复拉起 `customIcon-gateway`：

- 网关意外退出（panic / 被杀 / OOM）→ 日志记一行 `守护：网关 pid N 意外退出（code=...，存活 Ns），2 秒后自动重启` 并立刻重新拉起，界面重新打开就能用；
- `cmd/main stop` → 先立停止标记（`$TRIM_PKGVAR/gateway.stop`）再收掉守护和网关，守护不会把它拉回来（`start` 会清掉标记）；
- pid 文件：`supervisor.pid`（与 `app.pid` 同值，守护）、`gateway.pid`（当前网关进程）；旧版本遗留的「`app.pid` 直接是网关」在 `start` / `stop` 里也认得出来，会被收编成带守护的形态；
- 后台 goroutine（写后置动作、周期自愈、启动对账）统一走 `src/internal/safe`：panic 只记 `panic 已拦截（xxx）: ...` 和调用栈，不再把整个进程带崩；
- 排障：`bash /var/apps/customIcon/cmd/main log | tail -n 50` —— 崩溃栈（`panic:` / `signal SIGSEGV` / `fatal error:`）和守护的重启记录都落在同一份 `app.log`。

## 构建

```bash
# 1. 构建前端：web/ → app/web（首次会自动 npm install）
powershell -File tools/build/build-frontend.ps1

# 2. 交叉编译网关（产物是 linux/amd64 静态 ELF），顺手拷进 app/ui 并校验 md5
powershell -File tools/build/build-gateway.ps1

# 3. 打包：先校验版本 / 网关二进制 / 前端产物是否最新，再出 app.tgz 与 fpk
python tools/build/pack.py --write     # 不加 --write 只校验并打印计划
```

`.gitignore` 排除了 `build/`（编译产物与 fpk 输出）与 `web/node_modules/`；`app/web/` 是构建产物，跟旧版 `app/dist` 一样入库。

## 验证

| 命令 | 覆盖 |
| --- | --- |
| `go test ./...`（在 `src/`） | 前端出盘（门户 / 管理 SPA / assets / images / 防穿越）、前缀重写、gzip 协商、Location、JS 注入、自愈 SQL、门户鉴权、原生图标接口（列表/CRUD/409/404/重名检查/重载、图标落盘、地址形态规整） |
| `GW_BASE=http://<host>:<port>/app/customIcon/ PORTAL_PW=<管理密码> node tools/verify/verify-web.mjs` | 真浏览器 21 条：门户渲染与页脚、点管理弹密码框、列表、新增表单与自定义 URL 预览、编辑改端口不丢不串、保存回列表、深链刷新、改密码框、深色、390px 移动端无横向溢出、无 4xx、无 JS 报错 |
| `node tools/verify/verify-proxy-dom.mjs` | 真浏览器：无根路径泄漏 / 无 4xx / SW 被拦 / 静态+运行时资源带前缀 / Worker 内 fetch / WebSocket 101 透传 |
| `node tools/verify/verify-open.mjs` | 「打开」四种情况真的加载出应用页面 |
| `bash tools/verify/verify.sh` | 在 NAS 上逐项断言数据形态、网关版本、前端产物、代理路由、图片快照 |

前缀代理的验证需要一个假面板：`tools/mock/fakeapp.js` 会 gzip、发 `url(/`、三种引号 `fetch`、运行时赋值 `img.src`、注册 SW、建 Worker、做真 WS 升级、302 到自己的绝对地址。跑法是把它放在目标端口起一个进程，再由网关代理到它：

```bash
node tools/mock/fakeapp.js &                  # 假面板，默认 18081
CUSTOMICON_HEAL=0 build/customIcon-gateway \
  --listen tcp:0.0.0.0:18080 --prefix /app/customIcon \
  --appdest app/ui --socket /tmp/gw.sock &    # proxy 断言不依赖前端产物，--appdest 指到含 images/ 的目录即可

GW_HOST=127.0.0.1 GW_PORT=18080 APP_PORT=18081 node tools/verify/verify-proxy-dom.mjs
```

> 注意：Docker Desktop 的端口映射在 Windows 上只出现在 WSL vEthernet 地址（如 `172.21.208.1`），`127.0.0.1` 连不通，验证脚本用 `GW_HOST` 指定。

## 已知限制

- 图标接口已由网关原生实现，不再调用 `index.cgi`；老版本留在库里的 `/cgi/ThirdParty/customIcon/index.cgi/?toURL=...` 形态由启动规整 / 自愈改写成 `/app/customIcon/p/<端口><路径>`（`CUSTOMICON_NORMALIZE=0` 可关）。已有图标要立刻修正：

  ```bash
  bash /var/apps/customIcon/cmd/main fix
  ```

- 旧库里 `url` 形态不一的记录在读取时由 `decodeRowURL` 统一归位（`http://${host}:<端口><路径>` + `full_url`），不用手工改库。
- 中继流量落在 `10.126.126.0/24` 隧道网段，抓 5666 抓不到，排障用 `tools/diag/relay-what.sh`。

## 变更历史

| 版本 | 主题 |
| --- | --- |
| **3.0.4** | **网关崩溃自动重启 + 后台 panic 兜底 + 列表显示「系统图标」开关**：① 后台 goroutine 里的 panic 会把整个网关进程带崩（Go 只在 net/http 请求处理器里自动 recover），socket 没人接之后 fnOS 的应用窗口只剩一行 `Not Found` → 新增 `src/internal/safe`（`Do` / `Go` / `Recover`），`afterWrite`、`reload`、启动规整与对账、socket 服务、周期自愈每轮全部套 recover，panic 只记 `panic 已拦截（…）` + 调用栈到 `app.log`；② `cmd/main` 加 bash 守护循环（`__supervise`，`setsid` 脱离调用方进程组；`supervisor.pid` / `app.pid` 是守护、`gateway.pid` 是网关）：网关意外退出（panic / 被杀 / OOM）2 秒后自动拉起，`stop` 先立 `gateway.stop` 标记不会被拉回，并发 `start` 只留一个守护，旧版「`app.pid` 就是网关」的遗留进程与孤儿网关会被收编；③ 管理列表新增「系统图标」列（宽屏表格 `显示` / `不显示` 标签、移动端卡片一行），数据来自 `__portal/installed`，新增 `style.css` `.tag-ok` |
| **3.0.3** | **「显示在 NAS 桌面」图标不对（entry.icon 路径口径）**：① 桌面端把 `trim_sac.entry.icon` 直接当图片 URL 用（桌面 JS `icon: `${e.icon}?size=256``），真机 entry 行里是完整静态路径 `/app-center-static/serviceicon/customIcon/ui/images/<file>`；3.0.0~3.0.2 的 `InstallEntry` 把库里 `app_service.icon`（`ui/images/<file>`）原样写进 entry，桌面请求 `/ui/images/<file>?size=256` → 404，于是关掉再打开开关后图标不对 → 新增 `store.EntryIcon` 统一把 `ui/images/…`、老 `images/…`、完整路径归一成完整静态路径，`InstallEntry` / 快照补回 / `EntryInsertSQL` 全部走它；新增 `healEntryIconSQL`，每次自愈把已写坏的 entry 行补成完整路径（升级后旧行自动修好）；② 老库里 `app_service.icon` 是完整静态路径时 `api.present` 不认识（只 `TrimPrefix("ui/")`），接口给出的 icon 落到 `/images/*` 之外、`iconBase64` 读不到文件，编辑页变成「没图标」，再保存一次就把用户图标冲成默认 `icon_256.png` → 新增 `iconForAPI`，三种形态都归成 `images/<file>` 并正常给出 `iconBase64` |
| **3.0.2** | **升级不丢图标（非 PNG 图标 + 还原截断）+ 门户不受管理登录控制**：① 「按访问地址自动取图标」抓到的 favicon 是 `.ico/.svg/.jpg/.gif/.webp`，而 `heal.imageFileNameOK` 只认 `.png`，这类图标从不进 `customicon_image_bak`，升级整包覆盖 `ui/images` 后补不回来 → 快照/还原放开 `png/jpg/jpeg/gif/webp/svg/ico`（仍拦路径分隔符与 `..`）；② 还原出来的图被截成 ≤57 字节：Postgres `encode(bytea,'base64')` 按 76 字符折行，`parseImageDump` 只读第一行，且启动「还原 → 快照」会把截断后的文件回写覆盖唯一备份 → SQL 改 `replace(encode(data,'base64'), E'\n', '')`，解析器把续行拼回再解码；③ 门户去掉 `if_admin` 未登录过滤，应用入口不再受管理登录控制（`if_admin` 只影响 fnOS 桌面/应用中心口径） |
| **3.0.1** | **「显示在 NAS 桌面」开关修复 + 删图标不再复活**：编辑页开关回显永远为关（表单里是短名 `xxx`，`__portal/installed` 给的是全名 `customIcon.xxx`，`syncInstall` 没补前缀）；删图标后 entry / app_service 行会复活（`AfterDelete` 先 `Rebuild` 再异步摘 entry，重建的仓把刚删的 entry 写进快照，随后的自愈照快照补回 —— 改成同步顺序：记墓碑 → 摘 entry → 重建仓）；图标仓合并写复活（`Store` 加墓碑 `deadSvc`/`deadEnt`，`mergeSnapshot`、`restoreMissing` 跳过墓碑，`Revive` 在保存/重新打开开关时解除，`DumpEntries` 改返回 `(rows, ok)` 区分读失败与读到空）；服务名放开连字符（`clash-party` 这类老数据，前后端校验与提示同步）；`EntryTitleSQL` 多态报错改用 `to_json('x'::text)::text` |
| **3.0.0** | **图标接口原生实现**：新增 `src/internal/api`（`Store` 接口 + `PgStore`(psql) + `MemoryStore`、`/api/icons` `/api/services[/<id>]` `/api/check/<name>` `/api/restartService/<id>`），读写口径统一（内部服务 `http://${host}:<端口><路径>` + `<前缀>/p/…`，外链原样，单条与列表字段一致）；从包内移除上游 `index.cgi`，删掉只为黑盒 CGI 存在的胶水（CGI 执行桥 `proxy/cgi.go`、URI 伪装/`-uri-mode`、老前缀响应体改写、自重定向拦截、读侧 JSON 兜底 `NormalizeIconResponse`、`proxy/service.go` 写侧改写）；`config` 去掉 `CGIPath/WorkDir/URIMode`，`heal.ImagesDir` 改用 `cfg.ImagesDir`；`/__gateway/health` 改为 `api: native` + `images_dir`；诊断端点改走 `api.List`；测试删假 CGI（`testdata/fakecgi`）并新增原生接口用例（api 包 + server 包）；前端重写为 Vite + Vue 3 + UnoCSS 工程（`web/` → `app/web/`，双入口 portal/admin，自写极简路由与组件，去掉上游 `app/dist` 与 overlay 注入层，删掉「批量填端口」）；网关新增前端出盘（`server/web.go`）与 `/images/*` 出盘（老 CGI 读 `../dist/images` 会 500），空 body 的写接口按成功处理；新自绘 SVG 图标（`favicon.svg` / `ICON*.PNG` / `ui/images/*`，无上游署名）；图标存储重构：图标仓（`var/icons-snapshot.json`）只合并不缩水、每次自愈对账补回、删图标同步摘 `entry` 并重建仓；`customIcon.Application` 不再算「库里还有数据」；Go 代码改成官方布局并收进 `src/`（`src/go.mod` + `src/cmd/customIcon-gateway` + `src/internal/`），按职责拆包（config / db / iconurl / store / heal / portal / proxy / server）；`cmd/` 只留 fnOS 协议脚本（`main` + 8 个钩子），公共连库逻辑进 `cmd/lib/common.sh`，`main` 补 `restart` 与用法；`tools/` 按作用分成 build / verify / mock / diag，打包流程固化进 `tools/build/pack.py`（可复现出包，Go 源码不进 fpk）；删掉上游重复的 `app/config/`（privilege/resource 只认包根 `config/`），`cmd/main status` 未运行改返回 3（fnOS 约定） |
| **2.6.0** | 拆成两层：默认打开是图标门户，点图标直达应用；管理界面移到密码后面（首次自己设、存 `var/portal.json`、12h 会话、`if_admin` 登录前隐藏、`CUSTOMICON_PORTAL=0` 可退回） |
| 2.5.4 | 发布者信息改为 HKMV，README / LICENSE 只留一行上游署名 |
| **2.5.3** | 中继前缀代理真正覆盖运行时地址：删 `Accept-Encoding` 修复 gzip 损坏；HTML/CSS/JS 全重写；shim 覆盖 fetch/XHR/WS/Worker/同源绝对地址/DOM 属性；每个 JS 前置 shim（worker 内生效）；SW 注册拒绝 |
| 2.5.0–2.5.2 | 界面覆盖层（移动端卡片化、页脚收成一行）、「打开」改原生 `<a>` 当前页导航、中继代理逐轮修复（`(` 后误写成反引号、`br`/`zstd` 透传、Location 绝对地址） |
| 2.4.9 | 图标图片持久化：快照进 `trim_sac.customicon_image_bak`，自愈写回；`health.images` |
| 2.4.7 | 手机 App 点图标报「暂无权限」：根因是 `entry.url` 端口形态，改成路径形态；`healEntryPathURLSQL` |
| 2.4.6 | 访问路径与自定义 URL 分离（`full_url` 自动生成、只读）；图标名 `"` / `\` 前后缀清理 |
| 2.4.5 | `app_service` 自愈（按 `trim_sac.entry` 补行 + 补网关映射） |
| 2.4.3 | `/p/<port>/` 反向代理上线；裸端口行迁移；中继拒绝发生在 `trim-connect`，与 `authorization_path` 无关 |
| 2.4.2 | 升级后图标消失：`state='upgrading'` 不自动恢复，回调置回 `running` |
| 2.4.1 | 网关按老 CGI 世界观跑（`REQUEST_URI` 报旧路径、CGI 工作目录取 `ui/`），修「重定向你太多次」 |
| 2.4.0 | 入口迁到统一网关 `/app/customIcon`，网关接管 service 生命周期 |

工具清单见 `tools/`：`build/` 出包、`verify/` 验证、`mock/` 假目标、`diag/` 只读诊断（图标丢失、中继取证）。会写库的一次性修复脚本已删除，对应能力由网关自愈（`src/internal/heal`）与 `cmd/upgrade_callback` 承担。
