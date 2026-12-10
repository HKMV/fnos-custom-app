#!/bin/bash
#
# 只读：把「页面上新建一个图标」之后库里到底写了什么，原样抄出来。
#
# 目的：页面上那 4 条图标在 appcenter.app_service 里被重装清掉了，桌面条目
#       （trim_sac.entry）还在。要把它们补回 app_service，必须先看到一条
#       「新建成功」的真实样本（url / default_url / full_url / control 的写法、
#       icon 存相对路径还是静态路径），否则只能猜。
#
# 用法（NAS 上，root）：
#   bash probe-icon-row.sh 2>&1 | tee /tmp/probe.out
#
# 前置：在应用页面里新增一条图标当探针（名字 probe，随便指一个链接，随便传图）。

set -u
APP=customIcon
APPDEST=/vol1/@appcenter/customIcon
[ -d "$APPDEST" ] || APPDEST=/var/apps/customIcon/target

qs() { # db sql -> 只读，原始值
    if sudo -n -u postgres psql -d "$1" -tAc "$2" 2>/dev/null; then return 0; fi
    PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -tAc "$2" 2>&1
}
qc() { # db sql -> 表格输出
    if sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; then return 0; fi
    PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -c "$2" 2>&1
}

APPID="$(qs appcenter "select id from app where app_name='${APP}'" | tr -d '[:space:]')"

echo "== 0. 安装目录与图片文件（0 字节 = 空壳，不是真图）"
echo "APPDEST = ${APPDEST}"
ls -l "${APPDEST}/ui/images/" 2>&1

echo
echo "== 1. appcenter.app_service 里 app_id=${APPID} 的全部行（用户图标本来该在这）"
qc appcenter "select id, app_id, service_name, title, \"type\" as type, icon,
                     url, default_url, full_url, is_admin, control
                from app_service where app_id = ${APPID} order by id;"

echo
echo "== 2. app_id=${APPID} 的行数（探针建成功的话这里应该 = 2）"
qc appcenter "select count(*) as rows from app_service where app_id = ${APPID};"

echo
echo "== 3. 最新插入的行（探针；按 id 倒序，不看时间窗）"
qc appcenter "select id, service_name, title, \"type\" as type, icon,
                     url, default_url, full_url, is_admin, control
                from app_service where app_id = ${APPID} order by id desc limit 3;"

echo
echo "== 4. 上面第一条的逐字段字面量（可直接复制成 INSERT）"
qs appcenter "select format('app_id=%s service_name=%L title=%L icon=%L type=%L url=%L default_url=%L full_url=%L is_admin=%L control=%L',
                     app_id, service_name, title, icon, \"type\", url, default_url,
                     coalesce(full_url,''), is_admin::text, control)
                from app_service where app_id = ${APPID} order by id desc limit 3" 

echo
echo "== 5. trim_sac.entry 里本应用的条目（桌面侧，已置回 running）"
qc trim_sac "select id, service_name, title, state, is_display, display_order, open_type,
                    icon, url, full_url
               from entry where service_name like '${APP}.%' order by display_order;"

echo
echo "== 6. 探针有没有在 entry 里生成桌面条目（created_at 在最近 1 小时内）"
qc trim_sac "select id, service_name, state, created_at from entry
              where service_name like '${APP}.%'
                and created_at > now() - interval '1 hour' order by id desc;"
