package boards

import (
	"context"
	"slices"

	"app/engine/block"
	"app/engine/model"
	"app/engine/sqlgen"
)

// regroup changes the groups of the card to the periods that the reader chose, and gives
// the ranges without a width one that fits the numbers they are about to see.
func (d *drawer) regroup(ctx context.Context) error {
	dimensions := d.Spec.Dimensions()
	if len(d.applied.Periods) == 0 && !slices.ContainsFunc(dimensions, sqlgen.Dimension.NeedsStep) {
		return nil
	}
	steps := map[string]float64{}
	for _, dimension := range dimensions {
		if !dimension.NeedsStep() {
			continue
		}
		low, high, err := d.extent(ctx, dimension.Field)
		if err != nil {
			return err
		}
		steps[dimension.Field] = sqlgen.StepFor(low, high)
	}
	same := *d.Card
	same.Spec = d.Spec.Regrouped(func(dimension sqlgen.Dimension) sqlgen.Dimension {
		if dimension.NeedsStep() {
			dimension.Step = steps[dimension.Field]
		}
		if period := d.applied.Periods[dimension.Field]; period != "" && dimension.IsCalendar() {
			dimension.Bucket = period
		}

		return dimension
	})
	d.Card = &same

	return nil
}

// extent reads the lowest and the highest number of a field among the rows of the card.
func (d *drawer) extent(ctx context.Context, field string) (low, high float64, err error) {
	if d.Model.Field(field) == nil {
		return 0, 0, nil // the question says it better
	}
	extremes := []model.Metric{
		{Name: "md_lowest", Label: "lowest", Agg: model.Min, Field: field}, {Name: "md_highest", Label: "highest", Agg: model.Max, Field: field},
	}
	reads, err := d.Model.With(extremes...)
	if err != nil {
		return 0, 0, err
	}
	question := sqlgen.Question{Metrics: []string{extremes[0].Name, extremes[1].Name}, Filters: d.filters(d.rowFilters())}

	answer, err := d.read(ctx, 1, nil, func(options sqlgen.Options) (*asked, error) {
		query, err := sqlgen.Build(reads, question, d.Source.Engine, options)

		return &asked{query, question, extremes}, err
	})
	if err != nil || len(answer.Rows) == 0 {
		return 0, 0, err
	}
	low, _ = block.Number(answer.Rows[0][0])
	high, _ = block.Number(answer.Rows[0][1])

	return low, high, nil
}

// rowFilters are the ones of the question of a card that choose rows, and not groups.
func (c *Card) rowFilters() []model.Filter {
	var filters []model.Filter
	if c.Spec.Query != nil {
		filters = c.Spec.Query.Filters
	} else {
		filters = c.Spec.Pivot.Filters
	}

	return slices.DeleteFunc(slices.Clone(filters), func(f model.Filter) bool { return c.Model.Metric(f.Field) != nil })
}
