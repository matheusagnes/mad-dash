package dashboard_test

import (
	"errors"
	"testing"

	"app/engine/dashboard"
	"app/engine/widget"
)

func TestOnClick(t *testing.T) {
	filters := []dashboard.Filter{{Key: "country"}}
	country, both := []widget.Emit{{From: "c", As: "country"}}, []widget.Emit{{From: "c", As: "country"}, {From: "secret", As: "id"}}
	drill := func(mode string, target widget.DrillTarget) *widget.Drill {
		return &widget.Drill{Enabled: true, Mode: mode, Target: &target}
	}
	open := func(ulid string) (bool, error) { return ulid == first, nil }
	tests := map[string]struct {
		drill   *widget.Drill
		emit    []widget.Emit
		want    string
		warning string
	}{
		"off":              {drill: &widget.Drill{Mode: "filter"}, emit: country, want: `null`},
		"nothing to send":  {drill: drill("filter", widget.DrillTarget{}), want: `null`},
		"filter":           {drill: &widget.Drill{Enabled: true, Mode: "filter"}, emit: country, want: `{"mode":"filter","emit":[{"as":"country"}],"autoBind":true}`},
		"some have filter": {drill: drill("filter", widget.DrillTarget{}), emit: both, want: `{"mode":"filter","emit":[{"as":"country"},{"as":"id"}],"autoBind":false}`},
		"dashboard":        {drill: drill("dashboard", widget.DrillTarget{Dashboard: first, Params: map[string]string{"a": "{{country}}"}}), emit: country, want: `{"mode":"dashboard","emit":[{"as":"country"}],"autoBind":true,"href":"/dashboards/` + first + `","params":{"a":"{{country}}"}}`},
		"dashboard gone":   {drill: drill("dashboard", widget.DrillTarget{Dashboard: second}), emit: country, want: `null`, warning: dashboard.TargetUnavailable},
		"url":              {drill: drill("url", widget.DrillTarget{URLTemplate: "https://example.com/{{country}}", NewTab: true}), emit: country, want: `{"mode":"url","emit":[{"as":"country"}],"autoBind":true,"urlTemplate":"https://example.com/{{country}}","newTab":true}`},
		"script":           {drill: drill("url", widget.DrillTarget{URLTemplate: "javascript:alert(1)//https://"}), emit: country, want: `null`},
		"unknown":          {drill: drill("other", widget.DrillTarget{}), emit: country, want: `null`},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			click, warnings, err := dashboard.OnClick(test.drill, test.emit, filters, open)
			if err != nil {
				t.Fatal(err)
			}
			if got := written(t, click); got != test.want {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
			if test.warning == "" && len(warnings) > 0 || test.warning != "" && (len(warnings) != 1 || warnings[0] != test.warning) {
				t.Errorf("got warnings %v", warnings)
			}
		})
	}

	broken := errors.New("no database")
	if _, _, err := dashboard.OnClick(drill("dashboard", widget.DrillTarget{Dashboard: first}), country, filters,
		func(string) (bool, error) { return false, broken }); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}

	if got := dashboard.Outside(drill("filter", widget.DrillTarget{}), both, filters).Emit; len(got) != 1 || got[0].As != "country" || len(both) != 2 {
		t.Errorf("outside, a filter gets %v", got)
	}
	for _, mode := range []string{"url", "dashboard"} {
		if got := dashboard.Outside(drill(mode, widget.DrillTarget{}), both, filters).Emit; got != nil {
			t.Errorf("outside, %s gets %v", mode, got)
		}
	}
}

func TestEachColumnHasItsClick(t *testing.T) {
	filters := []dashboard.Filter{{Key: "country"}}
	table := &widget.Drill{Enabled: true, Mode: "none", Columns: map[string]*widget.Drill{
		"country": {Enabled: true, Mode: "filter", Emit: []widget.Emit{{From: "country", As: "country"}, {From: "id", As: "id"}}},
		"orders":  {Enabled: true, Mode: "url", Emit: []widget.Emit{{From: "id", As: "id"}}, Target: &widget.DrillTarget{URLTemplate: "https://example.com/{{id}}"}},
		"gone":    {Enabled: true, Mode: "dashboard", Emit: []widget.Emit{{From: "id", As: "id"}}, Target: &widget.DrillTarget{Dashboard: second}},
	}}
	nowhere := func(string) (bool, error) { return false, nil }
	click, warnings, err := dashboard.OnClick(table, nil, filters, nowhere)
	want := `{"mode":"none","emit":[],"autoBind":false,"columns":{"country":{"mode":"filter","emit":[{"as":"country"},{"as":"id"}],"autoBind":false},` +
		`"orders":{"mode":"url","emit":[{"as":"id"}],"autoBind":false,"urlTemplate":"https://example.com/{{id}}"}}}`
	if got := written(t, click); err != nil || got != want || len(warnings) != 1 {
		t.Errorf("got  %s\nwant %s\n%v %v", got, want, warnings, err)
	}
	click, _, err = dashboard.OnClick(dashboard.Outside(table, nil, filters), nil, filters, nowhere)
	want = `{"mode":"none","emit":[],"autoBind":false,"columns":{"country":{"mode":"filter","emit":[{"as":"country"}],"autoBind":true}}}`
	if got := written(t, click); err != nil || got != want {
		t.Errorf("outside, got %s, %v", got, err)
	}
}

func TestTheFilterOfAGroup(t *testing.T) {
	board := dashboard.Board{
		Filters: []dashboard.Filter{{Key: "country", Type: dashboard.Select}, {Key: "days", Type: dashboard.DateRange}},
		Layout: dashboard.Layout{Items: []dashboard.Item{{Card: &dashboard.Card{Source: dashboard.Source{Widget: first, Bindings: map[string]dashboard.Binding{
			"country": {Target: dashboard.ToField, Field: "country"}, "days": {Target: dashboard.ToField, Field: "day"},
		}}}}}},
	}
	for _, test := range []struct {
		access        dashboard.Access
		field, bucket string
		want          string
	}{
		{dashboard.Access{Studio: true}, "country", "", "country"},
		{dashboard.Access{Studio: true}, "day", "month", "days"},
		{dashboard.Access{Studio: true}, "day", "day-of-week", ""},
		{dashboard.Access{Studio: true}, "other", "", ""},
		{dashboard.Access{Allowed: []string{"country"}}, "country", "", "country"},
		{dashboard.Access{Allowed: []string{"country"}}, "day", "month", ""},
		{dashboard.Access{Allowed: []string{"country"}, Locked: map[string]any{"country": "BR"}}, "country", "", ""},
	} {
		if got := board.FilterOn(first, dashboard.Widget{}, test.access, test.field, test.bucket); got != test.want {
			t.Errorf("%+v: got %q", test, got)
		}
	}
}

func TestUsesDraft(t *testing.T) {
	for _, test := range []struct{ editor, asked, published, want, refused bool }{
		{editor: true, asked: true, published: true, want: true},
		{editor: true, published: true},
		{editor: true, want: true},
		{asked: true, published: true}, // a reader cannot ask for it
		{published: true},
		{asked: true, refused: true},
		{refused: true},
	} {
		got, err := dashboard.UsesDraft(test.editor, test.asked, test.published)
		if got != test.want || (err != nil) != test.refused {
			t.Errorf("%+v: got %v, %v", test, got, err)
		}
	}
}
