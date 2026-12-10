#!/bin/bash
#
# 只读诊断：装完 2.4.x 之后「之前建的图标都没了」到底是数据没了还是列表读不到。
# 全程只跑 SELECT / 只打 HTTP 请求，不写库、不重启服务。
#
# 用法（NAS 上，root）：
#   bash diagnose-icons.sh 2>&1 | tee /tmp/diag.out
#
# 结论看最后一节「判定」。

APP=customIcon
PREFIX="/app/customIcon"

APPDEST=""
for cand in "/vol1/@appcenter/${APP}" "/var/apps/${APP}/target" "/var/apps/${APP}" "/vol1/@appcenter/${APP}/target"; do
    [ -f "${cand}/ui/index.cgi" ] || [ -f "${cand}/index.cgi" ] && { APPDEST="$cand"; break; }
done
[ -n "$APPDEST" ] || APPDEST="/vol1/@appcenter/${APP}"
SOCK="${APPDEST}/customIcon.sock"

PSQL=""
if sudo -n -u postgres psql -d appcenter -tAc "select 1" >/dev/null 2>&1; then
    PSQL="sudo -n -u postgres psql -d appcenter"
elif command -v psql >/dev/null 2>&1 && PGHOST=/var/run/postgresql PGUSER=postgres psql -d appcenter -tAc "select 1" >/dev/null 2>&1; then
    PSQL="env PGHOST=/var/run/postgresql PGUSER=postgres psql -d appcenter"
fi

q() { $PSQL -tAc "$1" 2>&1; }
qq() { $PSQL -c "$1" 2>&1; }

echo "== 0. 环境"
echo "APPDEST = ${APPDEST}"
echo "SOCK    = ${SOCK}"
[ -n "$PSQL" ] && echo "psql    = 可用" || echo "psql    = 不可用（下面数据库部分会跳过）"

echo
echo "== 1. 应用自己的列表接口（应用内列表空不空，看这里最准）"
if [ -S "$SOCK" ] && command -v curl >/dev/null 2>&1; then
    body="$(curl -s --unix-socket "$SOCK" "http://localhost${PREFIX}/api/services")"
    echo "GET ${PREFIX}/api/services 返回 $(echo "$body" | wc -c) 字节："
    echo "$body" | head -c 2000
    echo
    n="$(echo "$body" | grep -o '"service_name"' | wc -l)"
    echo "其中 service_name 出现 ${n} 次（0 说明接口返回空数组 = 库里查不到行）"
else
    echo "跳过：socket 不存在或没有 curl"
fi

echo
echo "== 2. 库里的表结构自检"
if [ -n "$PSQL" ]; then
    qq "select table_name from information_schema.tables where table_schema='public' and table_name in ('app','apps','app_service') order by 1;"
    qq "select column_name, data_type from information_schema.columns where table_name='app_service' order by ordinal_position;"
else
    echo "跳过"
fi

echo
echo "== 3. app 表里 customIcon 这一行（重装后 id 可能变了）"
if [ -n "$PSQL" ]; then
    qq "select id, app_name from app where app_name='${APP}';" \
      || qq "select id, name from app where name='${APP}';"
    echo "--- app 表全部行（看 id 有没有跳号/新增）"
    qq "select id, app_name from app order by id;" 2>/dev/null | head -n 40
else
    echo "跳过"
fi

echo
echo "== 4. app_service 里所有和 customIcon 沾边的行（不看 app_id，先看行还在不在）"
if [ -n "$PSQL" ]; then
    qq "select id, app_id, service_name, title, length(icon) as icon_len, left(coalesce(icon,''),24) as icon_head,
               url, full_url
          from app_service
         where service_name ilike '%${APP}%'
            or url ilike '%${APP}%'
            or coalesce(full_url,'') ilike '%${APP}%'
            or coalesce(default_url,'') ilike '%${APP}%'
         order by id;"
    echo "--- 命中行数"
    q "select count(*) from app_service
        where service_name ilike '%${APP}%'
           or url ilike '%${APP}%'
           or coalesce(full_url,'') ilike '%${APP}%'
           or coalesce(default_url,'') ilike '%${APP}%';"
