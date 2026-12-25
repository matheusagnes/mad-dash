package sqlgen_test

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"app/engine/model"
	"app/engine/phpjson"
	"app/engine/pivot"
	"app/engine/sqlgen"
	"app/engine/transport"
)

// database is one to ask the same questions to.
type database struct {
	name, engine, variable string
	// types of the columns that are not spelled the same everywhere.
	boolean, datetime, moment string
	storage                   string // after the columns of a table
	// tolerance is for divisions and averages only. MySQL gives them four decimals more
	// than the dividend has, so 2 / 3 is 0.6667.
	tolerance float64
}

// databases starts with the one the others are compared to. The variables hold
// scheme://user:password@host:port/database, and one without its variable is left out.
var databases = []database{
	{name: "sqlite", engine: sqlgen.SQLite, boolean: "boolean", datetime: "datetime", moment: "datetime", tolerance: 1e-9},
	{name: "postgres", engine: sqlgen.PostgreSQL, variable: "MD_TEST_POSTGRES",
		boolean: "boolean", datetime: "timestamp", moment: "timestamptz", tolerance: 1e-9},
	{name: "mysql", engine: sqlgen.MySQL, variable: "MD_TEST_MYSQL",
		boolean: "boolean", datetime: "datetime(6)", moment: "datetime(6)", tolerance: 1e-4},
	{name: "mariadb", engine: sqlgen.MySQL, variable: "MD_TEST_MARIADB",
		boolean: "boolean", datetime: "datetime(6)", moment: "datetime(6)", tolerance: 1e-4},
	{name: "clickhouse", engine: sqlgen.ClickHouse, variable: "MD_TEST_CLICKHOUSE", storage: " engine = Memory",
		boolean: "boolean", datetime: "DateTime64(6, 'UTC')", moment: "DateTime64(6, 'UTC')", tolerance: 1e-9},
	{name: "sqlserver", engine: sqlgen.SQLServer, variable: "MD_TEST_SQLSERVER",
		boolean: "bit", datetime: "datetime2", moment: "datetime2", tolerance: 1e-5},
}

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
	skip    map[string]string // the reason, by engine
}

func TestEveryDatabaseGivesTheSameAnswers(t *testing.T) {
	prefix := "md" + strconv.FormatInt(time.Now().UnixNano(), 36) + "_"
	questions := slices.Concat(shopQuestions(t, prefix), expressionQuestions(t, prefix), filterQuestions(t, prefix),
		calendarQuestions(t, prefix), filteredDays(t, prefix), otherQuestions(t, prefix))

	answers := ask(t, databases[0], prefix, questions)
	for i, q := range questions {
		if q.want == "" {
			questions[i].want = answers[i]
		}
	}
	for _, d := range databases[1:] {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			ask(t, d, prefix, questions)
		})
	}
}

