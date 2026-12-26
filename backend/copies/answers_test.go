package copies_test

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/copies"
	"app/engine/dbtest"
	"app/engine/model"
	"app/engine/rollup"
	"app/engine/sqlgen"
	"app/engine/transport"
)

var plenty = copies.Limits{Rows: 100_000, Bytes: 50 << 20}

// world is a source with its tables, and the file of the organization.
type world struct {
	database dbtest.Database
	pools    *transport.Pools
	source   transport.Source
	prefix   string
	file     copies.File
}

func newWorld(t *testing.T, d dbtest.Database) *world {
	t.Helper()
	w := &world{
		database: d, source: d.Source(t), prefix: "mc" + strconv.FormatInt(time.Now().UnixNano(), 36) + "_",
		pools: transport.NewPools(transport.Settings{Connect: 10 * time.Second, Statement: 20 * time.Second, Open: 4, Idle: time.Minute}),
		file:  copies.File{Path: filepath.Join(t.TempDir(), "uploads", "org.sqlite")},
	}
	t.Cleanup(w.pools.Close)
	const integer, text = "integer", "varchar(20)"
	w.table(t, "customers", [][2]string{{"id", integer}, {"country", text}}, [][]any{{1, "BR"}, {2, "PT"}, {3, nil}, {4, "Ásia"}})
	w.table(t, "items", [][2]string{{"id", integer}, {"order_id", integer}, {"product", text}, {"qty", integer}}, items())
	w.table(t, "orders", [][2]string{
		{"id", integer}, {"customer_id", integer}, {"total", "numeric(10, 2)"}, {"rate", integer},
		{"status", text}, {"paid", d.Boolean}, {"day", "date"}, {"sold_at", d.Datetime},
	}, orders())

	return w
}

func (w *world) table(t *testing.T, name string, columns [][2]string, rows [][]any) {
	t.Helper()
	name = w.prefix + name
	t.Cleanup(func() {
		if _, err := w.pools.Run(context.Background(), w.source, w.database.Drop(name)); err != nil {
			t.Errorf("the table %s stays behind: %v", name, err)
		}
	})
	w.run(t, w.database.Create(name, columns...))
	for part := range slices.Chunk(rows, 50) {
		statements, args := w.database.Insert(name, part)
		for i, statement := range statements {
			if _, err := w.pools.Run(t.Context(), w.source, statement, args[i]...); err != nil {
				t.Fatalf("%v\n%s\n%v", err, statement, args[i])
			}
		}
	}
}

func (w *world) run(t *testing.T, query string, args ...any) [][]any {
	t.Helper()
	query, args = w.database.Native(query, args)
	result, err := w.pools.Run(t.Context(), w.source, query, args...)
	if err != nil {
		t.Fatalf("%v\n%s\n%v", err, query, args)
	}

	return result.Rows
}

// orders are always the same. Their moments, in UTC, are around the changes of the clocks
// of São Paulo in 2018, and on another day there for a few hours of each one.
func orders() [][]any {
	random := rand.New(rand.NewPCG(1, 2))
	maybe := func(value any) any {
		if random.IntN(9) == 0 {
			return nil
		}

		return value
	}
	statuses := []any{"007", "7", "7.0", "paid", "Paid", " x", "50%", "2018-02-18", "open"}
	var rows [][]any
	for i := range 400 {
		from := time.Date(2018, 2, 10, 0, 0, 0, 0, time.UTC)
		if i%2 == 0 {
			from = time.Date(2018, 10, 28, 0, 0, 0, 0, time.UTC)
		}
		at := from.Add(time.Duration(random.IntN(20*24*60)) * time.Minute)
		text := at.Format(time.DateTime)
		if i%5 == 0 {
			text += ".25"
		}
		rows = append(rows, []any{
			i, maybe(1 + random.IntN(5)), maybe(float64(random.IntN(200_000)-50_000) / 100), maybe(random.IntN(4)),
			maybe(statuses[random.IntN(len(statuses))]), maybe(random.IntN(2) == 0),
			maybe(from.AddDate(0, 0, random.IntN(75)).Format(time.DateOnly)), maybe(text),
		})
	}

	return rows
}

