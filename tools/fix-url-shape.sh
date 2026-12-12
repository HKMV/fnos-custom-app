#!/bin/bash
#
# 把 v2.4.3 / v2.4.5 改坏的数据改回应用原本的形态。
#
# 原本的语义（用户维护的三块是分开的）：
#   访问路径  url / default_url  = http://${host}:端口+路径      （端口 + 路径两栏，编辑表单要能吃）
#   自定义URL full_url           = /app/customIcon/p/端口+路径   （FN Connect 中继用这一栏）
#   图标名称  title              = 裸名 magpie                   （v2.4.5 自愈从 entry 抄过来带上了 " 前缀）
#
# 本脚本做四件事，全部幂等，默认只打印、不写库：
#   1. app_service：把塞了代理路径的 url/default_url 还原成端口形态，代理路径挪进 full_url
#   2. app_service：清掉 title 前后多出来的 " 和 \
#   3. entry：访问规则固定成路径形态 {"path":"/app/customIcon/p/<端口><路径>"}
#      —— 手机 App 点图标读的就是这一列，端口形态（带 port 键）会被中继按裸端口处理，直接回「暂无权限」
#   4. entry：中继地址 full_url 同步成生成值，并补网关映射 gateway_prefix / gateway_socket
#
# 用法（NAS 上，root）：
#   bash fix-url-shape.sh            # 只看，不写
#   bash fix-url-shape.sh --apply    # 建备份表再写；末尾打印回滚 SQL

set -u

APPLY=0
[ "${1:-}" = "--apply" ] && APPLY=1

APP=customIcon
PREFIX=/app/customIcon
SOCK=/var/apps/customIcon/target/customIcon.sock
TS="$(date +%Y%m%d_%H%M%S)"

qs() { if sudo -n -u postgres psql -d "$1" -tAc "$2" 2>/dev/null; then return 0; fi
       PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -tAc "$2" 2>&1; }
qc() { if sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; then return 0; fi
       PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -c "$2" 2>&1; }

APPID="$(qs appcenter "select id from app where app_name='${APP}'" | tr -d '[:space:]')"
if [ -z "${APPID}" ]; then
    echo "查不到 ${APP} 的 app.id（数据库连不上？）"; exit 2
fi

# 端口/路径反解：url 里现在是 ://${host}<prefix>/p/<port><rest>
PORT_OF="substring(url from '/p/([0-9]+)')"
REST_OF="coalesce(substring(url from '/p/[0-9]+(.*)\$'), '/')"
PROXY="'${PREFIX}/p/' || ${PORT_OF} || ${REST_OF}"

WHERE_AS="app_id = ${APPID} and service_name <> '${APP}.Application'"
WHERE_EN="service_name like '${APP}.%' and service_name <> '${APP}.Application'"

echo "== 0. 现状（app_id=${APPID}）"
echo "--- app_service"
echo "$(qs appcenter "select id, service_name, title, url, default_url, coalesce(full_url,'') as full_url from app_service where ${WHERE_AS} order by id")"
echo "--- trim_sac.entry"
echo "$(qs trim_sac "select id, service_name, title, url::text, coalesce(full_url,'') as full_url, coalesce(gateway_prefix,'') as prefix from entry where ${WHERE_EN} order by display_order")"

N_URL="$(qs appcenter "select count(*) from app_service where ${WHERE_AS} and url like '://\${host}${PREFIX}/p/%'" | tr -d '[:space:]')"
N_TITLE="$(qs appcenter "select count(*) from app_service where ${WHERE_AS} and (position('\\' in title) > 0 or position('\"' in title) > 0)" | tr -d '[:space:]')"
N_ENT="$(qs trim_sac "select count(*) from entry where ${WHERE_EN} and coalesce(open_type,'iframe') = 'iframe' and url::jsonb ? 'port'" | tr -d '[:space:]')"
N_FU="$(qs trim_sac "select count(*) from entry where ${WHERE_EN} and coalesce(open_type,'iframe') = 'iframe' and coalesce(url::jsonb ->> 'port', substring(url::jsonb ->> 'path' from '/p/([0-9]+)')) is not null and coalesce(full_url,'') is distinct from '${PREFIX}/p/' || coalesce(url::jsonb ->> 'port', substring(url::jsonb ->> 'path' from '/p/([0-9]+)')) || (case when url::jsonb ? 'port' then coalesce(url::jsonb ->> 'path','/') else coalesce(substring(url::jsonb ->> 'path' from '/p/[0-9]+(.*)\$'), '/') end)" | tr -d '[:space:]')"
N_AFU="$(qs appcenter "select count(*) from app_service where ${WHERE_AS} and \"type\" = 'iframe' and url ~ '^https?://[^/:]+:[0-9]+' and coalesce(full_url,'') is distinct from '${PREFIX}/p/' || substring(url from '^https?://[^/:]+:([0-9]+)') || coalesce(substring(url from '^https?://[^/:]+:[0-9]+(/.*)\$'), '/')" | tr -d '[:space:]')"
N_MAP="$(qs trim_sac "select count(*) from entry where ${WHERE_EN} and (coalesce(gateway_prefix,'') = '' or coalesce(gateway_socket,'') = '')" | tr -d '[:space:]')"

echo
echo "== 1. 待修：url 里是代理路径的行 ${N_URL:-?} 条"
echo "== 2. 待修：title 带 \" 或 \\ 的行 ${N_TITLE:-?} 条"
echo "== 3. 待修：自定义URL（full_url）不是生成值的 app_service 行 ${N_AFU:-?} 条"
echo "== 4. 待修：entry 还是端口形态（要改成路径形态，App 才走中继）的条目 ${N_ENT:-?} 条"
echo "== 5. 待修：entry 中继地址不是生成值的 ${N_FU:-?} 条；缺网关映射的 ${N_MAP:-?} 条"