// ask fills a database, compares its answers with the wanted ones and returns them.
func ask(t *testing.T, d database, prefix string, questions []question) []string {
	t.Helper()
	pools := transport.NewPools(transport.Settings{Connect: 10 * time.Second, Statement: 20 * time.Second, Open: 8, Idle: time.Minute})
	t.Cleanup(pools.Close)
	source := d.source(t)
	d.fill(t, pools, source, prefix)

	answers := make([]string, len(questions))
	var group sync.WaitGroup
	queue := make(chan int)
	for range 8 {
		group.Go(func() {
			for i := range queue {
				q := questions[i]
				if q.skip[d.engine] != "" {
					continue
				}
				query, err := q.build(d.engine)
				if err != nil {
					t.Errorf("%s: %v", q.name, err)

					continue
				}
				sql, args := d.native(query.SQL, query.Args)
				result, err := pools.Run(t.Context(), source, sql, args...)
				if err != nil {
					t.Errorf("%s: %v\n%s\n%v", q.name, err, query.SQL, query.Args)

					continue
				}
				tolerance := 0.0
				if q.divides {
					tolerance = d.tolerance
				}
				answers[i] = answer(query.Columns, result.Rows, q.ordered)
				if q.want != "" && !same(answers[i], q.want, tolerance) {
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

func (d database) source(t *testing.T) transport.Source {
	t.Helper()
	if d.variable == "" {
		path := filepath.Join(t.TempDir(), "shop.sqlite")
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}

		return transport.Source{Engine: d.engine, Database: path}
	}
	text := os.Getenv(d.variable)
	if text == "" {
		t.Skip("needs " + d.variable)
	}
	address, err := url.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(address.Port())
	password, _ := address.User.Password()

	return transport.Source{
		Engine: d.engine, Host: address.Hostname(), Port: port, Database: strings.Trim(address.Path, "/"),
		Username: address.User.Username(), Password: password,
		PlainText: address.Scheme == "http", AnyCertificate: d.engine == sqlgen.SQLServer,
	}
}

func (d database) fill(t *testing.T, pools *transport.Pools, source transport.Source, prefix string) {
	t.Helper()
	// ClickHouse leaves null out of a column that does not ask for it.
	columns := map[string]string{
		"orders": "id integer null, customer_id integer null, total numeric(10, 2) null, rate integer null, status varchar(20) null, paid " +
			d.boolean + " null, day date null, sold_at " + d.datetime + " null, moment " + d.moment + " null",
		"customers": "id integer null, country varchar(20) null",
		"items":     "id integer null, order_id integer null, product varchar(20) null, qty integer null",
		"payments":  "order_id integer null, amount integer null",
		"visits":    "day date null, sold_at " + d.datetime + " null, moment " + d.moment + " null",
	}
	for name, rows := range stock() {
		table := prefix + name
		t.Cleanup(func() {
			if _, err := pools.Run(context.Background(), source, "DROP TABLE IF EXISTS "+table); err != nil {
				t.Errorf("the table %s stays behind: %v", table, err)
			}
		})
		if _, err := pools.Run(t.Context(), source, "CREATE TABLE "+table+" ("+columns[name]+")"+d.storage); err != nil {
			t.Fatal(err)
		}
		marks := "(?" + strings.Repeat(", ?", len(rows[0])-1) + ")"
		var args []any
		for _, row := range rows {
			args = append(args, row...)
			if last := len(args) - 1; (name == "orders" || name == "visits") && d.engine == sqlgen.PostgreSQL && args[last] != nil {
				args[last] = fmt.Sprint(args[last], "+00") // whatever the zone of the session is
			}
		}
		insert, args := d.native("INSERT INTO "+table+" VALUES "+marks+strings.Repeat(", "+marks, len(rows)-1), args)
		if _, err := pools.Run(t.Context(), source, insert, args...); err != nil {
			t.Fatal(err)
		}
	}
}

// native writes the ? marks and their values the way the transport wants them.
func (d database) native(query string, args []any) (string, []any) {
	parts := strings.Split(query, "?")
	named := make([]any, len(args))
	for i, arg := range args {
		mark := "?"
		named[i] = arg
		switch d.engine {
		case sqlgen.PostgreSQL:
			mark = fmt.Sprintf("$%d", i+1)
		case sqlgen.SQLServer:
			mark = fmt.Sprintf("@p%d", i+1)
		case sqlgen.ClickHouse:
			kind, text := "Nullable(String)", fmt.Sprint(arg)
			switch arg := arg.(type) {
			case nil:
				text = `\N`
			case string:
				kind, text = "String", strings.ReplaceAll(arg, `\`, `\\`)
			case bool:
				kind = "Bool"
			case int, int64:
				kind = "Int64"
			case float64:
				kind = "Float64"
			}
			mark, named[i] = fmt.Sprintf("{p%d:%s}", i+1, kind), sql.Named(fmt.Sprintf("p%d", i+1), text)
		}
		parts[i] += mark
	}

	return strings.Join(parts, ""), named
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
			model.Field{Name: "moment", Type: model.Datetime, Table: "o", Column: "moment"})
		d.Metrics = append(d.Metrics,
			model.Metric{Name: "average", Agg: model.Avg, Field: "total"},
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

// expressionQuestions ask each expression for each order, and the sum of the numbers.
func expressionQuestions(t *testing.T, prefix string) []question {
	var fields []func(*model.Definition)
	var questions []question
	add := func(kind model.FieldType, divides bool, expressions ...string) {
		for _, expression := range expressions {
			name := fmt.Sprintf("x%d", len(questions))
			fields = append(fields, sqlgen.WithField(name, kind, expression))
			q := question{name: expression, divides: divides}
			if kind == model.Boolean {
				q.skip = map[string]string{sqlgen.SQLServer: "a condition is not a value there"}
			}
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
		"floor(total)", "ceil(total)", "length(status)")
	add(model.Number, true, "total / rate", "total / 3", "rate / 3", "1 / 3", "total / 0", "(total + 1) / (rate - 2)", "round(rate / 3, 2)")
	// Only integers and dates look the same as text: 7.50 is 7.5 in SQLite, where a column
	// has no decimals, and true is 1 in MySQL.
	add(model.String, false,
		"cast(rate as text)", "cast(day as text)", "concat(lower(country), ' - ', upper(trim(status)))", "concat('a', cast(rate as text))",
		"substr(status, 2)", "substr(status, 2, 2)", "coalesce(status, 'none')", "nullif(status, 'paid')",
		"case when paid then 'yes' when not paid then 'no' else '?' end", "case when day > '2025-01-01' then status end")
	add(model.Date, false, "cast('2025-01-31' as date)", "cast(sold_at as date)", "coalesce(day, cast('2025-01-31' as date))")
	add(model.Boolean, false, "total is null", "paid = true", "paid <> false and rate > 2", "status not in ('paid', 'open')", "not (rate >= 2 or paid)")

	m := shop(t, prefix, fields...)
	for i := range questions {
		questions[i].build = asked(t, m, fmt.Sprintf(`{"dimensions":["id","x%d"]}`, i), sqlgen.Options{})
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
	for _, bucket := range []string{"day", "week", "month", "quarter", "year"} {
		text := fmt.Sprintf(`{"dimensions":[{"field":"%%s","bucket":"%s"}],"metrics":["orders"]}`, bucket)
		// A date has no clock to change.
		plain := fmt.Sprintf(text, "day")
		questions = append(questions, question{name: plain, build: asked(t, m, plain, sqlgen.Options{Timezone: "Asia/Tokyo"})})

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
			{`"op":"last_days","value":1`, func(day string) bool { return day == today(0) }},
			{`"op":"last_days","value":2`, func(day string) bool { return day == today(0) || day == today(1) }},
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
							counts[period(visit, bucket)]++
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

func period(moment time.Time, bucket string) string {
	year, month, day := moment.Date()
	switch bucket {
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
		counts[period(moment.In(location), bucket)]++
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
		value, err := phpjson.Decode([]byte(text))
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
		question{name: "preview", want: "\n1 | BR\n2 | PT\n3 | null", build: func(engine string) (*sqlgen.Query, error) {
			query, err := sqlgen.Preview(sqlgen.EveryRow, prefix+"customers", engine, 5)

			return described(query, err, model.Number, model.String)
		}})

	return questions
}
