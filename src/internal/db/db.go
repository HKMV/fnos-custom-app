// Package db 是网关访问 fnOS 数据库的唯一出口：跑 psql、拼 SQL 字面量。
// 没有连接池也没有驱动依赖 —— fnOS 只给了本机 psql，网关就照它的规矩来。
package db

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Run 跑一条 psql 命令，返回 stdout。
func Run(args ...string) (string, error) {
	return RunInput("", args...)
}

// RunInput 与 Run 相同，但把 input 从 stdin 喂给 psql —— 图标快照要写几十上百 KB
// 的 bytea，塞命令行参数会顶到 ARG_MAX，所以走 stdin。
func RunInput(input string, args ...string) (string, error) {
	try := [][]string{
		append([]string{"-u", "postgres", "psql"}, args...),
		append([]string{"psql"}, args...),
	}
	var lastErr error
	for i, a := range try {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		var cmd *exec.Cmd
		if i == 0 {
			cmd = exec.CommandContext(ctx, "sudo", a...)
		} else {
			cmd = exec.CommandContext(ctx, a[0], a[1:]...)
			// 真机上是 fnOS 自己的 unix socket；CUSTOMICON_PGHOST 可以覆盖（测试或自定义部署）
			pgHost := strings.TrimSpace(os.Getenv("CUSTOMICON_PGHOST"))
			if pgHost == "" {
				pgHost = "/var/run/postgresql"
			}
			cmd.Env = append(os.Environ(),
				"PGHOST="+pgHost,
				"PGUSER=postgres",
			)
		}
		if input != "" {
			cmd.Stdin = strings.NewReader(input)
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		cancel()
		if err != nil {
			lastErr = fmt.Errorf("%v: %s", err, Truncate(strings.TrimSpace(stderr.String()), 300))
			continue
		}
		return stdout.String(), nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("psql 不可用")
	}
	return "", lastErr
}

// Truncate 截断长字符串（日志与错误信息用）。
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// SQLLit 转义成 SQL 单引号字面量。
func SQLLit(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// QuoteIdent 给标识符加双引号：真实表里有 "desc" 这种保留字列，裸写直接语法错误。
func QuoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// AtoiOrZero 给 psql 输出用（主键、端口、行数），非数字一律当 0。
func AtoiOrZero(s string) int {
	n := 0
	for _, r := range strings.TrimSpace(s) {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}
