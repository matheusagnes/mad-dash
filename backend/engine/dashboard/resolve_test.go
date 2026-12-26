package dashboard_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"app/engine/dashboard"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
)

func param(name string) dashboard.Binding {
	return dashboard.Binding{Target: dashboard.ToParam, Param: name}
}
func field(name string) dashboard.Binding {
	return dashboard.Binding{Target: dashboard.ToField, Field: name}
}

// today has a month before it with fewer days.
var today = period.Day{Time: time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC)}

type bindings = map[string]dashboard.Binding

func board(filters []dashboard.Filter, cards ...bindings) *dashboard.Board {
	b := &dashboard.Board{Filters: filters}
	for i, bindings := range cards {
		b.Layout.Items = append(b.Layout.Items, dashboard.Item{Card: &dashboard.Card{Source: dashboard.Source{Widget: []string{first, second}[i], Bindings: bindings}}})
	}

	return b
}

func orders(t *testing.T) *sqlgen.Model {
	t.Helper()
	fields := []model.Field{}
	for name, kind := range map[string]model.FieldType{
		"country": model.String, "total": model.Number, "day": model.Date, "at": model.Datetime, "paid": model.Boolean,
	} {
		fields = append(fields, model.Field{Name: name, Type: kind, Table: "o", Column: name})
	}
	m, err := sqlgen.Prepare(model.Definition{Primary: "o", Tables: []model.Table{{Alias: "o", Name: "orders"}}, Fields: fields})
	if err != nil {
		t.Fatal(err)
	}

	return m
}

func with(params ...string) dashboard.Widget {
	w := dashboard.Widget{Params: map[string]any{}}
	for _, name := range params {
		w.Params[name] = nil
	}

	return w
}

func refusal(t *testing.T, err error) string {
	t.Helper()
	var refused *failure.Error
	if !errors.As(err, &refused) {
		t.Fatalf("got %v, want a refusal", err)
	}
	reason, _ := at(refused.Details, "reason").(string)

	return refused.Code + " " + reason
}

