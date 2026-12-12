#!/bin/bash
#
# 把桌面条目（trim_sac.entry）里还活着的自定义图标，补回 appcenter.app_service。
#
# 背景：
#   页面列表查的是 app_service：
#     SELECT ... FROM app_service
#      WHERE service_name != 'customIcon.Application' AND app_id = <id>
#        AND service_name ILIKE $ AND title ILIKE $ ORDER BY id LIMIT $ OFFSET $
#   重装 2.4.x 时 appcenter 按 config 重建这张表，用户自建的 4 行被清掉，
#   于是列表「暂无数据」；数据本体还在 trim_sac.entry。
#
# 取值依据（都是从 index.cgi 里扒出来的，不是拍脑袋）：
#   INSERT INTO app_service (app_id, service_name, title, icon, "type",
#                            url, default_url, is_admin, control, full_url)
#   url_type=1（内网端口/路径）时 url = "http://${host}:" + port + path
#   control 默认值 = {"show":0,"showRoute":0,"auth":0,"port":1,"path":1,
#                    "fullUrl":1,"accessPerm":"editable","portPerm":"readonly",
#                    "pathPerm":"readonly","fullUrlPerm":"editable"}
#
# 用法（NAS 上，root）：
#   bash resurrect-icons.sh                 # 只打印将要执行的 SQL，不写库
#   bash resurrect-icons.sh --apply         # 备份 + 写入 appcenter.app_service
#
# 只处理 service_name like 'customIcon.%' 且不是 customIcon.Application 的行。

set -u
APPLY=0
[ "${1:-}" = "--apply" ] && APPLY=1

APP=customIcon
APPDEST=/vol1/@appcenter/customIcon
[ -d "$APPDEST" ] || APPDEST=/var/apps/customIcon/target

qs() { if sudo -n -u postgres psql -d "$1" -tAc "$2" 2>/dev/null; then return 0; fi
       PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -tAc "$2" 2>&1; }
qc() { if sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; then return 0; fi
       PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -c "$2" 2>&1; }

APPID="$(qs appcenter "select id from app where app_name='${APP}'" | tr -d '[:space:]')"
[ -n "$APPID" ] || { echo "查不到 ${APP} 的 app.id"; exit 2; }

CONTROL='{"show":0,"showRoute":0,"auth":0,"port":1,"path":1,"fullUrl":1,"accessPerm":"editable","portPerm":"readonly","pathPerm":"readonly","fullUrlPerm":"editable"}'

echo "== 0. 现状"
echo "app_id = ${APPID}   APPDEST = ${APPDEST}"
echo "$(qs appcenter "select id, service_name, title, \"type\" as type, icon, url, default_url, is_admin from app_service where app_id = ${APPID} order by id")"
echo "rows_now = $(qs appcenter "select count(*) from app_service where app_id = ${APPID}")"

echo "== 1. 桌面条目里待补的行（trim_sac.entry，state 已置回 running）"
echo "$(qs trim_sac "select service_name, title, open_type, icon, url, is_admin, display_order from entry where service_name like '${APP}.%' and service_name <> '${APP}.Application' order by display_order")"

echo "== 2. 生成 INSERT（从 trim_sac.entry 取 service_name/title/icon；访问路径=端口形态，自定义URL=生成的中继地址）"
GEN="$(qs trim_sac "select format(
  'INSERT INTO app_service (app_id, service_name, title, icon, \"type\", url, default_url, is_admin, control, full_url) VALUES (%s, %L, %L, %L, %L, %L, %L, %L, %L, %L);',
  ${APPID},
  service_name,
  trim(both '\"' from replace(coalesce(title, service_name), '\\', '')),
  replace(icon, '/app-center-static/serviceicon/${APP}/', ''),
  coalesce(open_type,'iframe'),
  'http://\${host}:' || (case when url::jsonb ? 'port' then (url::jsonb->>'port')
                             else substring(url::jsonb->>'path' from '/p/([0-9]+)') end)
                    || (case when url::jsonb ? 'port' then coalesce(url::jsonb->>'path','/')
                             else coalesce(substring(url::jsonb->>'path' from '/p/[0-9]+(.*)\$'), '/') end),
  'http://\${host}:' || (case when url::jsonb ? 'port' then (url::jsonb->>'port')
                             else substring(url::jsonb->>'path' from '/p/([0-9]+)') end)
                    || (case when url::jsonb ? 'port' then coalesce(url::jsonb->>'path','/')
                             else coalesce(substring(url::jsonb->>'path' from '/p/[0-9]+(.*)\$'), '/') end),
  coalesce(is_admin::text, 'true'),
  '${CONTROL}',
  '/${APP}/p/' || (case when url::jsonb ? 'port' then (url::jsonb->>'port')
                        else substring(url::jsonb->>'path' from '/p/([0-9]+)') end)
               || (case when url::jsonb ? 'port' then coalesce(url::jsonb->>'path','/')
                        else coalesce(substring(url::jsonb->>'path' from '/p/[0-9]+(.*)\$'), '/') end)
) from entry where service_name like '${APP}.%'
     and service_name <> '${APP}.Application'
 order by display_order")"

