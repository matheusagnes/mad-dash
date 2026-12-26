package boards

import (
	"context"
	"maps"
	"slices"

	"app/engine/block"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/widget"
)

// advance goes through the steps of the question, and leaves in the card the last one and the
// model that it asks. The filters of the dashboard choose rows, so they are for the first.
func (d *drawer) advance(ctx context.Context) error {
	spec := *d.Spec
	var question sqlgen.Question
	if spec.Query != nil {
		question = *spec.Query
	} else {
		question = spec.Pivot.Before()
	}
	if !question.HasSteps() && !question.IsWritten() {
		return d.regroup(ctx)
	}
	d.own = true
	steps := question.Steps
	question.Steps = nil
	m, question, err := d.Model.Written(question)
	if err != nil {
		return err
	}
	use := func(question sqlgen.Question) {
		last := spec
		if spec.Query != nil {
			last.Query = &question
		} else {
			table := spec.Pivot.Over()
			last.Pivot = &table
		}
		card := *d.Card
		card.Model, card.Spec, d.Card = m, &last, &card
	}
	if len(steps) == 0 {
		use(question)

		return d.regroup(ctx)
	}

	written := map[string]bool{} // it may be made of a date, whatever its type
	for _, step := range d.Spec.Questions() {
		for _, column := range step.Columns {
			written[column.Name] = true
		}
	}
	source := m
	// A condition on a number of the groups leaves periods out too.
	takesPeriods := func(filter model.Filter) bool {
		field := source.Field(filter.Field)

		return field == nil || written[filter.Field] || field.Type == model.Date || field.Type == model.Datetime
	}

	first := *d.Card
	first.Model, first.Spec = m, &widget.Spec{Kind: widget.Model, Query: &question, Params: spec.Params, Display: spec.Display}
	d.Card = &first
	if err := d.regroup(ctx); err != nil {
		return err
	}
	question, spec.Display = *d.Spec.Query, d.Spec.Display
	question.Steps = steps
	before := append([]sqlgen.Question{question}, steps[:len(steps)-1]...)
	before[0].Filters = d.filters(question.Filters)
	m, question, err = sqlgen.Last(m, question, d.Source.Engine, func(_ *sqlgen.Model, filters []model.Filter) []model.Filter {
		filters = d.filters(filters)
		reached := *d.applied
		reached.Conditions, reached.Periods, d.applied = nil, nil, &reached

		return filters
	})
	if err != nil {
		return err
	}
	use(question)
	calculations := question.Calculations
	if spec.Pivot != nil {
		calculations = spec.Pivot.Calculations
	}
	if cutBefore(calculations, before, takesPeriods) {
		d.notices = append(d.notices, block.Notice{Reason: block.CutBefore})
	}

	return d.regroup(ctx)
}

// readBy gives the conditions on fields that decide which rows of the model the card reads,
// in all of its steps. It is not ok when one of them is about something that the model does
// not have, and so cannot be told of its rows.
func (c *Card) readBy() (filters []model.Filter, ok bool) {
	same := map[string]bool{} // the fields of the model that a step reads as they are
	for _, field := range c.Model.Definition().Fields {
		same[field.Name] = true
	}
	numbers := map[string]bool{} // what groups are chosen by, as with a metric of the model
	for _, metric := range c.Model.Definition().Metrics {
		numbers[metric.Name] = true
	}
	for _, step := range c.Spec.Questions() {
		// Rows that a join leaves out, or another question, are not told by any filter.
		if step.Source != nil || slices.ContainsFunc(step.Joins, func(join sqlgen.Join) bool { return join.Type != model.LeftJoin }) {
			return nil, false
		}
		// A name that the step before did not answer with is free, and may be of something else.
		for _, column := range step.Columns {
			delete(same, column.Name)
			delete(numbers, column.Name)
		}
		given := maps.Clone(numbers)
		for _, measure := range step.Measures {
			delete(same, measure.Name)
			numbers[measure.Name] = true
		}
		for _, filter := range step.Filters {
			switch {
			case filter.Segment != "" || same[filter.Field]:
				filters = append(filters, filter)
			case !numbers[filter.Field]:
				return nil, false
			}
		}
		if len(step.Dimensions)+len(step.Metrics) == 0 {
			numbers = given

			continue
		}
		fields, metrics := map[string]bool{}, map[string]bool{}
		for _, dimension := range step.Dimensions {
			if _, twice := fields[dimension.Field]; !twice { // the second one has another name
				fields[dimension.Field] = same[dimension.Field] && dimension.Bucket == ""
			}
		}
		for _, metric := range step.Metrics {
			metrics[metric] = numbers[metric]
		}
		same, numbers = fields, metrics
	}

	return filters, true
}

// cutBefore tells whether a calculation of the last step goes back in time further than the
// steps before it do. Only the filters of its own question can be moved to an earlier period.
func cutBefore(calculations []sqlgen.Calculation, steps []sqlgen.Question, takesPeriods func(model.Filter) bool) bool {
	goesBack := slices.ContainsFunc(calculations, func(c sqlgen.Calculation) bool {
		return c.Kind.Compares() || c.Kind == sqlgen.MovingAverage || c.Kind == sqlgen.RunningTotal && c.Restart != ""
	})

	return goesBack && slices.ContainsFunc(steps, func(step sqlgen.Question) bool {
		return step.Limit > 0 || slices.ContainsFunc(step.Filters, takesPeriods)
	})
}