func TestResolve(t *testing.T) {
	type values = map[string]any
	studio := dashboard.Access{Studio: true}
	filter := func(key string) dashboard.Filter { return dashboard.Filter{Key: key, Type: dashboard.Text} }
	defaulting := func(key string, value any) dashboard.Filter {
		return dashboard.Filter{Key: key, Type: dashboard.Text, Default: value}
	}
	required := dashboard.Filter{Key: "a", Type: dashboard.Text, Required: true}

	tests := map[string]struct {
		board   *dashboard.Board
		access  dashboard.Access
		sent    dashboard.Sent
		params  values
		filters values
		refused string
	}{
		"a filter and a parameter of the same name are apart": {
			board: board([]dashboard.Filter{defaulting("a", "DE")}, bindings{"a": param("p")}), access: studio,
			sent:   dashboard.Sent{Filters: values{"a": "BR"}, Params: values{"a": "paid", "p": "JP"}},
			params: values{"a": "paid", "p": "BR"}, filters: values{"a": "BR"},
		},
		"a choice wins over the default of another filter": {
			board: board([]dashboard.Filter{filter("a"), defaulting("b", "JP")}, bindings{"a": param("p"), "b": param("p")}), access: studio,
			sent:   dashboard.Sent{Filters: values{"a": "BR"}},
			params: values{"p": "BR"}, filters: values{"a": "BR", "b": "BR"},
		},
		"two choices for one parameter": {
			board: board([]dashboard.Filter{filter("a"), filter("b")}, bindings{"a": param("p"), "b": param("p")}), access: studio,
			sent:    dashboard.Sent{Filters: values{"a": "BR", "b": "JP"}},
			refused: "params.invalid conflicting_bindings",
		},
		"without a binding the name decides": {
			board: board([]dashboard.Filter{filter("p"), filter("nobody")}, nil), access: studio,
			sent:   dashboard.Sent{Filters: values{"p": []any{"BR", int64(7)}, "nobody": "x"}},
			params: values{"p": "BR,7"}, filters: values{"p": "BR,7"},
		},
		"an empty choice removes the default": {
			board: board([]dashboard.Filter{defaulting("p", "BR")}, nil), access: studio,
			sent:   dashboard.Sent{Filters: values{"p": ""}},
			params: values{"p": ""}, filters: values{"p": ""},
		},
		"a parameter that does not exist": {
			board: board([]dashboard.Filter{defaulting("a", "x")}, bindings{"a": param("gone")}), access: studio,
			refused: "params.invalid binding_parameter_missing",
		},
		"required, and not given":           {board: board([]dashboard.Filter{required}, nil), access: studio, refused: "params.invalid "},
		"required, and given as empties":    {board: board([]dashboard.Filter{required}, nil), access: studio, sent: dashboard.Sent{Filters: values{"a": []any{"", nil}}}, refused: "params.invalid "},
		"required, where it does not reach": {board: board([]dashboard.Filter{{Key: "z", Required: true}}, nil), access: studio, params: values{}, filters: values{}},
		"a public link reaches a parameter only through a filter": {
			board: board([]dashboard.Filter{filter("a")}, bindings{"a": param("p")}), access: dashboard.Access{Allowed: []string{"a"}},
			sent:   dashboard.Sent{Params: values{"a": "hidden", "q": "hidden", "p": "BR"}},
			params: values{"p": "BR"}, filters: values{"a": "BR"},
		},
		"a public link does not reach a parameter through an ignored filter": {
			board: board([]dashboard.Filter{filter("a")}, bindings{"a": {Target: dashboard.Ignore}}), access: dashboard.Access{Allowed: []string{"a"}},
			sent:   dashboard.Sent{Params: values{"a": "x"}, Filters: values{"a": "x"}},
			params: values{}, filters: values{},
		},
		"an embed may allow a parameter that no filter is named after": {
			board: board(nil, nil), access: dashboard.Access{Allowed: []string{"q"}},
			sent:   dashboard.Sent{Params: values{"q": "x", "p": "x"}, Filters: values{"p": "x"}},
			params: values{"q": "x"}, filters: values{},
		},
		"nothing is allowed by default": {
			board:  board([]dashboard.Filter{filter("a"), filter("p")}, bindings{"a": param("q")}),
			sent:   dashboard.Sent{Params: values{"a": "x", "p": "x", "q": "x"}, Filters: values{"a": "x", "p": "x", "q": "x"}},
			params: values{}, filters: values{},
		},
		"a lock on a filter": {
			board:  board([]dashboard.Filter{filter("a"), filter("b")}, bindings{"a": param("p"), "b": param("p")}),
			access: dashboard.Access{Allowed: []string{"a", "b", "p"}, Locked: values{"a": "BR"}},
			sent:   dashboard.Sent{Params: values{"a": "x", "p": "x"}, Filters: values{"a": "x", "b": "x", "p": "x"}},
			params: values{"a": "BR", "p": "BR"}, filters: values{"a": "BR", "b": "BR"},
		},
		"a lock on a parameter": {
			board:  board([]dashboard.Filter{defaulting("a", "DE")}, bindings{"a": param("p")}),
			access: dashboard.Access{Allowed: []string{"a", "p"}, Locked: values{"p": "BR"}},
			sent:   dashboard.Sent{Params: values{"a": "x", "p": "x"}, Filters: values{"a": "x", "p": "x"}},
			params: values{"p": "BR"}, filters: values{"a": "BR"},
		},
		"locks that disagree": {
			board: board([]dashboard.Filter{filter("a")}, bindings{"a": param("p")}), access: dashboard.Access{Locked: values{"a": "BR", "p": "JP"}},
			refused: "params.invalid conflicting_locks",
		},
		"locks that agree, written in two ways": {
			board: board([]dashboard.Filter{filter("a")}, bindings{"a": param("p")}), access: dashboard.Access{Locked: values{"a": "7", "p": int64(7)}},
			params: values{"a": "7", "p": "7"}, filters: values{"a": "7"},
		},
		"locks on two filters, one named as the parameter of the other": {
			board: board([]dashboard.Filter{filter("p"), filter("q")}, bindings{"p": param("q"), "q": param("r")}), access: dashboard.Access{Locked: values{"p": "1", "q": "2"}},
			params: values{"p": "1", "q": "1", "r": "2"}, filters: values{"p": "1", "q": "2"},
		},
		"the default of a filter that is not allowed cannot be changed through another": {
			board: board([]dashboard.Filter{defaulting("a", "BR"), filter("b")}, bindings{"a": param("p"), "b": param("p")}), access: dashboard.Access{Allowed: []string{"b"}},
			sent:   dashboard.Sent{Filters: values{"a": "x", "b": "x"}, Params: values{"p": "x"}},
			params: values{"p": "BR"}, filters: values{"a": "BR", "b": "BR"},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := test.board.Resolve(first, with("a", "p", "q", "r"), test.access, test.sent, today)
			if test.refused != "" {
				if got := refusal(t, err); got != test.refused {
					t.Errorf("refused with %q, want %q", got, test.refused)
				}

				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Params, test.params) || !reflect.DeepEqual(got.Filters, test.filters) {
				t.Errorf("got  %v %v\nwant %v %v", got.Params, got.Filters, test.params, test.filters)
			}
		})
	}
}

