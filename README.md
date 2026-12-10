## App.Bin.customIcon
![Static Badge](https://img.shields.io/badge/fnOS_AppCenter-Original__Binary-008000)
![Static Badge](https://img.shields.io/badge/AppCenter_Release-False-800000)
![Static Badge](https://img.shields.io/badge/AppName-customIcon-purple)
![Static Badge](https://img.shields.io/badge/DisplayName-扩展图标管理-purple)
![Static Badge](https://img.shields.io/badge/Distributor-MR__XIAOBO-purple)
![Static Badge](https://img.shields.io/badge/version-2.4.5-green)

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

