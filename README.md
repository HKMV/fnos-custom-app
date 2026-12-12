# customIcon — fnOS 扩展图标管理（增强分支）

![fnOS](https://img.shields.io/badge/fnOS-%3E%3D1.1.3100-008000)
![version](https://img.shields.io/badge/version-2.7.10-green)
![license](https://img.shields.io/badge/license-MIT-purple)

用于自定义生成第三方应用、docker 应用及外部链接的图标快捷方式，兼容 App、http 与 https 访问。

## 这是什么

fnOS 上「扩展图标管理」第三方应用包的**增强分支**。上游 `FNOSP/App.Bin.customIcon` 是一个只有编译产物、没有前端与 CGI 源码的应用包；本仓库在把它真正跑通的过程中补上了三块上游没有的东西：

1. **统一网关**（`gateway/`，Go 源码）：`/app/customIcon` 入口 + `/p/<端口>/` 子路径反向代理，让图标在 FN Connect 中继下也能打开。
2. **界面覆盖层**（`overlay/`）：移动端适配、列表卡片化、页脚、每行「打开」入口。
3. **数据自愈**：`appcenter.app_service` 行被升级清掉时按 `trim_sac.entry` 补回；图标图片快照进数据库，升级不再需要重传。

> 基于 [FNOSP/App.Bin.customIcon](https://github.com/FNOSP/App.Bin.customIcon) 优化。

## 安装

- 目标系统：fnOS ≥ **1.1.3100**（统一网关 `gatewayPrefix` 从此版本开始可用）
- 架构：`x86_64`，包类型 `thirdparty`

安装后布局（`TRIM_APPDEST = /var/apps/customIcon`）：

```
/var/apps/customIcon/
├── customIcon.sock          # 网关监听的 Unix Socket，系统网关转发到此
├── customIcon-gateway       # 网关二进制
├── ui/index.cgi             # 上游业务逻辑（编译产物，无源码）
├── ui/images/*.png          # 图标图片，被网关快照进库
└── dist/index.html          # SPA（上游构建产物 + overlay 注入）
```

入口：`/app/customIcon`（系统先校验登录态，再转发给 socket，因此内网、系统域名、FN Connect 是同一个地址）。老 CGI 通道 `/cgi/ThirdParty/customIcon/index.cgi/` 仅作兼容保留。

## 使用

- **新增**：应用右上角【添加图标】→ 填表保存。多个图标建议先在应用内陆续加完，再前往【应用中心】>【已安装】>【扩展图标管理】>【应用设置】二次保存刷新图标。
- **修改**：同新增。图标不更新时硬刷新（Ctrl + F5）。
- **删除**：列表内删除后，点右上角【重载服务】。

## 保存时自动取图标

编辑界面的图标只能走「选择图片」（`el-upload` 是受控组件，脚本往 `input[type=file]` 塞 File 不会进 Vue 的表单模型，
实测请求体里 `iconBase64` 仍是空串），所以取图标放在网关侧：**保存 / 更新时如果 `iconBase64` 为空，
就按表单里配的访问地址去目标站点抓一个**。

- 内部链接：`访问端口` + `访问路径` → `http://127.0.0.1:<端口><路径>`（NAS 上的服务和网关同一台机器）
- 外部链接：`访问路径` 里的完整 URL 原样使用
- 抓取顺序：页面里 `<link rel="icon">` / `apple-touch-icon` → `/favicon.ico` → `/favicon.png` → `/apple-touch-icon.png`
- 只认文件魔数（PNG / JPEG / GIF / WebP / ICO / SVG），不信 `Content-Type`；单文件上限 256 KB，整体超时 6 s
- 自己传了图标就不覆盖；两处都没有则原样转发。抓取失败不影响保存，日志里留一行
  `取图标失败（地址）：原因`，成功则是 `已从 <地址> 取到图标：image/png，base64 N 字节`

## 两层结构

打开 `/app/customIcon` 现在先落到**第一层门户**，而不是管理界面：

| 层 | 内容 | 怎么进 |
| --- | --- | --- |
| 第一层 门户 | 图标网格，点一下直达目标应用（内网直连 / 中继前缀自动判定，规则与管理页一致） | 默认就是 |
| 第二层 管理 | 原来的 SPA：新增 / 编辑 / 删除图标、重载服务 | 右上角「管理」，**要密码** |

密码不预置、不写在配置里：**第一次点「管理」时自己设**（至少 6 位，两次输入），之后每次都要输。
哈希与签名密钥存在 `<appdest 的父目录>/var/portal.json`（优先 `TRIM_PKGVAR`），升级覆盖 app 目录不会丢，
文件权限 `0600`，密码不落明文。

- 会话：HMAC 签名的 cookie，12 小时，`HttpOnly` + `SameSite=Lax`；改密码需要已登录且验证旧密码。
- 防护：未登录时只放行**只读**的 `api/icons`（门户要渲染列表）与 `/p/` 图标代理，写接口一律 401；访问其它内部页面 302 回门户。
- 只显示 `if_admin=f` 的图标给未登录者，管理员专属图标登录后才出现。
- 门户顶部显示可见图标数量；图标超过 8 个时出现搜索框（前端过滤，不发请求）。
- 首页 `/<prefix>/` **永远是门户**，登录了也一样；管理界面在 `?admin=1` 上（未登录访问它同样回门户）。
  从管理界面左下角的「入口」按钮（窄屏收成左上角圆钮）回到门户。
- 忘记密码：删掉 `var/portal.json`，下次点「管理」重新设置。
- 不想要门户（恢复成直接进管理界面）：`CUSTOMICON_PORTAL=0`。

验证：`tools/verify-portal.mjs` 用真浏览器跑 17 条断言（默认门户 / 两种图标地址形态 / 写接口被拦 / 首次设密码 /
退出回门户 / 错密码提示 / 正确密码放行 / 换设备仍需密码 / 无 JS 报错），配 `tools/mockcgi/index.cgi` 可脱离真机复现。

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

## 界面覆盖层 `overlay/`

`app/dist/index.html` 是上游构建产物、没有前端源码，所以界面改动以覆盖层形式随包分发 —— `index.cgi` 从磁盘读 `dist/index.html`，改完不需要重编译 Go 产物。

| 文件 | 内容 |
| --- | --- |
| `overlay/ui.css` | 设计 token、列表/表单外观、≤900px 表格转卡片、≤380px 属性行单列、深色模式 |
| `overlay/ui.js` | 从表头写 `data-label`（卡片里的字段名）、标记空单元格、注入页脚、每行补「打开」入口 |
| `tools/inject-ui.py` | 把上面两个文件注入 `app/dist/index.html`，幂等（整块替换），默认 dry-run |

约束：只加样式和结构标注，不删改 DOM 与业务逻辑。`overlay/` 只是源文件，**不进安装包**。

### 「打开」入口

列表每行（窄屏每张卡片）前多一个「打开」，是原生 `<a href>`：当前页导航，Ctrl/中键点击由浏览器另开标签，移动端长按走系统链接菜单，`title` 显示完整目标地址。地址按当前访问方式自动切换，页脚显示 `内网直连` / `外网中继`：

| 当前访问方式 | 判定 | 打开地址 |
| --- | --- | --- |
| 内网直连 | `location.hostname` 为 `10.` / `172.16-31.` / `192.168.` / `127.` / `*.local` | `<当前协议>//<当前主机>:<端口><路径>` |
| 外网中继 | 其余（`*.fnos.net` 等） | `<当前站点>/app/customIcon/p/<端口><路径>` |
| 外部链接 | `url` 是完整 URL、解析不出端口 | 原样打开 |

判定只看地址栏，不额外发请求。表格里只渲染解析后的端口与路径，外部链接的原始 URL 拿不到，所以 `ui.js` 额外读一次列表接口（同源、5 秒缓存）按图标名建索引；接口失败才退回读表格文本，且只认数字端口。拼不出地址时按钮置灰。

| 从哪里访问管理页 | 点「打开」跳到 |
| --- | --- |
| `http://192.168.10.10/app/customIcon/` | `http://192.168.10.10:8080/` |
| `https://abc123.fnos.net/app/customIcon/`（FN Connect） | `https://abc123.fnos.net/app/customIcon/p/8080/` |
| `https://nas.example.com/app/customIcon/`（反代域名） | `https://nas.example.com/app/customIcon/p/8080/` |

## 数据自愈

| 机制 | 说明 |
| --- | --- |
| `entry.state` | appcenter 安装/升级会把非 `config` 声明条目置成 `upgrading`，桌面只渲染 `running`。`cmd/install_callback`、`cmd/upgrade_callback` 事后置回。 |
| `appcenter.app_service` | appcenter 按 `ui/config` 对账重建这张表，用户自建行被删、行 id 每次都变。`gateway/heal.go` 启动时、每 60 秒、每次写请求后按 `trim_sac.entry` 补回（幂等，`CUSTOMICON_HEAL=0` 可关）。 |
| 图标图片 | `index.cgi` 把 png 写在 `ui/images/`，升级整包覆盖就没了。`gateway/images.go` 快照进 `trim_sac.customicon_image_bak`（`file_name` / `data bytea` / `size`，走 psql stdin），文件缺失或 0 字节时写回。 |

健康检查 `/__gateway/health` 会输出 `heal` 与 `images` 段；自愈出错不影响请求。

## 构建

```bash
# 1. 交叉编译网关（产物是 linux/amd64 静态 ELF）
powershell -File gateway/build.ps1
cp gateway/customIcon-gateway app/ui/customIcon-gateway

# 2. 改界面后重新注入（幂等）
python tools/inject-ui.py --write

# 3. 打包：app/{dist,ui,config} → app.tgz，manifest 的 checksum 必须等于 app.tgz 的 md5
#    发布版 manifest 以上一版包内 manifest 为基底，只改 version 与 checksum
```

`.gitignore` 排除了 `build/` 与 `gateway/customIcon-gateway`，**fpk 与本地编译产物不入库**。

## 验证

| 命令 | 覆盖 |
| --- | --- |
| `go test ./...`（在 `gateway/`） | 前缀重写、gzip 协商、Location、JS 注入、自愈 SQL、门户鉴权（设密码 / 登录 / 退出 / 改密码 / cookie 篡改 / state） |
| `node tools/verify-portal.mjs` | 真浏览器 17 条：默认落门户、图标地址两种形态、写接口被拦、首次设密码、退出、错密码、换设备、无 JS 错误 |
| `node tools/verify-proxy-dom.mjs` | 真浏览器 15 条：无根路径泄漏 / 无 4xx / SW 被拦 / 静态+运行时资源带前缀 / Worker 内 fetch / WebSocket 101 透传 |
| `node tools/verify-open.mjs` | 「打开」四种情况真的加载出应用页面 |
| `node tools/verify-ui.mjs` | 多视口：无横向溢出、卡片化、页脚、空态、深色 |
| `bash tools/verify.sh` | 在 NAS 上逐项断言数据形态、网关版本、代理路由、图片快照 |

前缀代理的验证需要一个假面板：`tools/fakeapp.js` 会 gzip、发 `url(/`、三种引号 `fetch`、运行时赋值 `img.src`、注册 SW、建 Worker、做真 WS 升级、302 到自己的绝对地址。跑法是把它放在目标端口起一个进程，再由网关代理到它：

```bash
node tools/fakeapp.js &                       # 假面板，默认 18081
CUSTOMICON_HEAL=0 gateway/customIcon-gateway \
  --listen tcp:0.0.0.0:18080 --prefix /app/customIcon \
  --appdest app/ui --socket /tmp/gw.sock &    # --appdest 必须指向含 index.cgi 的目录

GW_HOST=127.0.0.1 GW_PORT=18080 APP_PORT=18081 node tools/verify-proxy-dom.mjs
```

本机预览管理界面用 `python tools/preview-mock.py 18080`。

> 注意：Docker Desktop 的端口映射在 Windows 上只出现在 WSL vEthernet 地址（如 `172.21.208.1`），`127.0.0.1` 连不通，验证脚本用 `GW_HOST` 指定。

## 已知限制

- `app/ui/index.cgi` 是编译产物，源码不在本仓库。它插入条目时仍会写 `http://<host>/cgi/ThirdParty/customIcon/index.cgi/?toURL=...`，网关会在启动与每次增改后改写回 `/app/customIcon/?toURL=...`（`CUSTOMICON_NORMALIZE=0` 可关）。已有图标要立刻修正：

  ```bash
  bash /var/apps/customIcon/cmd/main fix
  ```

- 网关的可选口径：`-uri-mode` / `CUSTOMICON_URI_MODE` 为 `legacy`（默认）/ `stripped` / `native`，换新版 `index.cgi` 时切换。`legacy` 是必须的：`index.cgi` 的 `handleRequest` 第一步是 `SplitN(r.URL.Path, "index.cgi", 2)`，切不出来就 302，所以网关必须「报旧不报新」，否则重定向打不完。
- 中继流量落在 `10.126.126.0/24` 隧道网段，抓 5666 抓不到，排障用 `tools/relay-what.sh`。

## 变更历史

| 版本 | 主题 |
| --- | --- |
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

工具清单见 `tools/`，每个脚本默认 dry-run，写库需 `--apply` 且会先建备份表。