func TestWidgetsOutsideTheLayout(t *testing.T) {
	dash := board([]dashboard.Filter{{Key: "a"}}, bindings{"a": param("p")})
	locked := dashboard.Access{Locked: map[string]any{"a": "BR"}}
	if got, err := dash.Resolve(second, with("p"), locked, dashboard.Sent{}, today); err == nil {
		t.Errorf("drawn with %v, without the lock", got.Params)
	} else if got := refusal(t, err); got != "resource.not_found " {
		t.Errorf("refused with %q", got)
	}
	if _, err := dash.Resolve(second, with("p"), dashboard.Access{Studio: true}, dashboard.Sent{}, today); err != nil {
		t.Errorf("a card that was just added: %v", err)
	}
}

// TestNobodyMovesWhatIsLocked goes through every small dashboard with two filters, with
// every set of locks and permissions, and sends a value under every name.
func TestNobodyMovesWhatIsLocked(t *testing.T) {
	w := with("a", "b", "p")
	w.Model = orders(t)
	names := []string{"a", "b", "p"}
	targets := []dashboard.Binding{{}, {Target: dashboard.Ignore}, field("country"), param("a"), param("b"), param("p")}
	every := map[string]any{"a": "sent", "b": "sent", "p": "sent"}

	subset := func(bits int) (out []string) {
		for i, name := range names {
			if bits>>i&1 == 1 {
				out = append(out, name)
			}
		}

		return out
	}
	resolved, moved := 0, 0
	for a, b := range pairs(len(targets), len(targets)) {
		for defaults := range 4 {
			filters := []dashboard.Filter{{Key: "a", Type: dashboard.Text}, {Key: "b", Type: dashboard.Text}}
			for i := range filters {
				if defaults>>i&1 == 1 {
					filters[i].Default = "default " + filters[i].Key
				}
			}
			bound := bindings{}
			for i, key := range names[:2] {
				if target := targets[[]int{a, b}[i]]; target.Target != "" {
					bound[key] = target
				}
			}
			dash := board(filters, bound)
			for locks, allowed := range pairs(8, 8) {
				access := dashboard.Access{Allowed: subset(allowed), Locked: map[string]any{}}
				for _, name := range subset(locks) {
					access.Locked[name] = "lock " + name
				}
				before, err := dash.Resolve(first, w, access, dashboard.Sent{}, today)
				if err != nil {
					refusal(t, err)

					continue
				}
				shown, err := dash.Shown(map[string]dashboard.Widget{first: w}, access)
				if err != nil {
					t.Fatalf("%v, but the widget was drawn", err)
				}
				after, err := dash.Resolve(first, w, access, dashboard.Sent{Filters: every, Params: every}, today)
				if err != nil {
					t.Fatalf("what somebody sent was mixed with what is fixed: %v", err)
				}
				resolved++

				for name, value := range access.Locked {
					isFilter := slices.ContainsFunc(filters, func(f dashboard.Filter) bool { return f.Key == name })
					if got := after.Params[name]; got != value && !(isFilter && got != "sent") {
						t.Fatalf("bindings %v, access %+v: the lock on %s became %v", bound, access, name, got)
					}
				}
				for i, filter := range shown {
					if !filter.Locked {
						if after.Filters[filter.Key] == "sent" {
							moved++
						}

						continue
					}
					if before.Filters[filter.Key] != after.Filters[filter.Key] {
						t.Fatalf("bindings %v, defaults %b, access %+v: %s is shown as locked and moved from %v to %v",
							bound, defaults, access, filter.Key, before.Filters[filter.Key], after.Filters[filter.Key])
					}
					if value, ok := after.Filters[filter.Key]; ok && value != filter.Default {
						t.Fatalf("bindings %v, access %+v: %s is shown as %v and is %v", bound, access, filter.Key, filter.Default, value)
					}
					if locked, ok := access.Locked[filters[i].Key]; ok && bound[filter.Key].Target == dashboard.ToField {
						if !slices.ContainsFunc(after.Conditions, func(c model.Filter) bool { return c.Value == locked }) {
							t.Fatalf("access %+v: the condition of %s was lost", access, filter.Key)
						}
					}
				}
				for name, value := range after.Params {
					if value == "sent" && len(access.Allowed) == 0 {
						t.Fatalf("access %+v: %s was sent by somebody who may send nothing", access, name)
					}
				}
			}
		}
	}
	if resolved < 5000 || moved < 1000 {
		t.Errorf("only %d dashboards were tried, and %d filters moved", resolved, moved)
	}
}

