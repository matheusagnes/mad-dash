package widget

import (
	"slices"
	"strings"

	"app/engine/expr"
	"app/engine/model"
	"app/engine/sqlgen"
)

// Refs are the names of the fields and the metrics of the model that the spec uses, each of
// them once. The steps after the first one only read what the one before answers.
func (s *Spec) Refs() []string {
	var refs []string
	questions := s.Questions()
	if len(questions) > 0 && questions[0].Source == nil {
		refs = refsOf(questions[0])
	}
	if s.Goal != nil && !slices.Contains(refs, s.Goal.Field) {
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
			if !own[name] && !slices.Contains(refs, name) && !joins(question, name) {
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
	for _, join := range question.Joins {
		for _, pair := range join.On {
			if node, err := expr.Parse(pair.Left); err == nil {
				add(expr.Fields(node)...)
			}
		}
	}
	for _, measure := range question.Measures {
		add(measure.Field)
		for _, filter := range measure.Filter {
			add(filter.Field)
		}
		if measure.Expression != "" {
			if node, err := expr.ParseSummary(measure.Expression); err == nil {
				add(expr.Fields(node)...)
			}
		}
	}

	return refs
}

// joins tells whether a name is of a field that some join of the question brings.
func joins(question sqlgen.Question, name string) bool {
	return slices.ContainsFunc(question.Joins, func(join sqlgen.Join) bool { return strings.HasPrefix(name, join.Name+sqlgen.JoinedBy) })
}

// Segments are the names of the ones of the model that the spec filters by.
func (s *Spec) Segments() []string {
	questions := s.Questions()
	if len(questions) == 0 || questions[0].Source != nil {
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
