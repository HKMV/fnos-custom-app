#!/bin/bash
#
# 切换「自定义图标」的地址形态，用来判定 App 端到底读的是哪一列。
#
#   path 形态（App 走中继需要这种）：
#       app_service.url / default_url / full_url = /app/customIcon/p/<port><rest>
#       trim_sac.entry.url                        = {"path":"/app/customIcon/p/<port><rest>"}
#   port 形态（Web 编辑表单维护用，v2.4.6 默认）：
#       app_service.url / default_url             = http://${host}:<port><rest>
#       app_service.full_url                      = /app/customIcon/p/<port><rest>
#       trim_sac.entry.url                        = {"protocol":"http","port":"<port>","path":"<rest>"}
#
# 两种形态都会保留 gateway_prefix / gateway_socket（路径型条目没有它，桌面和 App 解析不出来）。
#
# 用法（NAS 上，root）：
#   bash url-mode.sh path              # 只看，不写库
#   bash url-mode.sh path   --apply    # 改成中继路径形态
#   bash url-mode.sh port   --apply    # 改回端口形态
#
# 每次 --apply 都会先建 app_service_bak_urlmode_<ts> / entry_bak_urlmode_<ts> 整表备份。

set -u

MODE="${1:-}"
APPLY=0
[ "${2:-}" = "--apply" ] && APPLY=1

APP=customIcon
PREFIX=/app/customIcon
SOCK=/var/apps/customIcon/target/customIcon.sock
TS="$(date +%Y%m%d_%H%M%S)"

case "$MODE" in
    path|port) ;;
    *) echo "用法: bash $0 {path|port} [--apply]"; exit 2 ;;
esac

qs() { if sudo -n -u postgres psql -d "$1" -tAc "$2" 2>/dev/null; then return 0; fi
       PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -tAc "$2" 2>&1; }
qc() { if sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; then return 0; fi
       PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -c "$2" 2>&1; }

APPID="$(qs appcenter "select id from app where app_name='${APP}'" | tr -d '[:space:]')"
[ -n "$APPID" ] || { echo "查不到 ${APP} 的 app.id"; exit 2; }

WHERE_AS="app_id = ${APPID} and service_name <> '${APP}.Application' and \"type\" = 'iframe'"
WHERE_EN="service_name like '${APP}.%' and service_name <> '${APP}.Application' and coalesce(open_type,'iframe') = 'iframe'"

# 从「当前形态」反解端口与路径：两种形态都能吃
P="(case when url ~ '^https?://[^/:]+:[0-9]+' then substring(url from '^https?://[^/:]+:([0-9]+)')
         else substring(url from '/p/([0-9]+)') end)"
R="(case when url ~ '^https?://[^/:]+:[0-9]+' then coalesce(substring(url from '^https?://[^/:]+:[0-9]+(/.*)\$'), '/')
         else coalesce(substring(url from '/p/[0-9]+(.*)\$'), '/') end)"
EP="(case when url::jsonb ? 'port' then (url::jsonb ->> 'port')
          else substring(url::jsonb ->> 'path' from '/p/([0-9]+)') end)"
ER="(case when url::jsonb ? 'port' then coalesce(url::jsonb ->> 'path','/')
          else coalesce(substring(url::jsonb ->> 'path' from '/p/[0-9]+(.*)\$'), '/') end)"

if [ "$MODE" = "path" ]; then
    SQL_AS="update app_service set
              url         = '${PREFIX}/p/' || ${P} || ${R},
              default_url = '${PREFIX}/p/' || ${P} || ${R},
              full_url    = '${PREFIX}/p/' || ${P} || ${R}
            where ${WHERE_AS} and ${P} is not null"
    SQL_EN="update entry set
              url = json_build_object('path', '${PREFIX}/p/' || ${EP} || ${ER}),
              full_url = '${PREFIX}/p/' || ${EP} || ${ER},
              gateway_prefix = '${PREFIX}',
              gateway_socket = '${SOCK}',
              update_time = now()
            where ${WHERE_EN} and ${EP} is not null"
else
    SQL_AS="update app_service set
              url         = 'http://\${host}:' || ${P} || ${R},
              default_url = 'http://\${host}:' || ${P} || ${R},
              full_url    = '${PREFIX}/p/' || ${P} || ${R}
            where ${WHERE_AS} and ${P} is not null"
    SQL_EN="update entry set
              url = json_build_object('protocol','http','port',${EP},'path',${ER}),
              full_url = '${PREFIX}/p/' || ${EP} || ${ER},
              gateway_prefix = '${PREFIX}',
              gateway_socket = '${SOCK}',
              update_time = now()
            where ${WHERE_EN} and ${EP} is not null"
fi

echo "== 目标形态: ${MODE}"
echo "--- 现在 app_service"
echo "$(qs appcenter "select id, service_name, url, coalesce(full_url,'') as full_url from app_service where ${WHERE_AS} order by id")"
echo "--- 现在 trim_sac.entry"
echo "$(qs trim_sac "select id, service_name, url::text, coalesce(full_url,'') as full_url from entry where ${WHERE_EN} order by display_order")"

if [ "$APPLY" != "1" ]; then
    echo
    echo "--- 将要执行（dry-run）"
    echo "$SQL_AS;"
    echo "$SQL_EN;"
    echo
    echo "（dry-run）确认后执行： bash $0 ${MODE} --apply"
    exit 0
fi

echo
echo "== 备份"
qc appcenter "create table app_service_bak_urlmode_${TS} as table app_service" >/dev/null
qc trim_sac  "create table entry_bak_urlmode_${TS} as table entry" >/dev/null
echo "appcenter.app_service_bak_urlmode_${TS} / trim_sac.entry_bak_urlmode_${TS}"

echo "== 写库"
qc appcenter "$SQL_AS"
qc trim_sac "$SQL_EN"

echo
echo "== 改完"
echo "--- app_service"
echo "$(qs appcenter "select id, service_name, url, coalesce(full_url,'') as full_url from app_service where ${WHERE_AS} order by id")"
echo "--- trim_sac.entry"
echo "$(qs trim_sac "select id, service_name, url::text, coalesce(full_url,'') as full_url, coalesce(gateway_prefix,'') as prefix from entry where ${WHERE_EN} order by display_order")"

echo
echo "== 回滚（复制执行）"
echo "   sudo -u postgres psql -d appcenter -c 'update app_service a set url=b.url, default_url=b.default_url, full_url=b.full_url from app_service_bak_urlmode_${TS} b where a.id=b.id'"
echo "   sudo -u postgres psql -d trim_sac  -c 'update entry e set url=b.url, full_url=b.full_url, gateway_prefix=b.gateway_prefix, gateway_socket=b.gateway_socket from entry_bak_urlmode_${TS} b where e.id=b.id'"
echo
echo "改完去管理页点「重载服务」，然后手机切蜂窝点图标再看。"
echo "注意：2.4.6 的网关自愈每 60 秒会把 app_service 拉回 port 形态（它就是按 port 形态设计的），"
echo "      所以用 path 形态做 App 端测试时，请在 60 秒内完成点击，或者先临时停应用避免自愈覆盖。"
