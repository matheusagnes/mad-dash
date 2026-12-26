package sqlgen

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
)

func TestFilterValues(t *testing.T) {
	for _, test := range []struct {
		field, op string
		value     any
		want      string // the values, or the error
	}{
		{"total", "=", " 8 ", "[8]"},
		{"total", ">", "1e3", "[1000]"},
		{"total", "<", "99999999999999999999", "[1e+20]"},
		{"total", "between", []any{int64(1), "2.5"}, "[1 2.5]"},
		{"total", "=", "x", "Value for 'total' must be numeric."},
		{"total", "=", math.Inf(1), "Value for 'total' must be numeric."},
		{"total", "=", nil, "Op '=' on 'total' requires a value."},
		{"total", "between", []any{"x", int64(1)}, "Value for 'total' must be numeric."},
		{"total", "between", []any{int64(1)}, "Op 'between' on 'total' requires a [min, max] pair."},
		{"total", "contains", "1", "Op 'contains' only applies to string fields ('total' is number)."},
		{"total", "in", []any{}, "Op 'in' on 'total' requires a non-empty list of values."},
		{"total", "in", []any{"x"}, "Value for 'total' must be numeric."},
		{"total", "in", make([]any, 201), "Op 'in' on 'total' exceeds 200 values."},
		{"total", "is_null", nil, "[]"},
		{"total", "or 1=1", int64(1), "Unknown filter op 'or 1=1'."},
		{"status", "=", int64(5), "[5]"},
		{"status", "=", 1.5, "[1.5]"},
		{"status", "ends_with", `50%_\`, `[%50\%\_\\]`},
		{"status", "contains", true, "Value for 'status' must be a string."},
		{"status", "=", strings.Repeat("x", 513), "Value for 'status' exceeds 512 bytes."},
		{"paid", "=", int64(1), "[true]"},
		{"paid", "!=", int64(0), "[false]"},
		{"paid", "=", "yes", "Value for 'paid' must be a boolean."},
		{"paid", ">", true, "Op '>' cannot apply to boolean field 'paid'."},
		{"day", "=", "2025-01-31T10:20", "[2025-01-31]"},
		{"sold_at", "=", "2025-01-31T10:20", "[2025-01-31 10:20:00]"},
		{"sold_at", "=", "2025-01-31 10:20:30", "[2025-01-31 10:20:30]"},
		{"sold_at", "between", []any{"2025-01-31"}, "Op 'between' on 'sold_at' requires a [min, max] pair."},
		{"sold_at", "in", []any{}, "Op 'in' on 'sold_at' requires a non-empty list of values."},
		{"sold_at", "=", []any{"2025-01-31"}, "Value for 'sold_at' must be an ISO date string."},
		{"sold_at", ">", nil, "Op '>' on 'sold_at' requires a value."},
		{"sold_at", ">", "2025-01-31 10:20", "[2025-01-31 10:20:00]"},
		{"sold_at", "<=", "2025-01-31 10:20", "[2025-01-31 10:20:00]"},
		{"sold_at", "<=", "9999-12-31", "[9999-12-31 23:59:59]"},
		{"sold_at", "=", "last-7-days-with-current", "[2025-12-26 2026-01-02]"},
		{"day", "=", "last-1-month", "[2025-12-01 2025-12-31]"},
		{"day", "=", "today", "[2026-01-01]"},
		{"sold_at", "=", "yesterday", "[2025-12-31 2026-01-01]"},
		{"sold_at", ">=", "last-1-month", "[2025-12-01]"},
		{"sold_at", "<", "last-1-month", "[2025-12-01]"},
		{"sold_at", "<=", "last-1-month", "[2026-01-01]"},
		{"sold_at", ">", "last-1-month", "[2026-01-01]"},
		{"day", "between", []any{"last-1-month", "this-month"}, "[2025-12-01 2026-01-31]"},
		{"day", "between", []any{"2025-01-01", "yesterday"}, "[2025-01-01 2025-12-31]"},
		{"day", "in", []any{"today", "2025-01-01"}, "[2026-01-01 2025-01-01]"},
		{"day", "in", []any{"last-1-month"}, "Op 'in' on 'day' takes days, and 'last-1-month' is a period."},
		// On a Monday it would be one day, and it is refused all the same.
		{"day", "!=", "week-to-date", "Op '!=' on 'day' takes days, and 'week-to-date' is a period."},
		{"day", "=", "last-0-days", "Value for 'day' must be an ISO date (YYYY-MM-DD[ HH:MM[:SS]])."},
		{"country", "=", "today", "[today]"},
		{"total", "=", "today", "Value for 'total' must be numeric."},
		{"revenue", "=", "today", "Value for 'revenue' must be numeric."},
		{"day", "=", "2025-02-30", "Value for 'day' is not a valid calendar date."},
		{"day", "=", "2025-01-31 25:00", "Value for 'day' must be an ISO date (YYYY-MM-DD[ HH:MM[:SS]])."},
		{"day", "=", int64(20250131), "Value for 'day' must be an ISO date string."},
		{"statsu", "=", "x", "Filter references unknown field 'statsu'."},
		{"revenue", "contains", "1", "Op 'contains' cannot apply to metric 'revenue' (numeric ops only)."},
		{"revenue", ">", "x", "Value for 'revenue' must be numeric."},
	} {
		question := Question{Metrics: []string{"orders"}, Filters: []model.Filter{{Field: test.field, Op: test.op, Value: test.value}}}
		query, err := Build(Shop(t), question, MySQL, Options{MaxRows: 10, Rows: EveryRow, Now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
		var got string
		if err == nil {
			got = fmt.Sprint(query.Args)
		} else {
			got = refusal(t, err).Message
		}
		if got != test.want {
			t.Errorf("%s %s %v: got %s, want %s", test.field, test.op, test.value, got, test.want)
		}
	}
}

func TestBracketIsNotAWildcardInSQLServer(t *testing.T) {
	question := Question{Metrics: []string{"orders"}, Filters: []model.Filter{{Field: "status", Op: "contains", Value: "[a-z]"}}}
	query, err := Build(Shop(t), question, SQLServer, Options{MaxRows: 10, Rows: EveryRow})
	if err != nil {
		t.Fatal(err)
	}
	if want := `%\[a-z]%`; query.Args[0] != want || !strings.Contains(query.SQL, `like ? escape '\'`) {
		t.Errorf("got %s %v", query.SQL, query.Args)
	}
}

func TestNumbersThatPostgresWouldNotCompare(t *testing.T) {
	for value, want := range map[any]string{
		int64(5):          `("o"."total" = ?)`,
		int64(9999999999): `("o"."total" = cast(? as bigint))`,
		10.5:              `("o"."total" = cast(? as numeric))`,
	} {
		w := &writer{options: Options{Rows: EveryRow}, dialect: dialects[PostgreSQL], model: Shop(t), resolved: map[string]operand{}}
		got, err := w.where(model.Filter{Field: "total", Op: "=", Value: value})
		if err != nil || got.sql != want {
			t.Errorf("%v: got %s, %v", value, got.sql, err)
		}
	}
}

func TestRefusedQuestions(t *testing.T) {
	repeat := func(item string, times int) string { return strings.Repeat(item+",", times-1) + item }
	for question, want := range map[string]string{
		`null`:                   "Query must have at least one dimension or metric.",
		`{"dimensions":"total"}`: `"dimensions" must be a list.`,
		`{"dimensions":[1]}`:     "dimensions[0] must be a field name or {field, bucket?, step?}.",
		`{"dimensions":[` + repeat(`"day"`, 21) + `]}`:                  "Too many dimensions (max 20).",
		`{"metrics":"orders"}`:                                          `"metrics" must be a list.`,
		`{"metrics":[1]}`:                                               "metrics[0] must be a metric name string.",
		`{"metrics":["orders"],"filters":[1]}`:                          "filters[0] must be an object.",
		`{"metrics":["orders"],"filters":{"field":"a"}}`:                `"filters" must be a list.`,
		`{"metrics":["orders"],"orderBy":1}`:                            `"orderBy" must be a list.`,
		`{"metrics":["orders"],"orderBy":[{}]}`:                         "orderBy entries must be {ref, dir?}.",
		`{"metrics":["orders"],"limit":1.5}`:                            `"limit" must be a whole number.`,
		`{"dimensions":["orders"]}`:                                     `'orders' is a metric; list it under "metrics", not "dimensions".`,
		`{"dimensions":["totl"]}`:                                       "Unknown field 'totl'.",
		`{"metrics":["total"]}`:                                         "'total' is a field; use it as a dimension or define a metric over it.",
		`{"metrics":["ordres"]}`:                                        "Unknown metric 'ordres'.",
		`{"dimensions":[{"field":"day","bucket":"era"}]}`:               "Unknown bucket 'era' (use: hour, day, week, month, quarter, year, hour-of-day, day-of-week, month-of-year, range).",
		`{"dimensions":[{"field":"day","bucket":1}]}`:                   "Unknown bucket '1' (use: hour, day, week, month, quarter, year, hour-of-day, day-of-week, month-of-year, range).",
		`{"dimensions":[{"field":"total","bucket":"day"}]}`:             "Bucket requires a date field ('total' is number).",
		`{"dimensions":[{"field":"day","bucket":"hour"}]}`:              "'day' is a date without a time, so it has no hours.",
		`{"dimensions":[{"field":"day","bucket":"range","step":7}]}`:    "Ranges require a number field ('day' is date).",
		`{"dimensions":[{"field":"total","bucket":"range"}]}`:           "The ranges of 'total' need a step here, such as 10.",
		`{"dimensions":[{"field":"total","bucket":"range","step":-1}]}`: "dimensions[0] must be a field name or {field, bucket?, step?}.",
		`{"dimensions":[{"field":"day","bucket":"month","step":2}]}`:    "dimensions[0] must be a field name or {field, bucket?, step?}.",
		`{"metrics":["orders"],"orderBy":[{"ref":"day"}]}`:              "orderBy ref 'day' must be one of the queried dimensions or metrics.",
		`{"metrics":["orders"],"orderBy":[{"ref":"dya"}]}`:              "Unknown orderBy ref 'dya'.",
	} {
		value, err := ordered.Decode([]byte(question))
		if err != nil {
			t.Fatal(err)
		}
		q, err := ParseQuestion(value)
		if err == nil {
			_, err = Build(Shop(t), q, MySQL, Options{MaxRows: 10, Rows: EveryRow})
		}
		if got := refusal(t, err).Message; got != want {
			t.Errorf("%s: got %s, want %s", question, got, want)
		}
	}
}

func TestLimit(t *testing.T) {
	for question, want := range map[string]int{
		`{"metrics":["orders"]}`:              10,
		`{"metrics":["orders"],"limit":"7"}`:  7,
		`{"metrics":["orders"],"limit":-3}`:   1,
		`{"metrics":["orders"],"limit":5000}`: 10,
	} {
		query, err := Build(Shop(t), ParseText(t, question), MySQL, Options{MaxRows: 10, Rows: EveryRow})
		if err != nil {
			t.Fatal(err)
		}
		if query.Limit != want || !strings.HasSuffix(query.SQL, fmt.Sprintf(" limit %d", want+1)) {
			t.Errorf("%s: got %d, %s", question, query.Limit, query.SQL)
		}
	}
}

func TestCalculatedFieldsThatCannotBeWritten(t *testing.T) {
	double := func(d *model.Definition) {
		WithField("c0", model.Number, strings.Repeat("total + ", 90)+"total")(d)
		WithField("c1", model.Number, strings.Repeat("c0 + ", 90)+"c0")(d)
	}
	for _, test := range []struct {
		change func(*model.Definition)
		field  string
		want   string
	}{
		{double, "c1", "Field 'c1' is too large once the fields it refers to are written out."},
		// Each % repeats what is before it: without a limit this never ends.
		{WithField("a", model.Number, strings.Repeat("total % ", 60)+"1"), "a", "Field 'a' is too large once the fields it refers to are written out."},
	} {
		_, err := Build(Shop(t, test.change), Question{Dimensions: []Dimension{{Field: test.field}}}, SQLite, Options{MaxRows: 10, Rows: EveryRow})
		if got := refusal(t, err).Message; got != test.want {
			t.Errorf("%s: got %s, want %s", test.field, got, test.want)
		}
	}
}

func TestMistakesOfTheServer(t *testing.T) {
	day := Question{Dimensions: []Dimension{{Field: "sold_at", Bucket: "day"}}}
	overSQL, err := Prepare(model.Definition{Base: "sql", SQL: "select 1 as total", Fields: []model.Field{
		{Name: "total", Type: model.Number, Column: "total"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	total := Question{Dimensions: []Dimension{{Field: "total"}}}
	scope := &RowScope{}
	for name, err := range map[string]error{
		"engine":  second(Build(Shop(t), day, "db2", Options{Rows: EveryRow})),
		"zone":    second(Build(Shop(t), day, MySQL, Options{Rows: EveryRow, Timezone: "Mars/Base') --"})),
		"windows": second(Build(Shop(t), day, SQLServer, Options{Rows: EveryRow, Timezone: "Antarctica/Troll"})),
		"no now": second(Build(Shop(t), Question{Metrics: []string{"orders"}, Filters: []model.Filter{
			{Field: "day", Op: "=", Value: "today"}}}, MySQL, Options{Rows: EveryRow})),
		"scope":    second(Build(overSQL, total, MySQL, Options{Rows: scope})),
		"unlisted": second(Preview(scope, "orders", MySQL, 5)),
		"profile":  second(Profile(scope, "orders", MySQL, nil, 5)),
		"labels":   second(Labels(scope, "orders", MySQL, "id", "name", nil)),
		"preview":  second(Preview(scope, "orders", "db2", 5)),
	} {
		if err == nil {
			t.Errorf("%s: it was accepted", name)
		}
	}

	open, err := NewRowScope([]TableRows{{Name: "orders", All: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Profile(open, "orders", MySQL, []ProfileColumn{{Name: "a b"}}, 5); err == nil {
		t.Error("a column that is not a name was profiled")
	}
	if _, err := Labels(open, "orders", MySQL, "a b", "name", nil); err == nil {
		t.Error("a column that is not a name was read")
	}
}

// Whoever forgets the scope must not get the rows of everybody, nor an answer that
// looks like a mistake of the client.
func TestAForgottenRowScopeIsAMistakeOfTheServer(t *testing.T) {
	for name, err := range map[string]error{
		"build":   second(Build(Shop(t), Question{Metrics: []string{"orders"}}, MySQL, Options{MaxRows: 10})),
		"preview": second(Preview(nil, "orders", MySQL, 5)),
		"profile": second(Profile(nil, "orders", MySQL, nil, 5)),
		"labels":  second(Labels(nil, "orders", MySQL, "id", "name", nil)),
	} {
		if !errors.Is(err, errNoScope) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if query, err := Preview(EveryRow, "shop.orders", MySQL, 5); err != nil || query.SQL != "select * from `shop`.`orders` limit 6" {
		t.Errorf("got %v, %v", query, err)
	}
}

func second(_ *Query, err error) error { return err }

func TestRowScopes(t *testing.T) {
	scope, err := NewRowScope([]TableRows{{Name: "orders", Column: "seller", Values: []any{"b", int64(1), "1", "b", true, 1.5}}})
	if err != nil {
		t.Fatal(err)
	}
	query, err := Preview(scope, "orders", SQLite, 5)
	if err != nil {
		t.Fatal(err)
	}
	if want := []any{true, 1.5, int64(1), "1", "b"}; !reflect.DeepEqual(query.Args, want) {
		t.Errorf("got %#v", query.Args)
	}

	for name, tables := range map[string][]TableRows{
		"table":        {{Name: "or ders", All: true}},
		"schema":       {{Schema: "a.b", Name: "orders", All: true}},
		"column":       {{Name: "orders", Column: "1 = 1 or x"}},
		"no column":    {{Name: "orders"}},
		"twice":        {{Name: "orders", All: true}, {Name: "orders", Column: "id"}},
		"both":         {{Name: "orders", All: true, Column: "id"}},
		"type":         {{Name: "orders", Column: "id", Values: []any{nil}}},
		"not a number": {{Name: "orders", Column: "id", Values: []any{math.NaN()}}},
		"long":         {{Name: "orders", Column: "id", Values: []any{strings.Repeat("x", 4097)}}},
		"values":       {{Name: "orders", Column: "id", Values: make([]any, 1001)}},
		"tables":       make([]TableRows, 257),
	} {
		if _, err := NewRowScope(tables); err == nil {
			t.Errorf("%s: it was accepted", name)
		}
	}
}

func TestParams(t *testing.T) {
	for _, test := range []struct {
		param model.Param
		sent  any
		want  any // or the error
	}{
		{model.Param{Type: model.String}, "BR", "BR"},
		{model.Param{Type: model.String}, int64(5), "5"},
		{model.Param{Type: model.String}, 1.5, "1.5"},
		{model.Param{Type: model.String}, true, "1"},
		{model.Param{Type: model.String}, false, "0"},
		{model.Param{Type: model.String}, "", nil},
		{model.Param{Type: model.String}, []any{"a"}, `Param "p" must be a scalar value.`},
		{model.Param{Type: model.Number}, "1.5", 1.5},
		{model.Param{Type: model.Number}, "x", `Param "p" must be a number.`},
		{model.Param{Type: model.Date}, " 2025-01-31 ", "2025-01-31"},
		{model.Param{Type: model.Date}, "2025-01-31T10:20", "2025-01-31 10:20:00"},
		{model.Param{Type: model.Date}, "2025-02-30", `Param "p" must be an ISO date (YYYY-MM-DD).`},
		{model.Param{Type: model.Date}, int64(1), `Param "p" must be an ISO date (YYYY-MM-DD).`},
		{model.Param{Type: model.Date}, "last-1-month", "2025-02-01"},
		{model.Param{Type: model.Date}, "yesterday", "2025-03-30"},
		{model.Param{Type: model.String}, "yesterday", "yesterday"},
		{model.Param{Type: model.String, Required: true}, "", `Param "p" is required.`},
		{model.Param{Type: model.String, Required: true, Default: "BR"}, nil, `Param "p" is required.`},
	} {
		test.param.Name = "p"
		m := &Model{definition: model.Definition{Params: []model.Param{test.param}}}
		values, err := ResolveParams(m, map[string]any{"p": test.sent, "other": "ignored"}, period.Day{Time: time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC)})
		got := values["p"]
		if err != nil {
			got = refusal(t, err).Message
		}
		if got != test.want || len(values) > 1 {
			t.Errorf("%+v, %v: got %v, want %v", test.param, test.sent, values, test.want)
		}
	}
}

func TestARangeFillsTwoNames(t *testing.T) {
	const wrong = `Param "p" must be a period, or two dates as in 2026-01-01..2026-01-31.`
	for _, test := range []struct {
		sent     any
		required bool
		want     string
	}{
		{"last-1-month", false, "2025-02-01 2025-02-28"},
		{"2025-01-01..yesterday", false, "2025-01-01 2025-03-30"},
		{"2025-01-01..", false, "2025-01-01 <nil>"},
		{"..2025-01-01", false, "<nil> 2025-01-01"},
		{"..", false, "<nil> <nil>"},
		{nil, false, "<nil> <nil>"},
		{"", false, "<nil> <nil>"},
		{"2025-01-01..", true, `Param "p" is required.`},
		{nil, true, `Param "p" is required.`},
		{"2025-01-01", false, wrong},
		{"2025-01-01..x", false, wrong},
		{"2025-02-30..", false, wrong},
		{"a..b..c", false, wrong},
		{int64(7), false, wrong},
	} {
		m := &Model{definition: model.Definition{Params: []model.Param{{Name: "p", Type: model.DateRange, Required: test.required}}}}
		values, err := ResolveParams(m, map[string]any{"p": test.sent}, period.Day{Time: time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC)})
		got := fmt.Sprint(values["p_from"], " ", values["p_to"])
		if err != nil {
			got = refusal(t, err).Message
		}
		if got != test.want {
			t.Errorf("%v: got %s, want %s", test.sent, got, test.want)
		}
	}
}

func refusal(t *testing.T, err error) *failure.Error {
	t.Helper()
	var refused *failure.Error
	if !errors.As(err, &refused) {
		t.Fatalf("got the error %v, want one for the client", err)
	}

	return refused
}

func TestTheKeyOfAScopeTellsItsRowsApart(t *testing.T) {
	seen := map[string]int{"every": -1}
	for i, tables := range [][]TableRows{
		{},
		{{Name: "orders", All: true}},
		{{Name: "orders", Column: "seller"}},
		{{Name: "orders", Column: "seller", Values: []any{int64(1)}}},
		{{Name: "orders", Column: "seller", Values: []any{"1"}}},
		{{Name: "orders", Column: "seller", Values: []any{true}}},
		{{Name: "orders", Column: "buyer", Values: []any{"1"}}},
		{{Schema: "shop", Name: "orders", All: true}},
		{{Name: "orders", All: true}, {Name: "people", All: true}},
	} {
		scope, err := NewRowScope(tables)
		if err != nil {
			t.Fatal(err)
		}
		key, err := scope.Key()
		if other, repeated := seen[key]; err != nil || repeated {
			t.Errorf("%d has the key of %d: %s, %v", i, other, key, err)
		}
		seen[key] = i
	}
	one, _ := NewRowScope([]TableRows{{Name: "a", All: true}, {Name: "b", Column: "c", Values: []any{"x", "y"}}})
	two, _ := NewRowScope([]TableRows{{Name: "b", Column: "c", Values: []any{"y", "x", "y"}}, {Name: "a", All: true}})
	first, _ := one.Key()
	if second, _ := two.Key(); first != second {
		t.Errorf("%s and %s", first, second)
	}
}
