package sqlgen_test

import (
	"cmp"
	"testing"
	"time"

	"app/engine/model"
	"app/engine/sqlgen"
)

// among are the things that the questions of joins read: two tables that no model of the shop
// says how to join, and the answer to a question.
func among(t *testing.T, prefix, engine string, m *sqlgen.Model, rows *sqlgen.RowScope) map[sqlgen.Source]*sqlgen.Model {
	t.Helper()
	sources := map[sqlgen.Source]*sqlgen.Model{}
	for name, columns := range map[string]map[string]model.FieldType{
		"payments":  {"order_id": model.Number, "amount": model.Number},
		"customers": {"id": model.Number, "country": model.String},
		"items":     {"order_id": model.Number, "qty": model.Number},
	} {
		definition := model.Definition{Primary: "t", Tables: []model.Table{{Alias: "t", Name: prefix + name}}, Metrics: []model.Metric{}}
		for column, kind := range columns {
			definition.Fields = append(definition.Fields, model.Field{Name: column, Label: column, Type: kind, Table: "t", Column: column})
		}
		table, err := sqlgen.Prepare(definition)
		if err != nil {
			t.Fatal(err)
		}
		sources[sqlgen.Source{Table: name}] = table.For(rows)
	}
	answer, err := sqlgen.Answer(m.For(rows), sqlgen.ParseText(t, `{"dimensions":["country"],"metrics":["revenue","orders"]}`), engine, nil)
	if err != nil {
		t.Fatal(err)
	}
	sources[sqlgen.Source{Widget: "countries"}] = answer

	return sources
}

const (
	toPayments = `{"name":"p","source":{"table":"payments"},"on":[{"left":"id","right":"order_id"}]}`
	received   = `"measures":[{"name":"got","agg":"sum","field":"p__amount"}]`
)

// toCustomers joins by the country, which one of the customers does not have.
func toCustomers(kind string) string {
	return `{"name":"c","type":"` + kind + `","source":{"table":"customers"},"on":[{"left":"country","right":"country"}]}`
}

func inJoins(t *testing.T, prefix string) []question {
	onlySixty, err := sqlgen.NewRowScope([]sqlgen.TableRows{
		{Name: prefix + "orders", All: true}, {Name: prefix + "customers", All: true}, {Name: prefix + "items", All: true},
		{Name: prefix + "payments", Column: "amount", Values: []any{int64(60)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	needsEqual := map[string]string{sqlgen.ClickHouse: "it needs an equality", sqlgen.BigQuery: "it needs an equality"}
	m := shop(t, prefix)
	var questions []question
	for _, q := range []struct {
		text, want string
		rows       *sqlgen.RowScope
		skip       map[string]string
	}{
		// An order with two payments is one order, and its total counts once.
		{text: `{"joins":[` + toPayments + `],` + received + `,"dimensions":["country"],"metrics":["revenue","orders","got"]}`,
			want: "\nBR | 93.75 | 3 | 100\nPT | 27.5 | 2 | 27\nnull | 50 | 2 | null"},
		{text: `{"joins":[` + toPayments + `],` + received + `,"dimensions":["country"],"metrics":["revenue","got"]}`, rows: onlySixty,
			want: "\nBR | 93.75 | 60\nPT | 27.5 | null\nnull | 50 | null"},
		{text: `{"joins":[{"name":"p","type":"inner","source":{"table":"payments"},"on":[{"left":"id","right":"order_id"}]}],` + received +
			`,"metrics":["orders","revenue","got"]}`, want: "\n3 | 127.5 | 127"},
		// It leaves orders out even when nothing of it is asked.
		{text: `{"joins":[{"name":"p","type":"inner","source":{"table":"payments"},"on":[{"left":"id","right":"order_id"}]}],"metrics":["orders"]}`,
			want: "\n3"},
		{text: `{"joins":[` + toPayments + `,{"name":"i","source":{"table":"items"},"on":[{"left":"id","right":"order_id"}]}],` +
			`"measures":[{"name":"got","agg":"sum","field":"p__amount"},{"name":"pieces","agg":"sum","field":"i__qty"}],"metrics":["revenue","got","pieces"]}`,
			want: "\n171.25 | 127 | 11"},
		// The customer without a country matches nobody, and neither do its orders.
		{text: `{"joins":[` + toCustomers("right") + `],"dimensions":["c__id"],"metrics":["orders","revenue"]}`,
			want: "\n1 | 3 | 93.75\n2 | 2 | 27.5\n3 | 0 | null"},
		{text: `{"joins":[` + toCustomers("full") + `],"dimensions":["c__id"],"metrics":["orders","revenue"]}`,
			want: "\n1 | 3 | 93.75\n2 | 2 | 27.5\n3 | 0 | null\nnull | 2 | 50"},
		{text: `{"joins":[` + toCustomers("full") + `],"dimensions":["c__id"],"metrics":["orders"],"steps":[{"measures":[{"name":"all","agg":"max","field":"orders"}],"metrics":["all"]}]}`,
			want: "\n3"},
		{text: `{"joins":[{"name":"c","type":"inner","source":{"table":"customers"},"on":[{"left":"upper(country)","right":"upper(country)"},{"left":"id","op":">","right":"id"}]}],` +
			`"metrics":["orders"]}`, want: "\n3"},
		{text: `{"joins":[{"name":"c","type":"inner","source":{"table":"customers"},"on":[{"left":"id","op":"<=","right":"id"}]}],"metrics":["orders","revenue"]}`,
			skip: needsEqual, want: "\n3 | 108.5"},
		// The total of a country comes once for each of its orders.
		{text: `{"joins":[{"name":"all","source":{"widget":"countries"},"on":[{"left":"country","right":"country"}]}],` +
			`"measures":[{"name":"whole","agg":"sum","field":"all__revenue"}],"dimensions":["country"],"metrics":["whole","orders"]}`,
			want: "\nBR | 93.75 | 3\nPT | 27.5 | 2\nnull | null | 2"},
		{text: `{"joins":[{"name":"all","source":{"widget":"countries"},"on":[{"left":"country","right":"country"}]}],` +
			`"columns":[{"name":"part","type":"number","expression":"total / all__revenue"}],"dimensions":["id","part"],"filters":[{"field":"id","op":"=","value":1}]}`,
			want: "\n1 | 1.066667"},
		{text: `{"dimensions":["country"],"metrics":["revenue"],"steps":[{"joins":[` + toCustomers("left") + `],"dimensions":["c__id"],` +
			`"measures":[{"name":"all","agg":"sum","field":"revenue"}],"metrics":["all"]}]}`, want: "\n1 | 93.75\n2 | 27.5\nnull | 50"},
		{text: `{"source":{"widget":"countries"},"filters":[{"field":"revenue","op":">","value":30}],"dimensions":["country","orders"]}`,
			want: "\nBR | 3\nnull | 2"},
	} {
		options := sqlgen.Options{MaxRows: 1000, Rows: cmp.Or(q.rows, sqlgen.EveryRow), Now: time.Date(2025, 3, 1, 2, 0, 0, 0, time.UTC)}
		text := sqlgen.ParseText(t, q.text)
		questions = append(questions, question{name: q.text, want: q.want, close: true, skip: q.skip, build: func(engine string) (*sqlgen.Query, error) {
			last, question, err := sqlgen.Last(m.For(options.Rows).Among(among(t, prefix, engine, m, options.Rows)), text, engine, nil)
			if err != nil {
				return nil, err
			}

			return sqlgen.Build(last, question, engine, options)
		}})
	}

	return questions
}
