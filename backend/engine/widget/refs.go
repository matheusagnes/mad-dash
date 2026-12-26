package widget

import (
	"maps"
	"regexp"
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
	if s.Goal != nil && s.Goal.Field != "" && !slices.Contains(refs, s.Goal.Field) {
		refs = append(refs, s.Goal.Field)
	}
	for _, dimension := range s.opened() {
		if !slices.Contains(refs, dimension.Field) {
			refs = append(refs, dimension.Field)
		}
	}

	return refs
}

// RefsTo are the names of a source that the spec uses, whether it reads it in place of a model or
// joins it.
func (s *Spec) RefsTo(source sqlgen.Source) []string {
	var refs []string
	add := func(name string) {
		if !slices.Contains(refs, name) {
			refs = append(refs, name)
		}
	}
	for _, question := range s.Questions() {
		if question.Source != nil && *question.Source == source {
			for _, name := range refsOf(question) {
				add(name)
			}
		}
		for _, join := range question.Joins {
			if join.Source != source {
				continue
			}
			for _, name := range namesOf(question) {
				if field, ok := strings.CutPrefix(name, join.Name+sqlgen.JoinedBy); ok {
					add(field)
				}
			}
			for _, pair := range join.On {
				if node, err := expr.Parse(pair.Right); err == nil {
					for _, field := range expr.Fields(node) {
						add(field)
					}
				}
			}
		}
	}

	return refs
}

func refsOf(question sqlgen.Question) []string {
	return slices.DeleteFunc(namesOf(question), func(name string) bool { return joins(question, name) })
}

// namesOf are the names that a question uses and does not make, of its model and of its joins.
func namesOf(question sqlgen.Question) []string {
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

// opened are the fields that a click on a number leads to.
func (s *Spec) opened() []sqlgen.Dimension {
	var groups []sqlgen.Dimension
	if s.Display.Drill != nil {
		groups = append(groups, s.Display.Drill.Levels...)
	}
	if points := s.Display.Points; points != nil {
		groups = append(groups, points.By...)
		for _, name := range points.Records {
			groups = append(groups, sqlgen.Dimension{Field: name})
		}
	}

	return groups
}

// Columns are the names of what a question to a model gives back.
func (s *Spec) Columns() []string {
	questions := s.Questions()
	if len(questions) == 0 {
		return nil
	}
	last := questions[len(questions)-1]
	names := slices.Clone(last.Metrics)
	for _, dimension := range last.Dimensions {
		names = append(names, dimension.Field)
	}
	for _, calculation := range last.Calculations {
		names = append(names, calculation.Name)
	}

	return names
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

// About leaves only what is said of some columns, besides what is said of all the card.
func (s Style) About(columns []string) Style {
	isOther := func(name string) bool { return name != "" && !slices.Contains(columns, name) }
	s.Labels, s.Formats = only(s.Labels, isOther), only(s.Formats, isOther)
	s.ComboRoles, s.Align = only(s.ComboRoles, isOther), only(s.Align, isOther)
	s.Conditions = slices.DeleteFunc(slices.Clone(s.Conditions), func(c Condition) bool { return isOther(c.Col) || isOther(c.ValueCol) })
	s.Goals = slices.DeleteFunc(slices.Clone(s.Goals), func(g GoalLine) bool { return isOther(g.Col) || isOther(g.Of) })
	if slices.ContainsFunc(s.Zones, func(z Zone) bool { return isOther(z.Col) }) {
		s.Zones = nil // the next band would begin where this one did
	}
	s.Totals = slices.DeleteFunc(slices.Clone(s.Totals), isOther)
	s.Grid = s.Grid.Of(columns)
	s.Tooltip = slices.DeleteFunc(slices.Clone(s.Tooltip), isOther)
	if slices.ContainsFunc(TemplateColumns(s.Template), isOther) {
		s.Template = ""
	}
	if isOther(s.GroupBy) {
		s.GroupBy = ""
	}

	return s
}

var mark = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// Place is the mark of a template for the place of the row, from 1.
const Place = "#"

// TemplateColumns are the columns that a template has marks for, each one once.
func TemplateColumns(template string) []string {
	var names []string
	for _, found := range mark.FindAllStringSubmatch(template, -1) {
		if name := found[1]; name != Place && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}

	return names
}

func only[V any](of map[string]V, isOther func(name string) bool) map[string]V {
	left := maps.Clone(of)
	maps.DeleteFunc(left, func(name string, _ V) bool { return isOther(name) })

	return left
}