func items() [][]any {
	random := rand.New(rand.NewPCG(3, 4))
	var rows [][]any
	for i := range 700 {
		rows = append(rows, []any{i, random.IntN(420), []any{"ink", "pen", "cap", nil}[random.IntN(4)], random.IntN(6)})
	}

	return rows
}

func (w *world) model(t *testing.T, change ...func(*model.Definition)) *sqlgen.Model {
	t.Helper()
	column := func(name string, kind model.FieldType, table string) model.Field {
		return model.Field{Name: name, Label: "The " + name, Type: kind, Table: table, Column: name}
	}
	metric := func(name string, agg model.Aggregation, field string, filters ...model.Filter) model.Metric {
		return model.Metric{Name: name, Label: "The " + name, Agg: agg, Field: field, Filter: filters}
	}
	definition := model.Definition{
		Primary: "o",
		Tables: []model.Table{
			{Alias: "o", Name: w.prefix + "orders", Key: []string{"id"}},
			{Alias: "c", Name: w.prefix + "customers", Key: []string{"id"}},
		},
		Joins: []model.Join{
			{Left: "o", Right: "c", Type: model.LeftJoin, Cardinality: model.One, On: []model.Pair{{Left: "customer_id", Right: "id"}}},
		},
		Fields: []model.Field{
			column("total", model.Number, "o"), column("rate", model.Number, "o"), column("status", model.String, "o"),
			column("paid", model.Boolean, "o"), column("day", model.Date, "o"), column("sold_at", model.Datetime, "o"),
			column("country", model.String, "c"),
			{Name: "value", Label: "value", Type: model.Number, Expression: "total * rate"},
			{Name: "size", Label: "size", Type: model.String, Expression: "case when total > 500 then 'big' else 'small' end"},
		},
		Metrics: []model.Metric{
			metric("orders", model.Count, model.AllRows),
			metric("revenue", model.Sum, "total"),
			metric("ticket", model.Avg, "total"),
			metric("lowest", model.Min, "total"),
			metric("highest", model.Max, "total"),
			metric("worth", model.Sum, "value"),
			metric("sold", model.Count, "sold_at"),
			metric("first_day", model.Min, "day"),
			metric("last_sale", model.Max, "sold_at"),
			metric("last_status", model.Max, "status"),
			metric("countries", model.CountDistinct, "country"),
			metric("rates", model.CountDistinct, "rate"),
			metric("paid_revenue", model.Sum, "total", model.Filter{Field: "paid", Op: "=", Value: true}),
			metric("paid_ticket", model.Avg, "total", model.Filter{Field: "paid", Op: "=", Value: true}),
			metric("late", model.Count, model.AllRows, model.Filter{Field: "sold_at", Op: ">", Value: "2018-11-03"}),
			metric("sevens", model.Count, model.AllRows, model.Filter{Field: "status", Op: "in", Value: []any{"7", "007"}}),
			{Name: "per_order", Label: "per_order", Expression: "revenue / orders"},
			{Name: "order_share", Label: "order_share", Expression: "orders / total(orders)"},
			{Name: "range", Label: "range", Expression: "coalesce(highest - lowest, 0) + per_order * 2"},
			{Name: "busy", Label: "busy", Expression: "case when orders > 20 then ticket end"},
		},
	}
	for _, change := range change {
		change(&definition)
	}
	m, err := sqlgen.Prepare(definition)
	if err != nil {
		t.Fatal(err)
	}

	return m
}

// table is a copy or a rollup.
type table interface {
	copies.Table
	Fingerprint() string
	Ask(rollup.Stored, sqlgen.Question, sqlgen.Options) (*sqlgen.Query, rollup.Reason, error)
}

type made struct {
	name string
	table
	stored rollup.Stored
}

