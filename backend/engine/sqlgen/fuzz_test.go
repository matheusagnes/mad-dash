package sqlgen

import (
	"math"
	"strings"
	"testing"
	"time"

	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
)

// harmless fails if the text of a user reached the SQL. What stays after removing the
// quoted names is ours: it has no marker, and as many ? marks as there are values.
func harmless(t *testing.T, engine string, query *Query) {
	t.Helper()
	quotes := dialects[engine].quotes
	var rest strings.Builder
	for text := query.SQL; ; {
		before, after, found := strings.Cut(text, quotes[0])
		rest.WriteString(before)
		if !found {
			break
		}
		name, after, closed := strings.Cut(after, quotes[1])
		if !closed || !model.IsIdentifier(name) {
			t.Fatalf("%s: the name %q in %s", engine, name, query.SQL)
		}
		text = after
	}
	ours := rest.String()
	if strings.Count(ours, "?") != len(query.Args) || strings.Count(query.SQL, "?") != len(query.Args) {
		t.Fatalf("%s: %d values for %s", engine, len(query.Args), query.SQL)
	}
	if strings.ContainsAny(ours, ";#\x00") || strings.Contains(ours, "--") || strings.Contains(ours, "/*") {
		t.Fatalf("%s: a comment or a second statement in %s", engine, query.SQL)
	}
	for _, r := range ours {
		if r > '~' {
			t.Fatalf("%s: %q in %s", engine, r, query.SQL)
		}
	}
	for _, arg := range query.Args {
		if f, ok := arg.(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
			t.Fatalf("%s: the value %v", engine, f)
		}
	}
}

func FuzzExpression(f *testing.F) {
	for _, seed := range []string{
		`total * -1.5 % 3 / qty`, `case when status like 'x%' then 'it''s' else "?" end`, `concat(status, '"; drop table x --')`,
		"concat(status, '`]\\\\', product)", `round(cast(total as number), 2) - date_diff(day, sold_at, '2025-01-01')`,
		`substr(status, 2) in ('a', '?', null)`, `extract(year, day) is not null and not paid`, `value + one`, `- - 1`,
		strings.Repeat("missing % ", 40) + "1", strings.Repeat("total % ", 40) + "1",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, expression string) {
		definition := Shop(t).definition
		WithField("tested", model.String, expression)(&definition)
		definition.Metrics = append(definition.Metrics, model.Metric{Name: "tested_sum", Agg: model.Sum, Field: "tested"})
		m, err := Prepare(definition)
		if err != nil {
			return
		}
		for _, question := range []Question{
			{Dimensions: []Dimension{{Field: "tested"}}, Metrics: []string{"orders"}},
			{Dimensions: []Dimension{{Field: "product"}}, Metrics: []string{"tested_sum", "revenue"}},
		} {
			for _, engine := range Engines() {
				if query, err := Build(m, question, engine, Options{MaxRows: 10, Rows: EveryRow}); err == nil {
					harmless(t, engine, query)
				}
			}
		}
	})
}

func FuzzQuestion(f *testing.F) {
	for _, seed := range []string{
		`{"dimensions":["status",{"field":"sold_at","bucket":"week","label":"\"; --"}],"metrics":["orders"],"limit":5}`,
		`{"metrics":["revenue"],"filters":[{"field":"status","op":"contains","value":"' or 1=1 -- ?"}],"orderBy":[{"ref":"revenue","dir":"desc"}]}`,
		`{"dimensions":["size"],"filters":[{"field":"revenue","op":"between","value":[1,"2e5"]},{"field":"qty","op":"not_in","value":[1,2.5]}]}`,
		`{"metrics":["sold_paid","orders_with_pens"],"filters":[{"field":"day","op":">=","value":"2025-01-31T10:20"}]}`,
		`{"metrics":["orders"],"filters":[{"field":"sold_at","op":"not_in","value":["2018-11-04","0001-01-01","9999-12-31 23:59"]},{"field":"day","op":"=","value":"last-7-days-with-current"}]}`,
	} {
		f.Add([]byte(seed))
	}
	m := Shop(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		value, err := ordered.Decode(data)
		if err != nil {
			return
		}
		question, err := ParseQuestion(value)
		if err != nil {
			return
		}
		for _, engine := range Engines() {
			if query, err := Build(m, question, engine, Options{MaxRows: 10, Rows: EveryRow, Timezone: "America/Sao_Paulo", Now: time.Unix(0, 0)}); err == nil {
				harmless(t, engine, query)
			}
		}
	})
}

func FuzzParams(f *testing.F) {
	f.Add("2025-01-31 10:20")
	f.Add("1e309")
	f.Add("\xff")
	f.Fuzz(func(t *testing.T, sent string) {
		m := &Model{definition: model.Definition{Params: []model.Param{{Name: "n", Type: model.Number}, {Name: "d", Type: model.Date}}}}
		for _, name := range []string{"n", "d"} {
			values, err := ResolveParams(m, map[string]any{name: sent}, period.Day{Time: time.Unix(0, 0).UTC()})
			if err != nil {
				continue
			}
			switch v := values[name].(type) {
			case nil, int64:
			case float64:
				if math.IsNaN(v) || math.IsInf(v, 0) {
					t.Errorf("%q became %v", sent, v)
				}
			case string:
				if _, _, ok := splitDate(v); !ok {
					t.Errorf("%q became %q", sent, v)
				}
			}
		}
	})
}
