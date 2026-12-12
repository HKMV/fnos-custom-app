#!/bin/bash
#
# 图标图片体检 / 还原。
#
# 为什么需要它：index.cgi 把用户上传的图标 PNG 写在 <APPDEST>/ui/images/<名字>.png，
# 而 app_service.icon / entry.icon 只存相对路径。升级安装整包覆盖 app 目录 ——
# 行能靠网关自愈从 trim_sac.entry 补回来，图片文件补不回来，于是「图标丢失 / 列表裂图」。
# 2.4.9+ 的网关会把图片字节快照进 trim_sac.customicon_image_bak，文件没了按快照写回。
#
# 用法：
#   bash icon-assets.sh            # 只体检（默认 dry-run）
#   bash icon-assets.sh --apply    # 按快照把缺失/0 字节的图片写回（先备份被覆盖的文件）
#
set -u

APP="customIcon"
APPDEST="${APPDEST:-/vol1/@appcenter/customIcon}"
IMGDIR="${APPDEST}/ui/images"
BAK_TABLE="customicon_image_bak"
TS="$(date +%Y%m%d_%H%M%S)"
APPLY=0

for a in "$@"; do
    case "$a" in
        --apply) APPLY=1 ;;
        -h|--help) sed -n '2,20p' "$0"; exit 0 ;;
        *) echo "未知参数: $a"; exit 2 ;;
    esac
done

psql_q() {
    local db="$1" sql="$2"
    if command -v sudo >/dev/null 2>&1 && sudo -n -u postgres psql -d "$db" -tAc "select 1" >/dev/null 2>&1; then
        sudo -u postgres psql -d "$db" -tAc "$sql" 2>/dev/null
        return $?
    fi
    if command -v psql >/dev/null 2>&1; then
        PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$db" -tAc "$sql" 2>/dev/null
        return $?
    fi
    return 1
}

echo "== 图标图片体检（APPDEST=${APPDEST}）"
[ "$APPLY" = "1" ] && echo "   模式：--apply（会写文件）" || echo "   模式：dry-run（只看，不改）"

if [ ! -d "$IMGDIR" ]; then
    echo "FAIL  图片目录不存在：$IMGDIR"
    exit 1
fi

echo
echo "-- 1. 目录里现在有什么"
ls -l "$IMGDIR" 2>/dev/null | sed 's/^/     /'

echo
echo "-- 2. app_service 里引用了哪些图"
refs="$(psql_q appcenter "select distinct icon from app_service where app_id = (select id from app where app_name = '${APP}') and service_name <> '${APP}.Application' and coalesce(icon,'') like 'ui/images/%' and icon not like '%{0}%'")"
if [ -z "${refs}" ]; then
    echo "     （没有自定义图标，或都还没配图）"
else
    miss=""
    for rel in $refs; do
        f="${APPDEST}/${rel}"
        if [ -s "$f" ]; then
            echo "     OK      ${rel}（$(stat -c %s "$f" 2>/dev/null) 字节）"
        else
            echo "     MISSING ${rel}"
            miss="${miss} ${rel}"
        fi
    done
fi

echo
echo "-- 3. 库里的快照（customicon_image_bak）"
bak_rows="$(psql_q trim_sac "select count(*) from ${BAK_TABLE}")"
if [ -z "${bak_rows}" ]; then
    echo "     表还不存在（2.4.9+ 网关启动时会自动建并快照）"
    bak_rows=0
else
    psql_q trim_sac "select file_name || '  ' || size || ' 字节  ' || update_time from ${BAK_TABLE} order by file_name" | sed 's/^/     /'
fi

echo
if [ -z "${miss:-}" ]; then
    echo "结论：图片文件齐全，没什么要修的。"
    if [ "${bak_rows:-0}" = "0" ]; then
        echo "     但快照表还是空的 —— 去应用中心把「扩展图标管理」重启一次，网关启动就会快照"
    fi
    exit 0
fi

echo "结论：${miss} 缺文件。"
if [ "${bak_rows:-0}" = "0" ]; then
    echo "     库里没有快照，救不回来 —— 只能去页面上重新上传这几张图。"
    exit 1
fi

if [ "$APPLY" != "1" ]; then
    echo "     库里有 ${bak_rows} 行快照，可以按快照写回。重跑加 --apply："
    echo "     bash $0 --apply"
    exit 1
fi

echo "     按快照写回："
psql_q trim_sac "select file_name || E'\t' || encode(data,'base64') from ${BAK_TABLE} order by file_name" \
| while IFS="$(printf '\t')" read -r name b64; do
    [ -z "${name:-}" ] && continue
    case "$name" in
        */*|*..*) echo "     跳过可疑文件名：$name"; continue ;;
    esac
    target="${IMGDIR}/${name}"
    if [ -s "$target" ]; then
        continue
    fi
    if [ -e "$target" ]; then
        cp -p "$target" "${target}.bak_${TS}" 2>/dev/null
    fi
    if printf '%s' "$b64" | base64 -d > "$target" 2>/dev/null && [ -s "$target" ]; then
        chmod 644 "$target" 2>/dev/null
        echo "     还原 ${name}（$(stat -c %s "$target") 字节）"
    else
        rm -f "$target"
        echo "     还原失败：${name}"
    fi
done

echo
echo "== 还原后复查"
ls -l "$IMGDIR" 2>/dev/null | sed 's/^/     /'
echo
echo "如果列表预览还裂图，浏览器 Ctrl+F5；桌面图标刷新一次应用中心即可。"
