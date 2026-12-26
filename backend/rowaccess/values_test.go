package rowaccess

import (
	"reflect"
	"strings"
	"testing"
)

func TestValuesAreTheOnesTheColumnCanHave(t *testing.T) {
	for _, test := range []struct {
		native, engine string
		good, bad      []any
	}{
		{"integer", "pgsql", []any{int64(1), "2147483647", "-2147483648"}, []any{"2147483648", "-2147483649", "1.0", 1.5, " 1", "01", "+1", "", true}},
		{"INTEGER", "sqlite", []any{"9223372036854775807", "-9223372036854775808"}, []any{"9223372036854775808"}},
		{"tinyint(1)", "mysql", []any{int64(-128), int64(127)}, []any{int64(128)}},
		{"tinyint", "sqlsrv", []any{int64(0), int64(255)}, []any{int64(256), int64(-1)}},
		{"bigint unsigned", "mysql", []any{"18446744073709551615"}, []any{"18446744073709551616", int64(-1)}},
		{"mediumint", "mysql", []any{int64(8388607)}, []any{int64(8388608)}},
		{"Nullable(UInt256)", "clickhouse", []any{strings.Repeat("9", 77)}, []any{strings.Repeat("9", 78), "-1"}},
		{"LowCardinality(Nullable(String))", "clickhouse", []any{" BR ", "", "001"}, []any{int64(1), nil, true}},
		{"NUMBER(3, 0)", "snowflake", []any{int64(999), "-999"}, []any{int64(1000), "1.5"}},
		{"numeric(10,2)", "pgsql", []any{1.5, int64(2), "3.25"}, []any{"3,25", "1e3", "NaN", true}},
		{"decimal(10,2) unsigned", "mysql", []any{1.5}, []any{-1.5, "-1"}},
		{"boolean", "pgsql", []any{true, false}, []any{"true", int64(1)}},
		{"uuid", "pgsql", []any{"0192F0C8-1111-7222-8333-444455556666"}, []any{"0192f0c8", ""}},
		{"date", "pgsql", []any{"2026-02-28"}, []any{"2026-02-30", "28/02/2026", "2026-2-8"}},
		{"character varying", "pgsql", []any{strings.Repeat("x", 4096)}, []any{strings.Repeat("x", 4097)}},
	} {
		for _, value := range test.good {
			if _, err := Values([]any{value}, test.native, test.engine, "f"); err != nil {
				t.Errorf("%s refused %v", test.native, value)
			}
		}
		for _, value := range test.bad {
			if _, err := Values([]any{value}, test.native, test.engine, "f"); err == nil {
				t.Errorf("%s accepted %#v", test.native, value)
			}
		}
	}
	for _, native := range []string{"timestamp", "jsonb", "bytea", "ARRAY", "USER-DEFINED", "geometry", ""} {
		if _, err := Values(nil, native, "pgsql", "f"); err == nil || InputKind(native) != "unsupported" {
			t.Errorf("%q was accepted", native)
		}
	}
}

func TestUnionKeepsTheTypes(t *testing.T) {
	got := Union([]any{"1", int64(1), true}, []any{int64(1), "1", 1.5, "true"})
	if want := []any{"1", int64(1), true, 1.5, "true"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v", got)
	}
}
