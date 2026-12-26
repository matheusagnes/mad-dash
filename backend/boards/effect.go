package boards

import (
	"cmp"
	"context"
	"slices"

	"app/engine/dashboard"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/widget"
)

// Effect is what leaves only some of the rows in a card, or in a dashboard.
type Effect struct {
	Filters []dashboard.Filter // of the dashboard
	Values  map[string]any     // by the key of the filter
	Chosen  []Condition        // by who reads the table
}

// Condition is one about a column or a parameter, with the name that people see. A parameter
// has no Op.
type Condition struct {
	Label string          `json:"label"`
	Type  model.FieldType `json:"type"`
	Op    string          `json:"op"`
	Value any             `json:"value"`
}

// Effect is the one on a card as somebody reads it, without what its author wrote in it.
func (c *Card) Effect(ctx context.Context, request *Request) (Effect, error) {
	ctx, err := c.reading(ctx, request.Dashboard)
	if err != nil {
		return Effect{}, err
	}
	d, err := c.drawer(ctx, request)
	if err != nil {
		return Effect{}, err
	}
	if d.isTable() {
		if err := d.prepare(ctx); err != nil {
			return Effect{}, err
		}
		if err := d.describe(ctx); err != nil {
			return Effect{}, err
		}
	}
	effect := Effect{Values: d.applied.Filters}
	for _, filter := range request.Board.Filters {
		if d.applied.Filters[filter.Key] != nil {
			effect.Filters = append(effect.Filters, filter)
		}
	}
	param := func(name, label string, kind model.FieldType) {
		if _, sent := request.Sent.Params[name]; !sent || slices.ContainsFunc(effect.Chosen, func(c Condition) bool { return c.Label == label }) {
			return
		}
		if value := d.applied.Params[name]; value != nil && value != "" {
			effect.Chosen = append(effect.Chosen, Condition{Label: label, Type: kind, Value: value})
		}
	}
	for _, p := range c.Spec.Params {
		param(p.Name, cmp.Or(p.Label, p.Name), p.Type)
	}
	if d.Model != nil {
		for _, p := range d.Model.Definition().Params {
			param(p.Name, p.Name, p.Type)
		}
	}
	if d.table == nil {
		return effect, nil
	}
	for _, where := range d.table.reading.Where {
		at, err := d.table.shown(where.Field)
		if err != nil {
			return Effect{}, err
		}
		effect.Chosen = append(effect.Chosen, Condition{d.label(where.Field), d.table.columns[at].Type, where.Op, where.Value})
	}

	return effect, nil
}

// label is what a column of the table is called at its top.
func (d *drawer) label(name string) string {
	if at := slices.IndexFunc(d.table.chosen, func(c widget.Column) bool { return c.Key == name }); at >= 0 && d.table.chosen[at].Label != "" {
		return d.table.chosen[at].Label
	}
	if d.Model == nil {
		return name
	}
	if at := slices.IndexFunc(d.Spec.Query.Calculations, func(c sqlgen.Calculation) bool { return c.Name == name }); at >= 0 {
		return cmp.Or(d.Spec.Query.Calculations[at].Label, name)
	}
	if field := d.Model.Field(name); field != nil {
		return cmp.Or(field.Label, name)
	}
	if metric := d.Model.Metric(name); metric != nil {
		return cmp.Or(metric.Label, name)
	}

	return name
}
