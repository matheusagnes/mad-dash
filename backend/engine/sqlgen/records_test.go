package sqlgen_test

import (
	"slices"
	"testing"

	"app/engine/model"
	"app/engine/sqlgen"
)

// recordQuestions list the rows behind a metric. What they add up to is the metric.
func recordQuestions(t *testing.T, prefix string) []question {
	m := shop(t, prefix)
	var questions []question
	for _, q := range []struct {
		name, metric string
		fields       []string
		filters      []model.Filter
		listing      *sqlgen.Listing
		among        []string
		want         string
	}{
		{name: "an order with two pens is there once", metric: "revenue", fields: []string{"status", "total"},
			filters: []model.Filter{{Field: "product", Op: "=", Value: "pen"}}, want: "\n50%_\\ | 7.5\npaid | 100"},
		{name: "only the rows that the metric counts", metric: "sold_paid", fields: []string{"product", "qty"}, want: "\nink | 2\npen | 3\npen | 5"},
		{name: "the ones without a value are not counted", metric: "average", fields: []string{"country"},
			filters: []model.Filter{{Field: "country", Op: "is_null"}}, want: "\nnull"},
		{name: "the highest is one of them", metric: "highest", fields: []string{"total"},
			filters: []model.Filter{{Field: "product", Op: "=", Value: "pen"}}, want: "\n100\n7.5"},
		{name: "a join that only shows something leaves nothing out", metric: "sold", fields: []string{"country", "product"}, want: "\nBR | ink\nBR | pen\nBR | pen\nPT | pen\nPT | pink"},
		{name: "the joins of the question count", metric: "revenue", among: []string{"product"}, fields: []string{"total"}, want: "\n-7.25\n1\n100\n20\n50\n7.5"},
		{name: "a page of the orders", metric: "orders", fields: []string{"id"},
			listing: &sqlgen.Listing{Sort: []sqlgen.Sort{{Column: 0, Descending: true}}, Skip: 1, Size: 1}, want: "\n5\n6"},
		{name: "the total of all of them", metric: "revenue", fields: []string{"total"}, filters: []model.Filter{{Field: "product", Op: "is_not_null"}},
			listing: &sqlgen.Listing{Totals: []sqlgen.Total{{Column: 0, Aggregation: model.Sum}}}, want: "\n4 | 120.25"},
		{name: "the ones of a day of the week", metric: "revenue", fields: []string{"id"},
			filters: []model.Filter{{Field: "day", Op: "=", Value: int64(3), Bucket: sqlgen.DayOfWeek}}, want: "\n1\n6"},
	} {
		asked := sqlgen.Question{Records: &sqlgen.Records{Metric: q.metric, Among: q.among}, Filters: q.filters}
		for _, field := range q.fields {
			asked.Dimensions = append(asked.Dimensions, sqlgen.Dimension{Field: field})
		}
		questions = append(questions, question{name: q.name, want: q.want, build: func(engine string) (*sqlgen.Query, error) {
			query, err := sqlgen.Build(m, asked, engine, sqlgen.Options{MaxRows: 100, Rows: sqlgen.EveryRow, Listing: q.listing})
			if err == nil && q.listing != nil && q.listing.Totals != nil { // a count and the sum
				query.Columns = []sqlgen.Column{{Type: model.Number}, {Type: model.Number}}
			}

			return query, err
		}})
	}

	return questions
}

func TestTheFieldsBehindAMetric(t *testing.T) {
	m := sqlgen.Shop(t)
	for metric, want := range map[string]struct{ has, lacks string }{
		"revenue":  {"country", "product"},
		"orders":   {"size", "qty"},
		"sold":     {"product", "amount"},
		"received": {"country", "qty"},
	} {
		fields := m.Behind(metric)
		if !slices.Contains(fields, want.has) || slices.Contains(fields, want.lacks) {
			t.Errorf("%s has %v", metric, fields)
		}
	}
	made := sqlgen.Shop(t, func(d *model.Definition) {
		d.Metrics = append(d.Metrics, model.Metric{Name: "ticket", Expression: "revenue / orders"})
	})
	if fields := made.Behind("ticket"); fields != nil {
		t.Errorf("a metric made of others has %v", fields)
	}
	if _, err := sqlgen.Build(made, sqlgen.Question{Records: &sqlgen.Records{Metric: "ticket"}}, sqlgen.SQLite, sqlgen.Options{Rows: sqlgen.EveryRow}); err == nil {
		t.Error("the rows of a metric made of others were listed")
	}
}