func pairs(m, n int) func(yield func(int, int) bool) {
	return func(yield func(int, int) bool) {
		for i := range m {
			for j := range n {
				if !yield(i, j) {
					return
				}
			}
		}
	}
}

func TestShown(t *testing.T) {
	filters := []dashboard.Filter{{
		Key: "customer", Type: dashboard.Select, Source: &dashboard.OptionsSource{Dataset: first},
		Options: []dashboard.Option{{Value: "1", Label: "One"}, {Value: "2", Label: "Two"}},
	}}
	bound := []bindings{{"customer": param("p")}, {"customer": param("q")}}
	widgets := map[string]dashboard.Widget{first: with("p"), second: with("q")}
	show := func(access dashboard.Access) string {
		t.Helper()
		shown, err := board(filters, bound...).Shown(widgets, access)
		if err != nil {
			t.Fatal(err)
		}

		return written(t, shown[0])
	}

	open := `{"key":"customer","label":"","type":"select","options":[{"value":"1","label":"One"},{"value":"2","label":"Two"}],"locked":false,"choices":{"by":[]}}`
	if got := show(dashboard.Access{Allowed: []string{"customer"}}); got != open {
		t.Errorf("allowed: got %s", got)
	}
	if got, want := show(dashboard.Access{Locked: map[string]any{"customer": int64(2)}}), `{"key":"customer","label":"","type":"select","options":[{"value":"2","label":"Two"}],"default":2,"locked":true}`; got != want {
		t.Errorf("locked: got %s, the other customers must not be told", got)
	}
	if got, want := show(dashboard.Access{Allowed: []string{"customer"}, Locked: map[string]any{"p": "1", "q": "2"}}), `{"key":"customer","label":"","type":"select","default":"","locked":true,"fixedPerWidget":true}`; got != want {
		t.Errorf("a value for each card: got %s", got)
	}

	widgets[first].Params["p"], widgets[second].Params["q"] = "1", "1"
	if got := show(dashboard.Access{}); !strings.Contains(got, `"default":"1","locked":true}`) {
		t.Errorf("the default of the widgets: got %s", got)
	}
}