echo "$GEN"
[ -n "$(echo "$GEN" | tr -d '[:space:]')" ] || { echo "没有可补的行，退出"; exit 0; }

echo "== 3. 图标文件检查（缺文件的话补了行也是裂图）"
for svc in $(echo "$GEN" | sed -n "s/.*'customIcon\.\([^']*\)'.*/\1/p" | sort -u); do
    f="${APPDEST}/ui/images/${svc}.png"
    [ -s "$f" ] && echo "OK      $f" || echo "MISSING $f"
done

if [ "$APPLY" != "1" ]; then
    needmap="$(qs trim_sac "select count(*) from entry where service_name like '${APP}.%' and service_name <> '${APP}.Application' and (coalesce(gateway_prefix,'') = '' or coalesce(gateway_socket,'') = '')" | tr -d '[:space:]')"
    echo "   需要补网关映射的条目: ${needmap} 行（--apply 会给它们补 gateway_prefix/gateway_socket）"
    echo
    echo "（dry-run）确认上面 4 条 INSERT 没问题后执行： bash $0 --apply"
    exit 0
fi

echo "== 4. 重复检查"
dup="$(qs appcenter "select count(*) from app_service where app_id=${APPID} and service_name <> '${APP}.Application'" | tr -d '[:space:]')"
if [ "${dup:-0}" != "0" ]; then
    echo "已经有 ${dup} 行用户图标，先把重复行处理掉再补（这里不动手，避免插重复）"
    exit 3
fi

echo "== 5. 备份 + 写入"
ts="$(date +%Y%m%d_%H%M%S)"
qc appcenter "create table if not exists app_service_bak_${ts} as
                select * from app_service where app_id = ${APPID};"
echo "$GEN" > /tmp/resurrect_icons.sql
qc appcenter "$(cat /tmp/resurrect_icons.sql | tr '\n' ' ')"

echo "== 5b. 给路径型条目补网关映射（桌面/App 靠它把 /app/customIcon/... 解到本网关 socket）"
MAP="update entry set gateway_prefix = '/app/customIcon',
                         gateway_socket = '/var/apps/customIcon/target/customIcon.sock',
                         update_time = now()
                where service_name like '${APP}.%'
                  and service_name <> '${APP}.Application'
                  and (coalesce(gateway_prefix,'') = '' or coalesce(gateway_socket,'') = '')"
qc trim_sac "create table if not exists entry_bak_map_${ts} as
               select * from entry where service_name like '${APP}.%';"
qc trim_sac "$MAP"

echo "== 6. 复查"
echo "$(qs appcenter "select id, service_name, title, \"type\" as type, icon, url, default_url, full_url, is_admin from app_service where app_id = ${APPID} order by id")"

cat <<'TIP'

下一步：
  1. 浏览器 Ctrl+F5 刷页面，列表应该回来 4 条（图标预览可能还是裂的，见下）。
  2. 把 4 张原图放到 ${APPDEST}/ui/images/ 下（文件名必须与 service_name 的后缀一致）：
       scp magpie.png workbody2api.png UZN.png clash-party.png  hkmv@192.168.10.10:/tmp/icons/
       sudo cp /tmp/icons/*.png /vol1/@appcenter/customIcon/ui/images/
       sudo chown root:root /vol1/@appcenter/customIcon/ui/images/*.png
       sudo chmod 644 /vol1/@appcenter/customIcon/ui/images/*.png
  3. 页面右上角点一次「重载服务」刷新图标缓存。
TIP