else
    echo "跳过"
fi

echo
echo "== 5. 孤儿行：app_service.app_id 在 app 表里找不到（重装换 id 的典型症状）"
if [ -n "$PSQL" ]; then
    qq "select s.app_id, count(*) as rows, min(s.id) as min_id, max(s.id) as max_id,
               min(s.service_name) as sample_service
          from app_service s
          left join app a on a.id = s.app_id
         where a.id is null
         group by s.app_id
         order by rows desc
         limit 20;"
    echo "--- 当前 customIcon 的 app_id 下有几行"
    qq "select a.id as app_id, count(s.id) as rows
          from app a left join app_service s on s.app_id = a.id
         where a.app_name = '${APP}'
         group by a.id;"
else
    echo "跳过"
fi

echo
echo "== 6. 判定"
if [ -z "$PSQL" ]; then
    echo "拿不到数据库权限，无法判定；请用 root 或先确认 sudo -u postgres psql -d appcenter 能连。"
    exit 2
fi

cur_id="$(q "select id from app where app_name='${APP}'" | tr -d '[:space:]')"
hit="$(q "select count(*) from app_service where service_name ilike '%${APP}%' or url ilike '%${APP}%' or coalesce(full_url,'') ilike '%${APP}%' or coalesce(default_url,'') ilike '%${APP}%'" | tr -d '[:space:]')"
own="$(q "select count(*) from app_service s join app a on a.id=s.app_id where a.app_name='${APP}'" | tr -d '[:space:]')"
orphan="$(q "select count(*) from app_service s left join app a on a.id=s.app_id where a.id is null and (s.service_name ilike '%${APP}%' or s.url ilike '%${APP}%' or coalesce(s.full_url,'') ilike '%${APP}%')" | tr -d '[:space:]')"

echo "当前 app.id            = ${cur_id:-?}"
echo "customIcon 相关行总数  = ${hit:-?}"
echo "其中 app_id 正确的行数 = ${own:-?}"
echo "其中孤儿行（app_id 失效）= ${orphan:-?}"
echo
if [ "${hit:-0}" = "0" ]; then
    echo ">>> 判定 A：行已经不在了（被 appcenter 在卸载/重装时清掉）。"
    echo "    图标图片是 base64 存在 icon 列里的，行没了图片也没了；只能重建。"
    echo "    可先确认是否有库备份： ls -lt /vol1/@appdata/appcenter/ /vol1/@appcenter/appcenter/var 2>/dev/null | head"
elif [ "${orphan:-0}" != "0" ]; then
    echo ">>> 判定 B：行还在，只是 app_id 指向旧的 app 记录（重装换了 id）。可直接改回来，icon 数据无损："
    echo
    echo "    sudo -u postgres psql -d appcenter -c \"begin; create table app_service_bak_\$(date +%s) as select * from app_service where app_id in (select app_id from app_service s left join app a on a.id=s.app_id where a.id is null); update app_service set app_id=${cur_id} where app_id in (select app_id from app_service s left join app a on a.id=s.app_id where a.id is null); commit;\""
    echo
    echo "    上面那条会把【所有】孤儿行挂到当前 app 下——先看第 5 节是不是只有 customIcon 的 app_id 是孤儿，"
    echo "    如果有别的应用的孤儿行，把 update 的 where 收窄成： where app_id = <第 5 节里那个 app_id> and service_name ilike '%customIcon%'"
elif [ "${own:-0}" != "0" ]; then
    echo ">>> 判定 C：数据在，app_id 也对，但应用内列表是空的 —— 问题在前端/接口，不在数据。"
    echo "    看第 1 节 /api/services 的原始返回：500 就是 CGI 报错（看 ${APPDEST}/../var/app.log 与系统 cgi 日志）；"
    echo "    返回 [] 则是查询条件（app_id/type）不匹配，把第 4 节的行和第 3 节的 id 一起贴出来。"
else
    echo ">>> 判定 D：命中行存在但不属于 customIcon 的 app_id，也不全是孤儿，按第 4/5 节明细人工判断。"
fi
