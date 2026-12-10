#!/bin/bash
#
# relay-compare.sh 的第二轮：上一轮被截断的 trim / trim_license / open_gateway，
# 以及本应用独有的 disable_authorization_path、ui/config 里的 control 键。
# 全部只读：不写任何库，不改任何文件。
#
# 用法（NAS 上）：sudo bash relay-compare2.sh 2>&1 | tee /tmp/relay2.out

set -u
APP=customIcon

psqlq() { sudo -n -u postgres psql -d "$1" -tAc "$2" 2>&1; }
psqle() { sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; }
psqlx() { sudo -n -u postgres psql -d "$1" -x -c "$2" 2>&1; }

echo "== 1. 全库 manifest：disable_authorization_path 的取值分布"
cnt=0
for f in /var/apps/*/manifest; do
    [ -f "$f" ] || continue
    a="$(basename "$(dirname "$f")")"
    cnt=$((cnt+1))
    v="$(grep -iE '^[[:space:]]*disable_authorization_path[[:space:]]*=' "$f" | head -1)"
    [ -n "$v" ] && echo "    ${a}: ${v}"
done
echo "    （安装的应用总数 ${cnt}；上面只列出显式声明了该键的）"

echo
echo "== 2. 全库 ui/config：谁声明了 control / accessPerm，url 是否带尾斜杠"
for d in /var/apps/*/target/ui/config /vol1/@appcenter/*/ui/config; do
    [ -f "$d" ] || continue
    a="$(echo "$d" | awk -F/ '{for(i=1;i<=NF;i++) if($i=="apps") print $(i+1)}')"
    slash=no; ctl=no; perm=""
    grep -qE '"url"[[:space:]]*:[[:space:]]*"[^"]*/"' "$d" && slash=yes
    if grep -q '"control"' "$d"; then
        ctl=yes; perm="$(grep -o '"accessPerm"[^,}]*' "$d" | head -1)"
    fi
    printf '    %-16s url_trailing_slash=%s control=%s %s\n' "$a" "$slash" "$ctl" "$perm"
done | sort -u

echo
echo "== 3. entry 关键列（本应用 vs iconstation vs baby-tracker），纵向展开"
psqlx trim_sac "
select service_name, app_name, open_type, fn_connect_allow_proxy,
       coalesce(gateway_socket,'') as gateway_socket,
       coalesce(gateway_prefix,'') as gateway_prefix,
       url, coalesce(full_url,'') as full_url, control,
       source, app_source, state, display_order
  from entry
 where service_name in ('${APP}.Application','iconstation.Application','baby-tracker.main')
 order by service_name"

echo
echo "== 4. open_gateway 库（中继/网关侧最可能记许可的地方）"
pit=0
for t in $(psqlq open_gateway "select table_name from information_schema.tables where table_schema='public' order by 1" | tr -d '\r'); do
    n="$(psqlq open_gateway "select count(*) from \"$t\"" | tr -d '\r')"
    printf '    %-28s rows=%s\n' "$t" "$n"
    pit=$((pit+1))
done
[ "$pit" = 0 ] && echo "    (open_gateway 里没有 public 表，或库为空)"
for t in $(psqlq open_gateway "select table_name from information_schema.tables where table_schema='public' order by 1" | tr -d '\r'); do
    hit="$(psqlq open_gateway "select count(*) from \"$t\" x where x::text ilike '%${APP}%'" | tr -d '\r')"
    ref="$(psqlq open_gateway "select count(*) from \"$t\" x where x::text ilike '%iconstation%'" | tr -d '\r')"
    if [ "${hit:-0}" != "0" ] || [ "${ref:-0}" != "0" ]; then
        echo "    --- ${t}: customIcon 命中 ${hit} 行 / iconstation 命中 ${ref} 行"
        psqle open_gateway "select * from \"$t\" x where x::text ilike '%${APP}%' or x::text ilike '%iconstation%' limit 20" 2>&1 | head -30
    fi
done

echo
echo "== 5. trim_connect 全量关键表"
for t in system domain fnassistant provider; do
    echo "    --- ${t}"
    psqle trim_connect "select * from ${t} limit 20" 2>&1 | head -25
done

echo
echo "== 6. trim / trim_license 表清单（上一轮被截断的部分）"
for db in trim trim_license appcenter; do
    echo "    --- ${db}: $(psqlq "$db" "select string_agg(table_name, ' ' order by table_name) from information_schema.tables where table_schema='public'" | tr -d '\r' | cut -c1-600)"
done

echo
echo "== 7. 我们 application 在 member/desktop 侧有没有被授权（trim_sac 相关表）"
echo "    --- user_desktop_entry 里 customIcon 的行"
psqle trim_sac "select * from user_desktop_entry limit 1" 2>&1 | head -6
psqlq trim_sac "select count(*) from user_desktop_entry where row_to_json(user_desktop_entry)::text ilike '%${APP}%'" | tr -d '\r' | sed 's/^/    count= /'
echo "    --- sac_config / common_config 里提到 customIcon 或 connect 的行"
for t in sac_config common_config; do
    echo "      ${t}:"
    psqlq trim_sac "select coalesce(string_agg(row_to_json(x)::text, E'\n'), '(empty)') from ${t} x where x::text ilike '%${APP}%' or x::text ilike '%connect%'" 2>&1 | head -20 | sed 's/^/        /'
done

echo
echo "== 8. socket 实际落地情况（entry 里记的路径 vs 真文件）"
for a in "$APP" iconstation baby-tracker game-space; do
    echo "    --- ${a}"
    ls -ld "/var/apps/${a}" "/var/apps/${a}/target" 2>&1 | sed 's/^/        /'
    ls -l "/var/apps/${a}/target/" 2>/dev/null | grep -E '\.sock$' | sed 's/^/        /'
    ls -l "/vol1/@appcenter/${a}/" 2>/dev/null | grep -E '\.sock$|^total' | sed 's/^/        /'
done

echo
echo "== 9. 结论速查"
echo "    1) 若 §1 只有我们 disable_authorization_path=true → 改成 false 或删掉再打包。"
echo "    2) 若 §2 只有我们 control/accessPerm → 去掉该键、url 补尾斜杠、补 \"port\": \"\"，与 iconstation 同形。"
echo "    3) 若 §4 的 open_gateway 存在「/app/<name> → socket + 允许访问」的表且我们缺行 → 改包也没用，"
echo "       要在 cmd/install_callback 里补写该行。"
echo "    4) 若 §5 trim_connect.system 里有允许访问的服务清单而我们不在 → 同上，安装期补写。"
