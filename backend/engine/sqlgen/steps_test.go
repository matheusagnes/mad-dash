package sqlgen

import (
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/model"
)

const byCountry = `"dimensions":["country"],"metrics":["orders"]`

func TestAStepSeesOnlyWhatTheOneBeforeAnswers(t *testing.T) {
	for _, test := range []struct{ question, want string }{
		{`{` + byCountry + `,"steps":[{"dimensions":["status"]}]}`, "Unknown field 'status'."},
		{`{` + byCountry + `,"steps":[{"metrics":["revenue"]}]}`, "Unknown metric 'revenue'."},
		{`{` + byCountry + `,"steps":[{"dimensions":["country"]},{"filters":[{"field":"orders","op":">","value":1}]}]}`, "Filter references unknown field 'orders'."},
		{`{` + byCountry + `,"steps":[{"columns":[{"name":"orders","type":"number","expression":"1"}]}]}`, "The name 'orders' is already taken."},
		{`{` + byCountry + `,"measures":[{"name":"revenue","agg":"count","field":"*"}]}`, "The name 'revenue' is already taken."},
		{`{` + byCountry + `,"steps":[{"calculations":[{"name":"x","kind":"rank","metric":"orders"}]}]}`,
			"This step puts nothing together. Choose what it is grouped by and its metrics, and the calculations are about them."},
		{`{` + byCountry + `,"calculations":[{"name":"x","kind":"rank","metric":"orders"}],"steps":[{}]}`,
			"Calculations are made with the answer, so only the last step has them."},
	} {
		question := ParseText(t, test.question)
		m, last, err := Last(Shop(t), question, MySQL, nil)
		if err == nil {
			_, err = Build(m, last, MySQL, Options{MaxRows: 10, Rows: EveryRow})
		}
		if got := refusal(t, err).Message; got != test.want {
			t.Errorf("%s: got %s, want %s", test.question, got, test.want)
		}
	}
}

func TestTheStepThatIsWrongIsTold(t *testing.T) {
	question := ParseText(t, `{`+byCountry+`,"steps":[{"dimensions":["status"]},{}]}`)
	_, _, err := Last(Shop(t), question, MySQL, nil)
	refused := refusal(t, err)
	if step, _ := refused.Details.Get("step"); step != 1 {
		t.Errorf("got the step %v of %s", step, refused.Message)
	}
}

// The averages of the countries do not add up to anything, nor do their different products.
func TestWhatDoesNotAddUpIsNotAdded(t *testing.T) {
	m := Shop(t, func(d *model.Definition) {
		d.Metrics = append(d.Metrics,
			model.Metric{Name: "average", Agg: model.Avg, Field: "total"},
			model.Metric{Name: "products", Agg: model.CountDistinct, Field: "product"},
			model.Metric{Name: "middle", Agg: model.Median, Field: "total"},
			model.Metric{Name: "ratio", Expression: "revenue / orders"},
			model.Metric{Name: "margin", Expression: "revenue - ones"})
	})
	for metric, adds := range map[string]bool{
		"revenue": true, "orders": true, "margin": true,
		"average": false, "products": false, "middle": false, "ratio": false,
	} {
		for _, agg := range []string{"sum", "avg", "max", "median"} {
			for _, written := range []string{
				`"measures":[{"name":"x","agg":"` + agg + `","field":"` + metric + `"}]`,
				`"columns":[{"name":"y","type":"number","expression":"` + metric + ` * 2"}],"measures":[{"name":"x","agg":"` + agg + `","field":"y"}]`,
			} {
				// A step that passes everything on changes nothing about it.
				for _, between := range []string{"", "{},"} {
					text := `{"dimensions":["country"],"metrics":["` + metric + `"],"steps":[` + between + `{` + written + `,"metrics":["x"]}]}`
					_, _, err := Last(m, ParseText(t, text), MySQL, nil)
					if wanted := adds || agg == "max" || agg == "median"; wanted != (err == nil) {
						t.Errorf("%s: %v", text, err)
					} else if err != nil {
						if reason, _ := refusal(t, err).Details.Get("reason"); reason != "summarized_twice" {
							t.Errorf("%s: %v", text, err)
						}
					}
				}
			}
		}
	}
}

func TestNoStepReadsAHiddenColumn(t *testing.T) {
	scope := without(t) // the total of the orders
	for _, text := range []string{
		`{"dimensions":["country"],"metrics":["revenue"],"steps":[{}]}`,
		`{"dimensions":["total"],"steps":[{}]}`,
		`{` + byCountry + `,"filters":[{"field":"total","op":">","value":1}],"steps":[{}]}`,
		`{` + byCountry + `,"orderBy":[{"ref":"revenue"}],"steps":[{}]}`,
		`{"columns":[{"name":"x","type":"number","expression":"total * 2"}],"dimensions":["x"]}`,
		`{"columns":[{"name":"x","type":"string","expression":"concat(size, 'x')"}],"dimensions":["x"],"steps":[{}]}`,
		`{"measures":[{"name":"x","agg":"max","field":"total"}],"metrics":["x"],"steps":[{}]}`,
		`{"measures":[{"name":"x","expression":"revenue / orders"}],"metrics":["x"],"steps":[{}]}`,
		`{"measures":[{"name":"x","agg":"count","field":"*","filter":[{"field":"total","op":">","value":1}]}],"metrics":["x"]}`,
		`{` + byCountry + `,"steps":[{"dimensions":["total"]}]}`,
		`{` + byCountry + `,"steps":[{"columns":[{"name":"x","type":"number","expression":"total"}]},{}]}`,
		`{` + byCountry + `,"steps":[{},{"measures":[{"name":"x","agg":"sum","field":"total"}],"metrics":["x"]}]}`,
	} {
		question := ParseText(t, text)
		for name, m := range map[string]*Model{"asked": withTotal(t).For(scope), "saved": withTotal(t).Under(scope)} {
			last, asked, err := Last(m, question, MySQL, nil)
			if err == nil {
				var query *Query
				if query, err = Build(last, asked, MySQL, Options{MaxRows: 10, Rows: scope}); err == nil {
					t.Errorf("%s: %s gives %s", name, text, query.SQL)

					continue
				}
			}
			refused, ok := err.(*failure.Error)
			if !ok {
				t.Errorf("%s: %s: %v", name, text, err)

				continue
			}
			if suggestion, _ := refused.Details.Get("suggestion"); suggestion == "total" || suggestion == "revenue" || suggestion == "size" {
				t.Errorf("%s: %s suggests %v", name, text, suggestion)
			}
		}
	}
}

func TestTheRowsOfAPersonAreChosenInTheFirstStep(t *testing.T) {
	scope, err := NewRowScope([]TableRows{
		{Name: "orders", Column: "status", Values: []any{"mine"}}, {Name: "customers", All: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	question := ParseText(t, `{`+byCountry+`,"steps":[{"filters":[{"field":"orders","op":">","value":7}]},{}]}`)
	for _, engine := range []string{PostgreSQL, MySQL, SQLite, SQLServer, ClickHouse, BigQuery, Snowflake} {
		m, last, err := Last(Shop(t).For(scope), question, engine, nil)
		if err != nil {
			t.Fatal(err)
		}
		query, err := Build(m, last, engine, Options{MaxRows: 10, Rows: scope})
		if err != nil {
			t.Fatal(err)
		}
		// The first value of the text is the one of the table, inside everything else.
		if len(query.Args) != 2 || query.Args[0] != "mine" || query.Args[1] != int64(7) || strings.Count(query.SQL, "(select ") < 3 {
			t.Errorf("%s: %s %v", engine, query.SQL, query.Args)
		}
	}
}
