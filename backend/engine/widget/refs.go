package widget

import (
	"maps"
	"slices"

	"app/engine/model"
	"app/engine/sqlgen"
)

// Refs are the names of the fields and the metrics of the model that the spec uses, each of
// them once.
func (s *Spec) Refs() []string {
	var refs []string
	seen := map[string]bool{}
	add := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			refs = append(refs, name)
		}
	}
	made := map[string]bool{} // by the question itself
	if s.Query != nil {
		for _, dimension := range s.Query.Dimensions {
			add(dimension.Field)
		}
		for _, metric := range s.Query.Metrics {
			add(metric)
		}
		for _, calculation := range s.Query.Calculations {
			add(calculation.Metric)
			add(calculation.Date)
			made[calculation.Name] = true
		}
		for _, filter := range s.Query.Filters {
			add(filter.Field)
		}
		for _, order := range s.Query.OrderBy {
			if !made[order.Ref] {
				add(order.Ref)
			}
		}
	}
	if s.Goal != nil {
		add(s.Goal.Field)
	}
	if drill := s.Display.Drill; drill != nil {
		for _, level := range drill.Levels {
			add(level.Field)
		}
	}
	if points := s.Display.Points; points != nil {
		for _, dimension := range points.By {
			add(dimension.Field)
		}
		for _, name := range points.Records {
			add(name)
		}
	}
	if s.Pivot != nil {
		for _, dimension := range s.Pivot.Rows {
			add(dimension.Field)
		}
		for _, dimension := range s.Pivot.Columns {
			add(dimension.Field)
		}
		for _, value := range s.Pivot.Values {
			add(value.Metric)
		}
		for _, calculation := range s.Pivot.Calculations {
			add(calculation.Metric)
			add(calculation.Date)
		}
		for _, filter := range s.Pivot.Filters {
			add(filter.Field)
		}
	}

	return refs
}

// Columns are the names of what a question to a model gives back.
func (s *Spec) Columns() []string {
	var dimensions []sqlgen.Dimension
	var names []string
	var calculations []sqlgen.Calculation
	if s.Query != nil {
		dimensions, names, calculations = s.Query.Dimensions, slices.Clone(s.Query.Metrics), s.Query.Calculations
	}
	if s.Pivot != nil {
		dimensions, calculations = slices.Concat(s.Pivot.Rows, s.Pivot.Columns), s.Pivot.Calculations
		for _, value := range s.Pivot.Values {
			names = append(names, value.Metric)
		}
	}
	for _, dimension := range dimensions {
		names = append(names, dimension.Field)
	}
	for _, calculation := range calculations {
		names = append(names, calculation.Name)
	}

	return names
}

// Segments are the names of the ones of the model that the spec filters by.
func (s *Spec) Segments() []string {
	var filters []model.Filter
	if s.Query != nil {
		filters = s.Query.Filters
	}
	if s.Pivot != nil {
		filters = s.Pivot.Filters
	}
	var names []string
	for _, filter := range filters {
		if filter.Segment != "" && !slices.Contains(names, filter.Segment) {
			names = append(names, filter.Segment)
		}
	}

	return names
}

// About leaves only what is said of some columns, besides what is said of all the card.
func (s Style) About(columns []string) Style {
	isOther := func(name string) bool { return name != "" && !slices.Contains(columns, name) }
	s.Labels, s.Formats = only(s.Labels, isOther), only(s.Formats, isOther)
	s.ComboRoles, s.Align = only(s.ComboRoles, isOther), only(s.Align, isOther)
	s.Conditions = slices.DeleteFunc(slices.Clone(s.Conditions), func(c Condition) bool { return isOther(c.Col) || isOther(c.ValueCol) })
	s.Goals = slices.DeleteFunc(slices.Clone(s.Goals), func(g GoalLine) bool { return isOther(g.Col) || isOther(g.Of) })
	s.Totals = slices.DeleteFunc(slices.Clone(s.Totals), isOther)
	if isOther(s.GroupBy) {
		s.GroupBy = ""
	}

	return s
}

func only[V any](of map[string]V, isOther func(name string) bool) map[string]V {
	left := maps.Clone(of)
	maps.DeleteFunc(left, func(name string, _ V) bool { return isOther(name) })

	return left
}
