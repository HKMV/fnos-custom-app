#!/bin/bash
#
# 蜂窝下点桌面图标仍提示「暂无权限访问该服务」时，收集判定用的现场证据。
#
# 判定逻辑（跑完看这几处）：
#   A. 抓包里出现了什么请求路径 —— 手机实际请求的是 /app/customIcon/p/3430/ 还是裸端口 :3430
#   B. 本应用 app.log 里有没有对应请求 —— 有=请求到了我们网关（问题在代理/上游）；没有=被 trim-connect 提前拦了
#   C. journalctl 里 trim-connect 有没有拒绝记录
#   D. 条目注册现状（url / full_url / gateway_prefix / state）
#
# 用法（NAS 上，root）：
#   1) 开一个终端抓包（60 秒）：
#        sudo timeout 60 tcpdump -i any -s0 -A 'tcp port 5666' > /vol1/1000/temp/tools/relay.pcap.txt 2>&1
#   2) 手机切蜂窝（关 Wi-Fi），点桌面上的自定义图标，看到报错
#   3) 回到终端等抓包结束，然后：
#        sudo bash /vol1/1000/temp/tools/relay-what.sh 2>&1 | tee /vol1/1000/temp/tools/relay-what.out
#
# 只读，不写库、不改任何配置。

set -u
APP=customIcon
PCAP=/vol1/1000/temp/tools/relay.pcap.txt
APPLOG=/var/apps/customIcon/var/app.log

echo "== 0. 时间与身份"
date
echo "host: $(hostname)  ip: $(hostname -I 2>/dev/null)"

echo
echo "== 1. 本应用网关日志（最近 40 行，看有没有 /p/<port>/ 请求）"
if [ -f "$APPLOG" ]; then
    tail -40 "$APPLOG"
else
    echo "没有 $APPLOG"
    ls -l /var/apps/customIcon/var/ 2>/dev/null
fi

echo
echo "== 2. 系统里跟中继/网关相关的 unit"
systemctl list-units --type=service --no-pager 2>/dev/null | grep -iE 'trim|connect|nginx|gateway' | head -20

echo
echo "== 3. trim-connect 最近 15 分钟日志（拒绝就发生在这里）"
if command -v journalctl >/dev/null 2>&1; then
    for u in trim-connect trim_connect trim-connect.service trim.service; do
        out="$(journalctl -u "$u" --since '-15 min' --no-pager 2>/dev/null | tail -40)"
        if [ -n "$out" ]; then
            echo "--- unit: $u"
            echo "$out"
        fi
    done
    echo "--- 全局 15 分钟内带 connect/权限 的行（限量 40）"
    journalctl --since '-15 min' --no-pager 2>/dev/null | grep -iE 'trim-connect|暂无权限|permission|denied|forbidden|403' | tail -40
else
    echo "没有 journalctl"
fi

echo
echo "== 4. 系统网关/中继的 access log（找 customIcon 的请求）"
for f in /var/log/nginx/access.log /var/log/nginx/error.log /usr/trim/log/*.log /var/log/trim/*.log /var/apps/trim-connect/*.log; do
    [ -f "$f" ] || continue
    hit="$(grep -i "$APP" "$f" 2>/dev/null | tail -15)"
    if [ -n "$hit" ]; then
        echo "--- $f"
        echo "$hit"
    fi
done
echo "（没输出说明这些日志里没有本应用的请求记录）"
echo "--- 候选日志目录"
ls -ld /var/log/nginx /usr/trim/log /var/log/trim /var/apps/trim-connect 2>/dev/null

echo
echo "== 5. 抓包里的请求（手机到底请求了什么）"
if [ -s "$PCAP" ]; then
    echo "--- 请求行"
    grep -aE '^(GET|POST|HEAD) ' "$PCAP" | sort | uniq -c | sort -rn | head -20
    echo "--- Host 头"
    grep -aiE '^Host:' "$PCAP" | sort | uniq -c | sort -rn | head -10
    echo "--- 含 customIcon / p/<port> 的行（限量 30）"
    grep -aiE 'customIcon|/p/[0-9]+' "$PCAP" | head -30
    echo "--- 应答状态行"
    grep -aE '^HTTP/1\.[01] [0-9]{3}' "$PCAP" | sort | uniq -c | sort -rn | head -10
    echo "--- 拒绝页特征（trim-connect 的 HTML）"
    grep -aiE '暂无权限|trim-connect|no permission' "$PCAP" | head -10
else
    echo "没有抓到包：$PCAP（先按用法里的第 1 步抓，再点图标）"
fi

echo
echo "== 6. 条目注册现状（本应用）"
qs() { sudo -n -u postgres psql -d "$1" -tAc "$2" 2>/dev/null || PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -tAc "$2" 2>/dev/null; }
echo "--- app_service"
qs appcenter "select id, service_name, title, url, full_url from app_service where app_id = (select id from app where app_name='${APP}') order by id"
echo "--- trim_sac.entry"
qs trim_sac "select id, service_name, state, is_display, open_type, url::text, coalesce(full_url,'') as full_url, coalesce(gateway_prefix,'') as prefix, coalesce(gateway_socket,'') as socket, coalesce(fn_connect_allow_proxy,0) as allow_proxy from entry where service_name like '${APP}.%' order by display_order"

echo
echo "== 7. 对照：一个能中继的应用，它的条目长什么样"
qs trim_sac "select service_name, state, open_type, url::text, coalesce(full_url,'') as full_url, coalesce(gateway_prefix,'') as prefix, coalesce(gateway_socket,'') as socket from entry where app_name not in ('${APP}','trim') and coalesce(gateway_prefix,'') <> '' order by service_name limit 8"

echo
echo "== 8. 本机自测（证明服务本身通，与中继无关）"
echo "--- 网关 health"
curl -s --max-time 5 --unix-socket /vol1/@appcenter/customIcon/customIcon.sock http://localhost/__gateway/health | head -c 400; echo
echo "--- 代理路径（本机）"
curl -s -o /dev/null -w 'p/3430/ -> %{http_code}\n' --max-time 5 --unix-socket /vol1/@appcenter/customIcon/customIcon.sock 'http://localhost/p/3430/'
echo "--- 直连端口"
curl -s -o /dev/null -w '127.0.0.1:3430 -> %{http_code}\n' --max-time 5 'http://127.0.0.1:3430/'

echo
echo "== 完。把本文件全部输出贴回来"
