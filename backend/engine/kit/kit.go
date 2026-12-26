// Package kit plans dashboards from one table: a kit for a common need of a business, with
// columns that somebody chose, or an X-ray of whatever is there. It asks nothing of the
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
	Invoicing   = "invoicing"
	Receivables = "receivables" // only what is still to be paid
	Payables    = "payables"    // the same, of what the business owes
	Cash        = "cash"        // what comes in is above zero, and what goes out below
	Operations  = "operations"  // how many, and how long they take
	Tickets     = "tickets"
	People      = "people"
)

// Names are the kits there are.
var Names = []string{Sales, Invoicing, Receivables, Payables, Cash, Operations, Tickets, People}

// recipe is what the dashboard of a kit shows.
type recipe struct {
	open    bool     // only the rows with something left
	noMoney bool     // its value is a time
	numbers []string // in the first card and in the summary
	trend   []string // month by month
	ranks   string   // the groups
	monthly bool     // the summary, which is by day otherwise
}

var recipes = map[string]recipe{
	Sales:       {numbers: totals, trend: []string{sum}, ranks: sum},
	Invoicing:   {numbers: totals, trend: []string{sum}, ranks: sum, monthly: true},
	Receivables: {numbers: totals, trend: []string{sum}, ranks: sum, open: true},
	Payables:    {numbers: totals, trend: []string{sum}, ranks: sum, open: true},
	Cash:        {numbers: []string{in, out, sum}, trend: []string{in, out}, ranks: out, monthly: true},
	Operations:  {numbers: []string{count, avg}, trend: []string{count}, ranks: avg, noMoney: true},
	Tickets:     {numbers: []string{count, avg}, trend: []string{count}, ranks: count, noMoney: true},
	People:      {numbers: totals, trend: []string{count}, ranks: count, monthly: true},
}

var totals = []string{count, sum, avg}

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
type Labels struct{ Count, Sum, Avg, In, Out, KPIs, Trend, Breakdown, Detail string }

type Plan struct {
	Definition model.Definition
	Cards      []Card
}

// Card is a widget and its size in the grid.
type Card struct {
	Name          string
	Width, Height int
	Spec          *widget.Spec
}

const (
	date   = "kit_date"
	value  = "kit_value"
	group  = "kit_group"
	status = "kit_status"

	count = "kit_count"
	sum   = "kit_sum"
	avg   = "kit_avg"
	in    = "kit_in"
	out   = "kit_out"
)

// New plans the kit over a model of the table. What it returns was not checked against the
// database.
func New(table *model.Definition, choices Choices) (*Plan, error) {
	made := recipes[choices.Kit]
	labels := Labels{
		Count: cmp.Or(choices.Labels.Count, "Records"), Sum: cmp.Or(choices.Labels.Sum, "Total"), Avg: cmp.Or(choices.Labels.Avg, "Average"),
		In: cmp.Or(choices.Labels.In, "In"), Out: cmp.Or(choices.Labels.Out, "Out"),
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
		field := model.Field{Name: slot.called, Label: chosen.Label, Type: chosen.Type, Table: chosen.Table, Column: chosen.Column, Read: chosen.Read, Path: chosen.Path}
		if slot.called == value && !made.noMoney && choices.Currency != "" {
			field.SemanticType, field.FormatOptions = "currency", &model.FormatOptions{Currency: choices.Currency, Decimals: new(2)}
		}
		definition.Fields = append(definition.Fields, field)
	}

	if choices.Kit == Cash {
		moved := func(name, label, op, taken string) {
			field := model.Field{Name: name + "_value", Label: label, Type: model.Number, Expression: "case when " + value + " " + op + " 0 then " + taken + " else 0 end"}
			for _, f := range definition.Fields {
				if f.Name == value {
					field.SemanticType, field.FormatOptions = f.SemanticType, f.FormatOptions
				}
			}
			definition.Fields = append(definition.Fields, field)
			definition.Metrics = append(definition.Metrics, model.Metric{Name: name, Label: label, Agg: model.Sum, Field: field.Name})
		}
		moved(in, labels.In, ">", value)
		moved(out, labels.Out, "<", "0 - "+value)
	}

	filters := []model.Filter{}
	if made.open {
		filters = append(filters, model.Filter{Field: value, Op: ">", Value: int64(0)})
	}
	if choices.Status != "" {
		if strings.TrimSpace(choices.StatusValue) == "" {
			return nil, refuse("Provide the exact status value to include.", "statusValue")
		}
		filters = append(filters, model.Filter{Field: status, Op: "=", Value: choices.StatusValue})
	}

	names := map[string]string{count: labels.Count, sum: labels.Sum, avg: labels.Avg, in: labels.In, out: labels.Out}
	items := make([]widget.KPI, len(made.numbers))
	for i, metric := range made.numbers {
		items[i] = widget.KPI{Label: names[metric], Col: metric}
	}
	kind, series, drawn := widget.Area, make([]widget.Series, len(made.trend)), &widget.Map{XCol: date}
	if len(series) > 1 {
		kind, drawn = widget.Bars, &widget.Map{LabelCol: date}
	}
	drawn.Series = series
	for i, metric := range made.trend {
		series[i] = widget.Series{Name: names[metric], Col: metric, Area: kind == widget.Area}
	}
	bucket, latest := "day", 50
	if made.monthly {
		bucket, latest = "month", 24
	}
	by := func(field, bucket string) []sqlgen.Dimension {
		return []sqlgen.Dimension{{Field: field, Bucket: bucket}}
	}
	first := func(ref string) []sqlgen.Order { return []sqlgen.Order{{Ref: ref, Descending: true}} }

	plan := &Plan{Definition: definition}
	add := func(name string, kind widget.Type, height int, question sqlgen.Question, mapped *widget.Map) {
		question.Filters = filters
		plan.Cards = append(plan.Cards, Card{name, columns, height, new(spec(kind, name, question, mapped))})
	}
	add(labels.KPIs, widget.KPIs, 2, sqlgen.Question{Metrics: made.numbers}, &widget.Map{Items: items})
	add(labels.Trend, kind, 4,
		sqlgen.Question{Dimensions: by(date, "month"), Metrics: made.trend, OrderBy: []sqlgen.Order{{Ref: date}}},
		drawn)
	if choices.Group != "" {
		add(labels.Breakdown, widget.Bar, 4,
			sqlgen.Question{Dimensions: by(group, ""), Metrics: []string{made.ranks}, OrderBy: first(made.ranks), Limit: 10},
			&widget.Map{LabelCol: group, ValueCol: made.ranks})
	}
	add(labels.Detail, widget.Table, 5,
		sqlgen.Question{Dimensions: by(date, bucket), Metrics: made.numbers, OrderBy: first(date), Limit: latest}, nil)

	for _, card := range plan.Cards {
		notes, err := Explain(card.Spec, &definition, choices.Locale, choices.Source)
		if err != nil {
			return nil, err
		}
		card.Spec.Display.Style.ReaderNotes = notes
	}

	return plan, nil
}

func refuse(message, field string) error {
	return failure.New(failure.Invalid, message, failure.Details("field", field))
}
