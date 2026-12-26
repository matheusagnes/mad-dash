package rollup_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
	"app/engine/rollup"
	"app/engine/sqlgen"
)

func decode(t testing.TB, text string) any {
	t.Helper()
	value, err := ordered.Decode([]byte(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}

	return value
}

func define(t testing.TB, text string) rollup.Definition {
	t.Helper()
	definition, err := rollup.Parse(decode(t, text))
	if err != nil {
		t.Fatal(err)
	}

	return definition
}

func ask(t testing.TB, text string) sqlgen.Question {
	t.Helper()
	question, err := sqlgen.ParseQuestion(decode(t, text))
	if err != nil {
		t.Fatal(err)
	}

	return question
}

// shop has orders, their customer and their items.
func shop(t testing.TB, change ...func(*model.Definition)) rollup.Source {
	t.Helper()
	var definition model.Definition
	if err := json.Unmarshal([]byte(`{
		"primary": "o",
		"tables": [{"alias": "o", "name": "orders", "key": ["id"]}, {"alias": "c", "name": "customers", "key": ["id"]},
			{"alias": "i", "name": "items", "key": ["id"]}],
		"joins": [{"left": "o", "right": "c", "type": "left", "cardinality": "one", "on": [{"left": "customer_id", "right": "id"}]},
			{"left": "o", "right": "i", "type": "left", "cardinality": "many", "on": [{"left": "id", "right": "order_id"}]}],
		"fields": [
			{"name": "status", "label": "Status", "type": "string", "table": "o", "column": "status_code"},
			{"name": "total", "label": "Total", "type": "number", "table": "o", "column": "total"},
			{"name": "paid", "label": "Paid", "type": "boolean", "table": "o", "column": "paid"},
			{"name": "order_date", "label": "Date", "type": "date", "table": "o", "column": "order_date"},
			{"name": "due", "label": "Due", "type": "date", "table": "o", "column": "due"},
			{"name": "sold_at", "label": "Sold at", "type": "datetime", "table": "o", "column": "sold_at"},
			{"name": "country", "label": "Country", "type": "string", "table": "c", "column": "country"},
			{"name": "product", "label": "Product", "type": "string", "table": "i", "column": "product"},
			{"name": "qty", "label": "Quantity", "type": "number", "table": "i", "column": "qty"}],
		"segments": [{"name": "brazil", "label": "Brazil", "filter": [{"field": "country", "op": "=", "value": "BR"}]},
			{"name": "late", "label": "Late", "filter": [{"field": "paid", "op": "=", "value": false}]}],
		"metrics": [
			{"name": "revenue", "label": "Revenue", "agg": "sum", "field": "total", "filter": []},
			{"name": "orders", "label": "Orders", "agg": "count", "field": "*", "filter": []},
			{"name": "late_orders", "label": "Late", "agg": "count", "field": "*", "filter": [{"segment": "late"}]},
			{"name": "ticket", "label": "Ticket", "agg": "avg", "field": "total", "filter": []},
			{"name": "first_sale", "label": "First sale", "agg": "min", "field": "order_date", "filter": []},
			{"name": "last_sold", "label": "Last sold", "agg": "max", "field": "sold_at", "filter": []},
			{"name": "last_status", "label": "Last status", "agg": "max", "field": "status", "filter": []},
			{"name": "buyers", "label": "Buyers", "agg": "countDistinct", "field": "country", "filter": []},
			{"name": "sold", "label": "Sold", "agg": "sum", "field": "qty", "filter": []},
			{"name": "recent", "label": "Recent", "agg": "count", "field": "*", "filter": [{"field": "sold_at", "op": "=", "value": "last-7-days-with-current"}]}]
	}`), &definition); err != nil {
		t.Fatal(err)
	}
	for _, change := range change {
		change(&definition)
	}
	m, err := sqlgen.Prepare(definition)
	if err != nil {
		t.Fatal(err)
	}

	return rollup.Source{Model: m, Connection: "7", Engine: sqlgen.SQLite, Timezone: "America/Sao_Paulo"}
}

func over(s rollup.Source) sqlgen.Options {
	return sqlgen.Options{MaxRows: 100, Rows: sqlgen.EveryRow, Timezone: s.Timezone, Now: time.Unix(1e9, 0)}
}

type asker interface {
	Fingerprint() string
	Ask(rollup.Stored, sqlgen.Question, sqlgen.Options) (*sqlgen.Query, rollup.Reason, error)
}

func reason(t testing.TB, source rollup.Source, table asker, question string) rollup.Reason {
	t.Helper()
	answer, reason, err := table.Ask(rollup.Stored{Table: "mat_1", Fingerprint: table.Fingerprint()}, ask(t, question), over(source))
	if err != nil {
		t.Fatalf("%s: %v", question, err)
	}
	if (answer == nil) != (reason != "") {
		t.Fatalf("%s: an answer and a reason, or none of them", question)
	}

	return reason
}

func newRollup(t testing.TB, source rollup.Source, definition string) *rollup.Rollup {
	t.Helper()
	r, err := rollup.New(source, define(t, definition))
	if err != nil {
		t.Fatalf("%s: %v", definition, err)
	}

	return r
}

func newCopy(t testing.TB, source rollup.Source) *rollup.Copy {
	t.Helper()
	c, err := rollup.NewCopy(source)
	if err != nil {
		t.Fatal(err)
	}

	return c
}

const stored = `{"dimensions": ["status", "country", "due"], "timeDimension": {"field": "order_date", "grain": "day"},
	"metrics": ["revenue", "orders", "ticket", "first_sale"]}`

func TestWhichQuestionsARollupAnswers(t *testing.T) {
	source := shop(t)
	for _, test := range []struct {
		definition, question string
		want                 rollup.Reason
	}{
		{stored, `{"dimensions": ["country"], "metrics": ["revenue"]}`, ""},
		{stored, `{"metrics": ["revenue"]}`, ""},
		{stored, `{"dimensions": ["country"]}`, ""},
		{stored, `{"dimensions": ["product"], "metrics": ["revenue"]}`, rollup.DimensionMissing},
		{stored, `{"dimensions": [{"field": "sold_at", "bucket": "day"}], "metrics": ["revenue"]}`, rollup.DimensionMissing},
		{stored, `{"dimensions": [{"field": "due", "bucket": "month"}], "metrics": ["revenue"]}`, rollup.BucketOnPlainDimension},
		// By day, a date is stored as it is.
		{stored, `{"dimensions": ["order_date"], "metrics": ["revenue"]}`, ""},
		{`{"timeDimension": {"field": "order_date", "grain": "month"}, "metrics": ["revenue"]}`,
			`{"dimensions": ["order_date"], "metrics": ["revenue"]}`, rollup.TimeDimensionRaw},
		{`{"timeDimension": {"field": "sold_at", "grain": "day"}, "metrics": ["revenue"]}`,
			`{"dimensions": ["sold_at"], "metrics": ["revenue"]}`, rollup.TimeDimensionRaw},

		{stored, `{"metrics": ["orders", "ticket", "first_sale"]}`, ""},
		{stored, `{"metrics": ["last_sold"]}`, rollup.MetricMissing},
		{stored, `{"metrics": ["buyers"]}`, rollup.MetricNotAdditive},
		// Without its count, the sum of an average is no use.
		{`{"dimensions": ["country"], "metrics": ["revenue"]}`, `{"metrics": ["ticket"]}`, rollup.MetricMissing},
		{`{"dimensions": ["country"], "metrics": ["ticket"]}`, `{"metrics": ["revenue"]}`, ""},

		{stored, `{"metrics": ["revenue"], "filters": [{"field": "country", "op": "=", "value": "BR"}]}`, ""},
		{stored, `{"metrics": ["revenue"], "filters": [{"field": "paid", "op": "=", "value": true}]}`, rollup.FilterNotCovered},
		{stored, `{"metrics": ["revenue"], "filters": [{"segment": "brazil"}]}`, ""},
		{stored, `{"metrics": ["revenue"], "filters": [{"segment": "late"}]}`, rollup.FilterNotCovered},
		{`{"dimensions": ["country"], "metrics": ["revenue"], "filters": [{"segment": "late"}]}`,
			`{"metrics": ["revenue"], "filters": [{"field": "paid", "op": "=", "value": false}]}`, ""},
		{stored, `{"metrics": ["revenue"], "filters": [{"field": "revenue", "op": ">", "value": 10}]}`, rollup.MetricFilter},
		{`{"dimensions": ["country"], "metrics": ["revenue"], "filters": [{"field": "paid", "op": "=", "value": true}]}`,
			`{"metrics": ["revenue"], "filters": [{"field": "paid", "op": "=", "value": true}, {"field": "paid", "op": "=", "value": true}]}`, ""},
		{`{"dimensions": ["country"], "metrics": ["revenue"], "filters": [{"field": "paid", "op": "=", "value": true}]}`,
			`{"metrics": ["revenue"]}`, rollup.RollupFilterNotApplied},
		{`{"dimensions": ["country"], "metrics": ["revenue"], "filters": [{"field": "paid", "op": "=", "value": true}]}`,
			`{"metrics": ["revenue"], "filters": [{"field": "paid", "op": "=", "value": false}]}`, rollup.FilterNotCovered},

		{stored, `{"dimensions": ["country"], "metrics": ["revenue"], "orderBy": [{"ref": "revenue", "dir": "desc"}, {"ref": "country"}]}`, ""},
		{stored, `{"dimensions": ["country"], "metrics": ["ticket"], "orderBy": [{"ref": "ticket"}]}`, ""},
		{stored, `{"dimensions": ["country"], "metrics": ["ticket"], "orderBy": [{"ref": "country"}]}`, ""},
	} {
		if got := reason(t, source, newRollup(t, source, test.definition), test.question); got != test.want {
			t.Errorf("%s\n%s\ngot %q, want %q", test.definition, test.question, got, test.want)
		}
	}
}

// A metric with an expression is answered from what it is made of, unless the last decimal
// of a sum could change it.
func TestMetricsMadeOfOthers(t *testing.T) {
	source := shop(t, withoutItems, func(d *model.Definition) {
		for name, expression := range map[string]string{
			"ratio": "revenue / orders", "share": "orders / total(orders)", "_s0": "revenue * 2 - revenue", "per_buyer": "revenue / buyers",
			"growth": "orders / _s0", "level": "case when ratio > 1 then 1 end", "few": "case when orders <= 2 then 0 else round(orders / 3) end",
			"many": "case when orders in (1, 2) or orders % 5 = 0 then 0 else ratio end",
		} {
			d.Metrics = append(d.Metrics, model.Metric{Name: name, Label: name, Expression: expression})
		}
	})
	r, c := newRollup(t, source, `{"dimensions": ["country"], "metrics": ["ratio"]}`), newCopy(t, source)
	for question, want := range map[string][2]rollup.Reason{ // of the rollup, and of the copy
		`{"dimensions": ["country"], "metrics": ["ratio", "share", "revenue", "_s0", "many"], "orderBy": [{"ref": "share"}]}`: {},
		`{"metrics": ["per_buyer"]}`: {rollup.MetricNotAdditive, ""},
		`{"metrics": ["growth"]}`:    {rollup.MetricRounded, rollup.MetricRounded},
		`{"metrics": ["few"]}`:       {rollup.MetricRounded, rollup.MetricRounded},
		`{"metrics": ["level"]}`:     {rollup.MetricRounded, rollup.MetricRounded},
		`{"dimensions": ["country"], "filters": [{"field": "ratio", "op": ">", "value": 1}]}`: {rollup.MetricFilter, rollup.MetricFilter},
	} {
		if got := [2]rollup.Reason{reason(t, source, r, question), reason(t, source, c, question)}; got != want {
			t.Errorf("%s: got %q, want %q", question, got, want)
		}
	}
	for metric, details := range map[string]string{
		"growth":    `{"field":"metrics","reason":"metric_rounded","metric":"growth"}`,
		"level":     `{"field":"metrics","reason":"metric_rounded","metric":"level"}`,
		"per_buyer": `{"field":"metrics","reason":"metric_not_additive","metric":"buyers"}`,
	} {
		_, err := rollup.New(source, define(t, `{"dimensions": ["country"], "metrics": ["`+metric+`"]}`))
		check(t, err, failure.InvalidRollup, details)
	}
}

func TestPeriodsAreOnlyMadeOfWholeOnes(t *testing.T) {
	source := shop(t)
	for grain, buckets := range map[string]string{
		"day": "day week month quarter year", "week": "week", "month": "month quarter year", "quarter": "quarter year", "year": "year",
	} {
		r := newRollup(t, source, fmt.Sprintf(`{"timeDimension": {"field": "sold_at", "grain": %q}, "metrics": ["revenue"]}`, grain))
		for _, bucket := range strings.Fields("day week month quarter year") {
			want := rollup.BucketNotDerivable
			if slices.Contains(strings.Fields(buckets), bucket) {
				want = ""
			}
			question := fmt.Sprintf(`{"dimensions": [{"field": "sold_at", "bucket": %q}], "metrics": ["revenue"]}`, bucket)
			if got := reason(t, source, r, question); got != want {
				t.Errorf("%s from %s: got %q, want %q", bucket, grain, got, want)
			}
		}
	}
}

func TestAPeriodIsNeverCutByAFilter(t *testing.T) {
	source := shop(t)
	for grain, filters := range map[string][2][]string{ // the ones it can answer, and the ones it cannot
		"month": {
			{`">=", "value": "2026-03-01"`, `">=", "value": "2026-03-01 00:00:00"`, `"<", "value": "2026-04-01"`,
				`"<=", "value": "2026-03-31"`, `">", "value": "2026-02-28"`, `"between", "value": ["2026-01-01", "2026-03-31"]`,
				`"=", "value": "last-1-month"`, `">=", "value": "last-3-months"`, `"<=", "value": "this-quarter"`,
				`"between", "value": ["this-year", "this-month"]`, `"is_null"`, `"is_not_null"`},
			{`">=", "value": "2026-03-15"`, `"<", "value": "2026-04-15"`, `"<=", "value": "2026-03-15"`, `"<=", "value": "2026-04-01"`,
				`"between", "value": ["2026-01-15", "2026-03-31"]`, `"between", "value": ["2026-01-01", "2026-03-30"]`,
				`">", "value": "2026-03-01"`, `"=", "value": "2026-03-01"`, `"!=", "value": "2026-03-01"`,
				`"in", "value": ["2026-03-01", "2026-04-01"]`, `"=", "value": "last-30-days-with-current"`, `">=", "value": "2026-03-01 09:00"`},
		},
		"week": {
			{`">=", "value": "2026-03-02"`, `"<=", "value": "2026-03-01"`},
			{`">=", "value": "2026-03-01"`, `">=", "value": "2026-03-03"`},
		},
		"quarter": {{`"<=", "value": "2026-06-30"`}, {`"<=", "value": "2026-05-31"`}},
		"year":    {{`"<=", "value": "2026-12-31"`}, {`"<=", "value": "2026-06-30"`}},
		"day": {
			{`"=", "value": "2026-03-15"`, `"in", "value": ["2026-03-15"]`, `"not_in", "value": ["2026-03-15"]`, `"=", "value": "last-7-days-with-current"`,
				`"between", "value": ["2026-03-15", "2026-04-02"]`},
			{`"<=", "value": "2026-03-15 12:00"`, `"in", "value": ["2026-03-15", "2026-03-16 10:00:00"]`,
				// Until midnight is not until the end of the day.
				`"<=", "value": "2026-03-15 00:00:00"`},
		},
	} {
		for _, field := range []string{"order_date", "sold_at"} {
			r := newRollup(t, source, fmt.Sprintf(`{"timeDimension": {"field": %q, "grain": %q}, "metrics": ["revenue"]}`, field, grain))
			for i, want := range []rollup.Reason{"", rollup.FilterTimeUnaligned} {
				for _, filter := range filters[i] {
					question := fmt.Sprintf(`{"metrics": ["revenue"], "filters": [{"field": %q, "op": %s}]}`, field, filter)
					if got := reason(t, source, r, question); got != want {
						t.Errorf("by %s, %s: got %q, want %q", grain, question, got, want)
					}
				}
			}
		}
	}
}

func withoutItems(d *model.Definition) {
	d.Joins, d.Tables = d.Joins[:1], d.Tables[:2]
	d.Fields = slices.DeleteFunc(d.Fields, func(f model.Field) bool { return f.Table == "i" })
	d.Metrics = slices.DeleteFunc(d.Metrics, func(m model.Metric) bool { return m.Field == "qty" })
}

func TestWhichQuestionsACopyAnswers(t *testing.T) {
	source := shop(t, withoutItems)
	c := newCopy(t, source)
	for question, want := range map[string]rollup.Reason{
		`{"dimensions": ["country", {"field": "sold_at", "bucket": "week"}], "metrics": ["revenue", "ticket", "buyers", "recent"], "orderBy": [{"ref": "ticket"}]}`: "",
		`{"dimensions": ["sold_at"]}`:                                    rollup.TimeDimensionRaw,
		`{"metrics": ["late_orders"], "filters": [{"segment": "late"}]}`: "",
		`{"metrics": ["last_sold"]}`:                                     rollup.TimeDimensionRaw,
		`{"metrics": ["orders"], "filters": [{"field": "sold_at", "op": "<=", "value": "2026-01-31"}]}`:       "",
		`{"metrics": ["orders"], "filters": [{"field": "sold_at", "op": "<=", "value": "2026-01-31 12:00"}]}`: rollup.FilterTimeUnaligned,
		`{"dimensions": ["country"], "filters": [{"field": "orders", "op": ">", "value": 3}]}`:                "",
		`{"dimensions": ["country"], "filters": [{"field": "revenue", "op": ">", "value": 3}]}`:               rollup.MetricFilter,
		`{"dimensions": ["country"], "filters": [{"field": "last_sold", "op": ">", "value": 3}]}`:             rollup.TimeDimensionRaw,
	} {
		if got := reason(t, source, c, question); got != want {
			t.Errorf("%s: got %q, want %q", question, got, want)
		}
	}
}

func TestOnlyWhoReadsEveryRowIsAnswered(t *testing.T) {
	source := shop(t)
	open := func(name string) sqlgen.TableRows { return sqlgen.TableRows{Name: name, All: true} }
	scope, err := sqlgen.NewRowScope([]sqlgen.TableRows{open("orders"), open("customers"), {Name: "items", Column: "id", Values: []any{int64(1)}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []asker{newCopy(t, source), newRollup(t, source, stored)} {
		for name, rows := range map[string]*sqlgen.RowScope{"some rows": scope, "a scope nobody gave": nil} {
			options := over(source)
			options.Rows = rows
			answer, reason, err := table.Ask(rollup.Stored{Table: "mat_1", Fingerprint: table.Fingerprint()},
				ask(t, `{"dimensions": ["status"], "metrics": ["revenue"]}`), options)
			if answer != nil || reason != rollup.RowScope || err != nil {
				t.Errorf("%T with %s: got %v, %q, %v", table, name, answer, reason, err)
			}
		}
	}
}

func TestATableIsOnlyForWhatItWasMadeFrom(t *testing.T) {
	source := shop(t, withoutItems)
	question := ask(t, `{"dimensions": ["status"], "metrics": ["orders"]}`)
	renamed := shop(t, withoutItems, func(d *model.Definition) { d.Fields[1].Column = "total_with_tax" }).Model
	for name, change := range map[string]func(*rollup.Source){
		"model":      func(s *rollup.Source) { s.Model = renamed },
		"connection": func(s *rollup.Source) { s.Connection = "8" },
		"zone":       func(s *rollup.Source) { s.Timezone = "Asia/Tokyo" },
		"no zone":    func(s *rollup.Source) { s.Timezone = "" },
	} {
		other := source
		change(&other)
		for _, pair := range [][2]asker{
			{newCopy(t, source), newCopy(t, other)}, {newRollup(t, source, stored), newRollup(t, other, stored)},
		} {
			before := rollup.Stored{Table: "mat_1", Fingerprint: pair[0].Fingerprint()}
			if _, reason, err := pair[1].Ask(before, question, over(other)); reason != rollup.DefinitionChanged || err != nil {
				t.Errorf("another %s: got %q, %v", name, reason, err)
			}
			if _, reason, err := pair[0].Ask(before, question, over(source)); reason != "" || err != nil {
				t.Errorf("the same %s: got %q, %v", name, reason, err)
			}
		}
	}

	r := newRollup(t, source, stored)
	options := over(source)
	options.Timezone = "Asia/Tokyo"
	if _, reason, _ := r.Ask(rollup.Stored{Table: "mat_1", Fingerprint: r.Fingerprint()}, question, options); reason != rollup.DefinitionChanged {
		t.Errorf("a question in another zone: got %q", reason)
	}
	if newRollup(t, source, `{"dimensions": ["status"], "metrics": ["orders"]}`).Fingerprint() == r.Fingerprint() {
		t.Error("two rollups of a model have the same fingerprint")
	}
}

func TestParametersHaveToBeTheOnesOfTheTable(t *testing.T) {
	sql := func(required bool) rollup.Source {
		source := shop(t)
		m, err := sqlgen.Prepare(model.Definition{
			Base: "sql", SQL: "select * from orders where :year is null or year = :year",
			Params: []model.Param{{Name: "year", Type: model.Number, Default: int64(2025), Required: required}},
			Fields: []model.Field{{Name: "status", Label: "Status", Type: model.String, Column: "status"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		source.Model = m

		return source
	}

	source := sql(false)
	c := newCopy(t, source)
	for _, test := range []struct {
		params map[string]any
		want   rollup.Reason
	}{{map[string]any{"year": int64(2025)}, ""}, {map[string]any{"year": int64(2024)}, rollup.Params}, {nil, rollup.Params}} {
		options := over(source)
		options.Params = test.params
		_, reason, err := c.Ask(rollup.Stored{Table: "mat_1", Fingerprint: c.Fingerprint()}, ask(t, `{"dimensions": ["status"]}`), options)
		if reason != test.want || err != nil {
			t.Errorf("%v: got %q, %v, want %q", test.params, reason, err, test.want)
		}
	}

	// What was made with the days of yesterday does not answer today.
	moving := sql(false)
	definition := moving.Model.Definition()
	definition.SQL, definition.Params = "select * from orders where day >= :since", []model.Param{{Name: "since", Type: model.Date, Default: "last-7-days"}}
	var err error
	if moving.Model, err = sqlgen.Prepare(definition); err != nil {
		t.Fatal(err)
	}
	moving.Today = period.Day{Time: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)}
	made := newCopy(t, moving).Fingerprint()
	for days, want := range []rollup.Reason{"", rollup.DefinitionChanged} {
		later, options := moving, over(moving)
		later.Today.Time = moving.Today.AddDate(0, 0, days)
		options.Params = map[string]any{"since": later.Today.AddDate(0, 0, -7).Format(time.DateOnly)}
		_, reason, err := newCopy(t, later).Ask(rollup.Stored{Table: "mat_1", Fingerprint: made}, ask(t, `{"dimensions": ["status"]}`), options)
		if reason != want || err != nil {
			t.Errorf("%d days later: got %q, %v, want %q", days, reason, err, want)
		}
	}

	// The days since an order are other ones tomorrow.
	aging := shop(t, func(d *model.Definition) {
		d.Fields = append(d.Fields, model.Field{Name: "age", Type: model.Number, Expression: "date_diff(day, today(), sold_at)"})
	})
	aging.Today = moving.Today
	made = newCopy(t, aging).Fingerprint()
	aging.Today.Time = moving.Today.AddDate(0, 0, 1)
	if newCopy(t, aging).Fingerprint() == made {
		t.Error("a copy with the age of an order serves on another day")
	}
	sundays := aging
	sundays.Today.Week = 6
	if newCopy(t, aging).Fingerprint() == newCopy(t, sundays).Fingerprint() {
		t.Error("a copy with weeks from Monday serves who begins them on Sunday")
	}

	_, err = rollup.NewCopy(sql(true))
	check(t, err, failure.CopyNeedsParams, `{"params":["year"]}`)
}

// PHP took any join for harmless, so orders without a customer were missing from a table
// that had the country, even in charts that do not show it.
func TestAJoinTheQuestionDoesNotHave(t *testing.T) {
	inner := shop(t, func(d *model.Definition) { d.Joins[0].Type = model.InnerJoin })
	byStatus := `{"dimensions": ["status"], "metrics": ["revenue"]}`
	byCountry := `{"dimensions": ["country"], "metrics": ["revenue"]}`
	for _, test := range []struct {
		name     string
		source   rollup.Source
		table    asker
		question string
		want     rollup.Reason
	}{
		{"an inner join", inner, newRollup(t, inner, stored), byStatus, rollup.RowsDiffer},
		{"an inner join it has", inner, newRollup(t, inner, stored), byCountry, ""},
		{"a left join", shop(t), newRollup(t, shop(t), stored), byStatus, ""},
		// The copy has an order as many times as it has items.
		{"many items", shop(t), newCopy(t, shop(t)), byStatus, rollup.RowsDiffer},
		{"many items it has", shop(t), newCopy(t, shop(t)), `{"dimensions": ["product"], "metrics": ["sold"]}`, ""},
		{"orders counted once", shop(t), newCopy(t, shop(t)), `{"dimensions": ["product"], "metrics": ["revenue"]}`, rollup.RowsDiffer},
		// A rollup counted each order once already.
		{"many items in a rollup", shop(t), newRollup(t, shop(t), `{"dimensions": ["status"], "metrics": ["sold", "revenue"]}`), byStatus, ""},
	} {
		if got := reason(t, test.source, test.table, test.question); got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}

func TestTextsAreComparedAsTheSourceDoes(t *testing.T) {
	const (
		group    = `{"dimensions": ["status"], "metrics": ["orders"]}`
		exact    = `{"dimensions": ["status", "country"], "metrics": ["orders"]}`
		equal    = `{"metrics": ["orders"], "filters": [{"field": "status", "op": "=", "value": "Paid"}]}`
		contains = `{"metrics": ["orders"], "filters": [{"field": "status", "op": "contains", "value": "pa"}]}`
		sorted   = `{"dimensions": ["status", "country"], "metrics": ["orders"], "orderBy": [{"ref": "status"}]}`
		null     = `{"metrics": ["orders"], "filters": [{"field": "status", "op": "is_null"}]}`
		highest  = `{"metrics": ["last_status"]}`
	)
	all := []string{group, exact, equal, contains, sorted, null, highest}
	for engine, can := range map[string][2][]string{ // for a rollup, and for a copy
		sqlgen.SQLite:     {all, all},
		sqlgen.PostgreSQL: {{group, exact, equal, null}, {group, exact, equal, null}},
		// It has the groups that the source made, but cannot put them together.
		sqlgen.MySQL:     {{exact, null}, {null}},
		sqlgen.SQLServer: {{exact, null}, {null}},
		sqlgen.BigQuery:  {{group, exact, equal, sorted, null, highest}, {group, exact, equal, sorted, null, highest}},
	} {
		source := shop(t, func(d *model.Definition) {
			d.Joins[1].Type, d.Fields, d.Metrics = model.LeftJoin, d.Fields[:7], d.Metrics[:7]
		})
		source.Engine = engine
		tables := []asker{newRollup(t, source, `{"dimensions": ["status", "country"], "metrics": ["orders", "last_status"]}`), newCopy(t, source)}
		for i, table := range tables {
			for _, question := range all {
				want := rollup.TextComparison
				if slices.Contains(can[i], question) {
					want = ""
				}
				if got := reason(t, source, table, question); got != want {
					t.Errorf("%s, %T, %s: got %q, want %q", engine, table, question, got, want)
				}
			}
		}
	}
}

func TestATotalOfNothingInClickHouse(t *testing.T) {
	source := shop(t)
	source.Engine = sqlgen.ClickHouse
	r := newRollup(t, source, stored)
	if got := reason(t, source, r, `{"metrics": ["revenue"]}`); got != rollup.EmptyTotal {
		t.Errorf("got %q", got)
	}
	if got := reason(t, source, r, `{"dimensions": ["country"], "metrics": ["revenue"]}`); got != "" {
		t.Errorf("got %q", got)
	}
}

// The tables know only of filters that all apply: one more list would be lost without a word.
func TestOneListOfFiltersOrAnotherGoesToTheSource(t *testing.T) {
	source := shop(t)
	question := ask(t, `{"dimensions": ["country"], "metrics": ["revenue"]}`)
	question.Any = [][]model.Filter{{{Segment: "brazil"}}}
	for _, table := range []asker{newCopy(t, source), newRollup(t, source, stored)} {
		_, reason, err := table.Ask(rollup.Stored{Table: "mat_1", Fingerprint: table.Fingerprint()}, question, over(source))
		if err != nil || reason != rollup.FilterNotCovered {
			t.Errorf("%T: got %q %v", table, reason, err)
		}
	}
}

func TestAWrongQuestionHasTheErrorOfTheSource(t *testing.T) {
	source := shop(t)
	question := ask(t, `{"dimensions": ["countri"]}`)
	_, want := sqlgen.Build(source.Model, question, source.Engine, over(source))
	for _, table := range []asker{newCopy(t, source), newRollup(t, source, stored)} {
		_, _, err := table.Ask(rollup.Stored{Table: "mat_1", Fingerprint: table.Fingerprint()}, question, over(source))
		if err == nil || err.Error() != want.Error() {
			t.Errorf("got %v, want %v", err, want)
		}
	}
}

func check(t *testing.T, err error, code, details string) {
	t.Helper()
	var refused *failure.Error
	if !errors.As(err, &refused) {
		t.Errorf("got %v, want %s", err, code)

		return
	}
	got, _ := json.Marshal(refused.Details)
	if refused.Code != code || string(got) != details {
		t.Errorf("got %s %s (%s), want %s %s", refused.Code, got, refused.Message, code, details)
	}
}

func TestDefinitionsThatAreRefused(t *testing.T) {
	list := func(count int) string {
		return strings.Repeat(`{"field": "a", "op": "="},`, count-1) + `{"field": "a", "op": "="}`
	}
	var many []string
	for i := range 21 {
		many = append(many, fmt.Sprintf(`"n%d"`, i))
	}
	for definition, field := range map[string]string{
		`null`: "definition",
		`{"dimensions": ["a", "a"], "metrics": ["m"]}`: "dimensions",
		`{"dimensions": "a", "metrics": ["m"]}`:        "dimensions",
		// PHP dropped it, and stored less than it was asked to.
		`{"dimensions": ["a", 1], "metrics": ["m"]}`:                               "dimensions",
		`{"dimensions": [` + strings.Join(many[:13], ",") + `], "metrics": ["m"]}`: "dimensions",
		`{"metrics": ["m"]}`:                                                                       "dimensions",
		`{"timeDimension": "a", "metrics": ["m"]}`:                                                 "timeDimension.field",
		`{"timeDimension": {"field": "a", "grain": "hour"}, "metrics": ["m"]}`:                     "timeDimension.grain",
		`{"dimensions": ["a"], "timeDimension": {"field": "a", "grain": "day"}, "metrics": ["m"]}`: "timeDimension.field",
		`{"dimensions": ["a"]}`:                                                                    "metrics",
		`{"dimensions": ["a"], "metrics": ["m", "m"]}`:                                             "metrics",
		`{"dimensions": ["a"], "metrics": [` + strings.Join(many, ",") + `]}`:                      "metrics",
		`{"dimensions": ["a"], "metrics": ["m"], "filters": {"field": "a"}}`:                       "filters",
		`{"dimensions": ["a"], "metrics": ["m"], "filters": [` + list(21) + `]}`:                   "filters",
		`{"dimensions": ["a"], "metrics": ["m"], "filters": [{"op": "="}]}`:                        "filters.0.field",
		`{"dimensions": ["a"], "metrics": ["m"], "filters": [{"field": "a"}]}`:                     "filters.0.op",
	} {
		_, err := rollup.Parse(decode(t, definition))
		check(t, err, failure.InvalidRollup, fmt.Sprintf(`{"field":%q}`, field))
	}
}

func TestADefinitionIsStoredAsItIsRead(t *testing.T) {
	const written = `{"dimensions":["a"],"timeDimension":{"field":"b","grain":"day"},"metrics":["m"],"filters":[{"field":"c","op":"=","value":1}]}`
	for text, want := range map[string]string{
		written: written, `{"dimensions": ["a"], "metrics": ["m"]}`: `{"dimensions":["a"],"timeDimension":null,"metrics":["m"],"filters":[]}`,
	} {
		if got, err := json.Marshal(define(t, text)); string(got) != want || err != nil {
			t.Errorf("got %s, %v, want %s", got, err, want)
		}
	}
}

func TestRollupsAModelCannotMake(t *testing.T) {
	unkeyed := func(d *model.Definition) { d.Tables[0].Key, d.Joins[1].Cardinality = nil, "" }
	for _, test := range []struct {
		definition, details string
		change              func(*model.Definition)
	}{
		{`{"dimensions": ["ghost"], "metrics": ["revenue"]}`, `{"field":"dimensions","reason":"unknown_field","name":"ghost"}`, nil},
		{`{"dimensions": ["status"], "metrics": ["ghost"]}`, `{"field":"metrics","reason":"unknown_metric","name":"ghost"}`, nil},
		{`{"dimensions": ["country"], "metrics": ["buyers"]}`, `{"field":"metrics","reason":"metric_not_additive","metric":"buyers"}`, nil},
		{`{"timeDimension": {"field": "status", "grain": "day"}, "metrics": ["revenue"]}`,
			`{"field":"timeDimension.field","reason":"not_a_date"}`, nil},
		{`{"dimensions": ["product"], "metrics": ["revenue"]}`,
			`{"field":"dimensions","reason":"fanout_dimension","dimension":"product"}`, nil},
		{`{"dimensions": ["product"], "metrics": ["revenue"]}`, `{"field":"dimensions","reason":"fanout_unsafe"}`, unkeyed},
		// Each moment would be a group.
		{`{"dimensions": ["sold_at"], "metrics": ["revenue"]}`, `{"field":"dimensions","reason":"datetime_dimension","name":"sold_at"}`, nil},
		// PHP stored these. They were wrong the day after.
		{`{"dimensions": ["status"], "metrics": ["recent"]}`, `{"field":"metrics","reason":"moving_period","metric":"recent"}`, nil},
		{`{"dimensions": ["status"], "metrics": ["revenue"], "filters": [{"field": "sold_at", "op": "=", "value": "last-7-days-with-current"}]}`,
			`{"field":"filters.0.value","reason":"moving_period"}`, nil},
		// PHP stored this one too, and larger groups lost the small ones.
		{`{"dimensions": ["status"], "metrics": ["revenue"], "filters": [{"field": "revenue", "op": ">", "value": 10}]}`,
			`{"field":"filters.0.field","reason":"metric_filter"}`, nil},
	} {
		source := shop(t)
		if test.change != nil {
			source = shop(t, test.change)
		}
		_, err := rollup.New(source, define(t, test.definition))
		check(t, err, failure.InvalidRollup, test.details)
	}
}

// The names of the model are looked up, and never written in a file that people also
// upload tables to.
func TestTheTableHasNamesOfOurs(t *testing.T) {
	source := shop(t)
	for _, table := range []interface {
		asker
		Columns() []rollup.Column
	}{newCopy(t, source), newRollup(t, source, stored)} {
		for i, column := range table.Columns() {
			if !slices.Contains([]string{fmt.Sprintf("d%d", i), fmt.Sprintf("m%d", i-4)}, column.Name) {
				t.Errorf("%T has the column %q", table, column.Name)
			}
		}
	}
	r := newRollup(t, source, stored)
	answer, _, err := r.Ask(rollup.Stored{Table: "rollup_1", Fingerprint: r.Fingerprint()}, ask(t, `{"dimensions": ["country"],
		"metrics": ["ticket", "orders"], "filters": [{"field": "country", "op": "!=", "value": "country"}]}`), over(source))
	if err != nil {
		t.Fatal(err)
	}
	const want = `select "m"."d1" as "d0", case when sum("m"."m2") = 0 then null else (sum("m"."m0") * 1.0 / sum("m"."m2")) end as "m0", ` +
		`coalesce(sum("m"."m1"), cast(? as numeric)) as "m1" ` +
		`from "rollup_1" as "m" where ("m"."d1" <> ?) group by "m"."d1" limit 101`
	if answer.SQL != want || !slices.Equal(answer.Args, []any{int64(0), "country"}) {
		t.Errorf("got  %s %v\nwant %s", answer.SQL, answer.Args, want)
	}
	var refs []string
	for _, column := range answer.Columns {
		refs = append(refs, column.Key+" "+column.Ref+" "+column.Label)
	}
	if want := []string{"d0 country Country", "m0 ticket Ticket", "m1 orders Orders"}; !slices.Equal(refs, want) {
		t.Errorf("got %q, want %q", refs, want)
	}
}

func TestCellsHaveTheTypeOfTheirColumn(t *testing.T) {
	source := shop(t, func(d *model.Definition) { d.Fields, d.Metrics, d.Segments = d.Fields[:6], d.Metrics[:0], nil })
	row := func(change int, value any) []any {
		row := []any{"007", int64(1), true, "2026-01-31", nil, "2026-01-31"}
		row[change] = value

		return row
	}
	for _, test := range []struct {
		column int
		value  any
		want   any // nil when it is refused
	}{
		{0, "007", "007"}, {0, int64(7), nil}, {0, true, nil},
		{1, "10.50", 10.5}, {1, "9007199254740993", int64(9007199254740993)}, {1, 0.1, 0.1},
		{1, "NaN", nil}, {1, math.Inf(1), nil}, {1, "1,5", nil}, {1, "0x10", nil}, {1, "", nil}, {1, true, nil},
		{2, false, int64(0)}, {2, int64(1), int64(1)}, {2, int64(2), nil}, {2, "t", nil},
		{3, "2026-01-31", "2026-01-31"}, {3, "2026-01-31 00:00:00", "2026-01-31"}, {3, "2026-01-31 10:00:00", nil},
		{3, "0000-00-00", nil}, {3, "infinity", nil}, {3, int64(20260131), nil},
	} {
		source.Engine = sqlgen.MySQL
		var got any
		for cells, err := range newCopy(t, source).Cells(func(yield func([]any, error) bool) { yield(row(test.column, test.value), nil) }) {
			if err == nil {
				got = cells[test.column]
			} else {
				check(t, err, failure.CopyFailed, fmt.Sprintf(`{"field":%q,"type":%q}`,
					[]string{"status", "total", "paid", "order_date"}[test.column], []string{"string", "number", "boolean", "date"}[test.column]))
			}
		}
		if got != test.want {
			t.Errorf("column %d, %#v: got %#v, want %#v", test.column, test.value, got, test.want)
		}
	}
}

func TestAdvice(t *testing.T) {
	source := shop(t)
	chart := func(id, question string, renders int) rollup.Chart {
		return rollup.Chart{ID: id, Name: "Chart " + id, Question: ask(t, question), Renders: renders}
	}
	const monthly = `{"dimensions": ["country", {"field": "order_date", "bucket": "month"}], "metrics": ["revenue"]}`
	charts := []rollup.Chart{
		chart("1", `{"dimensions": ["status"], "metrics": ["orders"]}`, 1),
		chart("2", monthly, 1),
		// The same groups in another order, with a filter of who reads it.
		chart("3", `{"dimensions": [{"field": "order_date", "bucket": "month"}, "country"], "metrics": ["revenue"],
			"filters": [{"field": "paid", "op": "=", "param": "paid"}]}`, 1),
		chart("4", `{"dimensions": ["country"], "metrics": ["buyers"]}`, 100),  // no rollup can
		chart("5", `{"dimensions": ["product"], "metrics": ["revenue"]}`, 100), // nor here
		chart("6", `{"dimensions": ["status"], "metrics": ["ghost"]}`, 100),
		chart("7", `{"metrics": ["orders"]}`, 100),
		chart("8", `{"dimensions": ["paid"], "metrics": ["orders"]}`, 5),
	}

	advice, err := rollup.Advise(source, charts, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(advice.Suggestions)
	if err != nil {
		t.Fatal(err)
	}
	const want = `[{"definition":{"dimensions":["country"],"timeDimension":{"field":"order_date","grain":"month"},"metrics":["revenue"],"filters":[]},` +
		`"widgets":[{"ulid":"2","name":"Chart 2"},{"ulid":"3","name":"Chart 3"}],"widgetCount":2,"renderCount":2,` +
		`"dimensionLabels":["Country"],"metricLabels":["Revenue"],"timeLabel":"Date","grain":"month"},` +
		`{"definition":{"dimensions":["paid"],"timeDimension":null,"metrics":["orders"],"filters":[]},` +
		`"widgets":[{"ulid":"8","name":"Chart 8"}],"widgetCount":1,"renderCount":5,` +
		`"dimensionLabels":["Paid"],"metricLabels":["Orders"],"timeLabel":null,"grain":null},` +
		`{"definition":{"dimensions":["status"],"timeDimension":null,"metrics":["orders"],"filters":[]},` +
		`"widgets":[{"ulid":"1","name":"Chart 1"}],"widgetCount":1,"renderCount":1,` +
		`"dimensionLabels":["Status"],"metricLabels":["Orders"],"timeLabel":null,"grain":null}]`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	existing := func(id, definition, fingerprint string) rollup.Existing {
		return rollup.Existing{ID: id, Definition: define(t, definition), Fingerprint: fingerprint}
	}
	const both = `{"dimensions": ["country", "status"], "timeDimension": {"field": "order_date", "grain": "day"}, "metrics": ["revenue", "orders"]}`
	advice, err = rollup.Advise(source, charts, []rollup.Existing{
		existing("a", both, newRollup(t, source, both).Fingerprint()),
		existing("never made", `{"dimensions": ["due"], "metrics": ["revenue"]}`, ""),
		existing("of before", both, "0"),
		existing("impossible", `{"dimensions": ["gone"], "metrics": ["revenue"]}`, "0"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(advice.Suggestions) != 1 || advice.Suggestions[0].Charts[0].ID != "8" {
		t.Errorf("suggested again what exists: %+v", advice.Suggestions)
	}
	got, _ = json.Marshal(advice.Verdicts, json.Deterministic(true))
	const verdicts = `{"a":{"matches":2,"reason":null},"impossible":{"matches":0,"reason":"definition_changed"},` +
		`"never made":{"matches":0,"reason":"dimension_missing"},"of before":{"matches":0,"reason":"definition_changed"}}`
	if string(got) != verdicts {
		t.Errorf("got  %s\nwant %s", got, verdicts)
	}

	advice, err = rollup.Advise(source, nil, []rollup.Existing{existing("a", both, "")})
	if verdict := advice.Verdicts["a"]; err != nil || verdict.Matches != 0 || verdict.Reason != nil {
		t.Errorf("without charts there is nothing to refuse: %+v, %v", verdict, err)
	}
}
