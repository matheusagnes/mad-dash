package sqlgen

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"app/engine/model"
	"app/engine/phpjson"
)

// shop is orders with the customer of each, their items, and payments of which nobody
// said how many an order has.
func shop(t testing.TB, change ...func(*model.Definition)) *Model {
	t.Helper()
	column := func(name string, kind model.FieldType, table string) model.Field {
		return model.Field{Name: name, Label: name, Type: kind, Table: table, Column: name}
	}
	metric := func(name string, agg model.Aggregation, field string, filters ...model.Filter) model.Metric {
		return model.Metric{Name: name, Label: name, Agg: agg, Field: field, Filter: filters}
	}
	on := func(left, right string) []model.Pair { return []model.Pair{{Left: left, Right: right}} }
	definition := model.Definition{
		Primary: "o",
		Tables: []model.Table{
			{Alias: "o", Name: "orders", Key: []string{"id"}},
			{Alias: "c", Name: "customers", Key: []string{"id"}},
			{Alias: "i", Name: "items", Key: []string{"id"}},
			{Alias: "p", Name: "payments"},
		},
		Joins: []model.Join{
			{Left: "o", Right: "c", Type: model.InnerJoin, Cardinality: model.One, On: on("customer_id", "id")},
			{Left: "o", Right: "i", Type: model.LeftJoin, Cardinality: model.Many, On: on("id", "order_id")},
			{Left: "p", Right: "o", Type: model.LeftJoin, On: on("order_id", "id")},
		},
		Fields: []model.Field{
			column("total", model.Number, "o"), column("rate", model.Number, "o"), column("status", model.String, "o"),
			column("paid", model.Boolean, "o"), column("day", model.Date, "o"), column("sold_at", model.Datetime, "o"),
			column("country", model.String, "c"),
			column("product", model.String, "i"), column("qty", model.Number, "i"),
			column("amount", model.Number, "p"),
			{Name: "value", Label: "value", Type: model.Number, Expression: "qty * rate"},
			{Name: "one", Label: "one", Type: model.Number, Expression: "1"},
			{Name: "size", Label: "size", Type: model.String, Expression: "case when total > 50 then 'big' else 'small' end"},
		},
		Metrics: []model.Metric{
			metric("orders", model.Count, model.AllRows),
			metric("revenue", model.Sum, "total"),
			metric("highest", model.Max, "total"),
			metric("sold", model.Sum, "qty"),
			metric("sold_value", model.Sum, "value"),
			metric("ones", model.Sum, "one"),
			metric("received", model.Sum, "amount"),
			metric("sold_paid", model.Sum, "qty", model.Filter{Field: "paid", Op: "=", Value: true}),
			metric("orders_with_pens", model.Count, model.AllRows, model.Filter{Field: "product", Op: "=", Value: "pen"}),
		},
	}
	for _, change := range change {
		change(&definition)
	}
	m, err := Prepare(definition)
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func withField(name string, kind model.FieldType, expression string) func(*model.Definition) {
	return func(d *model.Definition) {
		d.Fields = append(d.Fields, model.Field{Name: name, Label: name, Type: kind, Expression: expression})
	}
}

func parse(t testing.TB, question string) Question {
	t.Helper()
	value, err := phpjson.Decode([]byte(question))
	if err != nil {
		t.Fatal(err)
	}
	q, err := ParseQuestion(value)
	if err != nil {
		t.Fatal(err)
	}

	return q
}

func TestNumbersOfAnInventedShop(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1) // each connection would have its own memory
	if _, err := db.Exec(`
		create table orders (id, customer_id, total, rate, status, paid, day, sold_at);
		create table customers (id, country);
		create table items (id, order_id, product, qty);
		create table payments (order_id, amount);
		insert into orders values
			(1, 1, 100, 10, 'paid', 1, '2025-01-01', '2025-01-01 02:30:00'),
			(2, 2, 7, 2, '50%_\', 0, '2025-02-10', '2025-02-10 12:00:00'),
			(3, 1, 1, 1, 'open', 1, null, null);
		insert into customers values (1, 'BR'), (2, 'PT');
		insert into items values (1, 1, 'ink', 2), (2, 1, 'pen', 3), (3, 1, 'pen', 5), (4, 2, 'pen', 1);
		insert into payments values (1, 60), (1, 40), (2, 7)`); err != nil {
		t.Fatal(err)
	}

	onlyBrazil, err := NewRowScope([]TableRows{
		{Name: "orders", Column: "customer_id", Values: []any{int64(1)}},
		{Name: "customers", All: true}, {Name: "items", All: true}, {Name: "payments", Column: "order_id"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := shop(t, withField("half", model.Number, "total / 2"))
	for _, test := range []struct {
		question string
		rows     *RowScope
		want     string
	}{
		{question: `{"metrics":["orders","revenue"]}`, want: "[3 108]"},
		// Joined to its items, an order appears once for each.
		{question: `{"dimensions":["country"],"metrics":["orders","revenue","sold"]}`, want: "[BR 2 101 10] [PT 1 7 1]"},
		{question: `{"dimensions":["product"],"metrics":["orders","revenue","ones"]}`, want: "[<nil> 1 1 1] [ink 1 100 1] [pen 2 107 2]"},
		// Each item counts, although the paid orders are what the filter reads.
		{question: `{"metrics":["sold_paid"]}`, want: "[10]"},
		// The rate of the order and the quantity of the item: 2*10 + 3*10 + 5*10 + 1*2.
		{question: `{"metrics":["sold_value","revenue"]}`, want: "[102 108]"},
		{question: `{"metrics":["orders_with_pens","orders"]}`, want: "[2 3]"},
		{question: `{"metrics":["orders"],"filters":[{"field":"product","op":"is_not_null"}]}`, want: "[2]"},
		{question: `{"dimensions":["country"],"metrics":["highest"],"filters":[{"field":"revenue","op":">","value":50}]}`, want: "[BR 100]"},
		{question: `{"dimensions":["size"],"metrics":["orders"]}`, want: "[big 1] [small 2]"},
		{question: `{"dimensions":["half"]}`, want: "[0.5] [3.5] [50]"},
		{question: `{"dimensions":["status"],"filters":[{"field":"status","op":"contains","value":"0%_\\"}]}`, want: `[50%_\]`},
		{question: `{"dimensions":["status"],"filters":[{"field":"status","op":"starts_with","value":"_"}]}`, want: ""},
		{question: `{"metrics":["orders"],"filters":[{"field":"total","op":"in","value":["7",1.0]}]}`, want: "[2]"},
		{question: `{"metrics":["orders"],"filters":[{"field":"paid","op":"=","value":true}]}`, want: "[2]"},
		{question: `{"dimensions":[{"field":"day","bucket":"week"}],"metrics":["orders"]}`, want: "[2024-12-30 1] [2025-02-10 1] [<nil> 1]"},
		{question: `{"metrics":["orders","revenue"]}`, rows: onlyBrazil, want: "[2 101]"},
		{question: `{"metrics":["received"]}`, rows: onlyBrazil, want: "[<nil>]"},
	} {
		query, err := Build(m, parse(t, test.question), SQLite, Options{MaxRows: 10, Rows: test.rows})
		if err != nil {
			t.Fatalf("%s: %v", test.question, err)
		}
		if got := run(t, db, query); got != test.want {
			t.Errorf("%s\ngot  %s\nwant %s\n%s", test.question, got, test.want, query.SQL)
		}
	}

	if _, err := Build(shop(t), parse(t, `{"metrics":["orders"],"filters":[{"field":"amount","op":">","value":1}]}`), SQLite,
		Options{MaxRows: 10, Rows: &RowScope{}}); err == nil {
		t.Error("a table outside the row scope was read")
	}
}

// Lots of an item repeat the item and its order, while a lot itself appears once.
func TestOnlyTheTablesAJoinRepeatsAreDeduplicated(t *testing.T) {
	m := shop(t, func(d *model.Definition) {
		d.Tables = append(d.Tables, model.Table{Alias: "l", Name: "lots"})
		d.Joins = append(d.Joins, model.Join{
			Left: "i", Right: "l", Type: model.LeftJoin, Cardinality: model.Many, On: []model.Pair{{Left: "id", Right: "item_id"}},
		})
		d.Fields = append(d.Fields, model.Field{Name: "pieces", Type: model.Number, Table: "l", Column: "pieces"})
		d.Metrics = append(d.Metrics, model.Metric{Name: "all_pieces", Agg: model.Sum, Field: "pieces"})
	})
	for question, want := range map[string]string{
		`{"metrics":["all_pieces"]}`:                                                "[] false",
		`{"metrics":["all_pieces","sold","revenue"]}`:                               "[i o] false",
		`{"metrics":["sold","revenue"]}`:                                            "[o] false",
		`{"metrics":["received"],"filters":[{"field":"qty","op":">","value":1}]}`:   "error",
		`{"metrics":["revenue"],"filters":[{"field":"amount","op":">","value":1}]}`: "[o] false",
	} {
		got := "error"
		if query, err := Build(m, parse(t, question), PostgreSQL, Options{MaxRows: 10}); err == nil {
			got = fmt.Sprint(query.Deduplicated, query.Inflated)
		}
		if got != want {
			t.Errorf("%s: got %s, want %s", question, got, want)
		}
	}
}

func run(t *testing.T, db *sql.DB, query *Query) string {
	t.Helper()
	rows, err := db.Query(query.SQL, query.Args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, query.SQL)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		values := make([]any, len(query.Columns))
		targets := make([]any, len(values))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprint(values))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)

	return strings.Join(out, " ")
}
