## App.Bin.customIcon
![Static Badge](https://img.shields.io/badge/fnOS_AppCenter-Original__Binary-008000)
![Static Badge](https://img.shields.io/badge/AppCenter_Release-False-800000)
![Static Badge](https://img.shields.io/badge/AppName-customIcon-purple)
![Static Badge](https://img.shields.io/badge/DisplayName-扩展图标管理-purple)
![Static Badge](https://img.shields.io/badge/Distributor-MR__XIAOBO-purple)
![Static Badge](https://img.shields.io/badge/version-2.4.9-green)

### **📢 应用简介：**
![Logo](app/ui/images/logo.png)

用于自定义生成第三方应用、docker应用及外部链接等图标快捷方式，兼容App、http及https访问方便灵活配置。

### **🚀 使用方式：**
　　新增图标：访问应用在应用右上角点击【添加图标】按钮，根据表单内容完成填写点击保存，多个图标建议先在应用内陆续完成添加后，再依次前往【应用中心】&gt;【已安装】&gt;【扩展图标管理】&gt;【应用设置】进行二次保存即可刷新图标

　　修改图标：参照新增图标，如遇图标不更新刷新浏览器缓存，Ctrl + F5

　　删除图标：列表内完成删除后，点击右上角点击【重载服务】

### **🌐 统一网关与 FN Connect（中继）访问：**

　　v2.4 起应用入口迁到 fnOS 统一网关 `/app/customIcon`：系统先校验登录态，再转发到本应用监听的 Unix Socket，因此内网、系统域名、FN Connect 中继都是同一个地址。老 CGI 通道 `/cgi/ThirdParty/customIcon/index.cgi/` 只作为兼容保留，不再用于桌面入口。

架构：

```
桌面入口 /app/customIcon   →   系统网关(校验登录)   →   ${TRIM_APPDEST}/customIcon.sock
                                                        ↓ customIcon-gateway
                                                        ↓ exec ${TRIM_APPDEST}/ui/index.cgi（原业务逻辑不变）
图标点击 /app/customIcon/?toURL=<目标>   →   302 到目标地址（相对路径，不写死主机名）
```

安装后的真实布局（fnpack 打出来的结构）：`${TRIM_APPDEST}/ui/index.cgi`（原二进制）、`${TRIM_APPDEST}/ui/customIcon-gateway`、`${TRIM_APPDEST}/dist/index.html`（SPA）、socket 在 `${TRIM_APPDEST}/customIcon.sock`。

v2.4.1 起网关按**老入口的世界观**跑 CGI（这是「重定向你太多次」的修复）：

- `REQUEST_URI` / `SCRIPT_NAME` 还原成 `/cgi/ThirdParty/customIcon/index.cgi` + 业务路径，`PATH_INFO` 仍是剥掉网关前缀后的业务路径。`index.cgi` 的 `handleRequest` 第一步是 `strings.SplitN(r.URL.Path, "index.cgi", 2)`，切不出来就直接 302 到 `/cgi/ThirdParty/customIcon/index.cgi/`；而 `r.URL.Path` 来自 `REQUEST_URI`（`PATH_INFO` 只在 `REQUEST_URI` 为空时兜底），所以网关路径必须「报旧不报新」。
- CGI 工作目录取 `index.cgi` 所在目录（`ui/`）：`index.cgi` 读静态资源用的是 `"../dist/index.html"` 和 `"../dist"+路径`，取 `${TRIM_APPDEST}` 会让 SPA 直接 500。
- 若改写后的 `Location` 与当前请求地址相同（自重定向），网关自己拦下并回 502 + JSON 诊断，`app.log` 记 `自重定向已拦下`，不再把循环交给浏览器。
- `-uri-mode` / `CUSTOMICON_URI_MODE` 可选 `legacy`（默认）/ `stripped` / `native`，用于以后换新版 `index.cgi` 时切换口径。


v2.4.9 修「每次升级后图标都丢、图片还要重新上传」：

- 两件事叠在一起，行能自愈、图片不能：
  - `appcenter.app_service` 被 appcenter 按 `ui/config` 对账重建（只留 `customIcon.Application`），用户自建行被删、行 id 每次都变，页面列表查这张表于是「暂无数据」。网关自愈按 `trim_sac.entry` 补回行，所以是「闪一下」。
  - 图标图片本体由 `index.cgi` 的 `createService`/`updateService` 用 `os.Create` 写在 `<TRIM_APPDEST>/ui/images/<名字>.png`，而 `app_service.icon` / `entry.icon` 只存相对路径 `ui/images/<名字>.png`；升级安装整包覆盖 app 目录 → 文件被删，行补回来也是裂图。**这半自愈救不回来**，之前每次升级都要手动重传图片。
- 网关新增图片持久化（`gateway/images.go`）：把 `ui/images/*.png`（排除包自带的 `icon_256/icon_64/logo`）快照进 `trim_sac.customicon_image_bak`（`file_name` / `data bytea` / `size`），启动时、每 60 秒、每次写请求后按 md5 对比只写变化的；文件缺失或 0 字节就按快照写回（`0644`，`../` 等可疑文件名直接拒绝）。bytea 走 psql stdin，不顶 `ARG_MAX`。
- `health` 新增 `images` 段（`dir` / `last_at` / `last_out` / `last_err`），自愈报错时也照样还原图片。
- `tools/icon-assets.sh`（新）：图片体检 + `--apply` 按快照写回，默认 dry-run。
- `tools/verify.sh` 新增断言：`health.images.last_err` 为空 / `app_service` 引用的 png 文件都在且非 0 字节 / `customicon_image_bak` 有快照行。

v2.4.7 修「手机 App 点自定义图标仍提示『暂无权限访问该服务』」：

- 真机定位到根因：手机 App 点图标读的是 `trim_sac.entry.url`，不是 `appcenter.app_service`。条目是端口形态 `{"protocol":"http","port":"3430","path":"/"}` 时，中继把它当裸端口处理，直接回「暂无权限」；改成路径形态 `{"path":"/app/customIcon/p/3430/"}` 后立刻正常（同机蜂窝浏览器打开 `/app/customIcon/p/3430/` 拿到的是 magpie 自己的 401，说明中继本来就放行这个子路径）。
- 两种数据形态各管一段，别混：
  - `appcenter.app_service`：`url`/`default_url` 保持 `http://${host}:<port><path>`（Web 编辑表单维护的端口+路径），`full_url` = `/app/customIcon/p/<port><path>`（自动生成，表单只读显示），`title` 为裸名。
  - `trim_sac.entry`：`url` = `{"path":"/app/customIcon/p/<port><path>"}`（桌面与手机 App 读这列，路径形态才走中继），`full_url` 同步，另带 `gateway_prefix`/`gateway_socket`。
- 网关自愈新增 `healEntryPathURLSQL`：每次自愈把带 `port` 键的条目改成路径形态（幂等），`healEntryProxyURLSQL` 改成两种形态都吃，避免执行顺序依赖。
- `cmd/upgrade_callback` 去掉「还原成 protocol/port/path」那段（方向反了），改成生成 `full_url` + 把 `entry.url` 改路径形态（改前建 `entry_bak_pathurl_<时间戳>`）。
- `tools/url-mode.sh`（新）：`path` / `port` 两种形态一键切换，默认 dry-run，`--apply` 建备份并打印回滚；`path` 是生产语义，`port` 只用于对照排查（会打断手机访问）。
- `tools/relay-what.sh`（新）：蜂窝下点图标报错时的现场取证脚本（网关日志、trim-connect 日志、抓包解析、条目现状、能中继应用的对照、本机自测）。注意中继流量落在 `10.126.126.0/24` 隧道网段，抓 5666 抓不到。
- `tools/verify.sh` 新增断言：`trim_sac.entry` 的访问规则必须都是 `/app/customIcon/p/...` 路径形态，否则手机 App 会报暂无权限。

v2.4.6 修「访问路径被写成代理路径存不住、自定义URL 要手填、图标名称带引号」：

- v2.4.3/v2.4.5 把中继地址 `/app/customIcon/p/<port>/` 写进了 `url`/`default_url`，而编辑表单要求访问路径以 `/` 或 `http` 开头（内部链接还不能填 http），于是编辑页红字报错、根本存不住。现在 `url`/`default_url` 恢复应用原本的语义 `http://${host}:<port><path>`，端口与路径两栏照旧维护。
- 中继地址单独存 `full_url`（列表里的「自定义URL」）：固定生成 `/app/customIcon/p/<port><path>`，不用手填；手填了不一致的也按生成值覆盖。网关在启动时、每 60 秒、以及每次写请求（POST/PUT/PATCH；DELETE 不动，免得把删掉的图标又补回来）之后重算。
- 图标名称的 `"` / `\` 前后缀：`trim_sac.entry.title` 是平台 JSON 字符串形态 `"magpie"`，v2.4.5 自愈原样抄进 `app_service.title`，列表就显示成 `\"magpie\"`。现在抄的时候剥掉，并把已经抄脏的行清干净。
- `trim_sac.entry.url` 恢复 `{"protocol","port","path"}` 原形态；`gateway_prefix`/`gateway_socket` 只作为系统路由元数据补，不占编辑表单的字段。
- SPA（`dist/index.html`）的图标表单：打开编辑时把 `http://${host}:3430/`（或旧的 `://${host}/app/customIcon/p/3430/`）反解成 端口 3430 + 路径 `/`；「自定义URL」改成只读并直接显示生成值。
- `tools/fix-url-shape.sh`（新）：把已经改坏的数据就地修回来，默认 dry-run，`--apply` 才写库，写前建 `*_bak_fixurl_<时间戳>` 备份表并打印回滚语句。
- `tools/proxy-migrate.sh` 废弃，转发到 `fix-url-shape.sh`（方向反了：不再把访问路径改成代理路径）。
- `tools/resurrect-icons.sh` 写入的 `url` 改回端口形态、`full_url` 用生成值、`title` 去前后缀。
- `tools/verify.sh` §4 的断言换成：访问路径能解析出端口 / 自定义URL 等于生成值 / 图标名称没有 `"` 和 `\` 前后缀 / `app_service` 与 `trim_sac.entry` 行数一致 / 条目都带网关映射。

v2.4.5 修「升级/重装后图标又全没了、App 里也看不到」：

- 现象与 v2.4.2 同一机制，但这次查清了证据：升级时 appcenter 按 `ui/config` 重建 `appcenter.app_service`，只保留声明过的 `customIcon.Application`（实测该行 id 从 201 变 206），用户自建的图标行被删；页面列表查的就是这张表，于是「暂无数据」，而图标本体仍在 `trim_sac.entry`。
- 同时暴露第二个问题：条目 url 已迁成 `/app/customIcon/p/<port>/` 这种路径型，但 4 行没有 `gateway_prefix`/`gateway_socket`，桌面和 App 解析不出网关，于是图标也不显示。
- 网关新增自愈（`gateway/heal.go`）：启动时、每 60 秒、以及每次新增/改图标后，按 `trim_sac.entry` 把 `app_service` 缺的行补回（列与拼法同 `index.cgi` 的 `createService`，顺手把残留的裸端口行改写成 `/p/<port>/`），并给非 `Application` 条目补网关映射。只在缺东西时写库，幂等；`CUSTOMICON_HEAL=0` 可关。健康检查新增 `heal` 段（`runs`/`last_at`/`last_out`/`last_err`）。
- `tools/verify.sh` 把 v2.4.3 那条「裸端口 0 行」断言换掉：行不存在时它也会 PASS，掩盖了「表被清空」。现在断言 `app_service` 与 `trim_sac.entry` 的图标行数相等，且非 `Application` 条目都带网关映射，并检查自愈确实跑过。
- `tools/resurrect-icons.sh` 同步升级：写入 `/p/<port>/` 形式并补网关映射，恢复出来的状态直接能走中继。

v2.4.3 修「手机 App / FN Connect 打开自定义图标提示『暂无权限访问该服务』」：

- 根因是图标条目指向裸端口：`http://${host}:3430/` 这类地址，FN Connect 只把 5666 上的 `/app/customIcon` 放出去，裸端口不转发，拒绝就发生在 `/usr/trim/bin/trim-connect/trim-connect` 里（`appcenter` 的 `authorization_path` 那几张表管的是共享目录授权，与中继无关，已排除）。
- 只把地址改成相对路径不够：`/app/customIcon/?toURL=...` 是 302，手机在蜂窝网络下没有到 `192.168.10.10:<port>` 的路由，跳过去照样打不开。
- 网关新增反向代理：`/app/customIcon/p/<port>/<rest>` -> `http://127.0.0.1:<port><rest>`，只连回环、端口来自路径，手机始终只与中继通信；HTML 自动插 `<base>` 并把 `href/src`、`url(/`、`fetch("/` 这类根绝对路径补上前缀，`Location` 与 `Set-Cookie` 的 `Path` 同步改写（去掉 `Domain`/`Secure`：局域网是 http），上游 CSP 剥掉。
- `cmd/upgrade_callback` 升级时自动把历史裸端口行迁到 `/app/customIcon/p/<port>/`（`appcenter.app_service` 与 `trim_sac.entry` 都迁，迁前建 `*_bak_proxy_<时间戳>` 备份表，幂等）。
- 手工迁移/回滚：`tools/proxy-migrate.sh`（默认 dry-run，`--apply` 才写库并打印回滚语句）。
- 只读诊断：`tools/relay-compare.sh`、`relay-compare2.sh`、`relay-probe-auth.sh`、`relay-probe-url.sh`，用来对比能中继的应用与本应用的注册字段差异。
- `tools/verify.sh` 新增：网关版本 2.4.3 断言、代理路由断言（`/p/abc/` -> 400、`/p/1/` -> 502 且正文点名 `127.0.0.1:1`）、本应用不得残留裸端口地址。

v2.4.2 修「装完包之后之前创建的图标全没了」：

- 桌面图标条目存在 `trim_sac.entry`（`appcenter.app_service` 里只有应用自身的入口，用户创建的图标不在那张表），不是数据丢失。
- appcenter 在安装/升级应用时会把本应用「非 `config` 声明」的条目置成 `state='upgrading'`，之后不会自动恢复，桌面只渲染 `state='running'` 的条目，于是图标集体消失。
- `cmd/install_callback`、`cmd/upgrade_callback` 现在在安装/升级后把 `service_name like 'customIcon.%'` 的条目置回 `running`（幂等、连不上库就跳过、`exit 0`）。
- 已经被打成 `upgrading` 的老条目用 `tools/restore-icons.sh` 一次性恢复（默认 dry-run，`--apply` 才写库并先建 `entry_bak_<时间戳>` 备份表）。
关键改动：

| 位置 | 内容 |
| --- | --- |
| `manifest` | `os_min_version = 1.1.3100`（统一网关最低系统版本）、`ctl_stop = true` |
| `app/ui/config` | `gatewayPrefix: /app/customIcon`、`gatewaySocket: customIcon.sock`，`url` 同步为 `/app/customIcon` |
| `cmd/main` | 改为 start/stop/status 管理网关服务（PID `${TRIM_PKGVAR}/app.pid`，日志 `${TRIM_PKGVAR}/app.log`），不再重启 `trim_http_cgi.service` |
| `gateway/` | 新增网关服务源码，编译产物放 `app/ui/customIcon-gateway`（安装后即 `${TRIM_APPDEST}/customIcon-gateway`） |
| `app/dist/index.html` | SPA `<base>` 与 Vue Router base 改为 `/app/customIcon/`（用 `tools/patch-dist.py` 定点替换，可重复对账） |
| `sql/normalize_app_service.sql` | 把库里带主机名的老绝对地址改写成相对路径 |
| `cmd/install_callback`、`cmd/upgrade_callback` | 安装/升级后把 `trim_sac.entry` 里本应用条目的 `state` 从 `upgrading` 置回 `running` |

### **🎨 界面优化层（`overlay/`）**

`app/dist/index.html` 是上游构建产物、没有前端源码，所以界面改动以「覆盖层」形式随包分发，`index.cgi` 从磁盘读 `dist/index.html`，改完不需要重编译 Go 产物。

| 位置 | 内容 |
| --- | --- |
| `overlay/ui.css` | 设计 token、列表页/表单页外观、≤900px 表格转卡片列表、≤380px 属性行改单列、深色模式 |
| `overlay/ui.js` | 从表头给每个单元格写 `data-label`（卡片里的字段名）、标记空单元格、注入一行页脚、每行补「打开」入口 |
| `tools/inject-ui.py` | 把上面两个文件注入 `app/dist/index.html`，幂等（整块替换），默认 dry-run |

约束：只加样式和结构标注，不删改 DOM 与业务逻辑，功能零回归。原来的版权+致谢大块已收起，页脚只留一行来源。`overlay/` 只是源文件，不进安装包。

#### **直接打开应用（内网 / 外网两种地址）**

列表每一行（窄屏是每张卡片）前面多一个「打开」，点了在新标签页打开对应应用。地址按当前访问方式自动切换，页脚会显示 `内网直连` / `外网中继`：

| 当前访问方式 | 判定 | 打开的地址 |
| --- | --- | --- |
| 内网直连 | `location.hostname` 是 `10.` / `172.16-31.` / `192.168.` / `127.` / `*.local` | `<当前协议>//<当前主机>:<端口号><访问路径>`，直连端口，少走一层网关 |
| 外网中继 | 其余（`*.fnos.net` 等域名） | `<当前站点>/app/customIcon/p/<端口号><访问路径>`，即 FN Connect 中继路径 |
| 外部链接 | `url` 是完整 URL 且解析不出端口 | 原样打开，不做改写 |

判定只看浏览器地址栏，不额外发请求。表格里只渲染了解析后的端口和路径，外部链接的原始 URL 拿不到，所以 `ui.js` 会额外读一次列表接口（同源、5 秒缓存），按图标名称建索引取真实 `url`；接口失败才退回读表格文本，且只认数字端口。地址拼不出来（无端口、无自定义URL）时按钮置灰。

拼出来的地址长这样（以端口 8080、路径 `/` 为例，完整地址也写在按钮的 title 上）：

| 从哪访问管理页 | 点「打开」跳到 |
| --- | --- |
| `http://192.168.10.10/app/customIcon/` | `http://192.168.10.10:8080/` |
| `https://abc123.fnos.net/app/customIcon/`（FN Connect） | `https://abc123.fnos.net/app/customIcon/p/8080/` |
| `https://nas.example.com/app/customIcon/`（反代域名） | `https://nas.example.com/app/customIcon/p/8080/` |

中继地址 = 当前站点的 origin 加上存下来的 `full_url`（`/app/customIcon/p/<端口><路径>`），所以 443 默认端口下不会多出端口号，换成 https 也不会串成 http。

点开真的能打开吗？`tools/verify-open.mjs` 会自己起一个 8080 的假应用，用真实点击验证四种情况（内网直连、外网中继、外部链接、无地址置灰），并检查新标签页里确实加载出了应用页面：

```bash
python tools/preview-mock.py 18080
PUPPETEER_HOME=~/.cache/preview-tools node tools/verify-open.mjs
```

改界面流程：

```bash
# 1. 本地预览（mock 接口，不用装到 NAS）
python tools/preview-mock.py 18080     # http://127.0.0.1:18080/app/customIcon/

# 2. 改完 overlay/*.{css,js} 后重新注入
python tools/inject-ui.py --write

# 3. 多视口自检：无横向溢出 / 卡片化 / 页脚 / 空态 / 深色 / 打开地址
PUPPETEER_HOME=~/.cache/preview-tools node tools/verify-ui.mjs
```

构建与验证（详见 `tools/verify.sh`）：

```bash
# 交叉编译网关（Windows 便携 Go 也行，产物是 linux/amd64 静态 ELF）
powershell -File gateway/build.ps1
cp gateway/customIcon-gateway app/ui/customIcon-gateway

# 打包后在 NAS 上逐项断言
bash tools/verify.sh
```

已知限制：`app/ui/index.cgi` 是编译好的二进制，源码不在本仓库，它插入 `app_service` 时仍会写 `http://<host>/cgi/ThirdParty/customIcon/index.cgi/?toURL=...`；网关在启动时、以及每次新增/更新图标后会自动把这类地址改写回 `/app/customIcon/?toURL=...`（`CUSTOMICON_NORMALIZE=0` 可关闭）。已有图标要立刻修正，执行一条命令即可：

```bash
bash /var/apps/customIcon/cmd/main fix      # 等价于 customIcon-gateway -normalize-once，会 RETURNING 打印被改的行
```

正解仍是修改 index.go 里拼 URL 的那一处。

