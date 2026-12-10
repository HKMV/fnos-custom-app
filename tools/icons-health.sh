#!/bin/bash
#
# 「图标又没了」取证：分清三种情况
#   A) app_service 里用户自建的 4 行被 appcenter 删了（只剩 Application）
#   B) 行还在，但 url/gateway 字段让桌面/App 解析不出来
#   C) 行还在、字段也对，是前端接口/SPA 的问题
#
# 全部只读：不写库、不改文件。
# 用法（NAS 上）：sudo bash icons-health.sh 2>&1 | tee /tmp/icons.out

set -u
APP=customIcon
APPDEST="/vol1/@appcenter/${APP}"
SOCK="${APPDEST}/${APP}.sock"

psqlq() { sudo -n -u postgres psql -d "$1" -tAc "$2" 2>&1; }
psqle() { sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; }

echo "== 1. app_service 里本应用有几行（判 A 的关键）"
psqle appcenter "select count(*) as app_service_rows from app_service
                  where app_id = (select id from app where app_name = '${APP}')"
psqle appcenter "select id, service_name, url, coalesce(full_url,'') as full_url, icon
                   from app_service
                  where app_id = (select id from app where app_name = '${APP}')
                  order by id"

echo
echo "== 2. trim_sac.entry 里本应用有几行（桌面/App 的真实来源）"
psqle trim_sac "select count(*) as entry_rows from entry where service_name like '${APP}.%'"
psqle trim_sac "select id, service_name, state, is_display, display_order,
                       coalesce(gateway_prefix,'') as gateway_prefix,
                       coalesce(gateway_socket,'') as gateway_socket,
                       url, coalesce(full_url,'') as full_url
                  from entry where service_name like '${APP}.%' order by display_order"

echo
echo "== 3. 升级时建的备份表还在不在（能反证「升级前那 4 行存在过」）"
psqlq appcenter "select string_agg(table_name, ' ' order by table_name)
                   from information_schema.tables
                  where table_schema='public' and table_name like 'app_service_bak_proxy_%'" | tr -d '\r' | sed 's/^/    appcenter 备份表: /'
for t in $(psqlq appcenter "select table_name from information_schema.tables
                             where table_schema='public' and table_name like 'app_service_bak_proxy_%' order by table_name" | tr -d '\r'); do
    n="$(psqlq appcenter "select count(*) from \"$t\" where app_id = (select id from app where app_name = '${APP}')" | tr -d '\r')"
    echo "    ${t}: 本应用 ${n} 行（迁移前应有的行数）"
    psqle appcenter "select id, service_name, url from \"$t\" where app_id = (select id from app where app_name = '${APP}') order by id" 2>&1 | head -10
done
psqlq trim_sac "select string_agg(table_name, ' ' order by table_name)
                  from information_schema.tables
                 where table_schema='public' and table_name like 'entry_bak_proxy_%'" | tr -d '\r' | sed 's/^/    trim_sac 备份表: /'

echo
echo "== 4. 前端拿到的列表接口返回什么（判 C 的关键，这是「暂无数据」的来源）"
if command -v curl >/dev/null 2>&1; then
    echo "    --- GET ${APP}/api/icons"
    curl -s --unix-socket "$SOCK" "http://localhost/app/${APP}/api/icons?page=1&pageSize=10" | head -c 600
    echo
    echo "    --- GET ${APP}/api/icons?serviceName=&title= （带空筛选，SPA 实际口径）"
    curl -s --unix-socket "$SOCK" "http://localhost/app/${APP}/api/icons?page=1&pageSize=10&service_name=&title=" | head -c 600
    echo
else
    info="没有 curl"
    echo "    $info"
fi

echo
echo "== 5. app.log 最近 25 行"
tail -25 "/var/apps/${APP}/var/app.log" 2>/dev/null | sed 's/^/    /'

echo
echo "== 6. 结论速查"
echo "    A) §1 只有 1 行（Application）而 §3 备份表里有 4 行 → 升级时被 appcenter 清掉了，"
echo "       需要在 install/upgrade 回调里自愈（按 entry 补回 app_service）。"
echo "    B) §1 有 5 行但 §2 的 gateway_prefix/gateway_socket 为空 → 路径型 url 没有网关映射，"
echo "       桌面/App 解析不出来，需要给这 4 行补 gateway_prefix/gateway_socket。"
echo "    C) §1/§2 都正常但 §4 返回空数组或报错 → 前端/接口问题，看 §4 的报错体。"
