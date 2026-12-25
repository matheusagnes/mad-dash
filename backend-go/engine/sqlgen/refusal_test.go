package sqlgen

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/phpjson"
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
		{"day", "=", "2025-02-30", "Value for 'day' is not a valid calendar date."},
		{"day", "=", "2025-01-31 25:00", "Value for 'day' must be an ISO date (YYYY-MM-DD[ HH:MM[:SS]])."},
		{"day", "=", int64(20250131), "Value for 'day' must be an ISO date string."},
		{"statsu", "=", "x", "Filter references unknown field 'statsu'."},
		{"revenue", "contains", "1", "Op 'contains' cannot apply to metric 'revenue' (numeric ops only)."},
		{"revenue", ">", "x", "Value for 'revenue' must be numeric."},
	} {
		question := Question{Metrics: []string{"orders"}, Filters: []model.Filter{{Field: test.field, Op: test.op, Value: test.value}}}
		query, err := Build(Shop(t), question, MySQL, Options{MaxRows: 10, Rows: EveryRow})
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
		w := &writer{dialect: dialects[PostgreSQL], model: Shop(t), resolved: map[string]operand{}}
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
		`{"dimensions":[1]}`:     "dimensions[0] must be a field name or {field, bucket?}.",
		`{"dimensions":[` + repeat(`"day"`, 21) + `]}`:      "Too many dimensions (max 20).",
		`{"metrics":"orders"}`:                              `"metrics" must be a list.`,
		`{"metrics":[1]}`:                                   "metrics[0] must be a metric name string.",
		`{"metrics":["orders"],"filters":[1]}`:              "filters[0] must be an object.",
		`{"metrics":["orders"],"filters":{"field":"a"}}`:    `"filters" must be a list.`,
		`{"metrics":["orders"],"orderBy":1}`:                `"orderBy" must be a list.`,
		`{"metrics":["orders"],"orderBy":[{}]}`:             "orderBy entries must be {ref, dir?}.",
		`{"metrics":["orders"],"limit":1.5}`:                `"limit" must be a whole number.`,
		`{"dimensions":["orders"]}`:                         `'orders' is a metric; list it under "metrics", not "dimensions".`,
		`{"dimensions":["totl"]}`:                           "Unknown field 'totl'.",
		`{"metrics":["total"]}`:                             "'total' is a field; use it as a dimension or define a metric over it.",
		`{"metrics":["ordres"]}`:                            "Unknown metric 'ordres'.",
		`{"dimensions":[{"field":"day","bucket":"era"}]}`:   "Unknown bucket 'era' (use: day, week, month, quarter, year).",
		`{"dimensions":[{"field":"day","bucket":1}]}`:       "Unknown bucket '1' (use: day, week, month, quarter, year).",
		`{"dimensions":[{"field":"total","bucket":"day"}]}`: "Bucket requires a date field ('total' is number).",
		`{"metrics":["orders"],"orderBy":[{"ref":"day"}]}`:  "orderBy ref 'day' must be one of the queried dimensions or metrics.",
		`{"metrics":["orders"],"orderBy":[{"ref":"dya"}]}`:  "Unknown orderBy ref 'dya'.",
	} {
		value, err := phpjson.Decode([]byte(question))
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
	chain := func(d *model.Definition) {
		WithField("c0", model.Number, "total")(d)
		for i := range 6 {
			WithField(fmt.Sprintf("c%d", i+1), model.Number, fmt.Sprintf("c%d", i))(d)
		}
	}
	for _, test := range []struct {
		change func(*model.Definition)
		field  string
		want   string
	}{
		{WithField("a", model.Number, "a + 1"), "a", "Field 'a': circular or too deeply nested calculated-field reference."},
		{chain, "c6", "Field 'c1': circular or too deeply nested calculated-field reference."},
		{double, "c1", "Field 'c1' is too large once the fields it refers to are written out."},
		{WithField("a", model.Number, "totl"), "a", "Unknown field 'totl'."},
		// Each % repeats what is before it: without a limit this never ends.
		{WithField("a", model.Number, strings.Repeat("totl % ", 60)+"1"), "a", "Unknown field 'totl'."},
		{WithField("a", model.Number, strings.Repeat("total % ", 60)+"1"), "a", "Field 'a' is too large once the fields it refers to are written out."},
	} {
		_, err := Build(Shop(t, test.change), Question{Dimensions: []Dimension{{Field: test.field}}}, SQLite, Options{MaxRows: 10, Rows: EveryRow})
		if got := refusal(t, err).Message; got != test.want {
			t.Errorf("%s: got %s, want %s", test.field, got, test.want)
		}
	}
}

