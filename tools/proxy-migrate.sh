#!/bin/bash
#
# 兼容入口：v2.4.3 时代这个脚本把「裸端口」访问路径改写成代理路径，
# 那个方向是错的（编辑表单要求访问路径以 / 或 http 开头，把 /p/ 写进去就存不了）。
#
# 现在唯一正确的做法是 fix-url-shape.sh：
#   访问路径  url/default_url = http://${host}:端口+路径   （保持用户维护的原样）
#   自定义URL full_url        = /app/customIcon/p/端口+路径（固定生成，不用手填）
#
# 这里只做转发，参数原样传过去（默认 dry-run，--apply 才写库）。

set -u

HERE="$(cd "$(dirname "$0")" 2>/dev/null && pwd)"
TARGET="${HERE}/fix-url-shape.sh"

if [ ! -f "$TARGET" ]; then
    echo "找不到 ${TARGET}；请把 fix-url-shape.sh 放在同目录" >&2
    exit 2
fi

echo "proxy-migrate.sh 已废弃：改用 fix-url-shape.sh（访问路径不再改写，只生成自定义URL）"
exec bash "$TARGET" "$@"
