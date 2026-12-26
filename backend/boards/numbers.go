package boards

import (
	"context"

	"app/engine/block"
	"app/engine/dashboard"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/widget"
	"app/models"
)

// Figure is what a metric is, and how it is written.
type Figure struct {
	Value  *float64 // nil when nobody knows, as the average of no rows
	Format *model.Format
	Adds   bool
}

// Numbers reads metrics of a model, of the rows that the member may see. The ones that they may not
// know of are left out. All are, when a condition is about a field that is hidden from them.
func Numbers(ctx context.Context, dataset *models.Dataset, source *models.DataSource, metrics []string, filters []model.Filter) (map[string]Figure, error) {
	m, err := openFor(ctx, dataset, source)
	if err != nil {
		return nil, err
	}
	numbers, asked := map[string]Figure{}, []string{}
	for _, name := range metrics {
		if m.Metric(name) != nil {
			asked = append(asked, name)
		}
	}
	for _, filter := range filters {
		if m.Field(filter.Field) == nil {
			return numbers, nil
		}
	}
	if len(asked) == 0 {
		return numbers, nil
	}
	card := &Card{Widget: &models.Widget{}, Kind: widget.Model, Dataset: dataset, Model: m, Source: source, Spec: &widget.Spec{
		Kind: widget.Model, Query: &sqlgen.Question{Metrics: asked, Filters: filters}, Display: widget.Display{Type: widget.KPIs},
	}}
	d, err := card.drawer(ctx, &Request{Origin: "render", Access: dashboard.Access{Studio: true}})
	if err != nil {
		return nil, err
	}
	question, err := d.question()
	if err != nil {
		return nil, err
	}
	answer, err := d.askModel(ctx, question, nil)
	if err != nil {
		return nil, err
	}
	for i, name := range asked {
		metric := m.Metric(name)
		number := Figure{Format: metric.Format(m.Field(metric.Field)), Adds: metric.Adds()}
		if len(answer.Rows) > 0 && len(answer.Rows[0]) > i {
			if value, ok := block.Number(answer.Rows[0][i]); ok {
				number.Value = &value
			}
		}
		if number.Value == nil && metric.Adds() {
			number.Value = new(0.0) // a sum of no rows
		}
		numbers[name] = number
	}

	return numbers, nil
}
