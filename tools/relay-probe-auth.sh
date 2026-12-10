#!/bin/bash
#
# 第三轮：appcenter 库里的「授权路径」族表。
# 上一轮从 appcenter 的表清单里看到了 authorization_path / app_authorization_path /
# app_user_authorization_path，而我们的 manifest 恰好写着 disable_authorization_path = true
# ——「不注册授权路径」。这三个表就是对证：能中继的 app 有没有行、行长什么样。
#
# 全部只读：不写任何库。
# 用法（NAS 上）：sudo bash relay-probe-auth.sh 2>&1 | tee /tmp/relay3.out

set -u
APP=customIcon
REF="iconstation baby-tracker game-space huiyepdf FnMessageBot"

psqlq() { sudo -n -u postgres psql -d appcenter -tAc "$2" 2>&1; }
psqle() { sudo -n -u postgres psql -d appcenter -c "$2" 2>&1; }

echo "== 1. app id 对照"
psqle appcenter "select id, app_name, source, version from app where app_name in ('${APP}', $(for a in $REF; do printf "'%s'," "$a"; done | sed 's/,$//')) order by id"

for t in authorization_path app_authorization_path app_user_authorization_path app_auth app_scopes; do
    echo
    echo "== 2. ${t}"
    psqle appcenter "select column_name, data_type from information_schema.columns where table_name='${t}' order by ordinal_position" | head -22
    echo "    rows = $(psqlq appcenter "select count(*) from \"${t}\"" | tr -d '\r')"
    echo "    customIcon 命中行数 = $(psqlq appcenter "select count(*) from \"${t}\" x where x::text ilike '%${APP}%'" | tr -d '\r')"
    echo "    iconstation 命中行数 = $(psqlq appcenter "select count(*) from \"${t}\" x where x::text ilike '%iconstation%'" | tr -d '\r')"
    echo "    --- 前 25 行（按第一列排）"
    psqle appcenter "select * from \"${t}\" order by 1 limit 25" 2>&1 | head -30
    echo "    --- 与 customIcon / iconstation / baby-tracker 相关的行"
    psqle appcenter "select * from \"${t}\" x where x::text ilike '%${APP}%' or x::text ilike '%iconstation%' or x::text ilike '%baby-tracker%' limit 25" 2>&1 | head -30
done

echo
echo "== 3. 每个 app 的授权路径条数（看我们是不是 0）"
for t in app_authorization_path app_user_authorization_path; do
    echo "    --- ${t}"
    psqle appcenter "select a.app_name, count(p.*) as paths
                       from app a left join ${t} p on p.app_id = a.id
                      where a.app_name in ('${APP}', $(for a in $REF; do printf "'%s'," "$a"; done | sed 's/,$//'))
                      group by a.app_name order by paths desc" 2>&1 | head -20
done

echo
echo "== 4. app_service 里我们的 control 列（entry 表没有这个列，上一轮查错了）"
sudo -n -u postgres psql -d appcenter -x -c \
  "select app_id, service_name, url, default_url, full_url, \"type\", icon, control
     from app_service
    where service_name in ('${APP}.Application','iconstation.Application','baby-tracker.main')
    order by service_name" 2>&1 | head -60

echo
echo "== 5. 结论速查"
echo "    A) 若 iconstation 在 app_authorization_path 里有 /app/iconstation 而我们是 0 行"
echo "       → 就是 manifest 里 disable_authorization_path = true 干的，改成 false 重装即可让 appcenter 自己写。"
echo "    B) 若两边都是 0 行 → 授权路径不是这里管的，回头查 app_open / app_auth。"
echo "    C) 若我们有行但路径不对 → 需要安装期改写，不能只靠 manifest。"