func TestConditions(t *testing.T) {
	w := with()
	w.Model = orders(t)
	const (
		text, date, period, yesNo = dashboard.Text, dashboard.Date, dashboard.DateRange, dashboard.Boolean
	)
	tests := map[string]struct {
		kind     dashboard.FilterType
		multiple bool
		field    string
		op       string
		value    any
		want     string
	}{
		"a value":                      {kind: text, field: "country", value: "BR' OR 1=1 --", want: `[{"field":"country","op":"=","value":"BR' OR 1=1 --"}]`},
		"nothing":                      {kind: text, field: "country", value: "", want: `[]`},
		"many as a text":               {kind: text, multiple: true, field: "country", value: "BR,JP", want: `[{"field":"country","op":"in","value":["BR","JP"]}]`},
		"many as a list":               {kind: text, field: "country", value: []any{"BR", "JP"}, want: `[{"field":"country","op":"in","value":["BR","JP"]}]`},
		"one number of many":           {kind: text, multiple: true, field: "total", value: int64(7), want: `[{"field":"total","op":"in","value":[7]}]`},
		"an operator":                  {kind: text, field: "total", op: ">", value: "7", want: `[{"field":"total","op":">","value":"7"}]`},
		"between":                      {kind: text, field: "total", op: "between", value: "1..5", want: `[{"field":"total","op":"between","value":["1","5"]}]`},
		"yes as the studio sends it":   {kind: yesNo, field: "paid", value: "1", want: `[{"field":"paid","op":"=","value":true}]`},
		"no as the studio sends it":    {kind: yesNo, field: "paid", value: "0", want: `[{"field":"paid","op":"=","value":false}]`},
		"days":                         {kind: period, field: "day", value: "2025-01-01..2025-01-31", want: `[{"field":"day","op":">=","value":"2025-01-01"},{"field":"day","op":"<=","value":"2025-01-31"}]`},
		"days without an end":          {kind: period, field: "day", value: "2025-01-01..", want: `[{"field":"day","op":">=","value":"2025-01-01"}]`},
		"days without a start":         {kind: period, field: "day", value: []any{nil, "2025-01-31"}, want: `[{"field":"day","op":"<=","value":"2025-01-31"}]`},
		"days without both":            {kind: period, field: "day", value: "..", want: `[]`},
		"also when between is written": {kind: period, field: "at", op: "between", value: "2025-01-01..2025-01-31", want: `[{"field":"at","op":">=","value":"2025-01-01"},{"field":"at","op":"<=","value":"2025-01-31"}]`},
		"one day":                      {kind: date, field: "at", value: "2025-01-15", want: `[{"field":"at","op":"=","value":"2025-01-15"}]`},
		"a period":                     {kind: period, field: "at", value: "last-1-month", want: `[{"field":"at","op":">=","value":"2025-02-01"},{"field":"at","op":"<=","value":"2025-02-28"}]`},
		"a period as an end":           {kind: period, field: "day", value: "2025-01-01..today", want: `[{"field":"day","op":">=","value":"2025-01-01"},{"field":"day","op":"<=","value":"2025-03-31"}]`},
		"a period without an end":      {kind: period, field: "day", value: "this-year..", want: `[{"field":"day","op":">=","value":"2025-01-01"}]`},
		"a period for one day":         {kind: date, field: "at", value: "today-from-1-month-ago", want: `[{"field":"at","op":"=","value":"2025-02-28"}]`},
		"a longer one for one day":     {kind: date, field: "at", value: "last-1-month", want: `[{"field":"at","op":"=","value":"2025-02-01"}]`},
		"a text that says today":       {kind: text, field: "country", value: "today", want: `[{"field":"country","op":"=","value":"today"}]`},
		"a day that does not exist":    {kind: period, field: "at", value: "2025-02-31..", want: `[{"field":"at","op":">=","value":"2025-02-31"}]`},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			binding := field(test.field)
			binding.Op = test.op
			dash := board([]dashboard.Filter{{Key: "a", Type: test.kind, Multiple: test.multiple}}, bindings{"a": binding})
			got, err := dash.Resolve(first, w, dashboard.Access{Studio: true}, dashboard.Sent{Filters: map[string]any{"a": test.value}}, today)
			if err != nil {
				t.Fatal(err)
			}
			if got := written(t, got.Conditions); got != test.want {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
		})
	}

	// The days of a filter are the ones of the charts, also when they have 23 hours.
	dash := board([]dashboard.Filter{{Key: "a", Type: period}}, bindings{"a": field("at")})
	applied, err := dash.Resolve(first, w, dashboard.Access{Studio: true}, dashboard.Sent{Filters: map[string]any{"a": "2025-03-09..2025-03-09"}}, today)
	if err != nil {
		t.Fatal(err)
	}
	query, err := sqlgen.Build(w.Model, sqlgen.Question{Dimensions: []sqlgen.Dimension{{Field: "country"}}, Filters: applied.Conditions}, "pgsql",
		sqlgen.Options{MaxRows: 1, Rows: sqlgen.EveryRow, Timezone: "America/New_York"})
	if want := []any{"2025-03-09 05:00:00+00", "2025-03-10 04:00:00+00"}; err != nil || !reflect.DeepEqual(query.Args, want) {
		t.Errorf("got %+v, %v", query, err)
	}

	dash = board([]dashboard.Filter{{Key: "a", Type: period}}, bindings{"a": field("day")})
	sent := dashboard.Sent{Filters: map[string]any{"a": "2025-01-01"}}
	if _, err := dash.Resolve(first, w, dashboard.Access{Studio: true}, sent, today); err == nil {
		t.Error("a period of one date was accepted")
	}
	if _, err := dash.Resolve(first, with(), dashboard.Access{Studio: true}, sent, today); refusal(t, err) != "widget.invalid_spec " {
		t.Errorf("a field of a SELECT: %v", err)
	}
}

