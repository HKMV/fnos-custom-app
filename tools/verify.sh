#!/bin/bash
#
# 在 fnOS 上（root）逐项验证网关迁移是否生效。
# 用法：  bash verify.sh          # 放在 NAS 任意目录都行，脚本自己探测安装位置
#
# 全部 PASS 才说明「网关 + socket + 相对路径」这条链路在机器上是通的；
# 中继域名（FN Connect）那一跳需要在浏览器里点图标才能验证，见最后一节说明。

APP=customIcon
PREFIX="/app/customIcon"

pass=0
fail=0
ok()   { echo "PASS  $*"; pass=$((pass+1)); }
bad()  { echo "FAIL  $*"; fail=$((fail+1)); }
info() { echo "      $*"; }

# 安装根目录：fnOS 不同版本落点不一样（TRIM_APPDEST 可能是 /vol1/@appcenter/<app>，
# 也可能是 /var/apps/<app>/target），这里按候选探测，别写死。
APPDEST=""
for cand in "/vol1/@appcenter/${APP}" "/var/apps/${APP}/target" "/var/apps/${APP}" "/vol1/@appcenter/${APP}/target"; do
    if [ -f "${cand}/ui/index.cgi" ] || [ -f "${cand}/index.cgi" ]; then
        APPDEST="$cand"
        break
    fi
done
[ -n "$APPDEST" ] || APPDEST="/var/apps/${APP}/target"
SOCK="${APPDEST}/customIcon.sock"

# app.pid / app.log 在 TRIM_PKGVAR 下，同样按候选探测
PKGVAR=""
for cand in "/var/apps/${APP}/var" "${APPDEST}/var" "/vol1/@appcenter/${APP}/var"; do
    if [ -f "${cand}/app.pid" ] || [ -f "${cand}/app.log" ]; then
        PKGVAR="$cand"
        break
    fi
done
[ -n "$PKGVAR" ] || PKGVAR="/var/apps/${APP}/var"
PIDFILE="${PKGVAR}/app.pid"
LOGFILE="${PKGVAR}/app.log"

echo "== 0. 环境"
info "安装根目录 APPDEST = ${APPDEST}"
info "socket            = ${SOCK}"
info "pid / log         = ${PKGVAR}/app.pid , ${PKGVAR}/app.log"
[ -d "$APPDEST" ] && ok "安装目录存在" || bad "安装目录不存在: ${APPDEST}"

echo
echo "== 1. 文件与进程"
GW_BIN=""
for cand in "${APPDEST}/customIcon-gateway" "${APPDEST}/ui/customIcon-gateway"; do
    if [ -x "$cand" ]; then GW_BIN="$cand"; break; fi
done
[ -n "$GW_BIN" ] && ok "gateway 可执行文件存在: $GW_BIN" || bad "缺少 customIcon-gateway（${APPDEST} 与 ${APPDEST}/ui 都没有可执行位）"
if [ -f "$PIDFILE" ] && kill -0 "$(head -n1 "$PIDFILE" | tr -d '[:space:]')" 2>/dev/null; then
    ok "进程在跑 pid=$(head -n1 "$PIDFILE")"
else
    bad "进程未运行（看 ${LOGFILE}）"
fi
if [ -S "$SOCK" ]; then
    ok "socket 存在 $(stat -c '%A %U:%G' "$SOCK")"
else
    bad "socket 缺失 ${SOCK}"
fi
[ -f "${APPDEST}/ui/index.cgi" ] && ok "原 index.cgi 在位: ${APPDEST}/ui/index.cgi" || bad "找不到 ${APPDEST}/ui/index.cgi"
[ -f "${APPDEST}/dist/index.html" ] && ok "SPA 在位: ${APPDEST}/dist/index.html" || bad "找不到 ${APPDEST}/dist/index.html"

