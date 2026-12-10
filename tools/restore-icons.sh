#!/bin/bash
#
# 恢复「之前创建的自定义图标」在桌面上的显示。
#
# 症状：装完 2.4.0/2.4.1 之后桌面上的自定义图标消失，但图标本身没丢。
# 真因：fnOS 的桌面条目存在 trim_sac.entry，升级应用时 appcenter 会把
#       本应用「非 config 声明」的条目打成 state='upgrading'，之后不会自动恢复；
#       桌面只渲染 state='running' 的条目 → 图标看不见。
#       行、title、icon、url(protocol/port/path) 全部还在。
#
# 用法（NAS 上，root）：
#   bash restore-icons.sh            # 只读：看清要改什么
#   bash restore-icons.sh --apply    # 备份 + 置回 running
#
# 只动 service_name like 'customIcon.%' 的行，不碰别的应用。

set -u
APPLY=0
[ "${1:-}" = "--apply" ] && APPLY=1

APP=customIcon
DB=trim_sac
STATIC_PREFIX="/app-center-static/serviceicon/${APP}/"

APPDEST=""
for cand in "/vol1/@appcenter/${APP}" "/var/apps/${APP}/target" "/var/apps/${APP}"; do
    [ -d "${cand}/ui" ] && { APPDEST="$cand"; break; }
done
[ -n "$APPDEST" ] || APPDEST="/vol1/@appcenter/${APP}"

psql_q() { # 只读查询，返回原始输出
    if sudo -n -u postgres psql -d "$DB" -tAc "$1" 2>/dev/null; then
        return 0
    fi
    PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$DB" -tAc "$1" 2>&1
}
psql_c() { # 执行语句
    if sudo -n -u postgres psql -d "$DB" -c "$1" 2>&1; then
        return 0
    fi
    PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$DB" -c "$1" 2>&1
}

echo "== 0. 环境"
echo "APPDEST = ${APPDEST}"
echo "DB      = ${DB}"
if ! psql_q "select 1" | grep -q 1; then
    echo "连不上 ${DB}，用 root 跑（sudo -u postgres psql 需要 root）"
    exit 2
fi

echo
echo "== 1. entry 是表还是视图（视图不能直接 update，要先找到基表）"
psql_c "\d+ entry" | head -n 12

echo
echo "== 2. 本应用的桌面条目现状"
psql_c "select id, service_name, title, state, is_display, display_order, icon, url
          from entry
         where service_name like '${APP}.%'
         order by display_order;" 

echo
echo "== 3. 图标文件是否还在（条目能显示但图裂就是这里缺文件）"
for svc in $(psql_q "select service_name from entry where service_name like '${APP}.%' order by display_order" | tr -d '\r'); do
    iconpath="$(psql_q "select icon from entry where service_name='${svc}'" | tr -d '\r')"
    rel="${iconpath#${STATIC_PREFIX}}"
    if [ -f "${APPDEST}/${rel}" ]; then
        echo "OK      ${svc} -> ${APPDEST}/${rel} ($(stat -c%s "${APPDEST}/${rel}") B)"
    else
        echo "MISSING ${svc} -> ${APPDEST}/${rel}（图片文件不在了，需要重新上传这张图）"
    fi
done

echo
echo "== 4. 需要改的行"
psql_c "select id, service_name, state from entry
         where service_name like '${APP}.%' and state is distinct from 'running'
         order by display_order;"

if [ "$APPLY" != "1" ]; then
    echo
    echo "（dry-run）确认上面没问题后执行： bash $0 --apply"
    exit 0
fi

echo
echo "== 5. 备份 + 置回 running"
ts="$(date +%Y%m%d_%H%M%S)"
psql_c "create table if not exists entry_bak_${ts} as
          select * from entry where service_name like '${APP}.%';" || {
    echo "备份失败，已中止（不写库）"; exit 3;
}
psql_c "update entry set state='running', update_time=now()
         where service_name like '${APP}.%' and state is distinct from 'running'
         returning id, service_name, state;"

echo
echo "== 6. 改完复查"
psql_c "select id, service_name, state, update_time from entry
         where service_name like '${APP}.%' order by display_order;"

cat <<'TIP'

下一步（浏览器侧，脚本证不了）：
  1. 刷新 fnOS 桌面（或重新登录一次），那 4 个图标应该回来。
  2. 若仍不显示：systemctl list-units --type=service | grep -i -E 'sac|appcenter'
     找到桌面/应用中心服务后 restart 一次，再刷新。
  3. 若图标显示为破图，看第 3 节 MISSING 的那几个，需要重新上传图片（条目本身不用重建）。
TIP