SQL_URL="update app_service set
    url         = 'http://\${host}:' || (${PORT_OF}) || (${REST_OF}),
    default_url = 'http://\${host}:' || (${PORT_OF}) || (${REST_OF}),
    full_url    = ${PROXY}
  where ${WHERE_AS}
    and url like '://\${host}${PREFIX}/p/%'
    and (${PORT_OF}) is not null"

SQL_TITLE="update app_service set
    title = trim(both '\"' from replace(title, '\\', ''))
  where ${WHERE_AS}
    and (position('\\' in title) > 0 or position('\"' in title) > 0)"

SQL_AFU="update app_service set
    full_url = '${PREFIX}/p/' || substring(url from '^https?://[^/:]+:([0-9]+)') || coalesce(substring(url from '^https?://[^/:]+:[0-9]+(/.*)\$'), '/')
  where ${WHERE_AS}
    and \"type\" = 'iframe'
    and url ~ '^https?://[^/:]+:[0-9]+'
    and coalesce(full_url,'') is distinct from '${PREFIX}/p/' || substring(url from '^https?://[^/:]+:([0-9]+)') || coalesce(substring(url from '^https?://[^/:]+:[0-9]+(/.*)\$'), '/')"

SQL_ENTRY="update entry set
    url = json_build_object('path', '${PREFIX}/p/' || (url::jsonb ->> 'port') || coalesce(url::jsonb ->> 'path','/')),
    update_time = now()
  where ${WHERE_EN}
    and coalesce(open_type,'iframe') = 'iframe'
    and url::jsonb ? 'port'"

SQL_FU="update entry set
    full_url = '${PREFIX}/p/' || coalesce(url::jsonb ->> 'port', substring(url::jsonb ->> 'path' from '/p/([0-9]+)'))
               || (case when url::jsonb ? 'port' then coalesce(url::jsonb ->> 'path','/')
                        else coalesce(substring(url::jsonb ->> 'path' from '/p/[0-9]+(.*)\$'), '/') end)
  where ${WHERE_EN}
    and coalesce(open_type,'iframe') = 'iframe'
    and coalesce(url::jsonb ->> 'port', substring(url::jsonb ->> 'path' from '/p/([0-9]+)')) is not null
    and coalesce(full_url,'') is distinct from '${PREFIX}/p/' || coalesce(url::jsonb ->> 'port', substring(url::jsonb ->> 'path' from '/p/([0-9]+)'))
               || (case when url::jsonb ? 'port' then coalesce(url::jsonb ->> 'path','/')
                        else coalesce(substring(url::jsonb ->> 'path' from '/p/[0-9]+(.*)\$'), '/') end)"

SQL_MAP="update entry set
    gateway_prefix = '${PREFIX}',
    gateway_socket = '${SOCK}',
    update_time = now()
  where ${WHERE_EN}
    and (coalesce(gateway_prefix,'') = '' or coalesce(gateway_socket,'') = '')"

if [ "${APPLY}" != "1" ]; then
    echo
    echo "--- 将要执行的五条 SQL（dry-run）"
    echo "$SQL_URL;"
    echo "$SQL_TITLE;"
    echo "$SQL_AFU;"
    echo "$SQL_ENTRY;"
    echo "$SQL_FU;"
    echo "$SQL_MAP;"
    echo
    echo "（dry-run）确认没问题后执行： bash $0 --apply"
    exit 0
fi

echo
echo "== 备份整表"
qc appcenter "create table app_service_bak_fixurl_${TS} as table app_service"
qc trim_sac "create table entry_bak_fixurl_${TS} as table entry"
echo "appcenter.app_service_bak_fixurl_${TS} / trim_sac.entry_bak_fixurl_${TS}"

echo "== 写库"
echo "--- url 还原";         qc appcenter "$SQL_URL"
echo "--- title 清理";       qc appcenter "$SQL_TITLE"
echo "--- 自定义URL 生成";   qc appcenter "$SQL_AFU"
echo "--- entry 改路径形态"; qc trim_sac "$SQL_ENTRY"
echo "--- entry 中继地址";   qc trim_sac "$SQL_FU"
echo "--- entry 网关映射";   qc trim_sac "$SQL_MAP"

echo
echo "== 5. 改完的样子"
echo "--- app_service"
echo "$(qs appcenter "select id, service_name, title, url, default_url, coalesce(full_url,'') as full_url from app_service where ${WHERE_AS} order by id")"
echo "--- trim_sac.entry"
echo "$(qs trim_sac "select id, service_name, title, url::text, coalesce(full_url,'') as full_url, coalesce(gateway_prefix,'') as prefix from entry where ${WHERE_EN} order by display_order")"

echo
echo "== 6. 回滚（复制执行即可）"
echo "   sudo -u postgres psql -d appcenter -c 'update app_service a set url=b.url, default_url=b.default_url, full_url=b.full_url, title=b.title from app_service_bak_fixurl_${TS} b where a.id=b.id'"
echo "   sudo -u postgres psql -d trim_sac  -c 'update entry e set url=b.url, full_url=b.full_url, gateway_prefix=b.gateway_prefix, gateway_socket=b.gateway_socket from entry_bak_fixurl_${TS} b where e.id=b.id'"
echo
echo "改完去管理页面点「重载服务」，列表里三栏应该是：图标名称 magpie / 端口 3430 / 访问路径 http://\${host}:3430/"
echo "自定义URL 那一栏是 /app/customIcon/p/3430/（FN Connect 用），端口和路径两栏不用手填"
echo "trim_sac.entry 里 4 行的 url 应该是 {\"path\" : \"/app/customIcon/p/3430/\"} —— 手机 App 读这一列，路径形态才能走中继"
