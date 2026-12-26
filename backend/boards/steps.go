package boards

import (
	"context"
	"slices"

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

	first := *d.Card
	first.Model, first.Spec = m, &widget.Spec{Kind: widget.Model, Query: &question, Params: spec.Params, Display: spec.Display}
	d.Card = &first
	if err := d.regroup(ctx); err != nil {
		return err
	}
	question, spec.Display = *d.Spec.Query, d.Spec.Display
	question.Steps = steps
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

	return d.regroup(ctx)
}

// readBy gives the conditions on fields that decide which rows of the model the card reads,
// in all of its steps. It is not ok when one of them is about something that the model does
// not have, and so cannot be told of its rows.
func (c *Card) readBy() (filters []model.Filter, ok bool) {
	var question sqlgen.Question
	if c.Spec.Query != nil {
		question = *c.Spec.Query
	} else {
		question = c.Spec.Pivot.Before()
		question.Steps = append(slices.Clone(question.Steps), sqlgen.Question{
			Dimensions: c.Spec.Pivot.Dimensions(), Filters: c.Spec.Pivot.Filters,
		})
	}
	same := map[string]bool{} // the fields of the model that a step reads as they are
	for _, field := range c.Model.Definition().Fields {
		same[field.Name] = true
	}
	numbers := map[string]bool{} // what groups are chosen by, as with a metric of the model
	for _, metric := range c.Model.Definition().Metrics {
		numbers[metric.Name] = true
	}
	for _, step := range append([]sqlgen.Question{question}, question.Steps...) {
		for _, measure := range step.Measures {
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
			continue
		}
		next := map[string]bool{}
		for _, dimension := range step.Dimensions {
			next[dimension.Field] = same[dimension.Field] && dimension.Bucket == ""
		}
		same = next
	}

	return filters, true
}
