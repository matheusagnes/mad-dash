package sqlgen

import (
	"fmt"
	"testing"

	"app/engine/model"
	"app/engine/phpjson"
)

// Shop is orders with the customer of each, their items, and payments of which nobody
// said how many an order has.
func Shop(t testing.TB, change ...func(*model.Definition)) *Model {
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

func WithField(name string, kind model.FieldType, expression string) func(*model.Definition) {
	return func(d *model.Definition) {
		d.Fields = append(d.Fields, model.Field{Name: name, Label: name, Type: kind, Expression: expression})
	}
}

func ParseText(t testing.TB, question string) Question {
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

// Lots of an item repeat the item and its order, while a lot itself appears once.
func TestOnlyTheTablesAJoinRepeatsAreDeduplicated(t *testing.T) {
	m := Shop(t, func(d *model.Definition) {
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
		if query, err := Build(m, ParseText(t, question), PostgreSQL, Options{MaxRows: 10, Rows: EveryRow}); err == nil {
			got = fmt.Sprint(query.Deduplicated, query.Inflated)
		}
		if got != want {
			t.Errorf("%s: got %s, want %s", question, got, want)
		}
	}
}