func (w *world) stream(ctx context.Context, query *sqlgen.Query) iter.Seq2[[]any, error] {
	return func(yield func([]any, error) bool) {
		sql, args := w.database.Native(query.SQL, query.Args)
		result, err := w.pools.Run(ctx, w.source, sql, args...)
		if err != nil {
			yield(nil, err)

			return
		}
		for _, row := range result.Rows {
			if !yield(row, nil) {
				return
			}
		}
	}
}

func (w *world) make(t *testing.T, name, id string, table table) made {
	t.Helper()
	if err := w.file.Make(t.Context(), id, table, w.stream, plenty, anything); err != nil {
		t.Fatalf("%s: %v", name, err)
	}

	return made{name, table, rollup.Stored{Table: id, Fingerprint: table.Fingerprint()}}
}

func (w *world) rollup(t *testing.T, source rollup.Source, id int, definition string) made {
	t.Helper()
	r, err := rollup.New(source, parse(t, definition))
	if err != nil {
		t.Fatalf("%s: %v", definition, err)
	}

	return w.make(t, definition, copies.RollupName(strconv.Itoa(id)), r)
}

func (w *world) read(t *testing.T, query *sqlgen.Query) [][]any {
	t.Helper()
	file := transport.Source{Engine: transport.SQLite, Database: w.file.Path, ReadOnly: true}
	result, err := w.pools.Run(t.Context(), file, query.SQL, query.Args...)
	if err != nil {
		t.Fatalf("%v\n%s\n%v", err, query.SQL, query.Args)
	}

	return result.Rows
}

var rollups = []string{
	`{"dimensions":["country","status","paid"],"timeDimension":{"field":"day","grain":"day"},
		"metrics":["orders","revenue","ticket","lowest","highest","worth","sold","first_day","last_sale","last_status","paid_revenue","paid_ticket","late","sevens","per_order","order_share","range","busy"]}`,
	`{"dimensions":["status","rate"],"timeDimension":{"field":"sold_at","grain":"day"},"metrics":["orders","revenue","ticket","last_sale","late","per_order","busy"]}`,
	`{"dimensions":["country"],"timeDimension":{"field":"sold_at","grain":"month"},"metrics":["orders","ticket","highest","first_day","last_status"]}`,
	`{"dimensions":["paid"],"timeDimension":{"field":"sold_at","grain":"week"},"metrics":["orders","revenue","sevens"]}`,
	`{"dimensions":["size","day"],"metrics":["orders","revenue","ticket","last_status"]}`,
	`{"dimensions":["country","rate"],"metrics":["orders","revenue","ticket","sold"],"filters":[{"field":"paid","op":"=","value":true}]}`,
}

// near makes a question of what a rollup stores, so that most are answered by it.
func near(random *rand.Rand, d rollup.Definition) sqlgen.Question {
	q := asks(random)
	q.Dimensions, q.Metrics, q.OrderBy = nil, nil, nil
	for _, name := range d.Dimensions {
		if random.IntN(3) > 0 {
			q.Dimensions = append(q.Dimensions, sqlgen.Dimension{Field: name})
		}
	}
	if d.Time != nil && random.IntN(3) > 0 {
		bucket := []string{d.Time.Grain, d.Time.Grain, "month", "quarter", "year"}[random.IntN(5)]
		q.Dimensions = append(q.Dimensions, sqlgen.Dimension{Field: d.Time.Field, Bucket: bucket})
	}
	for _, at := range random.Perm(len(d.Metrics))[:1+random.IntN(2)] {
		q.Metrics = append(q.Metrics, d.Metrics[at])
	}
	q.Filters = append(q.Filters[:min(len(q.Filters), random.IntN(2))], d.Filters...)

	return q
}

var now = time.Date(2018, 11, 6, 1, 30, 0, 0, time.UTC) // the day before in São Paulo

