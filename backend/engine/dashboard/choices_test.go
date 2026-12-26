package dashboard_test

import (
	"reflect"
	"testing"

	"app/engine/dashboard"
	"app/engine/model"
	"app/engine/ordered"
)

func TestChoices(t *testing.T) {
	type values = map[string]any
	from := func(by map[string]string) *dashboard.OptionsSource {
		return &dashboard.OptionsSource{Dataset: "01hzzzzzzzzzzzzzzzzzzzzzzz", Field: "country", Limit: 10, By: by}
	}
	filters := func(by map[string]string, more ...dashboard.Filter) []dashboard.Filter {
		return append([]dashboard.Filter{{Key: "country", Type: dashboard.Select, Source: from(by)}}, more...)
	}
	paid := dashboard.Filter{Key: "paid", Type: dashboard.Boolean}
	during := dashboard.Filter{Key: "during", Type: dashboard.DateRange, Default: "last-1-month"}
	studio, anybody := dashboard.Access{Studio: true}, dashboard.Access{Allowed: []string{"country", "paid", "during"}}
	march := []model.Filter{{Field: "day", Op: ">=", Value: "2025-02-01"}, {Field: "day", Op: "<=", Value: "2025-02-28"}}

	for name, c := range map[string]struct {
		filters []dashboard.Filter
		access  dashboard.Access
		sent    values
		want    []model.Filter
		refused bool
	}{
		"nothing depends on it": {filters: filters(nil, paid), access: studio, sent: values{"paid": "1"}},
		"a value":               {filters: filters(map[string]string{"paid": "paid"}, paid), access: anybody, sent: values{"paid": "1"}, want: []model.Filter{{Field: "paid", Op: "=", Value: true}}},
		"a period, by default":  {filters: filters(map[string]string{"during": "day"}, during), access: studio, want: march},
		"its own value":         {filters: filters(map[string]string{"country": "country"}), access: studio, sent: values{"country": "BR"}},
		"a filter that is gone": {filters: filters(map[string]string{"gone": "paid"}), access: studio, sent: values{"gone": "1"}},

		"locked":                          {filters: filters(nil), access: dashboard.Access{Allowed: []string{"country"}, Locked: values{"country": "BR"}}, refused: true},
		"not allowed":                     {filters: filters(nil), access: dashboard.Access{Allowed: []string{"paid"}}, refused: true},
		"a lock of a parameter":           {filters: filters(nil), access: dashboard.Access{Allowed: []string{"country"}, Locked: values{"tenant": 7}}, refused: true},
		"a lock named as what is gone":    {filters: filters(map[string]string{"tenant": "total"}), access: dashboard.Access{Allowed: []string{"country"}, Locked: values{"tenant": 7}}, refused: true},
		"a lock that says nothing of it":  {filters: filters(nil, paid), access: dashboard.Access{Allowed: []string{"country"}, Locked: values{"paid": "1"}}, refused: true},
		"a default that cannot change":    {filters: filters(nil, during), access: dashboard.Access{Allowed: []string{"country"}}, refused: true},
		"a default that holds the values": {filters: filters(map[string]string{"during": "day"}, during), access: dashboard.Access{Allowed: []string{"country"}}, sent: values{"during": "2020-01-01..2020-01-02"}, want: march},
	} {
		got, err := board(c.filters).Choices("country", orders(t), c.access, c.sent, today)
		if c.refused {
			if refusal(t, err) != "resource.not_found " {
				t.Errorf("%s: got %v", name, err)
			}

			continue
		}
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v %v, want %v", name, got, err, c.want)
		}
	}
}

func TestWhatAPeriodReaches(t *testing.T) {
	period := dashboard.Filter{Key: "by", Type: dashboard.Period, Options: []dashboard.Option{{Value: "day"}, {Value: "year"}}}
	chart := dashboard.Widget{Params: map[string]any{}, Periods: []string{"sold", "paid"}}
	for name, c := range map[string]struct {
		bindings bindings
		widget   dashboard.Widget
		want     map[string]string
	}{
		"every one":      {widget: chart, want: map[string]string{"sold": "year", "paid": "year"}},
		"one of them":    {bindings: bindings{"by": field("paid")}, widget: chart, want: map[string]string{"paid": "year"}},
		"none":           {bindings: bindings{"by": {Target: dashboard.Ignore}}, widget: chart},
		"without a date": {widget: with()},
	} {
		applied, err := board([]dashboard.Filter{period}, c.bindings).Resolve(first, c.widget, dashboard.Access{Studio: true}, dashboard.Sent{Filters: map[string]any{"by": "year"}}, today)
		if err != nil || !reflect.DeepEqual(applied.Periods, c.want) {
			t.Errorf("%s: got %v %v, want %v", name, applied, err, c.want)
		}
	}
}

func TestParsePeriodsAndValues(t *testing.T) {
	written, err := ordered.Decode([]byte(`[{"key":"a","type":"period"},{"key":"b","type":"period","options":["year","hour"],"default":"day"},{"key":"c","type":"period","default":"week"}]`))
	if err != nil {
		t.Fatal(err)
	}
	filters, err := dashboard.ParseFilters(written)
	if err != nil {
		t.Fatal(err)
	}
	if got := filters[0].Options; len(got) != 3 || got[0].Value != "day" || got[2].Value != "month" {
		t.Errorf("without options got %v", got)
	}
	if len(filters[1].Options) != 1 || filters[1].Default != nil || filters[2].Default != "week" {
		t.Errorf("got %+v", filters[1:])
	}

	b := board(filters)
	if got := b.Known(map[string]any{"a": "month", "b": "week", "c": "", "gone": "x"}); !reflect.DeepEqual(got, map[string]any{"a": "month", "c": ""}) {
		t.Errorf("known: got %v", got)
	}
}
