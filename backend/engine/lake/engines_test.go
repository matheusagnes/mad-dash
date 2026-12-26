package lake

import (
	"reflect"
	"slices"
	"testing"

	"app/engine/transport"
)

func TestTheTypesOfTheOtherDatabases(t *testing.T) {
	for _, c := range []struct{ engine, native, want string }{
		{transport.SQLServer, "INT", Integer}, {transport.SQLServer, "TINYINT", Integer}, {transport.SQLServer, "BIT", Boolean},
		{transport.SQLServer, "DECIMAL(12,2)", "DECIMAL(12,2)"}, {transport.SQLServer, "MONEY", "DECIMAL(19,4)"}, {transport.SQLServer, "REAL", Double},
		{transport.SQLServer, "DATETIME", Timestamp}, {transport.SQLServer, "DATETIME2(7)", Timestamp}, {transport.SQLServer, "DATETIMEOFFSET(3)", Moment},
		{transport.SQLServer, "TIMESTAMP", Bigint}, {transport.SQLServer, "UNIQUEIDENTIFIER", Text}, {transport.SQLServer, "VARBINARY", ""},
		{transport.SQLServer, "HIERARCHYID", ""}, {transport.SQLServer, "XML", Text}, {transport.SQLServer, "TIME(7)", Text},
		{transport.ClickHouse, "UInt64", "DECIMAL(20,0)"}, {transport.ClickHouse, "Nullable(Int32)", Integer}, {transport.ClickHouse, "Int128", Double},
		{transport.ClickHouse, "LowCardinality(Nullable(String))", Text}, {transport.ClickHouse, "DateTime64(6, 'UTC')", Timestamp},
		{transport.ClickHouse, "DateTime('America/Sao_Paulo')", Timestamp}, {transport.ClickHouse, "DateTime", Timestamp}, {transport.ClickHouse, "Date32", Date},
		{transport.ClickHouse, "Nullable(Decimal(12, 2))", "DECIMAL(12,2)"}, {transport.ClickHouse, "Decimal(76, 10)", Double}, {transport.ClickHouse, "Array(Int8)", Text},
		{transport.ClickHouse, "AggregateFunction(sum, Int64)", ""}, {transport.ClickHouse, "SimpleAggregateFunction(sum, Int64)", Bigint},
		{transport.ClickHouse, "Enum8('a, (b' = 1)", Text}, {transport.ClickHouse, "Bool", Boolean}, {transport.ClickHouse, "Point", ""},
		{transport.BigQuery, "INT64", Bigint}, {transport.BigQuery, "NUMERIC", "DECIMAL(38,9)"}, {transport.BigQuery, "NUMERIC(10, 2)", "DECIMAL(10,2)"},
		{transport.BigQuery, "BIGNUMERIC", Double}, {transport.BigQuery, "TIMESTAMP", Moment}, {transport.BigQuery, "DATETIME", Timestamp},
		{transport.BigQuery, "ARRAY<STRUCT<a INT64, b STRING>>", Text}, {transport.BigQuery, "STRING(20)", Text}, {transport.BigQuery, "BYTES", ""},
		{transport.Snowflake, "NUMBER(18,0)", Bigint}, {transport.Snowflake, "NUMBER(38,0)", "DECIMAL(38,0)"}, {transport.Snowflake, "NUMBER(12,2)", "DECIMAL(12,2)"},
		{transport.Snowflake, "TIMESTAMP_NTZ", Timestamp}, {transport.Snowflake, "TIMESTAMP_TZ", Moment}, {transport.Snowflake, "VARIANT", Text}, {transport.Snowflake, "BINARY", ""},
	} {
		if got, ok := TypeOf(c.engine, c.native); got != c.want || ok != (c.want != "") {
			t.Errorf("%s %s is %q, and not %q", c.engine, c.native, got, c.want)
		}
	}
	for native, want := range map[string]bool{"Int128": true, "Decimal(76, 10)": true, "Float64": false, "Decimal(12, 2)": false} {
		if got := Rounded(transport.ClickHouse, native); got != want {
			t.Errorf("%s is rounded: %v", native, got)
		}
	}
	for native, want := range map[string]bool{
		"VARCHAR": true, "VARCHAR COLLATE GREEK_CI_AS": false, "DATETIME2(6)": true, "DATETIME2(7)": false, "UNIQUEIDENTIFIER": true, "NTEXT": false, "FLOAT": false,
	} {
		kind, _ := TypeOf(transport.SQLServer, native)
		if got := CanOrder(transport.SQLServer, Column{Native: native, Type: kind}); got != want {
			t.Errorf("a page can end at a %s: %v", native, got)
		}
	}
}

