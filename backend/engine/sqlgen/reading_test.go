package sqlgen_test

import (
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/sqlgen"
)

const oldColumns = "id integer null, seconds integer null, millis varchar(30) null, iso varchar(30) null, dmy varchar(30) null, mdy varchar(30) null, " +
	"ymd varchar(30) null, comma varchar(30) null, point varchar(30) null, doc varchar(200) null"

// oldRows are as old systems write what has no type of its own.
var oldRows = [][]any{
	{
		1, 1767225599, "1767225599500", "2025-12-31 23:59:59", "31/12/2025 23:59:59", "12/31/2025", "20251231", "1.234,56", " 1234.56 ",
		`{"name":"Ana","age":30,"vip":true,"address":{"city":"Porto","zip code":"4000"},"since":"2025-12-31T23:59:59Z","gone":null}`,
	},
	{2, 0, "0", "2026-01-05", "05/01/2026", "01-05-2026", "20260105", "-7,5", "-7.5", `{"name":"Bia","age":4.5,"vip":false,"address":{}}`},
	{3, nil, nil, nil, nil, nil, nil, nil, nil, nil},
	{4, -86400, "-86399500", "2026-01-05T10:00:00+03:00", "00/00/0000", "  /  /    ", "00000000", "0", "0", "{}"},
	// What is wrong is nothing, and never the end of the question.
	{5, nil, "N/D", "2026-01-05 25:61:00", "31/02/2026", "02/31/2026", "20260231", "1.2.3", "1.2.3", `{"name":"Ana"`},
	{6, nil, "1e99", "N/D", "05/01/2026 09:30", "13/01/2026", "2026010", "1,234.56", "-", "N/D"},
	{
		7, nil, "99999999999999999", "2024-02-29 23:59", "29/02/2023", "02/29/2024", "19000229", "-1.234.567,8", ".5",
		`{"name":"Jos\u00e9","age":12,"vip":null,"address":{"city":"x"},"tags":[1,{"a":[]},-2.5e3],"since":"2026-02-31T10:00:00Z"}`,
	},
}