func TestModelsThatCannotBeRead(t *testing.T) {
	for want, change := range map[string]func(*model.Definition){
		`"o\"; drop" is not a name`:                   func(d *model.Definition) { d.Tables[0].Alias = `o"; drop` },
		`"public x" is not a name`:                    func(d *model.Definition) { d.Tables[0].Schema = "public x" },
		`"i d" is not a name`:                         func(d *model.Definition) { d.Joins[0].On[0].Left = "i d" },
		`"to tal" is not a name`:                      func(d *model.Definition) { d.Fields[0].Column = "to tal" },
		`"a b" is not a name`:                         func(d *model.Definition) { d.Fields[0].Name = "a b" },
		`"m n" is not a name`:                         func(d *model.Definition) { d.Metrics[0].Name = "m n" },
		"table alias 'o' is repeated":                 func(d *model.Definition) { d.Tables[1].Alias = "o" },
		"primary table 'x' does not exist":            func(d *model.Definition) { d.Primary = "x" },
		"the join of 'o' and 'x' needs two tables":    func(d *model.Definition) { d.Joins[0].Right = "x" },
		"unknown join type 'cross'":                   func(d *model.Definition) { d.Joins[0].Type = "cross" },
		"the join of 'o' and 'c' has no columns":      func(d *model.Definition) { d.Joins[0].On = nil },
		"the joins must connect every table to 'o'":   func(d *model.Definition) { d.Joins = d.Joins[1:] },
		"field 'rate' is repeated":                    func(d *model.Definition) { d.Fields[0].Name = "rate" },
		"field 'total' has the unknown type 'money'":  func(d *model.Definition) { d.Fields[0].Type = "money" },
		"field 'total' is of the unknown table 'x'":   func(d *model.Definition) { d.Fields[0].Table = "x" },
		"the name of metric 'total' is repeated":      func(d *model.Definition) { d.Metrics[0].Name = "total" },
		"has the unknown aggregation 'median'":        func(d *model.Definition) { d.Metrics[1].Agg = "median" },
		"metric 'revenue' can only count all rows":    func(d *model.Definition) { d.Metrics[1].Field = model.AllRows },
		"metric 'revenue' is over the unknown field ": func(d *model.Definition) { d.Metrics[1].Field = "x" },
	} {
		definition := Shop(t).definition
		change(&definition)
		_, err := Prepare(definition)
		if got := refusal(t, err).Message; !strings.Contains(got, want) {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	definition := Shop(t).definition
	WithField("bad", model.Number, "1 +")(&definition)
	if _, err := Prepare(definition); refusal(t, err).Code != failure.InvalidExpression {
		t.Errorf("got %v", err)
	}
}

// A cycle of joins would have two ways to the same table, with different numbers.
func TestJoinsInACycle(t *testing.T) {
	definition := Shop(t).definition
	definition.Joins = append(definition.Joins, model.Join{
		Left: "c", Right: "i", Type: model.LeftJoin, On: []model.Pair{{Left: "id", Right: "id"}},
	})
	if _, err := Prepare(definition); err == nil {
		t.Error("the cycle was accepted")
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
		"engine":   second(Build(Shop(t), day, "oracle", Options{Rows: EveryRow})),
		"zone":     second(Build(Shop(t), day, MySQL, Options{Rows: EveryRow, Timezone: "Mars/Base') --"})),
		"windows":  second(Build(Shop(t), day, SQLServer, Options{Rows: EveryRow, Timezone: "Antarctica/Troll"})),
		"no bind":  second(Build(overSQL, total, MySQL, Options{Rows: EveryRow})),
		"scope":    second(Build(overSQL, total, MySQL, Options{Rows: scope})),
		"unlisted": second(Preview(scope, "orders", MySQL, 5)),
		"profile":  second(Profile(scope, "orders", MySQL, nil, 5)),
		"labels":   second(Labels(scope, "orders", MySQL, "id", "name", nil)),
		"preview":  second(Preview(scope, "orders", "oracle", 5)),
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
		{model.Param{Type: model.String, Required: true}, "", `Param "p" is required.`},
		{model.Param{Type: model.String, Required: true, Default: "BR"}, nil, `Param "p" is required.`},
	} {
		test.param.Name = "p"
		m := &Model{definition: model.Definition{Params: []model.Param{test.param}}}
		values, err := ResolveParams(m, map[string]any{"p": test.sent, "other": "ignored"})
		got := values["p"]
		if err != nil {
			got = refusal(t, err).Message
		}
		if got != test.want || len(values) > 1 {
			t.Errorf("%+v, %v: got %v, want %v", test.param, test.sent, values, test.want)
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
