package widget

import (
	"slices"

	"app/engine/expr"
	"app/engine/model"
	"app/engine/sqlgen"
)

// Refs are the names of the fields and the metrics of the model that the spec uses, each of
// them once. The steps after the first one only read what the one before answers.
func (s *Spec) Refs() []string {
	var refs []string
	questions := s.Questions()
	if len(questions) > 0 {
		refs = refsOf(questions[0])
	}
	if s.Goal != nil && s.Goal.Field != "" && !slices.Contains(refs, s.Goal.Field) {
		refs = append(refs, s.Goal.Field)
	}

	return refs
}

func refsOf(question sqlgen.Question) []string {
	var refs []string
	own := map[string]bool{"": true, model.AllRows: true} // what the question itself makes, and no name
	for _, column := range question.Columns {
		own[column.Name] = true
	}
	for _, measure := range question.Measures {
		own[measure.Name] = true
	}
	add := func(names ...string) {
		for _, name := range names {
			if !own[name] && !slices.Contains(refs, name) {
				refs = append(refs, name)
			}
		}
	}
	for _, dimension := range question.Dimensions {
		add(dimension.Field)
	}
	add(question.Metrics...)
	for _, calculation := range question.Calculations {
		add(calculation.Metric, calculation.Date)
	}
	for _, calculation := range question.Calculations {
		own[calculation.Name] = true
	}
	for _, filter := range question.Filters {
		add(filter.Field)
	}
	for _, order := range question.OrderBy {
		add(order.Ref)
	}
	for _, column := range question.Columns {
		if node, err := expr.Parse(column.Expression); err == nil { // or it was never saved
			add(expr.Fields(node)...)
		}
	}
	for _, measure := range question.Measures {
		add(measure.Field)
		for _, filter := range measure.Filter {
			add(filter.Field)
		}
		if measure.Expression != "" {
			if node, err := expr.ParseMetric(measure.Expression); err == nil {
				add(expr.Fields(node)...)
			}
		}
	}

	return refs
}

// Segments are the names of the ones of the model that the spec filters by.
func (s *Spec) Segments() []string {
	questions := s.Questions()
	if len(questions) == 0 {
		return nil
	}
	filters := slices.Clone(questions[0].Filters)
	for _, measure := range questions[0].Measures {
		filters = append(filters, measure.Filter...)
	}
	var names []string
	for _, filter := range filters {
		if filter.Segment != "" && !slices.Contains(names, filter.Segment) {
			names = append(names, filter.Segment)
		}
	}

	return names
}