echo
echo "== 2. socket 直连（不经过网关，证明服务本身健康）"
if command -v curl >/dev/null 2>&1; then
    health="$(curl -s --unix-socket "$SOCK" "http://localhost${PREFIX}/__gateway/health")"
    if echo "$health" | grep -q '"dist_present": true'; then
        ok "health: dist_present=true（CGI 用 ../dist 找得到 SPA）"
    else
        bad "health: dist_present 不是 true，工作目录可能不对（应为 index.cgi 所在目录）"
        info "$(echo "$health" | tr -d '\n' | cut -c1-400)"
    fi
    info "health: version=$(echo "$health" | sed -n 's/.*"version": "\([^"]*\)".*/\1/p') \
uri_mode=$(echo "$health" | sed -n 's/.*"uri_mode": "\([^"]*\)".*/\1/p') \
self_redirects=$(echo "$health" | sed -n 's/.*"self_redirects": \([0-9]*\).*/\1/p')"
    info "health: workdir=$(echo "$health" | sed -n 's/.*"workdir": "\([^"]*\)".*/\1/p')"
    info "health: dist_file=$(echo "$health" | sed -n 's/.*"dist_file": "\([^"]*\)".*/\1/p')"

    echo "$health" | grep -q '"version": "2.4.5-gateway"' \
        && ok "网关是 2.4.5（自愈 app_service + 裸端口反向代理版）" \
        || bad "网关版本不是 2.4.5-gateway，可能装的是旧包"
    if echo "$health" | grep -q '"heal"'; then
        if echo "$health" | grep -qE '"runs": [1-9]'; then
            ok "health: 自愈已跑过（$(echo "$health" | sed -n 's/.*"last_out": "\([^"]*\)".*/\1/p')）"
        else
            bad "health: 自愈一次都没跑过（CUSTOMICON_HEAL 被关了？或 psql 不可用）"
        fi
    else
        bad "health: 没有 heal 段，网关不是 2.4.5"
    fi
    echo "$health" | grep -q '"uri_mode": "legacy"' \
        && ok "health: uri_mode=legacy（交 CGI 的 REQUEST_URI 带 index.cgi 前缀）" \
        || bad "health: uri_mode 不是 legacy —— 会退回这次修掉的自重定向循环"
    echo "$health" | grep -q "\"workdir\": \"${APPDEST}/ui\"" \
        && ok "health: workdir 是 index.cgi 所在目录（../dist 才对）" \
        || info "health: workdir 不是 ${APPDEST}/ui，看上面 dist_file 是否指向 ${APPDEST}/dist/index.html"
    if echo "$health" | grep -q '"self_redirects": 0'; then
        ok "health: self_redirects=0（没有出现过自重定向）"
    else
        bad "health: 出现自重定向（见 app.log 的「自重定向已拦下」）"
        info "$(echo "$health" | tr -d '\n' | cut -c1-400)"
    fi

    root_code="$(curl -s -o /dev/null -w '%{http_code}' --unix-socket "$SOCK" "http://localhost${PREFIX}/")"
    [ "$root_code" = "200" ] && ok "GET ${PREFIX}/ -> 200（不再 302 转圈）" || bad "GET ${PREFIX}/ -> ${root_code}"
    code2="$(curl -s -o /dev/null -w '%{http_code}' --unix-socket "$SOCK" "http://localhost${PREFIX}")"
    [ "$code2" = "200" ] && ok "GET ${PREFIX}（无尾斜杠）-> 200" || bad "GET ${PREFIX} -> ${code2}"
    loc="$(curl -s -D - -o /dev/null --unix-socket "$SOCK" "http://localhost${PREFIX}/" | grep -i '^location:')"
    if echo "$loc" | grep -q '/cgi/ThirdParty'; then
        bad "响应里还有老前缀 Location: $loc"
    else
        ok "Location 已改写（或没有跳转）: ${loc:-无}"
    fi

    # SPA 静态资源：证明 CGI 的 ../dist 解析是对的（否则页面只有空壳）
    asset="$(curl -s --unix-socket "$SOCK" "http://localhost${PREFIX}/" | grep -o '/app/customIcon/assets/[^"'"'"']*' | head -n1)"
    if [ -n "$asset" ]; then
        acode="$(curl -s -o /dev/null -w '%{http_code}' --unix-socket "$SOCK" "http://localhost${asset}")"
        [ "$acode" = "200" ] && ok "静态资源 ${asset} -> 200" || bad "静态资源 ${asset} -> ${acode}（CGI 工作目录不对）"
    else
        info "index.html 里没抓到 /assets/ 引用，跳过静态资源断言"
    fi
else
    bad "没有 curl，无法做 socket 级断言"
fi

echo
echo "== 2b. 自重定向拦截（不该发生；发生了会在 app.log 留证据）"
if [ -f "$LOGFILE" ] && grep -q '自重定向已拦下' "$LOGFILE"; then
    bad "app.log 里出现了「自重定向已拦下」，说明还有请求在兜圈子:"
    grep '自重定向已拦下' "$LOGFILE" | tail -n 3 | sed 's/^/      /'
else
    ok "app.log 没有自重定向拦截记录"
fi

echo
echo "== 2c. 裸端口反向代理（/p/<port>/，蜂窝下靠它把图标服务带出去）"
if command -v curl >/dev/null 2>&1; then
    pbad="$(curl -s -o /dev/null -w '%{http_code}' --unix-socket "$SOCK" "http://localhost${PREFIX}/p/abc/")"
    [ "$pbad" = "400" ] && ok "非法端口被挡住（${PREFIX}/p/abc/ -> 400）" \
        || bad "${PREFIX}/p/abc/ -> ${pbad}，代理路由没生效（装的可能是旧网关）"
    pdead="$(curl -s -o /dev/null -w '%{http_code}' --unix-socket "$SOCK" "http://localhost${PREFIX}/p/1/")"
    [ "$pdead" = "502" ] && ok "端口不可达时返回 502（${PREFIX}/p/1/），代理这条路是通的" \
        || bad "${PREFIX}/p/1/ -> ${pdead}，期望 502（回环上不该有服务）"
    pbody="$(curl -s --unix-socket "$SOCK" "http://localhost${PREFIX}/p/1/")"
    echo "$pbody" | grep -q '127.0.0.1:1' \
        && ok "502 正文点名了 127.0.0.1:1，说明只连回环（不是开放代理）" \
        || info "502 正文：$(echo "$pbody" | head -n1)"
else
    bad "没有 curl，无法做代理断言"
fi

echo
echo "== 3. 网关路由（本机 5666，未登录应返回 invalid token）"
code_legacy="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:5666/cgi/ThirdParty/${APP}/index.cgi/")"
code_gw="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:5666${PREFIX}/")"
info "老入口 ${code_legacy} / 网关入口 ${code_gw}（都应是 200 的 invalid token 文本；浏览器的真实验证见第 5 节）"
case "$code_gw" in
    200|302) ok "网关入口已被系统接管（${code_gw}）" ;;
    *) bad "网关入口返回 ${code_gw}" ;;
esac

echo
echo "== 4. app_service 里图标地址是否已是相对路径"
if command -v sudo >/dev/null 2>&1 && sudo -n -u postgres psql -d appcenter -tAc "select 1" >/dev/null 2>&1; then
    rows="$(sudo -u postgres psql -d appcenter -tAc \
      "select count(*) from app_service where url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi' or default_url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi' or full_url ~ '^https?://[^/]+/cgi/ThirdParty/customIcon/index\.cgi'")"
    if [ "$rows" = "0" ]; then
        ok "没有残留的 http(s):// 老前缀绝对地址"
    else
        bad "还有 ${rows} 行是绝对地址，跑一键修正： bash ${PKGVAR}/../cmd/main fix"
        sudo -u postgres psql -d appcenter -c \
          "select id, service_name, url, full_url from app_service where url ~ 'customIcon/index\.cgi' limit 10"
    fi
    total="$(sudo -u postgres psql -d appcenter -tAc "select count(*) from app_service")"
    mine="$(sudo -u postgres psql -d appcenter -tAc "select count(*) from app_service where url like '/app/customIcon%'")"
    info "app_service 共 ${total} 行，其中 url 以 /app/customIcon 开头 ${mine} 行"

    # 裸端口是中继到不了的根因：trim-connect 只放行 /app/<name>，不放行 :3430 这类
    bare="$(sudo -u postgres psql -d appcenter -tAc \
      "select count(*) from app_service where app_id = (select id from app where app_name = '${APP}') and service_name <> '${APP}.Application' and url ~ '^https?://[^/:]+:[0-9]+'")"
    if [ "$bare" = "0" ]; then
        ok "本应用没有裸端口地址（都已迁到 /app/customIcon/p/<port>/）"
    else
        bad "还有 ${bare} 行是裸端口，蜂窝下点这些图标会报「暂无权限访问该服务」"
        info "修：bash ${APPDEST}/../tools/proxy-migrate.sh --apply   （或升级重装，回调会自动迁）"
        sudo -u postgres psql -d appcenter -c \
          "select service_name, url from app_service where app_id = (select id from app where app_name = '${APP}') and url ~ '^https?://[^/:]+:[0-9]+'"
    fi

    # appcenter 升级时会按 ui/config 重建 app_service，用户自建的图标行会被清掉，
    # 页面列表查的就是这张表 —— 行数对不上就是「暂无数据」。只查裸端口会漏掉这种情况。
    svc_n="$(sudo -u postgres psql -d appcenter -tAc \
      "select count(*) from app_service where app_id = (select id from app where app_name = '${APP}') and service_name <> '${APP}.Application'" | tr -d '[:space:]')"
    ent_n="$(sudo -u postgres psql -d trim_sac -tAc \
      "select count(*) from entry where service_name like '${APP}.%' and service_name <> '${APP}.Application'" | tr -d '[:space:]')"
    if [ "${svc_n:-x}" = "${ent_n:-y}" ]; then
        ok "app_service 与 trim_sac.entry 的图标行数一致（${svc_n} = ${ent_n}）"
    else
        bad "app_service 只有 ${svc_n} 行、trim_sac.entry 有 ${ent_n} 行 —— 页面列表会「暂无数据」（数据没丢，是 appcenter 重建表时清的）"
        info "修：bash ${APPDEST}/../tools/resurrect-icons.sh --apply；装了 2.4.5+ 后网关会自愈，等 60 秒或重启应用即可"
    fi

    nomap="$(sudo -u postgres psql -d trim_sac -tAc \
      "select count(*) from entry where service_name like '${APP}.%' and service_name <> '${APP}.Application' and (coalesce(gateway_prefix,'') = '' or coalesce(gateway_socket,'') = '')" | tr -d '[:space:]')"
    if [ "${nomap:-x}" = "0" ]; then
        ok "路径型条目都带网关映射（gateway_prefix/gateway_socket）"
    else
        bad "${nomap} 行缺 gateway_prefix/gateway_socket —— 路径型 url 没有网关映射，桌面和 App 都解析不出来"
        info "修：bash ${APPDEST}/../tools/resurrect-icons.sh --apply（会一并补映射）"
    fi
else
    info "跳过：当前用户无法免密连 appcenter 库"
fi

echo
echo "== 5. 参考实现(Fndesk)对照：桌面条目表里是否也有 customIcon 的行"
echo "      Fndesk 除了 appcenter.app_service，还会写 trim_sac.entry.full_url。"
echo "      如果这里查得到行，说明桌面图标的真实落库位置可能是 trim_sac.entry，需要一起规整。"
if command -v sudo >/dev/null 2>&1 && sudo -n -u postgres psql -d trim_sac -tAc "select 1" >/dev/null 2>&1; then
    sudo -u postgres psql -d trim_sac -c \
      "select * from entry where service_name like '${APP}.%' or url like '%${APP}%' limit 10" 2>/dev/null \
      || info "trim_sac.entry 查询失败（字段名可能不同，用 \\d entry 看结构）"
else
    info "跳过：无法连 trim_sac 库"
fi

echo
echo "== 6. 还需要在浏览器里做的两件事（脚本证不了）"
info "a) 局域网：浏览器登录后打开 http://192.168.10.10:5666${PREFIX}/ ，列表能加载、能新增图标"
info "b) 中继：手机切蜂窝网络（关 Wi-Fi）点桌面图标，应能打开；"
info "   报「暂无权限访问该服务」的根因是图标条目指向裸端口（trim-connect 只放行 /app/<name>），"
info "   要看第 2c / 第 4 节的代理与裸端口断言是否 PASS。"

echo
echo "== 汇总: ${pass} PASS / ${fail} FAIL"
[ "$fail" -eq 0 ]