func old(t *testing.T, prefix string, fields ...model.Field) *sqlgen.Model {
	t.Helper()
	d := model.Definition{
		Primary: "o", Tables: []model.Table{{Alias: "o", Name: prefix + "old"}}, Joins: []model.Join{},
		Fields:  []model.Field{{Name: "id", Label: "id", Type: model.Number, Table: "o", Column: "id"}},
		Metrics: []model.Metric{{Name: "rows", Label: "rows", Agg: model.Count, Field: model.AllRows}},
	}
	for _, field := range fields {
		field.Label, field.Table = field.Name, "o"
		d.Fields = append(d.Fields, field)
		if field.Type == model.Number {
			d.Metrics = append(d.Metrics, model.Metric{Name: "sum_" + field.Name, Label: field.Name, Agg: model.Sum, Field: field.Name})
		}
	}
	m, err := sqlgen.Prepare(d)
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func readings(t *testing.T, prefix string) []question {
	noJSON := map[string]string{sqlgen.Firebird: "it has no function for JSON", sqlgen.Sybase: "nor has it"}
	var questions []question
	for _, q := range []struct {
		field model.Field
		want  string // of the rows 1 to 7
	}{
		{model.Field{Name: "seconds", Type: model.Datetime, Read: model.Seconds}, "2025-12-31 23:59:59, 1970-01-01 00:00:00, null, 1969-12-31 00:00:00, null, null, null"},
		{model.Field{Name: "seconds", Type: model.Date, Read: model.Seconds}, "2025-12-31, 1970-01-01, null, 1969-12-31, null, null, null"},
		{model.Field{Name: "millis", Type: model.Datetime, Read: model.Milliseconds}, "2025-12-31 23:59:59, 1970-01-01 00:00:00, null, 1969-12-31 00:00:00, null, null, null"},
		{model.Field{Name: "iso", Type: model.Datetime, Read: model.ISO}, "2025-12-31 23:59:59, 2026-01-05 00:00:00, null, null, null, null, 2024-02-29 23:59:00"},
		{model.Field{Name: "iso", Type: model.Date, Read: model.ISO}, "2025-12-31, 2026-01-05, null, 2026-01-05, 2026-01-05, null, 2024-02-29"},
		{model.Field{Name: "dmy", Type: model.Datetime, Read: model.DayFirst}, "2025-12-31 23:59:59, 2026-01-05 00:00:00, null, null, null, 2026-01-05 09:30:00, null"},
		{model.Field{Name: "dmy", Type: model.Date, Read: model.DayFirst}, "2025-12-31, 2026-01-05, null, null, null, 2026-01-05, null"},
		{model.Field{Name: "mdy", Type: model.Date, Read: model.MonthFirst}, "2025-12-31, 2026-01-05, null, null, null, null, 2024-02-29"},
		{model.Field{Name: "ymd", Type: model.Date, Read: model.Compact}, "2025-12-31, 2026-01-05, null, null, null, null, null"},
		{model.Field{Name: "ymd", Type: model.Datetime, Read: model.Compact}, "2025-12-31 00:00:00, 2026-01-05 00:00:00, null, null, null, null, null"},
		{model.Field{Name: "comma", Type: model.Number, Read: model.DecimalComma}, "1234.56, -7.5, null, 0, null, null, -1234567.8"},
		{model.Field{Name: "point", Type: model.Number, Read: model.DecimalPoint}, "1234.56, -7.5, null, 0, null, null, 0.5"},
		{model.Field{Name: "doc", Type: model.String, Path: "name"}, "Ana, Bia, null, null, null, null, José"},
		{model.Field{Name: "doc", Type: model.Number, Path: "age"}, "30, 4.5, null, null, null, null, 12"},
		{model.Field{Name: "doc", Type: model.Boolean, Path: "vip"}, "true, false, null, null, null, null, null"},
		{model.Field{Name: "doc", Type: model.String, Path: "address.city"}, "Porto, null, null, null, null, null, x"},
		{model.Field{Name: "doc", Type: model.String, Path: "address.zip code"}, "4000, null, null, null, null, null, null"},
		{model.Field{Name: "doc", Type: model.Datetime, Path: "since"}, "2025-12-31 23:59:59, null, null, null, null, null, null"},
		{model.Field{Name: "doc", Type: model.String, Path: "gone"}, "null, null, null, null, null, null, null"},
	} {
		column := q.field.Name
		q.field.Name, q.field.Column = "value", column
		m := old(t, prefix, q.field)
		rows := question{
			name: "a " + string(q.field.Type) + " of " + column + " " + string(q.field.Read) + q.field.Path,
			build: func(engine string) (*sqlgen.Query, error) {
				return sqlgen.Build(m, sqlgen.Question{
					Records:    &sqlgen.Records{Metric: "rows"},
					Dimensions: []sqlgen.Dimension{{Field: "id"}, {Field: "value"}},
				}, engine, sqlgen.Options{MaxRows: 100, Rows: sqlgen.EveryRow})
			},
		}
		for i, value := range strings.Split(q.want, ", ") {
			rows.want += "\n" + string(rune('1'+i)) + " | " + value
		}
		if q.field.Path != "" {
			rows.skip = noJSON
		}
		questions = append(questions, rows)
	}
	m := old(t, prefix, model.Field{Name: "day", Type: model.Date, Column: "dmy", Read: model.DayFirst},
		model.Field{Name: "total", Type: model.Number, Column: "comma", Read: model.DecimalComma})
	questions = append(questions, question{
		name: "a month of days in text, with the sum of numbers in text", want: "\n2026-01-01 | -7.5",
		build: func(engine string) (*sqlgen.Query, error) {
			return sqlgen.Build(m, sqlgen.Question{
				Dimensions: []sqlgen.Dimension{{Field: "day", Bucket: "month"}}, Metrics: []string{"sum_total"},
				Filters: []model.Filter{{Field: "day", Op: ">=", Value: "2026-01-01"}},
			}, engine, sqlgen.Options{MaxRows: 100, Rows: sqlgen.EveryRow})
		},
	})

	return questions
}

func TestAPathIsNeverPartOfTheSQL(t *testing.T) {
	for _, path := range []string{"", "a..b", "a'b", `a"b`, "a]", `a\b`, "a{0}", "a?", "a;b", "a.b.c.d.e.f.g", strings.Repeat("a", 65)} {
		if model.Keys(path) != nil {
			t.Errorf("%q is taken for a path", path)
		}
	}
	d := model.Definition{
		Primary: "o", Tables: []model.Table{{Alias: "o", Name: "old"}}, Joins: []model.Join{}, Metrics: []model.Metric{},
		Fields: []model.Field{{Name: "a", Label: "a", Type: model.String, Table: "o", Column: "doc", Path: "a') or 1=1 --"}},
	}
	if _, err := sqlgen.Prepare(d); err == nil {
		t.Error("a path with a quote is accepted")
	}
}

func TestADatabaseWithoutJSONSaysSo(t *testing.T) {
	m := old(t, "", model.Field{Name: "city", Type: model.String, Column: "doc", Path: "address.city"})
	_, err := sqlgen.Build(m, sqlgen.Question{Dimensions: []sqlgen.Dimension{{Field: "city"}}}, sqlgen.Firebird, sqlgen.Options{MaxRows: 10, Rows: sqlgen.EveryRow})
	refused, ok := err.(*failure.Error)
	if !ok {
		t.Fatalf("got %v", err)
	}
	if reason, _ := refused.Details.Get("reason"); reason != "json_not_supported" {
		t.Errorf("got %v", refused.Details)
	}
}
