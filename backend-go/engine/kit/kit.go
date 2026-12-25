// Package kit plans a small dashboard for a common need of a business from one table: which
// numbers, over which columns, and what to tell their readers. It asks nothing of the
// database.
package kit

import (
	"cmp"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/widget"
)

const (
	Sales       = "sales"
	Receivables = "receivables" // only what is still to be paid
	Operations  = "operations"  // how many, and how long they take
)

// Names are the kits there are.
var Names = []string{Sales, Receivables, Operations}

// Choices are what somebody picked for a kit. The columns go by the names of the fields.
type Choices struct {
	Kit                        string
	Date, Value, Group, Status string // the last two may be empty
	StatusValue                string // the rows to count, when there is a Status
	Currency                   string
	Locale                     string
	Source                     string // who the numbers come from, for the readers
	Labels                     Labels
}

// Labels are the names of the numbers and the charts. The empty ones are in English.
type Labels struct{ Count, Sum, Avg, KPIs, Trend, Breakdown, Detail string }

type Plan struct {
	Definition model.Definition
	Cards      []Card
}

// Card is a widget, as wide as the dashboard.
type Card struct {
	Name   string
	Height int
	Spec   *widget.Spec
}

const (
	date   = "kit_date"
	value  = "kit_value"
	group  = "kit_group"
	status = "kit_status"

	count = "kit_count"
	sum   = "kit_sum"
	avg   = "kit_avg"
)

// New plans the kit over a model of the table. What it returns was not checked against the
// database.
func New(table *model.Definition, choices Choices) (*Plan, error) {
	operations := choices.Kit == Operations
	labels := Labels{
		Count: cmp.Or(choices.Labels.Count, "Records"), Sum: cmp.Or(choices.Labels.Sum, "Total"), Avg: cmp.Or(choices.Labels.Avg, "Average"),
		KPIs: cmp.Or(choices.Labels.KPIs, "Indicators"), Trend: cmp.Or(choices.Labels.Trend, "Monthly trend"),
		Breakdown: cmp.Or(choices.Labels.Breakdown, "By category"), Detail: cmp.Or(choices.Labels.Detail, "Daily summary"),
	}
	definition := model.Definition{Primary: table.Primary, Tables: table.Tables, Joins: table.Joins, Metrics: []model.Metric{
		{Name: count, Label: labels.Count, Agg: model.Count, Field: model.AllRows},
		{Name: sum, Label: labels.Sum, Agg: model.Sum, Field: value},
		{Name: avg, Label: labels.Avg, Agg: model.Avg, Field: value},
	}}
	for _, slot := range []struct {
		name, called, column string
		types                []model.FieldType
	}{
		{"date", date, choices.Date, []model.FieldType{model.Date, model.Datetime}},
		{"value", value, choices.Value, []model.FieldType{model.Number}},
		{"group", group, choices.Group, []model.FieldType{model.String, model.Boolean, model.Number}},
		{"status", status, choices.Status, []model.FieldType{model.String}},
	} {
		if slot.column == "" && slot.called != date && slot.called != value {
			continue
		}
		at := slices.IndexFunc(table.Fields, func(f model.Field) bool { return f.Name == slot.column })
		if at < 0 || !slices.Contains(slot.types, table.Fields[at].Type) {
			return nil, refuse("Choose a compatible column for each required field.", "mapping."+slot.name)
		}
		chosen := table.Fields[at]
		field := model.Field{Name: slot.called, Label: chosen.Label, Type: chosen.Type, Table: chosen.Table, Column: chosen.Column}
		if slot.called == value && !operations && choices.Currency != "" {
			field.SemanticType, field.FormatOptions = "currency", &model.FormatOptions{Currency: choices.Currency, Decimals: new(2)}
		}
		definition.Fields = append(definition.Fields, field)
	}

	filters := []model.Filter{}
	if choices.Kit == Receivables {
		filters = append(filters, model.Filter{Field: value, Op: ">", Value: int64(0)})
	}
	if choices.Status != "" {
		if strings.TrimSpace(choices.StatusValue) == "" {
			return nil, refuse("Provide the exact status value to include.", "statusValue")
		}
		filters = append(filters, model.Filter{Field: status, Op: "=", Value: choices.StatusValue})
	}

	names := map[string]string{count: labels.Count, sum: labels.Sum, avg: labels.Avg}
	numbers, main, compared := []string{count, sum, avg}, sum, sum
	if operations {
		numbers, main, compared = []string{count, avg}, count, avg
	}
	items := make([]widget.KPI, len(numbers))
	for i, metric := range numbers {
		items[i] = widget.KPI{Label: names[metric], Col: metric}
	}
	by := func(field, bucket string) []sqlgen.Dimension {
		return []sqlgen.Dimension{{Field: field, Bucket: bucket}}
	}
	first := func(ref string) []sqlgen.Order { return []sqlgen.Order{{Ref: ref, Descending: true}} }

	plan := &Plan{Definition: definition}
	add := func(name string, kind widget.Type, height int, question sqlgen.Question, columns *widget.Map) {
		question.Filters = filters
		plan.Cards = append(plan.Cards, Card{name, height, &widget.Spec{
			Kind: widget.Model, Query: &question, Map: columns, Display: widget.Display{Type: kind, Style: widget.Style{Title: name}},
		}})
	}
	add(labels.KPIs, widget.KPIs, 2, sqlgen.Question{Metrics: numbers}, &widget.Map{Items: items})
	add(labels.Trend, widget.Area, 4,
		sqlgen.Question{Dimensions: by(date, "month"), Metrics: []string{main}, OrderBy: []sqlgen.Order{{Ref: date}}},
		&widget.Map{XCol: date, Series: []widget.Series{{Name: names[main], Col: main, Area: true}}})
	if choices.Group != "" {
		add(labels.Breakdown, widget.Bar, 4,
			sqlgen.Question{Dimensions: by(group, ""), Metrics: []string{compared}, OrderBy: first(compared), Limit: 10},
			&widget.Map{LabelCol: group, ValueCol: compared})
	}
	add(labels.Detail, widget.Table, 5,
		sqlgen.Question{Dimensions: by(date, "day"), Metrics: numbers, OrderBy: first(date), Limit: 50}, nil)

	for _, card := range plan.Cards {
		notes, err := explain(card.Spec, &definition, choices.Locale)
		if err != nil {
			return nil, err
		}
		card.Spec.Display.Style.ReaderNotes = &widget.ReaderNotes{Definition: notes, Source: strings.TrimSpace(choices.Source)}
	}

	return plan, nil
}

func refuse(message, field string) error {
	return failure.New(failure.Invalid, message, failure.Details("field", field))
}
