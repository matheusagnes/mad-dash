package sqlgen

import (
	"strings"
	"testing"

	"app/engine/model"
	"app/engine/ordered"
)

// withSources has a table of payments and the revenue of each country to join to.
func withSources(t *testing.T, m *Model, rows *RowScope) *Model {
	t.Helper()
	payments, err := Prepare(model.Definition{
		Primary: "t", Tables: []model.Table{{Alias: "t", Name: "payments"}}, Metrics: []model.Metric{},
		Fields: []model.Field{
			{Name: "order_id", Label: "Order", Type: model.Number, Table: "t", Column: "order_id"},
			{Name: "amount", Label: "Amount", Type: model.Number, Table: "t", Column: "amount"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	countries, err := Answer(Shop(t), ParseText(t, `{"dimensions":["country"],"metrics":["revenue","orders"]}`), MySQL, nil)
	if err != nil {
		t.Fatal(err)
	}

	return m.For(rows).Among(map[Source]*Model{{Table: "payments"}: payments.For(rows), {Widget: "countries"}: countries})
}

const paid = `{"name":"p","source":{"table":"payments"},"on":[{"left":"total","right":"amount"}]}`

func TestWhatAJoinRefuses(t *testing.T) {
	for text, want := range map[string]string{
		`{"joins":[{"name":"p","source":{"table":"nothing"},"on":[{"left":"total","right":"amount"}]}]}`:                         "source_missing",
		`{"joins":[` + paid + `,` + paid + `]}`:                                                                                  "join_name",
		`{"joins":[{"name":"p","source":{"table":"payments"},"on":[{"left":"country","right":"amount"}]}]}`:                      "join_types",
		`{"joins":[{"name":"p","type":"full","source":{"table":"payments"},"on":[{"left":"total","op":">","right":"amount"}]}]}`: "join_equality",
		`{"joins":[{"name":"p","type":"right","source":{"table":"payments"},"on":[{"left":"total","right":"amount"}]},` +
			`{"name":"q","type":"full","source":{"table":"payments"},"on":[{"left":"total","right":"amount"}]}]}`: "join_twice",
	} {
		_, _, err := Last(withSources(t, Shop(t), EveryRow), ParseText(t, text), MySQL, nil)
		if reason, _ := refusal(t, err).Details.Get("reason"); reason != want {
			t.Errorf("%s: got %v: %v", text, reason, err)
		}
	}
	only := ParseText(t, `{"joins":[{"name":"p","type":"inner","source":{"table":"payments"},"on":[{"left":"total","op":">","right":"amount"}]}],"metrics":["orders"]}`)
	for engine, accepted := range map[string]bool{PostgreSQL: true, MySQL: true, SQLite: true, SQLServer: true, Snowflake: true, ClickHouse: false, BigQuery: false} {
		m, last, err := Last(withSources(t, Shop(t), EveryRow), only, engine, nil)
		if err == nil {
			_, err = Build(m, last, engine, Options{MaxRows: 10, Rows: EveryRow})
		}
		if accepted != (err == nil) {
			t.Errorf("%s: %v", engine, err)
		}
	}
}

func TestAJoinIsWrittenRight(t *testing.T) {
	for _, joins := range []string{
		`{}`, `[{}]`, `[{"name":"a__b","source":{"table":"payments"},"on":[{"left":"total","right":"amount"}]}]`,
		`[{"name":"1p","source":{"table":"payments"},"on":[{"left":"total","right":"amount"}]}]`,
		`[{"name":"p","type":"cross","source":{"table":"payments"},"on":[{"left":"total","right":"amount"}]}]`,
		`[{"name":"p","source":{"table":"payments","model":"x"},"on":[{"left":"total","right":"amount"}]}]`,
		`[{"name":"p","source":{"table":"payments"},"on":[]}]`,
		`[{"name":"p","source":{"table":"payments"},"on":[{"left":"total","op":"like","right":"amount"}]}]`,
		`[{"name":"p","source":{"table":"payments"},"on":[{"left":"","right":"amount"}]}]`,
	} {
		value, err := ordered.Decode([]byte(`{"metrics":["orders"],"joins":` + joins + `}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseQuestion(value); joins != `{}` && err == nil { // {} and [] are the same once read
			t.Errorf("%s was accepted", joins)
		}
	}
}

// A name of the author, however it is written, is never text of the SQL.
func TestNothingOfAJoinIsPastedInTheSQL(t *testing.T) {
	question := ParseText(t, `{"joins":[{"name":"p","label":"x' or 1=1 --","source":{"table":"payments"},"on":[{"left":"total","right":"amount"}]}],`+
		`"dimensions":["p__amount"],"metrics":["orders"]}`)
	for _, engine := range []string{PostgreSQL, MySQL, SQLite, SQLServer, ClickHouse, BigQuery, Snowflake} {
		m, last, err := Last(withSources(t, Shop(t), EveryRow), question, engine, nil)
		if err != nil {
			t.Fatal(err)
		}
		query, err := Build(m, last, engine, Options{MaxRows: 10, Rows: EveryRow})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(query.SQL, "1=1") {
			t.Errorf("%s: %s", engine, query.SQL)
		}
	}
}

func TestAJoinThatNothingUsesIsNotMade(t *testing.T) {
	question := ParseText(t, `{"joins":[`+paid+`],"metrics":["orders"]}`)
	m, last, err := Last(withSources(t, Shop(t), EveryRow), question, MySQL, nil)
	if err != nil {
		t.Fatal(err)
	}
	query, err := Build(m, last, MySQL, Options{MaxRows: 10, Rows: EveryRow})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(query.SQL, "payments") {
		t.Error(query.SQL)
	}
}

// What the source of a join hides from a person hides in the question too, by whatever way it
// is asked for, and the error does not tell that it is there.
func TestNoJoinReadsAHiddenColumn(t *testing.T) {
	scope, err := NewRowScope([]TableRows{
		{Name: "orders", All: true}, {Name: "customers", All: true}, {Name: "items", All: true},
		{Name: "payments", All: true, Columns: []string{"order_id"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	onOrder := `"joins":[{"name":"p","source":{"table":"payments"},"on":[{"left":"total","right":"order_id"}]}]`
	for _, text := range []string{
		`{"joins":[` + paid + `],"metrics":["orders"]}`,
		`{` + onOrder + `,"dimensions":["p__amount"]}`,
		`{` + onOrder + `,"metrics":["orders"],"filters":[{"field":"p__amount","op":">","value":1}]}`,
		`{` + onOrder + `,"columns":[{"name":"x","type":"number","expression":"p__amount * 2"}],"dimensions":["x"]}`,
		`{` + onOrder + `,"measures":[{"name":"x","agg":"sum","field":"p__amount"}],"metrics":["x"]}`,
		`{` + onOrder + `,"measures":[{"name":"x","expression":"sum(p__amount)"}],"metrics":["x"]}`,
		`{` + onOrder + `,"measures":[{"name":"x","expression":"sum(p__amount * 2)"}],"metrics":["x"]}`,
	} {
		m, last, err := Last(withSources(t, Shop(t), scope), ParseText(t, text), MySQL, nil)
		if err == nil {
			var query *Query
			if query, err = Build(m, last, MySQL, Options{MaxRows: 10, Rows: scope}); err == nil {
				t.Errorf("%s gives %s", text, query.SQL)

				continue
			}
		}
		if suggestion, _ := refusal(t, err).Details.Get("suggestion"); suggestion == "amount" || suggestion == "p__amount" {
			t.Errorf("%s suggests %v", text, suggestion)
		}
	}
}
