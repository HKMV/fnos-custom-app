#!/bin/bash
#
# 把自定义图标里的「裸端口」地址迁到网关相对路径：
#
#   http://${host}:3430/            ->  ://${host}/app/customIcon/p/3430/
#   http://${host}:7863/panel       ->  ://${host}/app/customIcon/p/7863/panel
#
# 为什么要迁：中继（FN Connect）只把 5666 上的 /app/customIcon 放出去，
# 裸端口到不了手机，trim-connect 直接回「暂无权限访问该服务」。
# 迁完之后手机访问的是「中继域名 + 我们的网关路径」，由网关在 NAS 本机把请求
# 转给 127.0.0.1:<port>，同一 origin，不再经过中继的端口判定。
#
# 默认只读（dry-run）；加 --apply 才写库，写前建备份表：
#   appcenter.app_service_bak_proxy_<ts> / trim_sac.entry_bak_proxy_<ts>
#
# 用法（NAS 上）：
#   sudo bash proxy-migrate.sh                 # 只看要改什么
#   sudo bash proxy-migrate.sh --apply         # 真改（带备份）

set -u
APP=customIcon
APPLY=0
[ "${1:-}" = "--apply" ] && APPLY=1

psqlq() { sudo -n -u postgres psql -d "$1" -tAc "$2" 2>&1; }
psqle() { sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; }

TS="$(date +%Y%m%d_%H%M%S)"

# app_service：url / default_url / full_url 三列一起迁
APP_SVC_PAT="^https?://[^/:]+:([0-9]+)(/.*)?\$"
APP_SVC_REP="://\${host}/app/customIcon/p/\1\2"
APP_SVC_WHERE="app_id = (select id from app where app_name = '${APP}')
   and service_name <> '${APP}.Application'
   and url ~ '^https?://[^/:]+:[0-9]+'"

echo "== 1. 现状 app_service"
psqle appcenter "select id, service_name, url, coalesce(full_url,'') as full_url
                   from app_service where ${APP_SVC_WHERE} order by service_name"
psqle appcenter "select id, service_name, url
                   from app_service where app_id = (select id from app where app_name = '${APP}')
                     and service_name = '${APP}.Application'"

echo
echo "== 2. 现状 trim_sac.entry"
psqle trim_sac "select id, service_name, url, coalesce(full_url,'') as full_url
                  from entry where service_name like '${APP}.%' order by service_name"

echo
echo "== 3. dry-run：将要变成什么样"
psqle appcenter "select service_name,
                        url as old_url,
                        regexp_replace(url, '${APP_SVC_PAT}', '${APP_SVC_REP}') as new_url
                   from app_service where ${APP_SVC_WHERE} order by service_name"

psqle trim_sac "select service_name,
                       url as old_url,
                       json_build_object('path',
                           '/app/customIcon/p/' || (url::json ->> 'port')
                           || coalesce(url::json ->> 'path', '/'))::text as new_url
                  from entry
                 where service_name like '${APP}.%'
                   and service_name <> '${APP}.Application'
                   and url like '{%'
                   and (url::json ? 'port')
                 order by service_name"

if [ "$APPLY" = 0 ]; then
    echo
    echo "== 4. 这是 dry-run，库里什么都没改。加 --apply 才执行。"
    exit 0
fi

echo
echo "== 4. 备份"
psqle appcenter "create table app_service_bak_proxy_${TS} as table app_service" | tail -2
psqle trim_sac "create table entry_bak_proxy_${TS} as table entry" | tail -2
echo "    备份表：appcenter.app_service_bak_proxy_${TS} / trim_sac.entry_bak_proxy_${TS}"

echo
echo "== 5. 应用改动"
psqle appcenter "update app_service
                    set url         = regexp_replace(url, '${APP_SVC_PAT}', '${APP_SVC_REP}'),
                        default_url = regexp_replace(default_url, '${APP_SVC_PAT}', '${APP_SVC_REP}'),
                        full_url    = regexp_replace(url, '${APP_SVC_PAT}', '${APP_SVC_REP}')
                  where ${APP_SVC_WHERE}"

psqle trim_sac "update entry
                   set url = json_build_object('path',
                           '/app/customIcon/p/' || (url::json ->> 'port')
                           || coalesce(url::json ->> 'path', '/'))::text,
                       full_url = coalesce(nullif(full_url, ''),
                           '/app/customIcon/p/' || (url::json ->> 'port')
                           || coalesce(url::json ->> 'path', '/'))
                 where service_name like '${APP}.%'
                   and service_name <> '${APP}.Application'
                   and url like '{%'
                   and (url::json ? 'port')"

echo
echo "== 6. 改动后"
psqle appcenter "select service_name, url, coalesce(full_url,'') as full_url
                   from app_service where app_id = (select id from app where app_name = '${APP}')
                  order by service_name"
psqle trim_sac "select service_name, url, coalesce(full_url,'') as full_url, state
                  from entry where service_name like '${APP}.%' order by service_name"

echo
echo "== 7. 回滚（万一要退回）"
echo "    sudo -u postgres psql -d appcenter -c \"delete from app_service; insert into app_service select * from app_service_bak_proxy_${TS};\""
echo "    sudo -u postgres psql -d trim_sac  -c \"delete from entry; insert into entry select * from entry_bak_proxy_${TS};\""
echo
echo "    改完必须重载服务：在应用里点「重载服务」，或重启应用后重开桌面图标。"
