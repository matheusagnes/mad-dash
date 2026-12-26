package model

import (
	"fmt"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/ordered"
)

const orders = `{"primary":"o","tables":[{"alias":"o","name":"orders","key":["id"]},{"alias":"c","name":"shop.customers"}],
"joins":[{"left":"o","right":"c","type":"inner","cardinality":"one","on":[{"left":"customer_id","right":"id"}]}],
"fields":[{"name":"total","type":"number","table":"o","column":"total"},{"name":"double","type":"number","expression":"total * 2"}],
"metrics":[{"name":"revenue","agg":"sum","field":"total","filter":[{"field":"total","op":">","value":0}]}]}`

const query = `{"base":"sql","sql":"select 1 as a","fields":[{"name":"a","type":"number","column":"a"}]}`

func check(t *testing.T, text string) error {
	t.Helper()
	value, err := ordered.Decode([]byte(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	definition, err := Parse(value)
	if err == nil {
		_, err = Check(definition)
	}

	return err
}

func TestRules(t *testing.T) {
	name := " must match /^[A-Za-z_][A-Za-z0-9_]{0,63}$/."
	many := func(item string, times int) string {
		var items []string
		for i := range times {
			items = append(items, fmt.Sprintf(item, i))
		}

		return strings.Join(items, ",")
	}
	for _, text := range []string{orders, query} {
		if err := check(t, text); err != nil {
			t.Fatal(err)
		}
	}

	const metric = `"metrics":[`
	const segments = `"segments":[{"name":"big","filter":[{"field":"total","op":">","value":9}]}],"metrics":[`
	for _, test := range []struct{ in, old, new, want string }{
		{orders, orders, `5`, "The definition must be an object."},
		{orders, `{"primary"`, `{"base":"view","primary"`, `"base" must be one of: tables, sql.`},
		{orders, `"primary":"o"`, `"primary":"x"`, `"primary" must name a declared table alias.`},
		{orders, `"primary":"o"`, `"primary":5`, `primary must be a text.`},

		{orders, "\n" + metric, strings.Replace(segments, `"big"`, `"b ig"`, 1), "segments[0].name" + name},
		{orders, "\n" + metric, strings.Replace(segments, `"total"`, `"totl"`, 1), "Segment 'big': filter references unknown field 'totl'."},
		{orders, "\n" + metric, strings.Replace(segments, `{"field":"total","op":">","value":9}`, ``, 1), "Segment 'big' needs at least one condition."},
		{orders, "\n" + metric, strings.Replace(segments, `{"field":"total","op":">","value":9}`, `{"segment":"big"}`, 1), "Segment 'big' cannot be made of another segment."},
		{orders, "\n" + metric, strings.Replace(segments, `"filter"`, `"description":"`+strings.Repeat("é", MaxDescription+1)+`","filter"`, 1), "segments[0].description must have at most 1000 characters."},
		{orders, metric + `{"name":"revenue","agg":"sum","field":"total","filter":[`, segments + `{"name":"revenue","agg":"sum","field":"total","filter":[{"segment":"bg"},`, "Metric 'revenue': unknown segment 'bg'."},

		// Everything that is written in a query as a name.
		{orders, `"alias":"o"`, `"alias":"o\"; drop"`, "tables[0].alias" + name},
		{orders, `"name":"orders"`, `"name":"or ders"`, "tables[0].name" + name},
		{orders, `shop.customers`, "sh`op.customers", "tables[1].schema" + name},
		{orders, `"key":["id"]`, `"key":["id","i d"]`, "tables[0].key[1]" + name},
		{orders, `"left":"customer_id"`, `"left":"a]b"`, "joins[0].on[0].left" + name},
		{orders, `"right":"id"`, `"right":"a'b"`, "joins[0].on[0].right" + name},
		{orders, `"column":"total"`, `"column":"total--"`, "fields[0].column" + name},
		{orders, `"name":"double"`, `"name":""`, "fields[1].name" + name},
		{orders, `"name":"revenue"`, `"name":"receita líquida"`, "metrics[0].name" + name},
		{query, `"column":"a"`, `"column":"a\n"`, "fields[0].column" + name},

		{orders, `"tables":[{"alias":"o","name":"orders","key":["id"]},{"alias":"c","name":"shop.customers"}],`, "", `Definition must declare a non-empty "tables" list.`},
		{orders, `{"alias":"c"`, `{"alias":"o"`, "Duplicate table alias 'o'."},
		{orders, `{"alias":"c","name":"shop.customers"}`, many(`{"alias":"t%d","name":"t"}`, 32), "Too many tables (33, max 32)."},
		{orders, `{"alias":"c"`, `5,{"alias":"c"`, "tables[1] must be an object."},
		{orders, `shop.customers`, `a.b.c`, "tables[1].name may have at most two dot-separated segments."},
		{orders, `"name":"shop.customers"`, `"name":"a.b","schema":"c"`, "tables[1]: use either a dotted name or a schema key, not both."},
		{orders, `"key":["id"]`, `"key":[]`, "tables[0].key must be a column name or a non-empty list of column names."},
		{orders, `"key":["id"]`, `"key":["id","id"]`, "tables[0].key must not repeat a column."},
		{orders, `"key":["id"]`, `"key":["id",1]`, "tables[0].key[1] must be a text."},

		{orders, `"joins":[`, `"joins":{"a":1},"x":[`, `"joins" must be a list.`},
		{orders, `"left":"o"`, `"left":"x"`, "joins[0].left must reference a declared table alias."},
		{orders, `"right":"c"`, `"right":"o"`, "joins[0] cannot join an alias to itself."},
		{orders, `"inner"`, `"cross"`, "joins[0].type must be one of: left, inner."},
		{orders, `"cardinality":"one"`, `"cardinality":"some"`, "joins[0].cardinality must be one of: one, many."},
		{orders, `"on":[{"left":"customer_id","right":"id"}]`, `"on":[]`, "joins[0].on must be a non-empty list of column pairs."},
		{orders, `"on":[{"left":"customer_id","right":"id"}]`, `"on":5`, `"joins[0].on" must be a list.`},
		{orders, `"joins":[`, `"joins":[{"left":"c","right":"o","on":[{"left":"a","right":"b"}]},`, "Join graph has a cycle (joins[1]: o ↔ c)."},
		{orders, `{"alias":"c"`, `{"alias":"x","name":"x"},{"alias":"y","name":"y"},{"alias":"c"`, "Join graph is disconnected: no join path from primary to: x, y."},

		{orders, `"fields":[`, `"fields":[],"x":[`, `Definition must declare a non-empty "fields" list.`},
		{orders, `{"name":"double"`, many(`{"name":"f%d","type":"number","expression":"1"}`, 200) + `,{"name":"double"`, "Too many fields (202, max 200)."},
		{orders, `"name":"double"`, `"name":"total"`, "Duplicate field name 'total'."},
		{orders, `"type":"number","table"`, `"type":"money","table"`, "fields[0].type must be one of: string, number, date, datetime, boolean."},
		{orders, `"table":"o"`, `"table":"x"`, "fields[0].table must reference a declared table alias."},
		{orders, `"expression":"total * 2"`, `"expression":" "`, "Field 'double': Unexpected end of expression."},
		{orders, `"expression":"total * 2"`, `"expression":"total * 2","column":"a"`, "fields[1] must have either table+column or an expression, not both."},
		{orders, `"expression":"total * 2"`, `"expression":"totl"`, "Field 'double' references unknown field 'totl'."},
		{orders, `"expression":"total * 2"`, `"expression":"revenue"`, "Field 'double' references unknown field 'revenue' ('revenue' is a metric; expressions may only reference fields)."},
		{orders, `"expression":"total * 2"`, `"expression":"1 + double"`, "Circular reference detected in field 'double': double → double."},
		{orders, `"expression":"total * 2"`, `"expression":"f0"},` + many(`{"name":"f%[1]d","type":"number","expression":"f%[1]d0"},{"name":"f%[1]d0","type":"number","expression":"f%[1]d00"},{"name":"f%[1]d00","type":"number","expression":"f%[1]d000"},{"name":"f%[1]d000","type":"number","expression":"f%[1]d0000"},{"name":"f%[1]d0000","type":"number","expression":"1"`, 1), "Field 'double': calculated-field references nest deeper than 5 levels."},

		{orders, `"column":"total"`, `"column":"total","semanticType":"money"`, "fields[0].semanticType must be one of: currency, percent, quantity, duration, country, url, email, identifier."},
		{orders, `"column":"total"`, `"column":"total","semanticType":"url"`, `fields[0].semanticType "url" requires a string field ('total' is number).`},
		{orders, `"column":"total"`, `"column":"total","formatOptions":{"compact":true}`, "fields[0].formatOptions requires a semanticType."},
		{orders, `"column":"total"`, `"column":"total","semanticType":"percent","formatOptions":[1]`, "fields[0].formatOptions must be an object."},
		{orders, `"column":"total"`, `"column":"total","semanticType":"percent","formatOptions":{"currency":"BRL"}`, `fields[0].formatOptions.currency requires semanticType "currency".`},
		{orders, `"column":"total"`, `"column":"total","semanticType":"currency","formatOptions":{"currency":"XXX"}`, "fields[0].formatOptions.currency must be one of: BRL, USD, EUR."},
		{orders, `"column":"total"`, `"column":"total","semanticType":"percent","formatOptions":{"decimals":4294967298}`, "fields[0].formatOptions.decimals must be an integer between 0 and 6."},
		{orders, `"column":"total"`, `"column":"total","semanticType":"percent","formatOptions":{"a":1,"b":1}`, "fields[0].formatOptions has unknown keys: a, b."},

		{orders, `{"name":"revenue"`, many(`{"name":"m%d","agg":"count","field":"*"}`, 100) + `,{"name":"revenue"`, "Too many metrics (101, max 100)."},
		{orders, `"name":"revenue"`, `"name":"total"`, "Metric 'total' collides with a field of the same name."},
		{orders, `{"name":"revenue"`, `{"name":"revenue","agg":"count","field":"*"},{"name":"revenue"`, "Duplicate metric name 'revenue'."},
		{orders, `"agg":"sum"`, `"agg":"mode"`, "metrics[0].agg must be one of: sum, avg, count, min, max, countDistinct, median, percentile, stddev, variance."},
		{orders, `"agg":"sum","field":"total"`, `"agg":"sum","field":"*"`, `Metric 'revenue': field "*" is only valid with agg "count".`},
		{orders, `"agg":"sum","field":"total"`, `"agg":"sum","field":"totl"`, "Metric 'revenue' references unknown field 'totl'."},
		{orders, `"filter":[{"field":"total"`, `"filter":[{"field":"totl"`, "Metric 'revenue': filter references unknown field 'totl'."},
		{orders, `"op":">"`, `"op":"matches"`, "Metric 'revenue': unknown filter op 'matches'."},
		{orders, `"filter":[`, `"filter":[5,`, "Metric 'revenue': filter[0] must be {field, op, value?}."},
		{orders, `"filter":[{"field":"total","op":">","value":0}]`, `"filter":5`, "metrics[0].filter must be a list of {field, op, value?}."},

		{orders, metric, `"expression":"rev / 2"`, "Metric 'm' uses unknown metric 'rev'."},
		{orders, metric, `"expression":"revenue / total"`, "Metric 'm' uses unknown metric 'total' ('total' is a field; make a metric that adds it up or counts it, and use that one)."},
		{orders, metric, `"expression":"revenue / m"`, "Circular reference detected in metric 'm': m → m."},
		{orders, metric, `"expression":"a * 2"},{"name":"a","expression":"revenue + b"},{"name":"b","expression":"total(m)"`, "Circular reference detected in metric 'm': m → a → b → m."},
		{orders, metric, `"expression":"revenue / 2","agg":"sum"`, "metrics[0] must have either agg+field or an expression, not both."},
		{orders, metric, `"expression":"revenue / 2","filter":[{"field":"total","op":"is_null"}]`, "metrics[0] must have either agg+field or an expression, not both."},
		{orders, metric, `"expression":"sum(revenue)"`, "Metric 'm': Aggregate function 'sum' is not allowed in expressions; define a metric with this aggregation instead."},
		{orders, metric, `"expression":"revenue / 'a'"`, "Metric 'm': A metric is calculated with the numbers of other metrics: expected a number here."},
		{orders, metric, `"expression":"revenue > 1"`, "Metric 'm': A metric is calculated with the numbers of other metrics: expected a number here."},
		{orders, metric, `"expression":"case when revenue then 1 end"`, "Metric 'm': A metric is calculated with the numbers of other metrics: expected a condition here."},
		{orders, metric, `"expression":"revenue","semanticType":"url"`, `metrics[0].semanticType "url" requires a string field ('m' is number).`},
		{orders, metric, `"expression":"revenue","formatOptions":{"compact":true}`, "metrics[0].formatOptions requires a semanticType."},
		{orders, metric, `"expression":"revenue","semanticType":"percent","formatOptions":{"decimals":9}`, "metrics[0].formatOptions.decimals must be an integer between 0 and 6."},

		{query, `"select 1 as a"`, `"  "`, `"sql" must be a non-empty SELECT statement.`},
		{query, `select 1 as a`, `select '` + strings.Repeat("a", 20000) + `'`, "SQL is too long (20009 chars, max 20000)."},
		{query, `"base":"sql"`, `"base":"sql","primary":"o"`, `SQL-based datasets must not declare "primary".`},
		{query, `"base":"sql"`, `"base":"sql","joins":[]`, `SQL-based datasets must not declare "joins".`},
		{query, `"column":"a"`, `"column":"a","table":"o"`, "fields[0] must not declare a table on a SQL-based dataset."},
		{query, `,"column":"a"`, ``, "fields[0] must have either a column or an expression, not both."},
	} {
		if test.old == metric { // one more, made of the others
			test.new = `"metrics":[{"name":"m",` + test.new + `},`
		}
		if !strings.Contains(test.in, test.old) {
			t.Fatalf("%s is not in the definition", test.old)
		}
		err := check(t, strings.Replace(test.in, test.old, test.new, 1))
		refused, ok := err.(*failure.Error)
		if !ok || refused.Message != test.want {
			t.Errorf("%.80s\ngot  %v\nwant %s", test.new, err, test.want)
		}
	}
}

func TestAccepted(t *testing.T) {
	for _, test := range []struct{ in, old, new string }{
		{orders, `"key":["id"]`, `"key":"id"`},
		{orders, `"filter":[{"field":"total","op":">","value":0}]`, `"filter":{"field":"total","op":"is_null"}`},
		{orders, `"filter":[{"field":"total","op":">","value":0}]`, `"filter":null`},
		{orders, `"type":"inner",`, ``},
		{orders, `"cardinality":"one"`, `"cardinality":null`},
		{orders, `{"primary"`, `{"base":"tables","primary"`},
		{orders, `"expression":"total * 2"`, `"expression":"f"},{"name":"f","type":"number","expression":"g"},{"name":"g","type":"number","expression":"h"},{"name":"h","type":"number","expression":"i"},{"name":"i","type":"number","expression":"total + total"`},
		{orders, `"metrics":[`, `"metrics":[{"name":"m","expression":"case when a in (1, 2) or not (revenue is null) then round(-a % 7, 2) else null end","semanticType":"percent"},{"name":"a","expression":"1 - revenue / total(revenue)"},`},
	} {
		if err := check(t, strings.Replace(test.in, test.old, test.new, 1)); err != nil {
			t.Errorf("%s: %v", test.new, err)
		}
	}
}
