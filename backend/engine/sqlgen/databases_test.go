package sqlgen_test

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"app/engine/dbtest"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
	"app/engine/pivot"
	"app/engine/sqlgen"
	"app/engine/sqltext"
	"app/engine/transport"
)

// sales are the moments of the orders, in UTC. The ones of March, October and November
// are next to a change of clocks, and on another day in some of the zones below.
var sales = []any{
	"2025-01-01 02:30:00", "2025-02-10 12:00:05.5", nil, "2025-03-09 04:30:00",
	"2025-03-10 04:30:00", "2025-11-03 04:30:00", "2025-10-26 23:30:00",
}

// visits are one for each hour, in UTC, around days that do not have 24: in São Paulo when
// the clocks still changed there, at midnight, and in Lisbon.
func visits() []time.Time {
	var out []time.Time
	for _, first := range []string{"2018-02-17", "2018-11-03", "2025-03-29", "2025-10-25"} {
		day, _ := time.Parse(time.DateOnly, first)
		for hour := range 72 {
			out = append(out, day.Add(time.Duration(hour)*time.Hour))
		}
	}

	return out
}

// stock are the rows of the tables of the shop, always the same.
func stock() map[string][][]any {
	orders := [][]any{ // id, customer_id, total, rate, status, paid, day
		{1, 1, 100, 10, "paid", true, "2025-01-01"},
		{2, 2, 7.5, 2, `50%_\`, false, "2025-02-10"},
		{3, 1, 1, 1, "open", true, nil},
		{4, 1, -7.25, 0, "501", false, "2024-12-29"},
		{5, 2, 20, 3, nil, nil, "2024-02-29"},
		{6, 3, 50, 4, "[a-z]", true, "2025-12-31"},
		{7, 3, nil, nil, " x ", true, "2025-07-01"},
	}
	for i := range orders {
		orders[i] = append(orders[i], sales[i], sales[i])
	}

	var hours [][]any
	for _, visit := range visits() {
		at := visit.Format(time.DateTime)
		hours = append(hours, []any{visit.Format(time.DateOnly), at, at})
	}

	return map[string][][]any{
		"orders":    orders,
		"visits":    hours,
		"customers": {{1, "BR"}, {2, "PT"}, {3, nil}},
		"items": {
			{1, 1, "ink", 2}, {2, 1, "pen", 3}, {3, 1, "pen", 5}, {4, 2, "pen", 1}, {5, 5, "pink", 0}, {6, 4, "cap", nil},
		},
		"payments": {{1, 60}, {1, 40}, {2, 7}, {5, 20}},
		"old":      oldRows,
	}
}

// question is something to ask to every database.
type question struct {
	name  string
	build func(engine string) (*sqlgen.Query, error)
	want  string // or empty, when the answer of SQLite is enough
	// ordered: the order of the rows is part of the answer.
	ordered bool
	divides bool
	// exact: the decimals of a division are not the ones of the database, but all of them.
	exact bool
	// close: only the first decimals are written in the answer.
	close bool
	skip  map[string]string // the reason, by engine
}

func TestEveryDatabaseGivesTheSameAnswers(t *testing.T) {
	prefix := "md" + strconv.FormatInt(time.Now().UnixNano(), 36) + "_"
	questions := everyQuestion(t, prefix)

	answers := ask(t, dbtest.All[0], prefix, questions)
	for i, q := range questions {
		if q.want == "" {
			questions[i].want = answers[i]
		}
	}
	for _, d := range dbtest.All[1:] {
		t.Run(d.Name, func(t *testing.T) {
			t.Parallel()
			ask(t, d, prefix, questions)
		})
	}
}

func everyQuestion(t *testing.T, prefix string) []question {
	return slices.Concat(shopQuestions(t, prefix), inSteps(t, prefix), inJoins(t, prefix), madeOfOthers(t, prefix), statistics(t, prefix), expressionQuestions(t, prefix), filterQuestions(t, prefix),
		calendarQuestions(t, prefix), filteredDays(t, prefix), otherQuestions(t, prefix), listings(t, prefix), conditions(prefix), recordQuestions(t, prefix), citations(t, prefix), readings(t, prefix))
}

// Oracle only takes the word before the name of a column. Its server is not in every run, so
// this looks at the text of all the questions.
func TestOracleNamesATableWithoutAs(t *testing.T) {
	dialect := sqltext.Dialects(transport.Oracle)[0]
	named := func(sql string) (tables []string) {
		tokens, err := dialect.Tokens(sql)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		for i, token := range tokens {
			if !token.Is("from") && !token.Is("join") {
				continue
			}
			depth, end := 0, i+1
			for ; end < len(tokens); end++ {
				if tokens[end].Is("(") {
					depth++
				} else if tokens[end].Is(")") {
					depth--
				}
				if depth <= 0 && (end+1 == len(tokens) || !tokens[end+1].Is(".") && !tokens[end].Is(".")) {
					break
				}
			}
			if end+1 < len(tokens) && tokens[end+1].Is("as") {
				tables = append(tables, tokens[min(end+2, len(tokens)-1)].Text)
			}
		}

		return tables
	}
	if got := named(`select a as "b" from (select extract(day from c) as "d" from e) as "f" cross join g.h as "i"`); len(got) != 2 {
		t.Fatalf("the test found %q", got)
	}
	for _, q := range everyQuestion(t, "md_") {
		if q.skip[sqlgen.Oracle] != "" {
			continue
		}
		query, err := q.build(sqlgen.Oracle)
		if err != nil {
			t.Fatalf("%s: %v", q.name, err)
		}
		if tables := named(query.SQL); tables != nil {
			t.Errorf("%s: %q has as before it in\n%s", q.name, tables, query.SQL)
		}
	}
}

var blank = regexp.MustCompile(`\n7 \| .*`)

// ask fills a database, compares its answers with the wanted ones and returns them.
func ask(t *testing.T, d dbtest.Database, prefix string, questions []question) []string {
	t.Helper()
	pools := transport.NewPools(transport.Settings{Connect: 10 * time.Second, Statement: 20 * time.Second, Open: 8, Idle: time.Minute})
	t.Cleanup(pools.Close)
	source := d.Source(t)
	fill(t, d, pools, source, prefix)

	answers := make([]string, len(questions))
	var group sync.WaitGroup
	queue := make(chan int)
	for range 8 {
		group.Go(func() {
			for i := range queue {
				q := questions[i]
				if q.skip[d.Engine] != "" {
					continue
				}
				query, err := q.build(d.Engine)
				if refused, ok := errors.AsType[*failure.Error](err); ok && d.Engine == sqlgen.Sybase {
					if reason, _ := refused.Details.Get("reason"); reason == "limit_inside" || reason == "with_not_supported" {
						continue
					}
				}
				if err != nil {
					t.Errorf("%s: %v", q.name, err)

					continue
				}
				written, err := d.Handwritten(query.SQL)
				if err != nil {
					t.Errorf("%s: %v", q.name, err)

					continue
				}
				sql, args := d.Native(written, query.Args)
				result, err := pools.Run(t.Context(), source, sql, args...)
				if refused, ok := errors.AsType[*failure.Error](err); ok && d.Old && refused.Code == failure.EngineTooOld &&
					(strings.Contains(query.SQL, "over (") || strings.Contains(query.SQL, "_samp(")) {
					continue
				}
				if err != nil && d.Name == "oracle" && strings.Contains(query.SQL, "json_value(") {
					continue // it came in version 12
				}
				if err != nil {
					t.Errorf("%s: %v\n%s\n%v", q.name, err, query.SQL, query.Args)

					continue
				}
				tolerance := 0.0
				if q.divides {
					tolerance = d.Tolerance
				}
				if q.exact {
					tolerance = 1e-9
				}
				if q.close {
					tolerance = 1e-6
				}
				if len(result.Columns) != len(query.Columns) {
					t.Errorf("%s has %d columns, want %d\n%s", q.name, len(result.Columns), len(query.Columns), query.SQL)

					continue
				}
				answers[i] = answer(query.Columns, result.Rows, q.ordered)
				got, want := answers[i], q.want
				if d.Engine == sqlgen.Sybase && !same(got, want, tolerance) { // it takes away the blanks at the end of a text, which only one row has
					got, want = blank.ReplaceAllString(got, ""), blank.ReplaceAllString(want, "")
				}
				if want != "" && !same(got, want, tolerance) {
					t.Errorf("%s\ngot  %s\nwant %s\n%s\n%v", q.name, answers[i], q.want, query.SQL, query.Args)
				}
			}
		})
	}
	for i := range questions {
		queue <- i
	}
	close(queue)
	group.Wait()

	return answers
}

func fill(t *testing.T, d dbtest.Database, pools *transport.Pools, source transport.Source, prefix string) {
	t.Helper()
	columns := map[string]string{
		"orders": "id integer null, customer_id integer null, total numeric(10, 2) null, rate integer null, status varchar(20) null, paid " +
			d.Boolean + " null, day date null, sold_at " + d.Datetime + " null, moment " + d.Moment + " null",
		"customers": "id integer null, country varchar(20) null",
		"items":     "id integer null, order_id integer null, product varchar(20) null, qty integer null",
		"payments":  "order_id integer null, amount integer null",
		"visits":    "day date null, sold_at " + d.Datetime + " null, moment " + d.Moment + " null",
		"old":       oldColumns,
	}
	for name, rows := range stock() {
		d.Table(t, pools, source, prefix+name, columns[name], rows)
	}
}

// answer writes the rows as "a | b" lines, each cell as the type of its column asks:
// 1, 1.00 and "1" are one number, and a date is not a time.
func answer(columns []sqlgen.Column, rows [][]any, ordered bool) string {
	lines := make([]string, len(rows))
	for i, row := range rows {
		cells := make([]string, len(row))
		for j, cell := range row {
			cells[j] = write(columns[j].Type, cell)
		}
		lines[i] = strings.Join(cells, " | ")
	}
	if !ordered {
		slices.Sort(lines)
	}

	return "\n" + strings.Join(lines, "\n")
}

func write(kind model.FieldType, cell any) string {
	if cell == nil {
		return "null"
	}
	text := fmt.Sprint(cell)
	switch kind {
	case model.Number:
		if n, err := strconv.ParseFloat(text, 64); err == nil {
			return strconv.FormatFloat(n, 'f', -1, 64)
		}
	case model.Boolean:
		return map[string]string{"1": "true", "0": "false"}[text] + strings.Trim(text, "01")
	case model.Date:
		return text[:min(len(text), len(time.DateOnly))]
	case model.Datetime:
		return strings.Replace(text[:min(len(text), len(time.DateTime))], "T", " ", 1)
	}

	return text
}

func same(got, want string, tolerance float64) bool {
	if got == want || tolerance == 0 {
		return got == want
	}
	split := func(r rune) bool { return r == '|' || r == '\n' }
	a, b := strings.FieldsFunc(got, split), strings.FieldsFunc(want, split)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, errX := strconv.ParseFloat(strings.TrimSpace(a[i]), 64)
		y, errY := strconv.ParseFloat(strings.TrimSpace(b[i]), 64)
		if a[i] != b[i] && (errX != nil || errY != nil || math.Abs(x-y) > tolerance*max(1, math.Abs(y))) {
			return false
		}
	}

	return true
}

// shop is the shop over the tables of this run, with more fields.
func shop(t *testing.T, prefix string, change ...func(*model.Definition)) *sqlgen.Model {
	t.Helper()

	return sqlgen.Shop(t, append(change, func(d *model.Definition) {
		for i := range d.Tables {
			d.Tables[i].Name = prefix + d.Tables[i].Name
		}
		d.Fields = append(d.Fields,
			model.Field{Name: "id", Type: model.Number, Table: "o", Column: "id"},
			model.Field{Name: "big", Type: model.Number, Expression: "1500000000"},
			model.Field{Name: "moment", Type: model.Datetime, Table: "o", Column: "moment"})
		d.Metrics = append(d.Metrics,
			model.Metric{Name: "average", Agg: model.Avg, Field: "total"},
			model.Metric{Name: "bigs", Agg: model.Sum, Field: "big"},
			model.Metric{Name: "each", Agg: model.Avg, Field: "qty"},
			model.Metric{Name: "lowest", Agg: model.Min, Field: "total"},
			model.Metric{Name: "products", Agg: model.CountDistinct, Field: "product"})
	})...)
}

func asked(t *testing.T, m *sqlgen.Model, text string, options sqlgen.Options) func(string) (*sqlgen.Query, error) {
	t.Helper()
	q := sqlgen.ParseText(t, text)
	options.MaxRows = cmp.Or(options.MaxRows, 1000)
	if options.Rows == nil {
		options.Rows = sqlgen.EveryRow
	}

	return func(engine string) (*sqlgen.Query, error) { return sqlgen.Build(m, q, engine, options) }
}

func shopQuestions(t *testing.T, prefix string) []question {
	onlyFirst, err := sqlgen.NewRowScope([]sqlgen.TableRows{
		{Name: prefix + "orders", Column: "customer_id", Values: []any{int64(1)}},
		{Name: prefix + "customers", All: true}, {Name: prefix + "items", All: true}, {Name: prefix + "payments", Column: "order_id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := shop(t, prefix)
	var questions []question
	for _, q := range []struct {
		text, want string
		rows       *sqlgen.RowScope
		ordered    bool
		divides    bool
	}{
		{text: `{"metrics":["orders","revenue"]}`, want: "\n7 | 171.25"},
		// Joined to its items, an order appears once for each.
		{text: `{"dimensions":["country"],"metrics":["orders","revenue","sold"]}`, want: "\nBR | 3 | 93.75 | 10\nPT | 2 | 27.5 | 1\nnull | 2 | 50 | null"},
		{text: `{"dimensions":["product"],"metrics":["orders","revenue","ones"]}`,
			want: "\ncap | 1 | -7.25 | 1\nink | 1 | 100 | 1\nnull | 3 | 51 | 3\npen | 2 | 107.5 | 2\npink | 1 | 20 | 1"},
		// Each item counts, although the paid orders are what the filter reads.
		{text: `{"metrics":["sold_paid"]}`, want: "\n10"},
		// The rate of the order and the quantity of the item: 2*10 + 3*10 + 5*10 + 1*2.
		{text: `{"metrics":["sold_value","revenue"]}`, want: "\n102 | 171.25"},
		{text: `{"metrics":["orders_with_pens","orders"]}`, want: "\n2 | 7"},
		{text: `{"metrics":["orders_with_pens"],"filters":[{"field":"product","op":"!=","value":"cap"}]}`, want: "\n2"},
		{text: `{"metrics":["orders"],"filters":[{"field":"product","op":"is_not_null"}]}`, want: "\n4"},
		{text: `{"dimensions":["size"],"metrics":["orders"]}`, want: "\nbig | 1\nsmall | 6"},
		// Payments are the to-many side of a join nobody declared.
		{text: `{"metrics":["revenue","sold"],"filters":[{"field":"amount","op":">","value":10}]}`, want: "\n120 | 10"},
		{text: `{"dimensions":["size","product"],"metrics":["revenue","orders_with_pens"],"filters":[{"field":"country","op":"is_not_null"}]}`,
			want: "\nbig | ink | 100 | 0\nbig | pen | 100 | 1\nsmall | cap | -7.25 | 0\nsmall | null | 1 | 0\nsmall | pen | 7.5 | 1\nsmall | pink | 20 | 0"},
		{text: `{"metrics":["orders","revenue"]}`, rows: onlyFirst, want: "\n3 | 93.75"},
		{text: `{"metrics":["received"]}`, rows: onlyFirst, want: "\nnull"},
		{text: `{"dimensions":["product"],"metrics":["average","lowest","highest","products"]}`, divides: true},

		// The quantities are integers, and their average is not.
		{text: `{"metrics":["each"],"filters":[{"field":"product","op":"is_not_null"}]}`, want: "\n2.2", divides: true},

		// Each one fits in 32 bits, and their sum does not.
		{text: `{"metrics":["bigs"]}`, want: "\n10500000000"},

		{text: `{"dimensions":["country"],"metrics":["highest"],"filters":[{"field":"revenue","op":">","value":50}]}`, want: "\nBR | 100"},
		{text: `{"dimensions":["product"],"filters":[{"field":"orders_with_pens","op":">=","value":2}]}`, want: "\npen"},
		{text: `{"dimensions":["country"],"filters":[{"field":"average","op":"between","value":[10,"31.5"]}]}`, want: "\nBR\nPT"},
		{text: `{"dimensions":["country"],"filters":[{"field":"orders","op":"not_in","value":[2]}]}`, want: "\nBR"},

		// What somebody searches for has no wildcards. There is an order "501".
		{text: `{"dimensions":["id"],"filters":[{"field":"status","op":"contains","value":"50%"}]}`, want: "\n2"},
		{text: `{"dimensions":["id"],"filters":[{"field":"status","op":"contains","value":"0_"}]}`, want: "\n"},
		{text: `{"dimensions":["id"],"filters":[{"field":"status","op":"contains","value":"%_\\"}]}`, want: "\n2"},
		{text: `{"dimensions":["id"],"filters":[{"field":"status","op":"contains","value":"[a-z]"}]}`, want: "\n6"},

		// Nothing is less than anything.
		{text: `{"dimensions":["product"],"metrics":["sold"],"orderBy":[{"ref":"sold","dir":"desc"},{"ref":"product"}]}`, ordered: true,
			want: "\npen | 9\nink | 2\npink | 0\nnull | null\ncap | null"},
		{text: `{"dimensions":["product"],"metrics":["sold"],"orderBy":[{"ref":"sold"},{"ref":"product","dir":"desc"}],"limit":2}`, ordered: true,
			want: "\ncap | null\nnull | null\npink | 0"},
		{text: `{"dimensions":["id"],"orderBy":[{"ref":"id","dir":"desc"}],"limit":2}`, ordered: true, want: "\n7\n6\n5"},
	} {
		questions = append(questions, question{
			name: q.text, build: asked(t, m, q.text, sqlgen.Options{Rows: q.rows}), want: q.want, ordered: q.ordered, divides: q.divides,
		})
	}

	return questions
}

// inSteps ask about the answers of other questions.
func inSteps(t *testing.T, prefix string) []question {
	onlyFirst, err := sqlgen.NewRowScope([]sqlgen.TableRows{
		{Name: prefix + "orders", Column: "customer_id", Values: []any{int64(1)}}, {Name: prefix + "customers", All: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := shop(t, prefix)
	const byCountry = `"dimensions":["country"],"metrics":["revenue","orders"]`
	const all = `"measures":[{"name":"all","agg":"sum","field":"revenue"}],"metrics":["all"]`
	var questions []question
	for _, q := range []struct {
		text, want string
		rows       *sqlgen.RowScope
		zone       string
		ordered    bool
	}{
		{text: `{` + byCountry + `,"steps":[{"filters":[{"field":"revenue","op":">","value":30}]}]}`, want: "\nBR | 93.75 | 3\nnull | 50 | 2"},
		{text: `{` + byCountry + `,"steps":[{"measures":[{"name":"mean","agg":"avg","field":"revenue"},{"name":"groups","agg":"count","field":"*"},` +
			`{"name":"middle","agg":"median","field":"revenue"}],"metrics":["mean","groups","middle"]}]}`, want: "\n57.083333 | 3 | 50"},
		{text: `{` + byCountry + `,"steps":[{"columns":[{"name":"kind","type":"string","expression":"case when revenue > 40 then 'high' else 'low' end"}],` +
			`"dimensions":["kind"],` + all + `}]}`, want: "\nhigh | 143.75\nlow | 27.5"},
		{text: `{` + byCountry + `,"steps":[{"columns":[{"name":"kind","type":"string","expression":"case when revenue > 40 then 'high' else 'low' end"}],` +
			`"dimensions":["kind"],` + all + `},{"columns":[{"name":"half","type":"number","expression":"all / 2"}],"filters":[{"field":"all","op":">","value":100}]}]}`,
			want: "\nhigh | 143.75 | 71.875"},
		// The groups that a step leaves out are not in the next one.
		{text: `{` + byCountry + `,"orderBy":[{"ref":"revenue","dir":"desc"}],"limit":2,"steps":[{` + all + `}]}`, want: "\n143.75"},
		{text: `{` + byCountry + `,"steps":[{"orderBy":[{"ref":"orders","dir":"desc"},{"ref":"revenue"}],"limit":1}]}`, ordered: true, want: "\nBR | 93.75 | 3\nPT | 27.5 | 2"},
		{text: `{"dimensions":["country","product"],"metrics":["sold"],"steps":[{"dimensions":["country"],` +
			`"measures":[{"name":"all","agg":"sum","field":"sold"}],"metrics":["all"]}]}`, want: "\nBR | 10\nPT | 1\nnull | null"},
		{text: `{"dimensions":[{"field":"day","bucket":"month"}],"metrics":["revenue"],"steps":[{"dimensions":[{"field":"day","bucket":"year"}],` + all + `}]}`,
			want: "\n2024-01-01 | 12.75\n2025-01-01 | 157.5\nnull | 1"},
		{text: `{"dimensions":["country"],"measures":[{"name":"last","agg":"max","field":"day"}],"metrics":["last"],"steps":[{"dimensions":[{"field":"last","bucket":"year"}],` +
			`"measures":[{"name":"groups","agg":"count","field":"*"}],"metrics":["groups"]}]}`, want: "\n2025-01-01 | 3"},
		{text: `{"columns":[{"name":"double","type":"number","expression":"total * 2"}],"dimensions":["double"],"filters":[{"field":"double","op":">","value":50}]}`,
			want: "\n100\n200"},
		{text: `{` + byCountry + `,"steps":[{` + all + `}]}`, rows: onlyFirst, want: "\n93.75"},
		// The summaries that are written in the expression of a metric.
		{text: `{"dimensions":["country"],"measures":[{"name":"last","expression":"max(day)"}],"metrics":["last"],"steps":[{"dimensions":[{"field":"last","bucket":"year"}],` +
			`"measures":[{"name":"groups","agg":"count","field":"*"}],"metrics":["groups"]}]}`, want: "\n2025-01-01 | 3"},
		{text: `{"measures":[{"name":"mean","expression":"sum(total) / count(*)"},{"name":"same","expression":"sum(total * 2) / 2 + revenue - sum(total)"}],` +
			`"dimensions":["country"],"metrics":["mean","same"]}`, want: "\nBR | 31.25 | 93.75\nPT | 13.75 | 27.5\nnull | 25 | 50"},
		{text: `{` + byCountry + `,"steps":[{"measures":[{"name":"times","expression":"sum(revenue) / max(revenue)"}],"metrics":["times"]}]}`, want: "\n1.826667"},
		{text: `{` + byCountry + `,"steps":[{` + all + `},{}]}`, rows: onlyFirst, want: "\n93.75"},
		// The hours of the first step are on the clocks of the organization already.
		{text: `{"dimensions":[{"field":"sold_at","bucket":"hour"}],"metrics":["orders"],"filters":[{"field":"id","op":"=","value":1}],"steps":[` +
			`{"dimensions":[{"field":"sold_at","bucket":"hour-of-day"}],"measures":[{"name":"all","agg":"sum","field":"orders"}],"metrics":["all"],` +
			`"filters":[{"field":"sold_at","op":"=","value":"2024-12-31"}]}]}`, zone: "America/Sao_Paulo", want: "\n23 | 1"},
	} {
		options := sqlgen.Options{MaxRows: 1000, Rows: cmp.Or(q.rows, sqlgen.EveryRow), Timezone: q.zone, Now: time.Date(2025, 3, 1, 2, 0, 0, 0, time.UTC)}
		text := sqlgen.ParseText(t, q.text)
		one := question{name: q.text + " " + q.zone, want: q.want, ordered: q.ordered, close: true, build: func(engine string) (*sqlgen.Query, error) {
			last, question, err := sqlgen.Last(m.For(options.Rows), text, engine, nil)
			if err != nil {
				return nil, err
			}

			return sqlgen.Build(last, question, engine, options)
		}}
		if q.zone != "" {
			one.skip = map[string]string{sqlgen.SQLite: "it has no zones"}
		}
		questions = append(questions, one)
	}

	return questions
}

// statistics ask for where the numbers of a group are and how far apart. The wanted ones were
// calculated apart, with the interpolation of a spreadsheet and the divisor of a sample.
func statistics(t *testing.T, prefix string) []question {
	m := shop(t, prefix, func(d *model.Definition) {
		onlyPaid := []model.Filter{{Field: "status", Op: "=", Value: "paid"}}
		d.Metrics = append(d.Metrics,
			model.Metric{Name: "middle", Agg: model.Median, Field: "total"},
			model.Metric{Name: "p90", Agg: model.Percentile, Percentile: 90, Field: "total"},
			model.Metric{Name: "p12", Agg: model.Percentile, Percentile: 12.5, Field: "rate"},
			model.Metric{Name: "deviation", Agg: model.StdDev, Field: "total"},
			model.Metric{Name: "variance", Agg: model.Variance, Field: "rate"},
			model.Metric{Name: "middle_paid", Agg: model.Median, Field: "total", Filter: onlyPaid},
			model.Metric{Name: "skew", Expression: "average / middle"})
	})
	var questions []question
	for _, q := range []struct{ text, want string }{
		{text: `{"metrics":["middle","p90","p12"]}`, want: "\n13.75 | 75 | 0.625"},
		{text: `{"metrics":["deviation","variance"]}`, want: "\n40.303975 | 12.666667"},
		{text: `{"dimensions":["country"],"metrics":["middle","p90","deviation","variance"]}`,
			want: "\nBR | 1 | 80.2 | 59.68197 | 30.333333\nPT | 13.75 | 18.75 | 8.838835 | 0.5\nnull | 50 | 50 | null | null"},
		// An order is once in the median of each of its products, whatever the number of items.
		{text: `{"dimensions":["product"],"metrics":["middle","deviation","revenue","orders"]}`,
			want: "\ncap | -7.25 | null | -7.25 | 1\nink | 100 | null | 100 | 1\nnull | 25.5 | 34.648232 | 51 | 3\npen | 53.75 | 65.407377 | 107.5 | 2\npink | 20 | null | 20 | 1"},
		{text: `{"metrics":["middle","sold"],"filters":[{"field":"product","op":"!=","value":"cap"}]}`, want: "\n20 | 11"},
		{text: `{"dimensions":["size"],"metrics":["middle_paid","middle","lowest"]}`, want: "\nbig | 100 | 100 | 100\nsmall | null | 7.5 | -7.25"},
		{text: `{"dimensions":["country"],"metrics":["skew"]}`, want: "\nBR | 31.25\nPT | 1\nnull | 1"},
		{text: `{"dimensions":["country"],"metrics":["orders"],"filters":[{"field":"middle","op":">","value":10}]}`, want: "\nPT | 2\nnull | 2"},
		{text: `{"metrics":["middle","deviation"],"filters":[{"field":"country","op":"=","value":"nowhere"}]}`, want: "\nnull | null"},
	} {
		questions = append(questions, question{name: q.text, build: asked(t, m, q.text, sqlgen.Options{}), want: q.want, close: true})
	}

	return questions
}

// madeOfOthers ask for metrics that are calculated with other metrics.
func madeOfOthers(t *testing.T, prefix string) []question {
	onlyFirst, err := sqlgen.NewRowScope([]sqlgen.TableRows{
		{Name: prefix + "orders", Column: "customer_id", Values: []any{int64(1)}}, {Name: prefix + "customers", All: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := shop(t, prefix, func(d *model.Definition) {
		for name, expression := range map[string]string{
			"ticket":       "revenue / orders",
			"share":        "revenue / total(revenue)",
			"margin":       "(revenue - received) / revenue",
			"never":        "revenue / (orders - orders)",
			"whole":        "revenue / 0",
			"ticket_share": "ticket / total(ticket)",
			"per_product":  "revenue / total(products)",
			"above":        "case when ticket > total(ticket) and orders >= 2 then ticket else 0 end",
			"written":      "round(coalesce(received, 0) * 100 / total(received), 1)",
			"with_pens":    "orders_with_pens / orders",
		} {
			d.Metrics = append(d.Metrics, model.Metric{Name: name, Expression: expression})
		}
	})
	var questions []question
	for _, q := range []struct {
		text, want string
		rows       *sqlgen.RowScope
		ordered    bool
	}{
		// The ticket of all is not the sum of the tickets, nor their average.
		{text: `{"metrics":["ticket"]}`, want: "\n24.464285714285715"},
		{text: `{"dimensions":["country"],"metrics":["ticket"]}`, want: "\nBR | 31.25\nPT | 13.75\nnull | 25"},
		// An order is once in each of its products, whatever the number of items.
		{text: `{"dimensions":["product"],"metrics":["ticket"]}`, want: "\ncap | -7.25\nink | 100\nnull | 17\npen | 53.75\npink | 20"},
		{text: `{"dimensions":["country"],"metrics":["share"]}`, want: "\nBR | 0.5474452554744526\nPT | 0.16058394160583941\nnull | 0.291970802919708"},
		{text: `{"dimensions":["product"],"metrics":["share","sold"]}`,
			want: "\ncap | -0.04233576642335766 | null\nink | 0.583941605839416 | 2\nnull | 0.29781021897810217 | null\npen | 0.6277372262773723 | 9\npink | 0.11678832116788321 | 0"},
		{text: `{"metrics":["share"]}`, want: "\n1"},
		// The size of an order is an expression with values.
		{text: `{"dimensions":["size"],"metrics":["share","ticket"]}`, want: "\nbig | 0.583941605839416 | 100\nsmall | 0.4160583941605839 | 11.875"},
		{text: `{"dimensions":["country"],"metrics":["share"],"filters":[{"field":"country","op":"is_not_null"}]}`,
			want: "\nBR | 0.7731958762886598\nPT | 0.2268041237113402"},
		{text: `{"metrics":["margin"]}`, want: "\n0.25839416058394163"},
		{text: `{"dimensions":["country"],"metrics":["margin"]}`, want: "\nBR | -0.06666666666666667\nPT | 0.01818181818181818\nnull | null"},
		{text: `{"dimensions":["country"],"metrics":["never","whole"]}`, want: "\nBR | null | null\nPT | null | null\nnull | null | null"},
		{text: `{"dimensions":["country"],"metrics":["ticket_share"]}`, want: "\nBR | 1.2773722627737227\nPT | 0.5620437956204379\nnull | 1.0218978102189782"},
		// Four different products, not the sum of the ones of each country.
		{text: `{"dimensions":["country"],"metrics":["per_product"]}`, want: "\nBR | 23.4375\nPT | 6.875\nnull | 12.5"},
		{text: `{"dimensions":["country"],"metrics":["above","with_pens"]}`, want: "\nBR | 31.25 | 0.3333333333333333\nPT | 0 | 0.5\nnull | 25 | 0"},
		{text: `{"dimensions":["country"],"metrics":["written"]}`, want: "\nBR | 78.7\nPT | 21.3\nnull | 0"},
		{text: `{"dimensions":["country"],"metrics":["share"]}`, rows: onlyFirst, want: "\nBR | 1"},

		{text: `{"dimensions":["country"],"metrics":["ticket"],"orderBy":[{"ref":"ticket","dir":"desc"}],"limit":1}`, ordered: true, want: "\nBR | 31.25\nnull | 25"},
		{text: `{"dimensions":["country"],"filters":[{"field":"ticket","op":">=","value":25}]}`, want: "\nBR\nnull"},
		{text: `{"dimensions":["country"],"metrics":["orders"],"filters":[{"field":"share","op":"<","value":0.2}]}`, want: "\nPT | 2"},
	} {
		questions = append(questions, question{
			name: q.text, build: asked(t, m, q.text, sqlgen.Options{Rows: q.rows}), want: q.want, ordered: q.ordered, exact: true,
		})
	}

	return questions
}

// expressionQuestions ask each expression for each order, and the sum of the numbers.
func expressionQuestions(t *testing.T, prefix string) []question {
	var fields []func(*model.Definition)
	var questions []question
	add := func(kind model.FieldType, divides bool, expressions ...string) {
		for _, expression := range expressions {
			name := fmt.Sprintf("x%d", len(questions))
			fields = append(fields, sqlgen.WithField(name, kind, expression))
			q := question{name: expression, divides: divides}
			questions = append(questions, q)
		}
	}
	add(model.Number, false,
		"(total + 2) * -rate - 1.5", "total % 7", "id % 4", "id % 0", "rate % (id - 3)", "total % 2.5", "- - 1", "9999999999", "qty + rate",
		"case when total > 10 and not paid then 1 when status in ('paid', 'b''c') then 2.5 else null end",
		"case when status like 'p%' or status not like '%0%' then 1 end", "case when status is null then rate end",
		"case when rate > 2 then total / 4 else total end", "coalesce(total, 0.5)", "case when paid then 0.5 else rate end", "coalesce(total * 0.5, rate)",
		"cast('12.5' as number) + 1", "cast(cast(rate as text) as number)",
		"extract(year, sold_at)", "extract(quarter, sold_at)", "extract(month, sold_at)", "extract(day, sold_at)",
		"extract(hour, sold_at)", "extract(minute, sold_at)", "extract(second, sold_at)", "extract(quarter, day)",
		"date_diff(day, sold_at, '2025-01-01')", "date_diff(month, day, '2025-01-01')", "date_diff(year, day, '2025-06-01')",
		"date_diff(day, day, sold_at)", "date_diff(month, sold_at, day)",
		"coalesce(total, rate, 0)", "coalesce(qty, 0)", "nullif(total, 1)", "abs(total)", "round(total)", "round(total, 1)",
		"floor(total)", "ceil(total)", "length(status)",
		"extract(week, day)", "extract(weekday, day)", "extract(weekday, sold_at)", "extract(week, date_add(day, 3, day))",
		"sqrt(id * id)", "sqrt(total - 1000)", "ln(1)", "ln(rate - 100)", "log10(1000 * id - 1000 * id + 100)", "log10(0)", "exp(0)", "sign(total)", "power(rate, 2)",
		"power(0, -1)", "power(total - total - 4, 0.5)", "power(-2, 3)", "greatest(total, rate)", "least(total, rate, 3)", "greatest(total, rate, id, 5.5)",
		"case when contains(status, 'AI') then 1 else 0 end", "case when starts_with(status, 'Pa') then 1 else 0 end",
		"case when ends_with(status, 'EN') then 1 else 0 end", "case when contains(status, '%') then 1 end",
		"date_diff(day, day, today())")
	add(model.Number, true, "total / rate", "total / 3", "rate / 3", "1 / 3", "total / 0", "(total + 1) / (rate - 2)", "round(rate / 3, 2)")
	// Only integers and dates look the same as text: 7.50 is 7.5 in SQLite, where a column
	// has no decimals, and true is 1 in MySQL.
	add(model.String, false,
		"cast(rate as text)", "cast(day as text)", "concat(lower(country), ' - ', upper(trim(status)))", "concat('a', cast(rate as text))",
		"substr(status, 2)", "substr(status, 2, 2)", "coalesce(status, 'none')", "nullif(status, 'paid')",
		"replace(status, 'a', 'A')", "replace(status, 'A', '-')", "left(status, 2)", "text_before(status, 'a')", "text_after(status, 'a')", "text_after(concat('ana@shop.com/', status), '@')", "text_before(text_after('https://shop.com/a/b', '://'), '/')", "text_after('São João da', ' ')", "text_before(status, 'none')", "text_after(status, 'none')", "text_before(status, '')", "text_after(country, status)", "right(status, 3)", "right(status, 50)", "least(status, 'open')",
		"case when paid then 'yes' when not paid then 'no' else '?' end", "case when day > '2025-01-01' then status end")
	add(model.Date, false, "cast('2025-01-31' as date)", "cast(sold_at as date)", "coalesce(day, cast('2025-01-31' as date))",
		"date_trunc(week, day)", "date_trunc(month, sold_at)", "date_trunc(quarter, day)", "date_trunc(year, '2025-07-09')", "date_trunc(day, sold_at)",
		"date_add(day, -1, day)", "date_add(week, 2, sold_at)", "date_add(month, 2, day)", "date_add(month, -id, day)", "date_add(quarter, 1, '2025-11-30')",
		"date_add(year, 1, day)", "today()", "greatest(day, cast('2025-01-31' as date))")
	add(model.Boolean, false, "total is null", "paid = true", "paid <> false and rate > 2", "status not in ('paid', 'open')", "not (rate >= 2 or paid)")

	m := shop(t, prefix, fields...)
	for i := range questions {
		questions[i].build = asked(t, m, fmt.Sprintf(`{"dimensions":["id","x%d"]}`, i), sqlgen.Options{Now: time.Date(2025, 3, 1, 2, 0, 0, 0, time.UTC)})
	}
	// A field with a time is read on the clocks of the organization, as in the groups of a
	// chart: the first order was on the last day of the year in São Paulo, at 23:30.
	for expression, want := range map[string]string{
		"extract(year, sold_at) * 10000 + extract(month, sold_at) * 100 + extract(day, sold_at)": "20241231",
		"extract(hour, sold_at) * 100 + extract(minute, sold_at)":                                "2330",
		"extract(weekday, moment)":                                  "2",
		"date_diff(year, sold_at, '2025-06-01')":                    "-1",
		"date_diff(day, cast(sold_at as date), '2025-01-01')":       "-1",
		"date_diff(day, date_trunc(month, sold_at), '2025-01-01')":  "-31",
		"date_diff(day, date_add(day, 1, sold_at), '2025-01-01')":   "0",
		"date_diff(day, today(), '2025-03-01')":                     "-1",
		"case when extract(hour, coalesced) = 23 then 1 else 0 end": "1",
	} {
		m := shop(t, prefix, sqlgen.WithField("coalesced", model.Datetime, "coalesce(sold_at, sold_at)"), sqlgen.WithField("x", model.Number, expression))
		q := question{name: "in São Paulo: " + expression, want: "\n1 | " + want, skip: map[string]string{sqlgen.SQLite: "it has no zones"}}
		q.build = asked(t, m, `{"dimensions":["id","x"],"filters":[{"field":"id","op":"=","value":1}]}`,
			sqlgen.Options{Now: time.Date(2025, 3, 1, 2, 0, 0, 0, time.UTC), Timezone: "America/Sao_Paulo"})
		questions = append(questions, q)
	}

	return questions
}

func filterQuestions(t *testing.T, prefix string) []question {
	m := shop(t, prefix)
	var questions []question
	for field, filters := range map[string][]string{
		"status": {
			`"op":"=","value":"paid"`, `"op":"!=","value":"paid"`, `"op":"in","value":["paid","open",501]`,
			`"op":"not_in","value":["paid"]`, `"op":"is_null"`, `"op":"is_not_null"`, `"op":"contains","value":"PA"`, `"op":"starts_with","value":"_"`,
			`"op":"starts_with","value":"50"`, `"op":"ends_with","value":"\\"`, `"op":"contains","value":"a-z"`,
			`"op":"=","value":"' or 1=1 --"`, `"op":"=","value":501`,
		},
		"total": {
			`"op":"=","value":7.5`, `"op":"=","value":"7.5"`, `"op":">","value":9`, `"op":"<=","value":"1e1"`, `"op":"in","value":["7.5",1]`,
			`"op":"not_in","value":[100,-7.25]`, `"op":"between","value":[-8,"7.5"]`, `"op":"<","value":9999999999`, `"op":"is_null"`,
			`"op":"<","value":"99999999999999999999"`,
		},
		"rate":    {`"op":">","value":2.5`, `"op":"=","value":2.0`, `"op":"<","value":9999999999`, `"op":"between","value":[0.5,3]`},
		"paid":    {`"op":"=","value":true`, `"op":"!=","value":true`, `"op":"=","value":0`, `"op":"in","value":[true,false]`, `"op":"is_null"`},
		"day":     {`"op":"=","value":"2025-01-01"`, `"op":">=","value":"2025-01-01T10:00"`, `"op":"between","value":["2024-12-29","2025-02-10"]`},
		"sold_at": {`"op":">=","value":"2025-02-10"`, `"op":"<","value":"2025-02-10 12:00"`, `"op":"=","value":"2025-03-09T04:30"`, `"op":"!=","value":"2025-03-09 04:30:00"`},
		"product": {`"op":">","value":"ink"`, `"op":"contains","value":"INK"`, `"op":"ends_with","value":"n"`, `"op":"is_null"`},
		"size":    {`"op":"=","value":"big"`},
		"value":   {`"op":">","value":20`},
	} {
		for _, filter := range filters {
			text := fmt.Sprintf(`{"dimensions":["id"],"filters":[{"field":"%s",%s}]}`, field, filter)
			questions = append(questions, question{name: text, build: asked(t, m, text, sqlgen.Options{})})
		}
	}

	return questions
}

// calendarQuestions count the orders by period. The zones are compared with the ones of
// Go: SQLite has none.
func calendarQuestions(t *testing.T, prefix string) []question {
	m := shop(t, prefix)
	var questions []question
	for _, bucket := range []string{"hour", "day", "week", "month", "quarter", "year", sqlgen.HourOfDay, sqlgen.DayOfWeek, sqlgen.MonthOfYear} {
		text := fmt.Sprintf(`{"dimensions":[{"field":"%%s","bucket":"%s"}],"metrics":["orders"]}`, bucket)
		if !strings.HasPrefix(bucket, "hour") {
			// A date has no clock to change.
			plain := fmt.Sprintf(text, "day")
			questions = append(questions, question{name: plain, build: asked(t, m, plain, sqlgen.Options{Timezone: "Asia/Tokyo"})})
		}

		for _, zone := range []string{"UTC", "America/Sao_Paulo", "America/New_York", "Europe/Lisbon", "Asia/Kolkata", "Pacific/Auckland"} {
			for _, field := range []string{"sold_at", "moment"} {
				q := question{name: fmt.Sprintf(text, field) + " " + zone, want: periods(t, bucket, zone)}
				q.build = asked(t, m, fmt.Sprintf(text, field), sqlgen.Options{Timezone: zone, Now: time.Now()})
				if zone != "UTC" {
					q.skip = map[string]string{sqlgen.SQLite: "it has no time zones"}
				}
				questions = append(questions, q)
			}
		}
	}
	for text, want := range map[string]string{
		`{"field":"total","bucket":"range","step":10}`:   "\nnull | 1\n-10 | 1\n0 | 2\n20 | 1\n50 | 1\n100 | 1",
		`{"field":"total","bucket":"range","step":2.5}`:  "\nnull | 1\n-7.5 | 1\n0 | 1\n7.5 | 1\n20 | 1\n50 | 1\n100 | 1",
		`{"field":"total","bucket":"range","step":0.05}`: "\nnull | 1\n-7.25 | 1\n1 | 1\n7.5 | 1\n20 | 1\n50 | 1\n100 | 1",
		// Integers, which some databases divide without decimals.
		`{"field":"rate","bucket":"range","step":3}`: "\nnull | 1\n0 | 3\n3 | 2\n9 | 1",
	} {
		text = `{"dimensions":[` + text + `],"metrics":["orders"]}`
		questions = append(questions, question{name: text, want: want, build: asked(t, m, text, sqlgen.Options{}), ordered: true})
	}

	return questions
}

// filteredDays: a filter leaves the same bars that a chart without it shows, no more and
// no less.
func filteredDays(t *testing.T, prefix string) []question {
	field := func(name string, kind model.FieldType) model.Field {
		return model.Field{Name: name, Label: name, Type: kind, Table: "v", Column: name}
	}
	m, err := sqlgen.Prepare(model.Definition{
		Primary: "v", Tables: []model.Table{{Alias: "v", Name: prefix + "visits"}},
		Fields:  []model.Field{field("sold_at", model.Datetime), field("moment", model.Datetime), field("day", model.Date)},
		Metrics: []model.Metric{{Name: "visits", Label: "visits", Agg: model.Count, Field: model.AllRows}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var questions []question
	// The weeks of an organization, from Sunday, from Wednesday and from Saturday, and the one of today.
	for _, first := range []int{6, 2, 5} {
		for _, name := range []string{"sold_at", "day"} {
			for _, filter := range []string{"", `,"filters":[{"field":"` + name + `","op":"=","value":"this-week"}]`} {
				now := time.Date(2018, 11, 4, 12, 0, 0, 0, time.UTC)
				begin := func(day time.Time) string {
					monday, _ := time.Parse(time.DateOnly, periodOf(day.AddDate(0, 0, -first), "week"))

					return monday.AddDate(0, 0, first).Format(time.DateOnly)
				}
				counts := map[string]int{}
				for _, visit := range visits() {
					if week := begin(visit); filter == "" || week == begin(now) {
						counts[week]++
					}
				}
				text := fmt.Sprintf(`{"dimensions":[{"field":"%s","bucket":"week"}],"metrics":["visits"]%s}`, name, filter)
				options := sqlgen.Options{Now: now, Week: period.Week(first)}
				questions = append(questions, question{name: fmt.Sprint(text, " from ", first), want: lines(counts), build: asked(t, m, text, options)})
			}
		}
	}
	for _, zone := range []string{"", "UTC", "America/Sao_Paulo", "Europe/Lisbon", "Asia/Kolkata", "Pacific/Auckland"} {
		location, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		// Today is the 5th of November in UTC, and still the 4th in São Paulo.
		now := time.Date(2018, 11, 5, 1, 0, 0, 0, time.UTC)
		today := func(before int) string { return now.In(location).AddDate(0, 0, -before).Format(time.DateOnly) }
		for _, filter := range []struct {
			text string
			keep func(day string) bool
		}{
			{`"op":"=","value":"2018-02-17"`, func(day string) bool { return day == "2018-02-17" }}, // 25 hours in São Paulo
			{`"op":"=","value":"2018-11-04"`, func(day string) bool { return day == "2018-11-04" }}, // 23
			{`"op":"=","value":"2025-03-30"`, func(day string) bool { return day == "2025-03-30" }}, // 23 in Lisbon
			{`"op":"=","value":"2025-10-26"`, func(day string) bool { return day == "2025-10-26" }}, // 25
			{`"op":"!=","value":"2025-10-26"`, func(day string) bool { return day != "2025-10-26" }},
			{`"op":"in","value":["2018-02-18","2025-03-31"]`, func(day string) bool { return day == "2018-02-18" || day == "2025-03-31" }},
			{`"op":"not_in","value":["2018-02-18","2025-03-31"]`, func(day string) bool { return day != "2018-02-18" && day != "2025-03-31" }},
			{`"op":">","value":"2018-11-04"`, func(day string) bool { return day > "2018-11-04" }},
			{`"op":">=","value":"2018-11-04"`, func(day string) bool { return day >= "2018-11-04" }},
			{`"op":"<","value":"2018-11-04"`, func(day string) bool { return day < "2018-11-04" }},
			{`"op":"<=","value":"2018-11-04"`, func(day string) bool { return day <= "2018-11-04" }},
			{`"op":"between","value":["2018-10-29","2018-11-04"]`, func(day string) bool { return day >= "2018-10-29" && day <= "2018-11-04" }}, // a week
			{`"op":"between","value":["2025-03-01","2025-03-31"]`, func(day string) bool { return day[:7] == "2025-03" }},                       // a month
			{`"op":"=","value":"last-1-days-with-current"`, func(day string) bool { return day == today(0) }},
			{`"op":"=","value":"last-2-days-with-current"`, func(day string) bool { return day == today(0) || day == today(1) }},
		} {
			for _, name := range []string{"sold_at", "moment", "day"} {
				for _, bucket := range []string{"day", "week", "month"} {
					text := fmt.Sprintf(`{"dimensions":[{"field":"%[1]s","bucket":"%[2]s"}],"metrics":["visits"],"filters":[{"field":"%[1]s",%[3]s}]}`, name, bucket, filter.text)
					counts := map[string]int{}
					for _, visit := range visits() {
						if name != "day" {
							visit = visit.In(location)
						}
						if filter.keep(visit.Format(time.DateOnly)) {
							counts[periodOf(visit, bucket)]++
						}
					}
					q := question{name: text + " " + zone, want: lines(counts)}
					q.build = asked(t, m, text, sqlgen.Options{Timezone: zone, Now: now})
					if name != "day" && location != time.UTC {
						q.skip = map[string]string{sqlgen.SQLite: "it has no time zones"}
					}
					questions = append(questions, q)
				}
			}
		}
	}

	return questions
}

func periodOf(moment time.Time, bucket string) string {
	year, month, day := moment.Date()
	switch bucket {
	case "hour":
		return moment.Format("2006-01-02 15") + ":00:00"
	case sqlgen.HourOfDay:
		return strconv.Itoa(moment.Hour())
	case sqlgen.DayOfWeek:
		return strconv.Itoa((int(moment.Weekday())+6)%7 + 1)
	case sqlgen.MonthOfYear:
		return strconv.Itoa(int(month))
	case "week":
		day -= (int(moment.Weekday()) + 6) % 7
	case "month":
		day = 1
	case "quarter":
		month, day = month-(month-1)%3, 1
	case "year":
		month, day = 1, 1
	}

	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
}

func lines(counts map[string]int) string {
	var lines []string
	for period, count := range counts {
		lines = append(lines, fmt.Sprintf("%s | %d", period, count))
	}
	slices.Sort(lines)

	return "\n" + strings.Join(lines, "\n")
}

func periods(t *testing.T, bucket, zone string) string {
	t.Helper()
	location, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, sale := range sales {
		if sale == nil {
			counts["null"]++

			continue
		}
		moment, err := time.Parse(time.DateTime, sale.(string))
		if err != nil {
			t.Fatal(err)
		}
		counts[periodOf(moment.In(location), bucket)]++
	}

	return lines(counts)
}

// otherQuestions are the ones that do not come from sqlgen.Build over tables.
func otherQuestions(t *testing.T, prefix string) []question {
	m := shop(t, prefix)
	everyRow := sqlgen.Options{MaxRows: 1000, Rows: sqlgen.EveryRow}
	var questions []question

	for _, text := range []string{
		`{"rows":["country"],"cols":["product"],"values":["revenue","average"],"options":{"rowTotals":true}}`,
		`{"rows":["country",{"field":"day","bucket":"month"}],"values":["average","orders"],"filters":[{"field":"total","op":">","value":0}]}`,
	} {
		value, err := ordered.Decode([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		spec, err := pivot.Parse(value)
		if err != nil {
			t.Fatal(err)
		}
		questions = append(questions, question{name: "pivot " + text, ordered: true, divides: true, build: func(engine string) (*sqlgen.Query, error) {
			plan, err := pivot.New(m, spec, engine, everyRow)
			if err != nil {
				return nil, err
			}

			return plan.Query, nil
		}})
	}

	overSQL := func(condition string) *sqlgen.Model {
		m, err := sqlgen.Prepare(model.Definition{
			Base: "sql",
			SQL: "select o.id, o.status, o.total, c.country from " + prefix + "orders o join " + prefix +
				"customers c on c.id = o.customer_id where " + condition + "; -- the end",
			Params: []model.Param{{Name: "country", Type: model.String}},
			Fields: []model.Field{
				{Name: "country", Type: model.String, Column: "country"}, {Name: "total", Type: model.Number, Column: "total"},
				{Name: "double", Type: model.Number, Expression: "total * 2"},
			},
			Metrics: []model.Metric{{Name: "all", Agg: model.Sum, Field: "double"}},
		})
		if err != nil {
			t.Fatal(err)
		}

		return m
	}
	const byCountry = `{"dimensions":["country","double"],"metrics":["all"],"filters":[{"field":"total","op":">","value":5}]}`
	questions = append(questions,
		question{name: "a model with its own SQL", want: "\nPT | 15 | 15\nPT | 40 | 40",
			build: asked(t, overSQL("c.country = :country"), byCountry, sqlgen.Options{Params: map[string]any{"country": "PT"}})},
		question{name: "a parameter without a value", want: "\nBR | 200 | 200\nPT | 15 | 15\nPT | 40 | 40\nnull | 100 | 100",
			build: asked(t, overSQL("(:country is null or c.country = :country)"), byCountry, sqlgen.Options{Params: map[string]any{"country": nil}})})

	// These queries do not describe their columns.
	described := func(query *sqlgen.Query, err error, kinds ...model.FieldType) (*sqlgen.Query, error) {
		if err == nil {
			for _, kind := range kinds {
				query.Columns = append(query.Columns, sqlgen.Column{Type: kind})
			}
		}

		return query, err
	}
	questions = append(questions,
		question{name: "profile", want: "\n7 | 6 | 6 | -7.25 | 100 | 6 | 6 | 6 | 6 | 2024-02-29 | 2025-12-31",
			skip: map[string]string{sqlgen.Druid: "its days are texts, which have no smallest"},
			build: func(engine string) (*sqlgen.Query, error) {
				query, err := sqlgen.Profile(sqlgen.EveryRow, prefix+"orders", engine, []sqlgen.ProfileColumn{
					{Name: "total", Type: model.Number}, {Name: "status", Type: model.String}, {Name: "day", Type: model.Date},
				}, 100)

				return described(query, err, model.Number, model.Number, model.Number, model.Number, model.Number,
					model.Number, model.Number, model.Number, model.Number, model.Date, model.Date)
			}},
		question{name: "labels", want: "\n1 | BR\n3 | null", build: func(engine string) (*sqlgen.Query, error) {
			query, err := sqlgen.Labels(sqlgen.EveryRow, prefix+"customers", engine, "id", "country", []any{int64(1), int64(3), int64(9)})

			return described(query, err, model.Number, model.String)
		}},
		question{name: "preview", want: "\n1 | BR\n2 | PT\n3 | null", skip: map[string]string{sqlgen.MongoDB: "each document has a key too", sqlgen.Druid: "each row has a moment too"}, build: func(engine string) (*sqlgen.Query, error) {
			query, err := sqlgen.Preview(sqlgen.EveryRow, prefix+"customers", engine, 5)

			return described(query, err, model.Number, model.String)
		}})

	return questions
}
