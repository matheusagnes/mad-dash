package writing

import (
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/sqlgen"
	"app/engine/transport"
)

func TestOnlyValuesAreParameters(t *testing.T) {
	table := Table{Engine: transport.Postgres, Schema: "public", Name: "orders", Key: []string{"id"}}
	only := []sqlgen.Only{{Column: "region", Values: []any{"south", "north"}}}
	got := func(statement Statement, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}

		return statement.SQL
	}
	tests := map[string]string{
		got(table.Read([]string{"id", "total"}, []any{int64(1)}, only, true)):                       `SELECT "id", "total" FROM "public"."orders" WHERE "id" = $1 AND "region" IN ($2, $3) FOR UPDATE`,
		got(table.Update([]string{"total"}, []any{"9.5"}, []any{int64(1)}, only)):                   `UPDATE "public"."orders" SET "total" = $1 WHERE "id" = $2 AND "region" IN ($3, $4)`,
		got(table.Delete([]any{int64(1)}, []sqlgen.Only{{Column: "region"}})):                       `DELETE FROM "public"."orders" WHERE "id" = $1 AND 0 = 1`,
		got(Call(transport.SQLServer, "dbo.close_month", []string{"month", "by"}, []any{"a", "b"})): `EXEC [dbo].[close_month] @month = @p1, @by = @p2`,
		got(Call(transport.MySQL, "close_month", []string{"month"}, []any{"a"})):                    "CALL `close_month`(?)",
		got(Call(transport.Postgres, "close_month", []string{"month"}, []any{"a"})):                 `CALL "close_month"("month" => $1)`,
	}
	for sql, want := range tests {
		if sql != want {
			t.Errorf("got  %s\nwant %s", sql, want)
		}
	}

	hostile := `id" = 1; DROP TABLE orders; --`
	for name, err := range map[string]error{
		"a column":    second(table.Update([]string{hostile}, []any{"x"}, []any{int64(1)}, nil)),
		"a condition": second(table.Delete([]any{int64(1)}, []sqlgen.Only{{Column: hostile, Values: []any{"x"}}})),
		"a table":     second(Table{Engine: transport.MySQL, Name: hostile, Key: []string{"id"}}.Delete([]any{int64(1)}, nil)),
		"a procedure": second(Call(transport.MySQL, "a.b.c", nil, nil)),
		"a parameter": second(Call(transport.SQLServer, "p", []string{"x = 1; --"}, []any{"x"})),
		"no key":      second(Table{Engine: transport.MySQL, Name: "orders"}.Delete(nil, nil)),
		"half a key":  second(Table{Engine: transport.MySQL, Name: "orders", Key: []string{"a", "b"}}.Delete([]any{int64(1)}, nil)),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func second(_ Statement, err error) error { return err }

func TestAValueIsOfItsColumn(t *testing.T) {
	zone := time.FixedZone("", -3*3600)
	ten, two := 10.0, int64(2)
	tests := []struct {
		field  Field
		engine string
		sent   any
		want   any
		reason string
	}{
		{Field{Kind: Integer}, "pgsql", "12", int64(12), ""},
		{Field{Kind: Integer}, "pgsql", 1.5, nil, WrongKind},
		{Field{Kind: Integer}, "pgsql", true, nil, WrongKind},
		{Field{Kind: Integer, Max: &ten}, "pgsql", int64(11), nil, TooLarge},
		{Field{Kind: Integer, Min: &ten}, "pgsql", int64(9), nil, TooSmall},
		{Field{Kind: Number}, "pgsql", "12345678901234567890.123456789", "12345678901234567890.123456789", ""},
		{Field{Kind: Number}, "pgsql", "1e400", nil, WrongKind},
		{Field{Kind: Number}, "pgsql", 0.1, "0.1", ""},
		{Field{Kind: Boolean}, "mysql", int64(1), true, ""},
		{Field{Kind: Boolean}, "mysql", "maybe", nil, WrongKind},
		{Field{Kind: Text}, "mysql", "", "", ""},
		{Field{Kind: Text, Required: true}, "mysql", "", nil, Required},
		{Field{Kind: Text, MaxLength: &two}, "mysql", "ação", nil, TooLong},
		{Field{Kind: Text, Options: []string{"a", "b"}}, "mysql", "c", nil, NotOption},
		{Field{Kind: Text}, "mysql", "a\x00b", nil, WrongKind},
		{Field{Kind: Date}, "pgsql", "2026-02-30", nil, WrongKind},
		{Field{Kind: Date, Nullable: true}, "pgsql", "", nil, ""},
		{Field{Kind: Date}, "pgsql", nil, nil, Required},
		{Field{Kind: Datetime}, "sqlsrv", "2026-02-03 10:20", "2026-02-03T10:20:00", ""},
		{Field{Kind: Datetime}, "mysql", "2026-02-03T10:20:30.5", "2026-02-03 10:20:30.5", ""},
		{Field{Kind: Datetime}, "mysql", "2026-02-03T25:20", nil, WrongKind},
		{Field{Kind: Moment}, "pgsql", "2026-02-03T10:20", "2026-02-03 10:20:00-03:00", ""},
		{Field{Kind: Moment}, "pgsql", "2026-02-03 10:20:00+00", "2026-02-03 10:20:00+00:00", ""},
		{Field{Kind: JSON}, "pgsql", "{", nil, WrongKind},
		{Field{Kind: UUID}, "pgsql", "x", nil, WrongKind},
		{Field{Kind: ""}, "pgsql", "x", nil, WrongKind},
	}
	for _, test := range tests {
		got, reason := test.field.Value(test.engine, test.sent, zone)
		if got != test.want || reason != test.reason {
			t.Errorf("%s of %v: got %v and %q", test.field.Kind, test.sent, got, reason)
		}
	}
}

func TestTheKindOfAColumn(t *testing.T) {
	for native, want := range map[string]Kind{
		"pgsql character varying": Text, "pgsql timestamp with time zone": Moment, "pgsql timestamp without time zone": Datetime,
		"pgsql ARRAY": "", "pgsql bytea": "", "pgsql numeric(10,2)": Number, "pgsql double precision": Number, "pgsql USER-DEFINED": Text,
		"mysql tinyint(1)": Boolean, "mysql int unsigned": Integer, "mysql enum('a','b')": Text, "mysql datetime(6)": Datetime, "mysql blob": "",
		"sqlsrv timestamp": "", "sqlsrv bit": Boolean, "sqlsrv money": Number, "pgsql money": "", "sqlsrv datetimeoffset": Moment,
	} {
		engine, name, _ := strings.Cut(native, " ")
		if got := KindOf(engine, name); got != want {
			t.Errorf("%s: got %q", native, got)
		}
	}
}

func TestTheVersionOfARow(t *testing.T) {
	columns := []string{"id", "at", "name"}
	version := func(row ...any) string {
		t.Helper()
		text, err := Version(columns, row)
		if err != nil {
			t.Fatal(err)
		}

		return text
	}
	one := version(int64(1), "2026-02-03 10:20:00-03", "a")
	if version(int64(1), "2026-02-03 13:20:00+00", "a") != one {
		t.Error("the same moment in another zone is another version")
	}
	others := []string{version(int64(1), "2026-02-03 10:20:00-03", "b"), version("1", "2026-02-03 10:20:00-03", "a"), version(int64(1), nil, "a")}
	if slices.Contains(others, one) {
		t.Error("another row has the same version")
	}
}
