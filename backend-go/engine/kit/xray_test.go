package kit_test

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"app/engine/kit"
	"app/engine/model"
	"app/engine/phpjson"
	"app/engine/sqlgen"
	"app/engine/widget"
)

var limits = kit.XrayLimits{Cards: 8, Measures: 3, TimeSeries: 2, Breakdowns: 3, BreakdownRows: 10, SampleRows: 50, Distinct: 50}

func shop() kit.Subject {
	subject := kit.Subject{Columns: map[string]kit.Seen{
		"region":     {Distinct: new(int64(5))},
		"city":       {Distinct: new(int64(30))},
		"country":    {Distinct: new(int64(1))},
		"customer":   {Distinct: new(int64(900))},
		"deleted_at": {Empty: true},
		"created_at": {Min: "2025-01-01 10:00:00", Max: "2025-06-01T00:00:00Z"},
		"seller":     {Key: true},
		"place":      {Native: "point"},
	}}
	for _, field := range []struct {
		name string
		of   model.FieldType
	}{
		{"id", model.Number}, {"height", model.Number}, {"floors", model.Number}, {"seller", model.Number}, {"total", model.Number}, {"qty", model.Number},
		{"deleted_at", model.Datetime}, {"birthday", model.Date}, {"created_at", model.Datetime},
		{"unseen", model.String}, {"city", model.String}, {"region", model.String}, {"country", model.String}, {"customer", model.String},
		{"place", model.String}, {"notes", model.String}, {"active", model.Boolean},
	} {
		subject.Fields = append(subject.Fields, model.Field{Name: field.name, Label: strings.ToUpper(field.name), Type: field.of, Table: "t", Column: field.name})
		if field.of == model.Number {
			subject.Metrics = append(subject.Metrics, model.Metric{Name: "sum_" + field.name, Label: "Sum of " + field.name, Agg: model.Sum, Field: field.name})
		}
	}
	subject.Metrics = append(subject.Metrics, model.Metric{Name: "rows", Label: "How many", Agg: model.Count, Field: model.AllRows})

	return subject
}

// saved checks that the cards could be saved over the subject, and lists them.
func saved(t *testing.T, subject kit.Subject, cards []kit.Card) []string {
	t.Helper()
	m, err := sqlgen.Accept(model.Definition{
		Primary: "t", Tables: []model.Table{{Alias: "t", Name: "shop"}}, Fields: subject.Fields, Metrics: subject.Metrics,
	}, "pgsql")
	if err != nil {
		t.Fatal(err)
	}
	listed := []string{}
	for _, card := range cards {
		written, err := json.Marshal(card.Spec)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := phpjson.Decode(written)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := widget.ParseFor(card.Spec.Kind, decoded, m, "pgsql"); err != nil {
			t.Errorf("%s: %v", card.Name, err)
		}
		listed = append(listed, string(card.Spec.Display.Type)+": "+card.Name)
	}

	return listed
}

func TestAnXrayShowsWhatMattersFirst(t *testing.T) {
	subject := shop()
	cards := kit.Xray(subject, kit.XrayWords{RowCount: "Records"}, limits)
	want := []string{
		"kpis: KPIs", "area: Sum of total over time", "area: Sum of total over time",
		"donut: Sum of total by region", "bar: Sum of total by city", "bar: Sum of total by unseen", "table: Sample",
	}
	if got := saved(t, subject, cards); !slices.Equal(got, want) {
		t.Errorf("the cards are %q", got)
	}
	if got := cards[0].Spec.Query.Metrics; !slices.Equal(got, []string{"rows", "sum_total", "sum_qty", "sum_height"}) {
		t.Errorf("the numbers are %q", got)
	}
	if label := cards[0].Spec.Map.Items[0].Label; label != "Records" {
		t.Errorf("the rows are called %q", label)
	}
	for i, want := range []sqlgen.Dimension{{Field: "created_at", Bucket: "week"}, {Field: "birthday", Bucket: "month"}} {
		if got := cards[i+1].Spec.Query.Dimensions[0]; got != want {
			t.Errorf("series %d is by %v", i, got)
		}
	}
	places := kit.Layout(cards)
	if want := []kit.Place{{0, 0, 12, 2}, {0, 2, 12, 4}, {0, 6, 12, 4}, {0, 10, 4, 4}, {4, 10, 4, 4}, {8, 10, 4, 4}, {0, 14, 12, 5}}; !slices.Equal(places, want) {
		t.Errorf("the places are %v", places)
	}
}

func TestAnXrayOfLittle(t *testing.T) {
	few := limits
	few.Breakdowns, few.TimeSeries = 0, 0
	subject := shop()
	subject.SampleSQL = "select * from shop"
	cards := kit.Xray(subject, kit.XrayWords{}, few)
	if got := saved(t, subject, cards); len(got) != 2 || cards[1].Spec.SQL != subject.SampleSQL || cards[1].Spec.Limit != 50 {
		t.Errorf("without charts: %q", got)
	}
	few.Cards = 1
	if cards := kit.Xray(subject, kit.XrayWords{}, few); len(cards) != 1 {
		t.Errorf("with room for one: %v", cards)
	}

	words := kit.Subject{Fields: subject.Fields[9:10], Metrics: subject.Metrics[len(subject.Metrics)-1:]}
	if got := saved(t, words, kit.Xray(words, kit.XrayWords{}, limits)); !slices.Equal(got, []string{"kpis: KPIs", "bar: How many by unseen", "table: Sample"}) {
		t.Errorf("without numbers: %q", got)
	}
	if cards := kit.Xray(kit.Subject{}, kit.XrayWords{}, limits); len(cards) != 0 {
		t.Errorf("of nothing: %v", cards)
	}
}

func TestTheGrainFollowsTheDates(t *testing.T) {
	for last, want := range map[any]string{
		"2020-02-01": "day", "2020-07-01": "week", "2022-01-01": "month", "2030-01-01": "quarter", "2040-01-01": "year",
		"2019-01-01": "month", nil: "month", "soon": "month",
	} {
		subject := shop()
		subject.Columns["created_at"] = kit.Seen{Min: "2020-01-01", Max: last}
		if got := kit.Xray(subject, kit.XrayWords{}, limits)[1].Spec.Query.Dimensions[0].Bucket; got != want {
			t.Errorf("until %v it is by %s, want %s", last, got, want)
		}
	}
}