// asks makes questions. Many are refused, and that is part of the test.
func asks(random *rand.Rand) sqlgen.Question {
	pick := func(values ...any) any { return values[random.IntN(len(values))] }
	date := func() string {
		return []string{
			"2018-02-17", "2018-02-18", "2018-03-01", "2018-10-29", "2018-11-01", "2018-11-04", "2018-11-05", "2018-11-30", "2018-12-01",
		}[random.IntN(9)]
	}
	var q sqlgen.Question
	for range random.IntN(4) {
		field := pick("status", "country", "paid", "rate", "size", "day", "day", "sold_at", "sold_at", "sold_at").(string)
		dimension := sqlgen.Dimension{Field: field}
		if field == "sold_at" || field == "day" && random.IntN(3) > 0 {
			dimension.Bucket = pick("day", "week", "month", "quarter", "year").(string)
		}
		if !slices.ContainsFunc(q.Dimensions, func(d sqlgen.Dimension) bool { return d.Field == field }) {
			q.Dimensions = append(q.Dimensions, dimension)
		}
	}
	names := []string{
		"orders", "orders", "revenue", "revenue", "ticket", "lowest", "highest", "worth", "sold", "first_day", "last_sale",
		"last_status", "countries", "rates", "paid_revenue", "paid_ticket", "late", "sevens",
		"per_order", "order_share", "range", "busy",
	}
	for range 1 + random.IntN(3) {
		if name := names[random.IntN(len(names))]; !slices.Contains(q.Metrics, name) {
			q.Metrics = append(q.Metrics, name)
		}
	}
	for range random.IntN(3) {
		filter := model.Filter{}
		switch filter.Field = pick("status", "country", "paid", "rate", "day", "sold_at", "sold_at", "total", "orders", "highest").(string); filter.Field {
		case "status", "country":
			filter.Op = pick("=", "!=", "in", "not_in", "is_null", "is_not_null", "contains", ">=").(string)
			filter.Value = pick("7", "007", "paid", "BR", "Ásia")
			if strings.HasSuffix(filter.Op, "in") {
				filter.Value = []any{filter.Value, "PT", "open"}
			}
		case "paid":
			filter.Op, filter.Value = pick("=", "!=").(string), true
		case "day", "sold_at":
			filter.Op = pick("=", "!=", ">", ">=", "<", "<=", "between", "in", "not_in", "is_null").(string)
			switch filter.Value = date(); filter.Op {
			case "between":
				filter.Value = []any{date(), date()}
			case "in", "not_in":
				filter.Value = []any{date(), date()}
			case "=":
				filter.Value = pick(filter.Value, "last-9-days-with-current", "last-1-week", "month-to-date", "yesterday")
			case ">=", "<":
				filter.Value = pick(filter.Value, filter.Value, filter.Value.(string)+" 00:00:00", filter.Value.(string)+" 12:00")
			}
		default:
			filter.Op, filter.Value = pick("=", "!=", ">", ">=", "<", "<=").(string), pick(int64(0), int64(2), 7.5, "3")
		}
		q.Filters = append(q.Filters, filter)
	}
	if random.IntN(2) == 0 {
		refs := slices.Clone(q.Metrics)
		for _, dimension := range q.Dimensions {
			refs = append(refs, dimension.Field)
		}
		q.OrderBy = []sqlgen.Order{{Ref: refs[random.IntN(len(refs))], Descending: random.IntN(2) == 0}}
	}

	return q
}

func TestATableGivesTheAnswerOfItsSource(t *testing.T) {
	for _, d := range dbtest.All {
		t.Run(d.Name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, d)
			m := w.model(t)
			for i, zone := range []string{"", "America/Sao_Paulo", "Asia/Kolkata"} {
				source := rollup.Source{Model: m, Connection: "1", Engine: d.Engine, Timezone: zone}
				own, err := rollup.NewCopy(source)
				if err != nil {
					t.Fatal(err)
				}
				tables := []made{w.make(t, "copy", copies.CopyName(strconv.Itoa(i)), own)}
				for j, definition := range rollups {
					tables = append(tables, w.rollup(t, source, 10*i+j, definition))
				}
				w.compare(t, m, zone, tables)
			}
		})
	}
}