func TestThePagesOfTheOtherDatabases(t *testing.T) {
	text := func(value string) Mark { return Mark{Text: value, IsText: true} }
	table := func(engine string, key []string, columns ...Column) *Table {
		for i := range columns {
			columns[i].Type, _ = TypeOf(engine, columns[i].Native)
		}

		return &Table{Engine: engine, Name: "a]`t", Key: key, Changed: columns[len(columns)-1].Name, Columns: columns}
	}
	server := table(transport.SQLServer, []string{"code", "day"}, Column{Name: "code", Native: "VARCHAR"}, Column{Name: "day", Native: "DATETIME"}, Column{Name: "rv", Native: "TIMESTAMP"})
	house := table(transport.ClickHouse, nil, Column{Name: "at", Native: "DateTime64(3, 'America/Sao_Paulo')"}, Column{Name: "kind", Native: "LowCardinality(String)"})
	house.Reading = Reading{Order: []string{"kind", "at"}, Final: true}
	google := table(transport.BigQuery, []string{"id"}, Column{Name: "id", Native: "INT64"}, Column{Name: "note", Native: "STRING"}, Column{Name: "at", Native: "DATETIME"})
	flakes := table(transport.Snowflake, []string{"ID"}, Column{Name: "ID", Native: "NUMBER(38,0)"}, Column{Name: "AT", Native: "TIMESTAMP_TZ"})
	since, until := text("2026-01-01 00:00:00"), text("2026-01-02 00:00:00")

	type asked struct {
		query string
		args  []any
	}
	ask := func(query string, args []any) asked { return asked{query, args} }
	for name, c := range map[string]struct{ got, want asked }{
		"SQL Server, the first": {ask(server.Page(Range{}, nil, 10)),
			asked{"SELECT TOP (10) [code], [day], [code], [day], CAST([rv] AS bigint) FROM [a]]`t] ORDER BY [a]]`t].[code], [a]]`t].[day]", nil}},
		"SQL Server, the next": {ask(server.Page(Range{KeysOnly: true}, []Mark{text("a-b"), text("2026-01-01 10:00:00.003")}, 10)),
			asked{"SELECT TOP (10) [code], [day], [code], [day] FROM [a]]`t] WHERE [code] >= CAST(? AS varchar(8000))" +
				" AND ([code] > CAST(? AS varchar(8000)) OR [code] = CAST(? AS varchar(8000)) AND [day] > CAST(CONVERT(datetime2, ?, 121) AS datetime))" +
				" ORDER BY [a]]`t].[code], [a]]`t].[day]", []any{"a-b", "a-b", "a-b", "2026-01-01 10:00:00.003"}}},
		"SQL Server, the last change": {ask(server.Latest(), nil),
			asked{"SELECT CAST(MAX([rv]) AS bigint) FROM [a]]`t] WHERE [rv] < MIN_ACTIVE_ROWVERSION()", nil}},
		"ClickHouse, the next": {ask(house.Page(Range{}, []Mark{text("x"), text("2026-01-01 10:00:00.000")}, 10)),
			asked{"SELECT `kind`, toTimeZone(`at`, 'UTC'), `at`, toValidUTF8(`kind`) FROM `a]\\`t` FINAL WHERE `kind` >= CAST(? AS String)" +
				" AND (`kind` > CAST(? AS String) OR `kind` = CAST(? AS String) AND `at` > CAST(? AS DateTime64(3, 'UTC')))" +
				" ORDER BY `a]\\`t`.`kind`, `a]\\`t`.`at` LIMIT 10 WITH TIES", []any{"x", "x", "x", "2026-01-01 10:00:00.000"}}},
		"ClickHouse, without an order": {ask((&Table{Engine: transport.ClickHouse, Name: "t", Columns: house.Columns}).Page(Range{}, nil, 10)),
			asked{"SELECT `at`, toValidUTF8(`kind`) FROM `t` LIMIT 10", nil}},
		"BigQuery, all": {ask(google.All(Range{})), asked{"SELECT `id`, `note`, `at` FROM `a]\\`t`", nil}},
		"BigQuery, what changed": {ask(google.All(Range{Since: &since, Until: &until})),
			asked{"SELECT `id`, `note`, `at` FROM `a]\\`t` WHERE `at` >= CAST(? AS DATETIME) AND `at` <= CAST(? AS DATETIME)", []any{since.Text, until.Text}}},
		"Snowflake, the keys": {ask(flakes.All(Range{KeysOnly: true, Dated: true})), asked{"SELECT \"ID\", \"AT\" FROM \"a]`t\"", nil}},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s:\n%s %v\n%s %v", name, c.got.query, c.got.args, c.want.query, c.want.args)
		}
	}
	// The lake goes on with the name of before.
	server.Columns[1].From = "moment"
	if query, _ := server.Page(Range{Within: &Period{Column: "day", From: "2026-01-01", To: "2026-01-02"}}, nil, 10); query != "SELECT TOP (10) [code], [moment], [code], [moment], CAST([rv] AS bigint) FROM [a]]`t]"+
		" WHERE [moment] >= CAST(CONVERT(datetime2, ?, 121) AS datetime) AND [moment] < CAST(CONVERT(datetime2, ?, 121) AS datetime) ORDER BY [a]]`t].[code], [a]]`t].[moment]" {
		t.Errorf("a column with another name is read with %s", query)
	}
	house.Key = []string{"at"}
	if query, _ := house.Rows([][]Mark{{since}}); query != "SELECT `at`, toValidUTF8(`kind`) FROM `a]\\`t` FINAL WHERE (`at` = CAST(? AS DateTime64(3, 'America/Sao_Paulo')))" {
		t.Errorf("a key of the lake is looked for with %s", query)
	}
	if free := slices.DeleteFunc(slices.Clone(Engines), func(engine string) bool { return !KeyIsFree(engine) }); !reflect.DeepEqual(free, []string{transport.ClickHouse, transport.BigQuery, transport.Snowflake}) {
		t.Errorf("the keys are free in %v", free)
	}
}

func TestAMomentHasItsZone(t *testing.T) {
	for text, want := range map[string]string{
		"2026-01-01 10:00:00": "2026-01-01 10:00:00+00:00", "2026-01-01 10:00:00.5 -03:00": "2026-01-01 10:00:00.5-03:00",
		"2026-01-01 10:00:00+00": "2026-01-01 10:00:00+00", "infinity": "infinity",
	} {
		if got := value(Moment, text); got != want {
			t.Errorf("%s is %s", text, got)
		}
	}
}
