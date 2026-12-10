## App.Bin.customIcon
![Static Badge](https://img.shields.io/badge/fnOS_AppCenter-Original__Binary-008000)
![Static Badge](https://img.shields.io/badge/AppCenter_Release-False-800000)
![Static Badge](https://img.shields.io/badge/AppName-customIcon-purple)
![Static Badge](https://img.shields.io/badge/DisplayName-扩展图标管理-purple)
![Static Badge](https://img.shields.io/badge/Distributor-MR__XIAOBO-purple)
![Static Badge](https://img.shields.io/badge/version-2.4.0-green)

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
                                                        ↓ exec ${TRIM_APPDEST}/index.cgi（原业务逻辑不变）
图标点击 /app/customIcon/?toURL=<目标>   →   302 到目标地址（相对路径，不写死主机名）
```

安装后的真实布局（fnpack 打出来的结构）：`${TRIM_APPDEST}/ui/index.cgi`（原二进制）、`${TRIM_APPDEST}/ui/customIcon-gateway`、`${TRIM_APPDEST}/dist/index.html`（SPA）、socket 在 `${TRIM_APPDEST}/customIcon.sock`。网关以 `dist/index.html` 所在层作为 CGI 工作目录（不是 CGI 同级目录）。

关键改动：

| 位置 | 内容 |
| --- | --- |
| `manifest` | `os_min_version = 1.1.3100`（统一网关最低系统版本）、`ctl_stop = true` |
| `app/ui/config` | `gatewayPrefix: /app/customIcon`、`gatewaySocket: customIcon.sock`，`url` 同步为 `/app/customIcon` |
| `cmd/main` | 改为 start/stop/status 管理网关服务（PID `${TRIM_PKGVAR}/app.pid`，日志 `${TRIM_PKGVAR}/app.log`），不再重启 `trim_http_cgi.service` |
| `gateway/` | 新增网关服务源码，编译产物放 `app/ui/customIcon-gateway`（安装后即 `${TRIM_APPDEST}/customIcon-gateway`） |
| `app/dist/index.html` | SPA `<base>` 与 Vue Router base 改为 `/app/customIcon/`（用 `tools/patch-dist.py` 定点替换，可重复对账） |
| `sql/normalize_app_service.sql` | 把库里带主机名的老绝对地址改写成相对路径 |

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

