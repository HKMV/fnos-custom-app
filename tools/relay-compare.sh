#!/bin/bash
#
# 「别的 app 都能走 FN Connect，就这个不行」的字段级对比。
# 全部只读：只扫已安装的 manifest / config，只查表，不写库。
#
# 用法（NAS 上，root）：
#   bash relay-compare.sh 2>&1 | tee /tmp/relay.out
#
# 输出四段：manifest 键的全库分布 → 能中继的第三方 app 的 manifest 键 → entry 关键列
#           → 结论（我们这个包多半是少/多了哪一项）。

set -u
APP=customIcon

psqlq() { if sudo -n -u postgres psql -d "$1" -tAc "$2" 2>/dev/null; then return 0; fi
          PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -tAc "$2" 2>&1; }
psqle() { if sudo -n -u postgres psql -d "$1" -c "$2" 2>&1; then return 0; fi
          PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$1" -c "$2" 2>&1; }

manifest_of() { # app -> manifest 路径
    for f in "/vol1/@appcenter/$1/manifest" "/var/apps/$1/target/manifest" "/var/apps/$1/manifest"; do
        [ -f "$f" ] && { echo "$f"; return 0; }
    done
    return 1
}
keys_of() { # manifest -> 非 desc 的键（去重）
    grep -oE '^[A-Za-z_][A-Za-z0-9_]*[[:space:]]*=' "$1" 2>/dev/null | tr -d ' =' | sort -u
}

echo "== 1. 全库 manifest 键的出现次数（Top 30；desc 类已排除）"
tmp="$(mktemp)"
for d in /vol1/@appcenter/*/ /var/apps/*/target/; do
    [ -f "${d}manifest" ] || continue
    keys_of "${d}manifest" >> "$tmp"
done
sort "$tmp" | uniq -c | sort -rn | head -30 | sed 's/^/    /'
echo "    本应用 manifest 的键："
keys_of "$(manifest_of "$APP")" | tr '\n' ' ' | sed 's/^/      /'
echo

echo "== 2. 关键键的归属（谁有、谁没有）"
for k in disable_authorization_path desktop_applaunchname desktop_uidir ctl_stop checkport os_min_version; do
    have=""; miss=0
    for d in /vol1/@appcenter/*/ ; do
        [ -f "${d}manifest" ] || continue
        a="$(basename "$d")"
        if keys_of "${d}manifest" | grep -qx "$k"; then have="$have $a"; else miss=$((miss+1)); fi
    done
    echo "    ${k}: 有 =$(echo $have | cut -c1-160) ... | 没有的应用数 = ${miss}"
done

echo
echo "== 3. 能走中继的第三方 app：从 entry 里挑 gateway_prefix 非空的"
apps="$(psqlq trim_sac "select distinct app_name from entry where coalesce(gateway_prefix,'') <> '' and app_name not like 'trim.%' and app_name <> '${APP}' order by app_name limit 5" | tr -d '\r')"
echo "    候选: $(echo $apps)"
for a in $apps; do
    f="$(manifest_of "$a")" || continue
    echo "    --- ${a}  (${f})"
    grep -vE '^(desc|description)[[:space:]]*=' "$f" | sed 's/^/        /' | head -20
    for c in "/vol1/@appcenter/${a}/ui/config" "/var/apps/${a}/target/ui/config" "/var/apps/${a}/ui/config"; do
        if [ -f "$c" ]; then echo "        --- ${c}"; head -c 900 "$c" | sed 's/^/        /'; echo; break; fi
    done
done

echo
echo "== 4. entry 关键列对比（本应用 vs 上面的候选）"
psqle trim_sac "select app_name, service_name, open_type, fn_connect_allow_proxy as allow_proxy,
                       coalesce(gateway_socket,'') as gateway_socket, coalesce(gateway_prefix,'') as gateway_prefix,
                       source, app_source, state
                  from entry
                 where service_name like '${APP}.%'
                    or app_name in ($(echo $apps | sed "s/\([^ ][^ ]*\)/'\1'/g; s/ /,/g"))
                 order by app_name, service_name;"

echo
echo "== 5. 中继许可的分布（整个 entry 表）"
psqle trim_sac "select coalesce(fn_connect_allow_proxy::text,'null') as allow_proxy, count(*) as rows,
                       count(distinct app_name) as apps,
                       min(app_name) as sample_app
                  from entry group by 1 order by rows desc;"

echo "== 6. 有没有单独的 connect 库/表在管这件事"
psqlq postgres "select datname from pg_database where datname not in ('template0','template1') order by 1" | tr -d '\r' | sed 's/^/    db: /'
for db in $(psqlq postgres "select datname from pg_database where datname ilike '%connect%' or datname ilike '%sac%' or datname ilike '%trim%'" | tr -d '\r'); do
    echo "    --- ${db} 里的表"
    psqlq "$db" "select table_name from information_schema.tables where table_schema='public' order by 1" | tr -d '\r' | head -20 | sed 's/^/        /'
done

echo
echo "== 7. 结论提示"
if keys_of "$(manifest_of "$APP")" | grep -qx disable_authorization_path; then
    n="$(grep -rl 'disable_authorization_path' /vol1/@appcenter/*/manifest 2>/dev/null | wc -l)"
    echo "    本应用 manifest 带 disable_authorization_path = true，全库带这个键的应用共 ${n} 个。"
    echo "    如果 ${n} 很小（比如只有我们），它就是「暂无权限访问该服务」的头号嫌疑："
    echo "    这个键的字面意思是「禁用授权路径」，而中继要的就是授权路径注册。"
fi
