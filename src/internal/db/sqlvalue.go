package db

import (
	"encoding/json"
	"fmt"
)

// SQLValue 把 JSON 解出来的值转成 SQL 字面量。快照恢复时整行重建都靠它，
// 所以数字要原样（json.Number 不转 float64）、字符串走 SQLLit 转义。
func SQLValue(v any) string {
	switch t := v.(type) {
	case nil:
		return "NULL"
	case string:
		return SQLLit(t)
	case bool:
		if t {
			return "true"
		}
		return "false"
	case json.Number:
		if t.String() == "" {
			return "NULL"
		}
		return t.String()
	case float64:
		return fmt.Sprintf("%v", t)
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return "NULL"
		}
		return SQLLit(string(b))
	}
}
