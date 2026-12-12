#!/bin/bash
#
# 诊断「升级后图标丢失」。只读，不写库。
#
# 两个数据源，丢图标时必须分开看：
#   appcenter.app_service  -> 应用内页面列表；被清空时页面显示「暂无数据」
#   trim_sac.entry         -> 桌面 / 手机 App 的图标条目；历史上丢图标是 state 卡在 upgrading
#
# gateway 的自愈方向是 entry -> app_service（按桌面条目补页面行），
# 所以 entry 在、app_service 空 => 一分钟内能自己回来；
# entry 也空了 => 自愈无能为力，只能从备份表或重新录入恢复。
#
# 用法（NAS 上，root）：
#   bash diagnose-icons.sh
#
set -u

APP="${APP:-customIcon}"
APPDEST="/var/apps/${APP}/target"

qs() {
    if sudo -n -u postgres psql -d "$1" -tAc "$2" 2>/dev/null; then return 0; fi
    PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -tAc "$2" 2>&1
}

echo "== 0. 应用记录"
qs appcenter "select id, app_name, version, status from app where app_name='${APP}'"
APPID="$(qs appcenter "select id from app where app_name='${APP}'" | tr -d '[:space:]')"
echo "app_id = ${APPID:-查不到}"
echo

echo "== 1. appcenter.app_service（页面列表数据源）"
echo "rows = $(qs appcenter "select count(*) from app_service where app_id=${APPID:-0} and service_name <> '${APP}.Application'")"
qs appcenter "select service_name, title, \"type\", url, coalesce(full_url,'') as full_url from app_service where app_id=${APPID:-0} and service_name <> '${APP}.Application' order by id"
echo

echo "== 2. trim_sac.entry（桌面 / 手机 App 图标数据源）"
echo "rows = $(qs trim_sac "select count(*) from entry where service_name like '${APP}.%' and service_name <> '${APP}.Application'")"
qs trim_sac "select service_name, title, state, open_type, url::text, coalesce(gateway_prefix,'') as gw from entry where service_name like '${APP}.%' and service_name <> '${APP}.Application' order by display_order, service_name"
echo

echo "== 3. entry.state 分布（卡在 upgrading 就是桌面看不见）"
qs trim_sac "select coalesce(state,'(null)') as state, count(*) from entry where service_name like '${APP}.%' group by state"
echo

echo "== 4. gateway 进程 / socket / 自愈状态"
echo "gateway 进程数: $(ps -ef | grep -c '[c]ustomIcon-gateway')"
ls -l "${APPDEST}" 2>&1 | head -20
for s in "${APPDEST}/customIcon.sock" "/vol1/@appdata/${APP}/customIcon.sock"; do
    if [ -S "$s" ]; then
        echo "socket: $s"
        curl -s --max-time 5 --unix-socket "$s" http://localhost/__gateway/health
        echo
    fi
done
echo

echo "== 5. 历史备份表（恢复用）"
qs appcenter "select tablename from pg_tables where tablename like 'app_service_bak%' order by tablename desc limit 5"
qs trim_sac "select tablename from pg_tables where tablename like 'entry_bak%' order by tablename desc limit 5"
echo

echo "== 6. 最近的应用日志"
for f in /var/log/appcenter/*.log /vol1/@appdata/${APP}/*.log "${APPDEST}"/*.log; do
    [ -f "$f" ] && { echo "--- $f"; tail -n 20 "$f"; }
done 2>/dev/null
exit 0
