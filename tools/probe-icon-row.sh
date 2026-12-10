#!/bin/bash
#
# 只读：把「页面上新建一个图标」之后库里到底写了什么，原样抄出来。
#
# 目的：页面上那 4 条图标在 appcenter.app_service 里被重装清掉了，桌面条目
#       （trim_sac.entry）还在。要把它们补回 app_service，必须先看到一条
#       「新建成"功」的真实样本（列宽、url/default_url/full_url 的写法、
#       icon 存的是相对路径还是静态路径），否则只能猜。
#
# 用法（NAS 上，root）：
#   bash probe-icon-row.sh 2>&1 | tee /tmp/probe.out
#
# 前置：在应用页面里随便【新增图标】一条当探针（名字 probe，随便指一个链接，
#       图片随便传一张）。看完样本后这条探针在页面上删掉即可。

set -u
APP=customIcon
APPDEST=/vol1/@appcenter/customIcon
[ -d "$APPDEST" ] || APPDEST=/var/apps/customIcon/target

qs() { # db sql
    if sudo -n -u postgres psql -d "$1" -tAc "$2" 2>/dev/null; then return 0; fi
    PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -tAc "$2" 2>&1
}
qc() { # db sql
    if sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; then return 0; fi
    PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -c "$2" 2>&1
}

echo "== 0. 安装目录与图片文件"
echo "APPDEST = ${APPDEST}"
ls -l "${APPDEST}/ui/images/" 2>&1

echo
echo "== 1. appcenter.app_service 里 app_id=54 的全部行（用户图标本来该在这）"
qc appcenter "select id, app_id, service_name, title, \\\"type\\\", icon, url, default_url, full_url, is_admin, control
                from app_service where app_id = (select id from app where app_name='${APP}')
                order by id;"

echo
echo "== 2. 最近 10 分钟写入的行（探针图标应该就在里面，含完整 url/full_url）"
qc appcenter "select id, service_name, title, \\\"type\\\", icon, url, default_url, full_url, control
                from app_service
               where app_id = (select id from app where app_name='${APP}')
                 and coalesce(updated_at, created_at) > now() - interval '10 minutes'
               order by id desc;"

echo
echo "== 3. trim_sac.entry 结构（是表还是视图，决定能不能直接 update）"
qc trim_sac "\\d entry" | head -n 30

echo
echo "== 4. trim_sac.entry 里本应用的条目"
qc trim_sac "select id, service_name, title, state, is_display, display_order, open_type, icon, url, full_url
               from entry where service_name like '${APP}.%' order by display_order;"

echo
echo "== 5. 探针图标在 entry 里的样子（对比 app_service 那条，看两张表的字段映射）"
qc trim_sac "select id, service_name, title, state, open_type, icon, url, full_url, display_order
               from entry where service_name like '${APP}.%'
               order by created_at desc nulls last, id desc limit 3;"