func TestParseValues(t *testing.T) {
	got, err := dashboard.ParseValues(`{"a":1,"b":1.5,"c":["x"]}`)
	if want := map[string]any{"a": int64(1), "b": 1.5, "c": []any{"x"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	for _, sent := range []string{`["BR"]`, `"x"`, `7`, `null`, `{`, `{} {}`} {
		if values, err := dashboard.ParseValues(sent); err == nil {
			t.Errorf("%s was read as %v", sent, values)
		}
	}
	for _, sent := range []string{``, `{}`} {
		if values, err := dashboard.ParseValues(sent); err != nil || len(values) > 0 {
			t.Errorf("%q: %v, %v", sent, values, err)
		}
	}
}

// A visitor may go further into a card only when every lock of the token chooses its rows.
func TestWhichLocksChooseTheRowsOfACard(t *testing.T) {
	filters := []dashboard.Filter{{Key: "uf", Type: "text"}, {Key: "since", Type: "date"}}
	with := func(op string) dashboard.Binding {
		return dashboard.Binding{Target: dashboard.ToField, Field: "country", Op: op}
	}
	w := dashboard.Widget{Model: orders(t), Params: map[string]any{"place": nil}}
	for name, c := range map[string]struct {
		card           bindings
		locks          map[string]any
		fields, params []string
		ok             bool
	}{
		"without a lock":          {card: bindings{}, ok: true},
		"by a field":              {card: bindings{"uf": field("country")}, locks: map[string]any{"uf": "SP"}, fields: []string{"country"}, ok: true},
		"by some of its values":   {card: bindings{"uf": with("in")}, locks: map[string]any{"uf": []any{"SP"}}, fields: []string{"country"}, ok: true},
		"by all but one":          {card: bindings{"uf": with("!=")}, locks: map[string]any{"uf": "SP"}},
		"by a part of the text":   {card: bindings{"uf": with("contains")}, locks: map[string]any{"uf": "S"}},
		"by a parameter":          {card: bindings{"uf": param("place")}, locks: map[string]any{"uf": "SP"}, params: []string{"place"}, ok: true},
		"by the parameter itself": {card: bindings{}, locks: map[string]any{"place": "SP"}, params: []string{"place"}, ok: true},
		"by nothing":              {card: bindings{"uf": {Target: dashboard.Ignore}}, locks: map[string]any{"uf": "SP"}},
		"by a name of nobody":     {card: bindings{}, locks: map[string]any{"tenant": "1"}},
		"by one of two":           {card: bindings{"uf": field("country"), "since": {Target: dashboard.Ignore}}, locks: map[string]any{"uf": "SP", "since": "2025-01-01"}},
	} {
		t.Run(name, func(t *testing.T) {
			fields, params, ok := board(filters, c.card).Hold(first, w, dashboard.Access{Locked: c.locks})
			if ok != c.ok || ok && (!slices.Equal(fields, c.fields) || !slices.Equal(params, c.params)) {
				t.Errorf("held by %v, %v, %v", fields, params, ok)
			}
		})
	}
}
