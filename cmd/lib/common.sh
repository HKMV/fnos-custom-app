#!/bin/bash
#
# fnOS 生命周期脚本的公共件（install_callback / upgrade_callback 共用）。
# 只放「怎么连库」「怎么把条目状态置回」这种基础动作，业务 SQL 留在各自脚本里。
#
# 约定：调用方用 `[ -f "$here/lib/common.sh" ] && . "$here/lib/common.sh"` 引入（$here 为 cmd/ 目录），
# 引不到就跳过自己的动作 —— 回调脚本绝不能让安装/升级流程失败。

APP_NAME="${APP_NAME:-customIcon}"
PREFIX="${PREFIX:-/app/customIcon}"

# ci_psql_q <db> <sql>：以 postgres 身份执行一条 psql（-tA 输出），连不上返回非 0
ci_psql_q() {
    local db="$1" sql="$2"
    if command -v sudo >/dev/null 2>&1 && sudo -n -u postgres psql -d "$db" -tAc "select 1" >/dev/null 2>&1; then
        sudo -n -u postgres psql -d "$db" -tAc "$sql" 2>/dev/null
        return $?
    fi
    if command -v psql >/dev/null 2>&1; then
        PGHOST=/var/run/postgresql PGUSER=postgres psql -d "$db" -tAc "$sql" 2>/dev/null
        return $?
    fi
    return 1
}

# ci_restore_entry_state：本应用自定义图标的桌面条目从 upgrading 置回 running。
# appcenter 安装/升级时会把「非 config 声明」的条目打成 upgrading，桌面只渲染 running。
ci_restore_entry_state() {
    ci_psql_q trim_sac "update entry set state='running', update_time=now()
                        where service_name like '${APP_NAME}.%' and state is distinct from 'running'" >/dev/null 2>&1
    return 0
}
