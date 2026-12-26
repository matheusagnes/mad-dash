package sqlgen_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
)

// hostile are values that would be more than a value if they ever became part of the text.
var hostile = []string{
	`x' OR '1'='1`, `x') OR (1=1) -- `, `x"; DROP TABLE orders; --`, `]] OR 1=1 [[`, `:other`, `?`, `\`, `\' OR 1=1 -- `, "x' /*", "$$", "{a:String}",
}

// written is SQL of a person, with the values of its parameters.
func written(sql, engine string, declared []model.Param, sent map[string]any, zone string) (*sqlgen.Query, error) {
	values := map[string]any{}
	for _, param := range declared {
		if _, problem := sqlgen.FillParam(values, param, sent[param.Name], period.Day{Time: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}); problem != "" {
			return nil, fmt.Errorf("%s %s", param.Name, problem)
		}
	}
	bound, args, err := sqlgen.Bind(sql, engine, values, sqlgen.Options{Timezone: zone})

	return &sqlgen.Query{SQL: bound, Args: args, Columns: []sqlgen.Column{{Type: model.Number}}}, err
}

func conditions(prefix string) []question {
	var questions []question
	ask := func(name string, param model.Param, value any, zone, want string) {
		param.Name = "x"
		questions = append(questions, question{name: "condition: " + name, want: want, build: func(engine string) (*sqlgen.Query, error) {
			return written("SELECT o.id FROM "+prefix+"orders o WHERE :x", engine, []model.Param{param}, map[string]any{"x": value}, zone)
		}})
	}
	all := "\n1\n2\n3\n4\n5\n6\n7"
	text := func(op string) model.Param { return model.Param{Type: model.String, Column: "o.status", Op: op} }
	several := text("")
	several.Multiple = true
	other := text("!=")
	other.Multiple = true
	total := func(op string) model.Param { return model.Param{Type: model.Number, Column: "o.total", Op: op} }
	day := func(op string) model.Param { return model.Param{Type: model.Date, Column: "o.day", Op: op} }
	days := model.Param{Type: model.DateRange, Column: "o.day"}
	hours := model.Param{Type: model.DateRange, Column: "o.sold_at"}
	zoned := hours
	zoned.Time = true

	ask("nothing", text(""), nil, "", all)
	ask("nothing of a list", several, []any{}, "", all)
	ask("blanks of a list", several, []any{"", nil}, "", all)
	ask("nothing of a range", days, "..", "", all)
	ask("a text", text(""), "paid", "", "\n1")
	ask("a mark is not a pattern", text("contains"), "%", "", "\n2")
	ask("nor a set", text("starts_with"), "[a", "", "\n6")
	ask("the end", text("ends_with"), "en", "", "\n3")
	ask("one of a list", several, []any{"open"}, "", "\n3")
	ask("two of a list", several, []any{"open", "paid"}, "", "\n1\n3")
	ask("a comma is no list", several, "open,paid", "", "\n")
	ask("none of a list", other, []any{"open", "paid", " x "}, "", "")
	ask("a number", total(">="), "20", "", "\n1\n5\n6")
	ask("a day", day(""), "2025-01-01", "", "\n1")
	ask("until a day", day("<="), "2025-01-01", "", "\n1\n4\n5")
	ask("a month where a day goes", day("="), "last-1-year", "", "\n1\n2\n6\n7")
	ask("a period", days, "last-1-year", "", "\n1\n2\n6\n7")
	ask("from a day on", days, "2025-02-10..", "", "\n2\n6\n7")
	ask("until the end of a day", hours, "..2025-01-01", "America/Los_Angeles", "\n1")
	ask("a day of hours", hours, "2025-03-09..2025-03-09", "America/Los_Angeles", "\n4")
	ask("a day of hours, where the organization is", zoned, "2025-03-09..2025-03-09", "America/Los_Angeles", "\n5")
	questions[len(questions)-1].skip = map[string]string{sqlgen.SQLite: "has no zones"}

	for i, value := range hostile {
		ask(fmt.Sprint("hostile text ", i), text(""), value, "", "\n")
		ask(fmt.Sprint("hostile part ", i), text("contains"), value+"zz", "", "\n")
		questions = append(questions, question{name: fmt.Sprint("hostile list ", i), want: "\n1", build: func(engine string) (*sqlgen.Query, error) {
			return written("SELECT o.id FROM "+prefix+"orders o WHERE 1 = 1 [[AND o.status IN (:x)]] [[AND o.status = :never]]", engine,
				[]model.Param{{Name: "x", Type: model.String, Multiple: true}, {Name: "never", Type: model.String}}, map[string]any{"x": []any{value, "paid"}}, "")
		}})
	}

	return questions
}

func TestNoValueIsPartOfTheSQL(t *testing.T) {
	for _, engine := range []string{"pgsql", "mysql", "sqlite", "sqlsrv", "clickhouse", "bigquery", "snowflake"} {
		declared := []model.Param{
			{Name: "x", Type: model.String, Column: "status", Op: "contains"}, {Name: "list", Type: model.String, Multiple: true}, {Name: "one", Type: model.String},
		}
		const sql = "SELECT 1 FROM t WHERE :x [[AND a IN (:list)]] [[AND b = :one]]"
		plain, err := written(sql, engine, declared, map[string]any{"x": "a", "list": []any{"a", "b"}, "one": "c"}, "")
		if err != nil {
			t.Fatal(engine, err)
		}
		for _, value := range append([]string{"\x00"}, hostile...) {
			query, err := written(sql, engine, declared, map[string]any{"x": value, "list": []any{value, value}, "one": value}, "")
			if err != nil {
				t.Errorf("%s, %q: %v", engine, value, err)
				continue
			}
			if query.SQL != plain.SQL || len(query.Args) != len(plain.Args) || !slices.Contains(query.Args, any(value)) {
				t.Errorf("%s, %q changed the SQL:\n%s\n%s\n%v", engine, value, plain.SQL, query.SQL, query.Args)
			}
		}
		if strings.Contains(plain.SQL, "[[") || strings.Contains(plain.SQL, ":") {
			t.Errorf("%s: %s", engine, plain.SQL)
		}
	}
}
