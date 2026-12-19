package db

import (
	"encoding/json"
	"testing"
)

func TestSQLValue(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, "NULL"},
		{"plain", "'plain'"},
		{"it's", "'it''s'"},
		{true, "true"},
		{false, "false"},
		{json.Number("42"), "42"},
		{float64(1.5), "1.5"},
	}
	for _, c := range cases {
		if got := SQLValue(c.in); got != c.want {
			t.Fatalf("SQLValue(%#v) = %s, want %s", c.in, got, c.want)
		}
	}
}

// insertSQL：app_id 用覆盖值，url 列套 ::jsonb，NULL 不加 cast。

func TestAtoiOrZero(t *testing.T) {
	cases := map[string]int{"54": 54, " 54\n": 54, "": 0, "abc": 0, "5x": 0}
	for in, want := range cases {
		if got := AtoiOrZero(in); got != want {
			t.Fatalf("%q: 期望 %d，得到 %d", in, want, got)
		}
	}
}

func TestSQLLitEscapes(t *testing.T) {
	if got := SQLLit("a'b"); got != "'a''b'" {
		t.Fatalf("转义不对：%s", got)
	}
}
