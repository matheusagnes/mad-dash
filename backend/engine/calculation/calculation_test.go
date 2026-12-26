package calculation_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/engine/calculation"
	"app/engine/dbtest"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/result"
	"app/engine/sqlgen"
	"app/engine/transport"
)

// today is a Sunday.
var today = time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)

// sales are the day, the shop, the amount and the person who bought.
var sales = [][]any{
	{"2024-12-31", "A", 5, 1},
	{"2025-01-10", "A", 10, 1}, {"2025-01-20", "A", 20, 2}, {"2025-01-05", "B", 100, 3},
	{"2025-03-05", "A", 40, 1}, {"2025-03-31", "A", 8, 2},
	{"2026-01-15", "A", 50, 1}, {"2026-02-28", "A", 7, 1}, {"2026-03-10", "A", 60, 4}, {"2026-03-01", "B", 30, 3},
}

func shop(t testing.TB, table string) *sqlgen.Model {
	t.Helper()
	m, err := sqlgen.Prepare(model.Definition{
		Primary: "s",
		Tables:  []model.Table{{Alias: "s", Name: table, Key: []string{"day", "shop"}}, {Alias: "v", Name: table}},
		Joins:   []model.Join{{Left: "s", Right: "v", Type: model.LeftJoin, Cardinality: model.Many, On: []model.Pair{{Left: "shop", Right: "shop"}}}},
		Fields: []model.Field{
			{Name: "day", Type: model.Date, Table: "s", Column: "day"}, {Name: "shop", Type: model.String, Table: "s", Column: "shop"},
			{Name: "amount", Type: model.Number, Table: "s", Column: "amount"}, {Name: "buyer", Type: model.Number, Table: "s", Column: "buyer"},
			{Name: "visit", Type: model.Date, Table: "v", Column: "day"},
		},
		Metrics: []model.Metric{
			{Name: "revenue", Agg: model.Sum, Field: "amount"}, {Name: "orders", Agg: model.Count, Field: "*"},
			{Name: "buyers", Agg: model.CountDistinct, Field: "buyer"}, {Name: "ticket", Expression: "revenue / orders"},
			{Name: "profit", Expression: "revenue * 0.5 - orders * 2"},
		},
		Segments: []model.Segment{{Name: "this_month", Filter: []model.Filter{{Field: "day", Op: "=", Value: "this-month"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func parse(t testing.TB, text string) sqlgen.Question {
	t.Helper()
	value, err := ordered.Decode([]byte(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	question, err := sqlgen.ParseQuestion(value)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}

	return question
}

var options = sqlgen.Options{Now: today, Rows: sqlgen.EveryRow, MaxRows: 1000}

func TestEveryDatabaseGivesTheSameColumns(t *testing.T) {
	const byMonth = `"dimensions":[{"field":"day","bucket":"month"}],"orderBy":[{"ref":"day"}]`
	const thisYear = `"filters":[{"field":"day","op":"=","value":"this-year"}]`
	cases := []struct{ text, want string }{
		// There was nothing in February of 2025, so March is compared with nothing, and not
		// with January. The month before the first one is in no row of the chart.
		{`{` + byMonth + `,"metrics":["revenue"],"filters":[{"field":"day","op":">=","value":"2025-01-01"}],
			"calculations":[{"name":"a","metric":"revenue","kind":"previous"},{"name":"b","metric":"revenue","kind":"change"},
			{"name":"c","metric":"revenue","kind":"change_percent"},{"name":"d","metric":"revenue","kind":"change_percent","back":1,"unit":"year"}]}`,
			"2025-01|130|5|125|25|null 2025-03|48|null|null|null|null 2026-01|50|null|null|null|-0.615384615 2026-02|7|50|-43|-0.86|null 2026-03|90|7|83|11.857142857|0.875"},
		// The accumulated of the year also has the days that the filter left out.
		{`{` + byMonth + `,"metrics":["revenue"],"filters":[{"field":"day","op":"between","value":["2025-01-08","2026-02-28"]}],
			"calculations":[{"name":"a","metric":"revenue","kind":"running_total"},{"name":"b","metric":"revenue","kind":"running_total","restart":"year"},
			{"name":"c","metric":"profit","kind":"running_total","restart":"quarter"}]}`,
			"2025-01|30|30|130|59 2025-03|48|78|178|79 2026-01|50|128|50|23 2026-02|7|135|57|24.5"},
		// Three months ago there was nothing to average. In February of 2025 nothing was sold,
		// which is a zero for the amount, and no ticket at all.
		{`{` + byMonth + `,"metrics":["revenue"],"filters":[{"field":"day","op":"between","value":["2025-01-01","2025-12-31"]}],
			"calculations":[{"name":"a","metric":"revenue","kind":"moving_average","periods":3},{"name":"b","metric":"ticket","kind":"moving_average","periods":3}]}`,
			"2025-01|130|67.5|24.166666667 2025-03|48|59.333333333|33.666666667"},
		// Each shop on its own.
		{`{"dimensions":[{"field":"day","bucket":"year"},"shop"],"metrics":["revenue"],"orderBy":[{"ref":"day"},{"ref":"shop"}],
			"calculations":[{"name":"a","metric":"revenue","kind":"running_total"},{"name":"b","metric":"revenue","kind":"previous"},
			{"name":"c","metric":"revenue","kind":"share"},{"name":"d","metric":"revenue","kind":"share","within":["day"]},
			{"name":"e","metric":"revenue","kind":"rank"},{"name":"f","metric":"revenue","kind":"rank","within":["shop"],"ascending":true}]}`,
			"2024-01|A|5|5|null|0.015151515|1|5|1 2025-01|A|78|83|5|0.236363636|0.438202247|3|2 " +
				"2025-01|B|100|100|null|0.303030303|0.561797753|2|2 2026-01|A|117|200|78|0.354545455|0.795918367|1|3 2026-01|B|30|130|100|0.090909091|0.204081633|4|1"},
		// The place is the one among all, whatever the chart shows.
		{`{"dimensions":["shop"],"metrics":["orders"],"filters":[{"field":"orders","op":"<","value":5}],
			"calculations":[{"name":"a","metric":"revenue","kind":"rank"},{"name":"b","metric":"revenue","kind":"share"}]}`,
			"B|2|2|0.393939394"},
		// Sorted by a calculation, before the limit.
		{`{` + byMonth[:strings.Index(byMonth, `,"orderBy`)] + `,"metrics":["revenue"],"orderBy":[{"ref":"a","dir":"desc"}],"limit":2,
			"calculations":[{"name":"a","metric":"revenue","kind":"change"}]}`,
			"2025-01|130|125 2026-03|90|83"},

		// A number has no dates, and its filter says which period it is: 117 + 30 until today,
		// and in the same days of last year 130 + 40.
		{`{"metrics":["revenue"],"filters":[{"field":"day","op":"=","value":"year-to-date"}],"calculations":[
			{"name":"a","metric":"revenue","kind":"previous"},{"name":"b","metric":"revenue","kind":"change_percent","back":1,"unit":"year"},
			{"name":"c","metric":"revenue","kind":"previous","back":1,"unit":"quarter"}]}`,
			"147|170|-0.135294118|null"},
		{`{"metrics":["revenue"],"filters":[{"field":"day","op":"=","value":"month-to-date"}],"calculations":[
			{"name":"a","metric":"revenue","kind":"previous"},{"name":"b","metric":"revenue","kind":"previous","back":1,"unit":"year"}]}`,
			"90|null|40"},
		// The 31st is in the month before one of 28 days.
		{`{"metrics":["revenue"],"filters":[{"field":"day","op":"=","value":"last-1-month"}],"calculations":[
			{"name":"a","metric":"revenue","kind":"previous"}]}`, "7|50"},
		{`{"metrics":["revenue"],"filters":[{"field":"day","op":">=","value":"2026-03-01"}],"calculations":[
			{"name":"a","metric":"revenue","kind":"previous"},{"name":"b","metric":"revenue","kind":"previous","back":1,"unit":"year"}]}`,
			"90|7|40"},
		{`{"metrics":["revenue"],"filters":[{"field":"day","op":"<","value":"2026-01-01"}],"calculations":[
			{"name":"a","metric":"revenue","kind":"previous"},{"name":"b","metric":"revenue","kind":"previous","back":1,"unit":"year"}]}`,
			"183|null|5"},
		{`{"metrics":["revenue"],"calculations":[{"name":"a","metric":"revenue","kind":"previous","back":1,"unit":"year"}]}`, "330|null"},
		{`{"metrics":["orders"],` + thisYear + `,"calculations":[{"name":"a","metric":"buyers","kind":"change"}]}`, "4|0"},

		// Weeks are compared with the ones 52 weeks before, which begin on Mondays too.
		{`{"dimensions":[{"field":"day","bucket":"week"}],"metrics":["revenue"],"filters":[{"field":"day","op":"between","value":["2026-03-02","2026-03-15"]}],
			"calculations":[{"name":"a","metric":"revenue","kind":"previous","back":1,"unit":"year"}]}`, "2026-03|60|null"},
		// The Januaries are no dates one after the other, so the filter says what is before.
		{`{"dimensions":[{"field":"day","bucket":"month-of-year"}],"metrics":["revenue"],"orderBy":[{"ref":"day"}],` + thisYear + `,
			"calculations":[{"name":"a","metric":"revenue","kind":"previous","back":1,"unit":"year"},{"name":"b","metric":"revenue","kind":"share"}]}`,
			"1|50|130|0.340136054 2|7|null|0.047619048 3|90|48|0.612244898"},
	}

	for _, d := range dbtest.All {
		t.Run(d.Name, func(t *testing.T) {
			t.Parallel()
			pools := transport.NewPools(transport.Settings{Connect: 10 * time.Second, Statement: 20 * time.Second, Open: 4, Idle: time.Minute})
			t.Cleanup(pools.Close)
			source := d.Source(t)
			table := "calc" + strconv.FormatInt(time.Now().UnixNano(), 36)
			run := func(ctx context.Context, sql string, args ...any) [][]any {
				sql, args = d.Native(sql, args)
				answer, err := pools.Run(ctx, source, sql, args...)
				if err != nil {
					t.Fatalf("%v\n%s\n%v", err, sql, args)
				}

				return answer.Rows
			}
			t.Cleanup(func() { run(context.Background(), d.Drop(table)) })
			run(t.Context(), d.Create(table, [][2]string{{"day", "date"}, {"shop", "varchar(9)"}, {"amount", "numeric(10, 2)"}, {"buyer", "integer"}}...))
			statements, args := d.Insert(table, sales)
			for i, statement := range statements {
				if _, err := pools.Run(t.Context(), source, statement, args[i]...); err != nil {
					t.Fatal(err)
				}
			}
			m := shop(t, table)

			for _, c := range cases {
				p, err := calculation.New(m, parse(t, c.text), options)
				if err != nil {
					t.Errorf("%s: %v", c.text, err)

					continue
				}
				answers := make([][][]any, len(p.Questions))
				var columns []sqlgen.Column
				for i, question := range p.Questions {
					query, err := sqlgen.Build(m, question, d.Engine, options)
					if err != nil {
						t.Fatalf("%s: %v", c.text, err)
					}
					if i == 0 {
						columns = p.Columns(query.Columns)
					}
					answers[i] = run(t.Context(), query.SQL, query.Args...)
				}
				rows, _ := p.Rows(answers)
				if got := written(columns, rows); got != c.want {
					t.Errorf("%s\ngot  %s\nwant %s", c.text, got, c.want)
				}
			}
		})
	}
}

// written has the months, and the numbers without the noise of their last decimals.
func written(columns []sqlgen.Column, rows [][]any) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cells[j] = "null"
			if n, ok := result.Float(cell); ok && columns[j].Type == model.Number {
				cells[j] = strings.TrimRight(strings.TrimRight(strconv.FormatFloat(n, 'f', 9, 64), "0"), ".")
			} else if cell != nil {
				cells[j] = fmt.Sprint(cell)
				if columns[j].Type == model.Date {
					cells[j] = cells[j][:7]
				}
			}
		}
		lines[i] = strings.Join(cells, "|")
	}

	return strings.Join(lines, " ")
}

func TestRefusals(t *testing.T) {
	m := shop(t, "sales")
	const byMonth = `"dimensions":[{"field":"day","bucket":"month"}],"metrics":["revenue"],`
	for text, reason := range map[string]string{
		`{"dimensions":[{"field":"day","bucket":"month-of-year"}],"calculations":[{"name":"a","metric":"revenue","kind":"running_total"}]}`: "needs_date",
		`{"dimensions":[{"field":"day","bucket":"hour"}],"calculations":[{"name":"a","metric":"revenue","kind":"change"}]}`:                 "unit",
		`{"dimensions":["shop"],"calculations":[{"name":"a","metric":"revenue","kind":"running_total"}]}`:                                   "needs_date",
		`{"dimensions":["shop"],"calculations":[{"name":"a","metric":"revenue","kind":"moving_average","periods":3}]}`:                      "needs_date",
		`{` + byMonth + `"calculations":[{"name":"a","metric":"buyers","kind":"running_total"}]}`:                                           "not_additive",
		`{` + byMonth + `"calculations":[{"name":"a","metric":"ticket","kind":"share"}]}`:                                                   "not_additive",
		`{` + byMonth + `"calculations":[{"name":"a","metric":"revenue","kind":"change","back":7,"unit":"day"}]}`:                           "unit",
		`{` + byMonth + `"calculations":[{"name":"a","metric":"revenue","kind":"running_total","restart":"week"}]}`:                         "unit",
		`{` + byMonth + `"calculations":[{"name":"a","metric":"revenue","kind":"rank","within":["shop"]}]}`:                                 "within",
		`{` + byMonth + `"calculations":[{"name":"orders","metric":"revenue","kind":"rank"}]}`:                                              "name",
		`{` + byMonth + `"calculations":[{"name":"a b","metric":"revenue","kind":"rank"}]}`:                                                 "name",
		`{"metrics":["revenue"],"calculations":[{"name":"a","metric":"revenue","kind":"change","date":"shop"}]}`:                            "needs_date",
		// An order is in the days of all the visits to its shop.
		`{"dimensions":["visit"],"calculations":[{"name":"a","metric":"revenue","kind":"running_total"}]}`: "not_additive",
		`{"metrics":["revenue"],"filters":[{"field":"day","op":"=","value":"today"},{"field":"visit","op":"=","value":"today"}],
			"calculations":[{"name":"a","metric":"revenue","kind":"change"}]}`: "date",
	} {
		_, err := calculation.New(m, parse(t, text), options)
		var refused *failure.Error
		if !errors.As(err, &refused) {
			t.Errorf("%s: got %v", text, err)

			continue
		}
		if got, _ := refused.Details.Get("reason"); got != reason {
			t.Errorf("%s: got %v, want %s", text, refused, reason)
		}
	}
}

func TestCalculationsThatSayTooMuchOrTooLittle(t *testing.T) {
	for _, text := range []string{
		`{}`, `{"name":"a","metric":"revenue"}`, `{"name":"a","metric":"revenue","kind":"median"}`, `{"name":"a","metric":"revenue","kind":"change","back":1}`,
		`{"name":"a","metric":"revenue","kind":"change","back":0,"unit":"day"}`, `{"name":"a","metric":"revenue","kind":"rank","unit":"day","back":1}`,
		`{"name":"a","metric":"revenue","kind":"moving_average"}`, `{"name":"a","metric":"revenue","kind":"moving_average","periods":1}`,
		`{"name":"a","metric":"revenue","kind":"share","periods":3}`, `{"name":"a","metric":"revenue","kind":"share","restart":"year"}`,
		`{"name":"a","metric":"revenue","kind":"running_total","restart":"day"}`, `{"name":"a","metric":"revenue","kind":"change","within":["shop"]}`,
		`{"name":"a","metric":"revenue","kind":"share","ascending":true}`, `{"name":"a","metric":"revenue","kind":"rank","within":"shop"}`,
		`{"name":"a","metric":"revenue","kind":"rank","other":1}`, `{"name":1,"metric":"revenue","kind":"rank"}`,
	} {
		value, err := ordered.Decode([]byte("[" + text + "]"))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := sqlgen.ParseCalculations(value); err == nil {
			t.Errorf("%s was accepted: %+v", text, got)
		}
	}
}

// The period of a segment is one of the question, and moves with the comparison.
func TestTheDatesOfASegmentMoveToo(t *testing.T) {
	m := shop(t, "sales")
	plan := func(filter string) *calculation.Plan {
		p, err := calculation.New(m, parse(t, `{"metrics":["revenue"],"filters":[`+filter+`],"calculations":[{"name":"before","metric":"revenue","kind":"previous","date":"day"}]}`), options)
		if err != nil {
			t.Fatal(err)
		}

		return p
	}
	with, without := plan(`{"segment":"this_month"}`), plan(`{"field":"day","op":"=","value":"this-month"}`)
	if len(with.Questions) != 2 || !reflect.DeepEqual(with.Questions, without.Questions) {
		t.Errorf("got %+v, want %+v", with.Questions, without.Questions)
	}
}
