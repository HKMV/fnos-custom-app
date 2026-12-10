#!/bin/bash
#
# 第四轮：不再猜表，直接拿两样硬证据
#   1) 报错字符串「暂无权限访问该服务」是哪个程序打出来的（决定查哪个组件）
#   2) app_service 里我们 5 行的 url/default_url/full_url/control 原值
#      —— 自建图标是 port 型（http://host:3430）还是 path 型（/app/customIcon/?toURL=...），
#         中继只穿 5666 上的 /app/<name>，port 型条目它穿不过去。
#   3) 复现瞬间的日志（journalctl + app.log）
#
# 跑之前请在手机蜂窝网络下点一次会报错的图标，让报错落进日志。
# 全部只读：不写库、不改文件。

set -u
APP=customIcon
APPDEST="/vol1/@appcenter/${APP}"

psqlq() { sudo -n -u postgres psql -d "$1" -tAc "$2" 2>&1; }
psqle() { sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; }
psqlx() { sudo -n -u postgres psql -d "$1" -x -c "$2" 2>&1; }

echo "== 1. app_service 里本应用的 5 行（url 类型是判定 port/path 的关键）"
psqlx appcenter "
select service_name, url, default_url, coalesce(full_url,'') as full_url, \"type\", icon, control
  from app_service
 where app_id = (select id from app where app_name = '${APP}')
 order by service_name"

echo
echo "== 2. 参照：能中继的 iconstation / baby-tracker 的同类行"
psqlx appcenter "
select service_name, url, default_url, coalesce(full_url,'') as full_url, control
  from app_service
 where app_id in (select id from app where app_name in ('iconstation','baby-tracker'))
 order by service_name"

echo
echo "== 3. trim_sac.entry 里本应用全行（含 4 个自建图标的 url JSON）"
psqle trim_sac "
select service_name, title, open_type, url, coalesce(full_url,'') as full_url,
       coalesce(gateway_prefix,'') as gateway_prefix, coalesce(gateway_socket,'') as gateway_socket
  from entry
 where service_name like '${APP}.%'
 order by service_name"

echo
echo "== 4. 报错字符串出自哪个程序（这是决定后续方向的关键）"
for d in /usr/trim /etc /var/log /vol1/@appdata; do
    [ -e "$d" ] || continue
    hits="$(grep -rl -a "暂无权限访问该服务" "$d" 2>/dev/null | head -8)"
    [ -n "$hits" ] && { echo "    在 ${d} 命中："; echo "$hits" | sed 's/^/        /'; }
done
echo "    （若命中 /usr/trim/bin/* 之类二进制，说明是服务端拒绝；若命中 js/前端包，说明是前端拦的）"

echo
echo "== 5. 最近 20 分钟里与中继/本应用相关的日志"
if command -v journalctl >/dev/null 2>&1; then
    echo "    --- journalctl"
    journalctl --since '-20min' --no-pager 2>/dev/null \
        | grep -iE "${APP}|fn_?connect|relay|tunnel|proxy|暂无权限|permission" \
        | tail -60 | sed 's/^/        /'
fi
for f in /var/log/trim* /var/log/*connect* /var/log/nginx/*.log "${APPDEST}/var/app.log"; do
    [ -f "$f" ] || continue
    echo "    --- ${f} (tail 30)"
    tail -30 "$f" 2>/dev/null | sed 's/^/        /'
done

echo
echo "== 6. 网关自己的访问日志（看有没有来自中继的 /app/customIcon 请求到达）"
for f in "${APPDEST}/var/"*.log; do
    [ -f "$f" ] || continue
    echo "    --- ${f}"
    grep -aE "app/customIcon|FN|connect|relay" "$f" 2>/dev/null | tail -20 | sed 's/^/        /'
done

echo
echo "== 7. 结论速查"
echo "    A) §1 里 customIcon.Application 是 ://\${host}/app/customIcon（path 型）"
echo "       而 4 个自建图标是 http://host:port 型 → 中继穿不到端口，这就是「无权限」的来源。"
echo "       修法：把这 4 行的 full_url 写成 /app/customIcon/?toURL=http://host:port/（相对路径），"
echo "       或让安装回调按 control.fullUrl 统一刷一遍。"
echo "    B) §4 若命中服务端二进制 → 说明是服务端拒绝，看 §5 日志里的判定条件。"
echo "    C) §6 里完全没有来自中继的请求 → 请求根本没到网关，卡在中继入口。"