func (w *world) compare(t *testing.T, m *sqlgen.Model, zone string, tables []made) {
	t.Helper()
	options := sqlgen.Options{MaxRows: 10_000, Rows: sqlgen.EveryRow, Timezone: zone, Now: now}
	random := rand.New(rand.NewPCG(5, uint64(len(zone))))
	answered, refused := map[string]int{}, map[rollup.Reason]int{}
	for i := range 1500 {
		question := asks(random)
		if definition := i % (2 * len(rollups)); definition < len(rollups) {
			question = near(random, parse(t, rollups[definition]))
		}
		var want [][]any
		for _, table := range tables {
			answer, reason, err := table.Ask(table.stored, question, options)
			if err != nil {
				t.Fatalf("%+v: %v", question, err)
			}
			if reason != "" {
				refused[reason]++

				continue
			}
			answered[table.name]++
			if want == nil {
				query, err := sqlgen.Build(m, question, w.database.Engine, options)
				if err != nil {
					t.Fatal(err)
				}
				want = w.run(t, query.SQL, query.Args...)
			}
			if got := w.read(t, answer); !w.same(answer.Columns, question, got, want) {
				t.Errorf("zone %q, %s\n%+v\ngot  %v\nwant %v\n%s", zone, table.name, question, got, want, answer.SQL)
			}
		}
	}
	t.Logf("zone %q: %d answers from the copy, %d refused %v", zone, answered["copy"], sum(refused), refused)
	for _, table := range tables {
		if answered[table.name] == 0 {
			t.Errorf("zone %q: %s answered nothing", zone, table.name)
		}
		if table.name != "copy" {
			t.Logf("%4d answers from %.60s", answered[table.name], table.name)
		}
	}
}

func sum(counts map[rollup.Reason]int) (total int) {
	for _, count := range counts {
		total += count
	}

	return total
}

// same compares the groups one by one. Without an order they come in any, and with one
// only the column it names has to follow it.
func (w *world) same(columns []sqlgen.Column, question sqlgen.Question, got, want [][]any) bool {
	if len(got) != len(want) {
		return false
	}
	for _, order := range question.OrderBy {
		at := slices.IndexFunc(columns, func(c sqlgen.Column) bool { return c.Ref == order.Ref })
		for i := range got {
			if !w.equal(columns[at], got[i][at], want[i][at]) {
				return false
			}
		}
	}
	groups := func(rows [][]any) [][]any {
		return slices.SortedFunc(slices.Values(rows), func(a, b []any) int {
			for i := range question.Dimensions {
				if order := cmp.Compare(text(columns[i], a[i]), text(columns[i], b[i])); order != 0 {
					return order
				}
			}

			return 0
		})
	}
	got, want = groups(got), groups(want)
	for i := range got {
		for j, column := range columns {
			if !w.equal(column, got[i][j], want[i][j]) {
				return false
			}
		}
	}

	return true
}

func (w *world) equal(column sqlgen.Column, got, want any) bool {
	a, b := text(column, got), text(column, want)
	if a == b {
		return true
	}
	x, errX := strconv.ParseFloat(a, 64)
	y, errY := strconv.ParseFloat(b, 64)
	tolerance := 1e-12
	if strings.HasSuffix(column.Ref, "ticket") || column.Ref == "busy" {
		tolerance = max(tolerance, w.database.Tolerance)
	}

	return errX == nil && errY == nil && math.Abs(x-y) <= tolerance*max(1, math.Abs(y))
}

func text(column sqlgen.Column, cell any) string {
	if cell == nil {
		return "null"
	}
	written := fmt.Sprint(cell)
	switch {
	case column.Type == model.Boolean:
		return map[string]string{"1": "true", "0": "false"}[written] + strings.Trim(written, "01")
	case column.Type == model.Date:
		return written[:min(len(written), len(time.DateOnly))]
	case column.Type == model.Number && !strings.Contains(column.Ref, "status"):
		if n, err := strconv.ParseFloat(written, 64); err == nil {
			return strconv.FormatFloat(n, 'f', -1, 64)
		}
	}

	return written
}
