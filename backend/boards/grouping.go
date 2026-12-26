package boards

import (
	"context"
	"slices"

	"app/engine/block"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/widget"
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
	same, isOther := *d.Card, false
	same.Spec = d.Spec.Regrouped(func(dimension sqlgen.Dimension) sqlgen.Dimension {
		if dimension.NeedsStep() {
			dimension.Step = steps[dimension.Field]
		}
		if period := d.applied.Periods[dimension.Field]; period != "" && dimension.IsCalendar() {
			isOther = isOther || dimension.Bucket != period
			dimension.Bucket = period
		}

		return dimension
	})
	d.Card = &same
	if isOther {
		d.forgetNumbers()
	}

	return nil
}

// forgetNumbers leaves out the goals, the colors and the limits that somebody wrote for
// another period: what is good for a month is too much for a week. The ones that are a metric
// were asked again, and zero is the same in every period.
func (d *drawer) forgetNumbers() {
	style := &d.Spec.Display.Style
	question := d.Spec.Query
	changes := func(name string) bool { // no name is for any of them
		if name != "" || question == nil {
			return d.growsWithTime(name)
		}

		return slices.ContainsFunc(question.Metrics, d.growsWithTime)
	}
	goals, conditions := len(style.Goals), len(style.Conditions)
	style.Goals = slices.DeleteFunc(slices.Clone(style.Goals), func(goal widget.GoalLine) bool {
		return (isSize(goal.Value) || goal.Card != "") && changes(goal.Of)
	})
	style.Conditions = slices.Clone(style.Conditions)
	for i := range style.Conditions {
		if c := &style.Conditions[i]; c.Kind != widget.RuleCondition && d.growsWithTime(c.Col) {
			c.Min, c.Max, c.Middle = atZero(c.Min), atZero(c.Max), atZero(c.Middle)
		}
	}
	style.Conditions = slices.DeleteFunc(style.Conditions, func(c widget.Condition) bool {
		value, isNumber := block.Number(c.Value)

		return c.Kind == widget.RuleCondition && d.growsWithTime(c.Col) && (c.Card != "" || isNumber && value != 0 || isSize(c.To))
	})
	if left := goals - len(style.Goals) + conditions - len(style.Conditions); left > 0 {
		d.notices = append(d.notices, block.Notice{Reason: block.OtherPeriod, Count: left})
	}
	if !changes("") {
		return
	}
	style.Min, style.Max, style.Middle, style.Target = atZero(style.Min), atZero(style.Max), atZero(style.Middle), atZero(style.Target)
	if style.Axes != nil {
		axes := *style.Axes
		axes.Min, axes.Max = atZero(axes.Min), atZero(axes.Max)
		style.Axes = &axes
	}
}

func isSize(n *float64) bool { return n != nil && *n != 0 }

func atZero(n *float64) *float64 {
	if isSize(n) {
		return nil
	}

	return n
}

// growsWithTime tells whether a number is another one for a longer period, as a sum is. An
// average, a share and a total since the beginning are not.
func (d *drawer) growsWithTime(name string) bool {
	if slices.ContainsFunc(d.Spec.Dimensions(), func(dimension sqlgen.Dimension) bool { return dimension.Field == name }) {
		return false
	}
	if d.Spec.Query != nil {
		for _, c := range d.Spec.Query.Calculations {
			if c.Name == name {
				return (c.Kind == sqlgen.Previous || c.Kind == sqlgen.Change || c.Kind == sqlgen.MovingAverage) && d.growsWithTime(c.Metric)
			}
		}
	}
	metric := d.Model.Metric(name)
	if metric == nil {
		return true // a pivot adds the numbers of a field
	}
	switch metric.Agg {
	case model.Avg, model.Median, model.Percentile, model.StdDev, model.Variance:
		return false
	}

	return metric.SemanticType != "percent"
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
