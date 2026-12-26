package sqlgen

import (
	"cmp"
	"maps"
	"slices"

	"app/engine/expr"
	"app/engine/model"
)

// For is the model as a person knows it: without the fields that read a column hidden from
// them, and without what is made of those. Asking it for one of them gives the same error
// as asking for a name that never existed.
func (m *Model) For(rows *RowScope) *Model {
	hidden := m.Hidden(rows)
	if len(hidden) == 0 {
		return m
	}
	known := *m
	known.definition.Fields = slices.DeleteFunc(slices.Clone(m.definition.Fields), func(f model.Field) bool { return slices.Contains(hidden, f.Name) })
	known.definition.Metrics = slices.DeleteFunc(slices.Clone(m.definition.Metrics), func(f model.Metric) bool { return slices.Contains(hidden, f.Name) })
	if segments := m.HiddenSegments(rows); segments != nil {
		hides := func(name string) bool { return slices.Contains(segments, name) }
		known.definition.Segments = slices.DeleteFunc(slices.Clone(m.definition.Segments), func(s model.Segment) bool { return hides(s.Name) })
		known.segments = maps.Clone(m.segments)
		maps.DeleteFunc(known.segments, func(name string, _ *model.Segment) bool { return hides(name) })
	}
	known.fields, known.nodes = maps.Clone(m.fields), maps.Clone(m.nodes)
	known.metrics, known.formulas = maps.Clone(m.metrics), maps.Clone(m.formulas)
	for _, name := range hidden {
		delete(known.fields, name)
		delete(known.nodes, name)
		delete(known.metrics, name)
		delete(known.formulas, name)
	}

	return &known
}

// Under is For, but asking for what is hidden says that a permission is missing. It is for
// a question that somebody else wrote and saved: whoever reads it did not choose the names.
func (m *Model) Under(rows *RowScope) *Model {
	known := m.For(rows)
	if known != m {
		known.veiled, known.veiledSegments = m.Hidden(rows), m.HiddenSegments(rows)
	}

	return known
}

// Closed is the refusal of a model whose main table a person cannot read. It comes before
// any name of the question is looked at, which could tell what the model has.
func (m *Model) Closed(rows *RowScope) error {
	base := m.tables[m.primary]
	if base == nil || rows.Visible(base.Schema, base.Name) {
		return nil
	}

	return errNoTable()
}

// Hidden are the names of the fields and metrics that read a column hidden from a person.
func (m *Model) Hidden(rows *RowScope) []string {
	if rows.every {
		return nil
	}
	known := map[string]bool{}
	var hides func(name string) bool
	hides = func(name string) bool {
		if hidden, ok := known[name]; ok {
			return hidden
		}
		known[name] = false // a definition was checked, so nothing leads back to itself
		known[name] = m.hides(rows, name, hides)

		return known[name]
	}
	var hidden []string
	for _, name := range append(m.fieldNames(), m.metricNames()...) {
		if hides(name) {
			hidden = append(hidden, name)
		}
	}

	return hidden
}

// HiddenSegments are the names of the segments with a condition on a hidden field. They are
// not in Hidden: a segment and a field may have the same name.
func (m *Model) HiddenSegments(rows *RowScope) []string {
	if len(m.segments) == 0 {
		return nil
	}
	fields := m.Hidden(rows)
	var hidden []string
	for _, segment := range m.definition.Segments {
		if slices.ContainsFunc(segment.Filter, func(f model.Filter) bool { return slices.Contains(fields, f.Field) }) {
			hidden = append(hidden, segment.Name)
		}
	}

	return hidden
}

// Conceals tells whether anything in the definition is not for a person, even what is only
// used to put the tables together. They cannot be shown the whole of it, nor change it.
func (m *Model) Conceals(rows *RowScope) bool {
	if rows.every {
		return false
	}
	hides := func(alias, column string) bool {
		table := m.tables[cmp.Or(alias, baseAlias)]

		return table == nil || rows.Hides(table.Schema, table.Name, column)
	}
	for _, table := range m.definition.Tables {
		if !rows.Visible(table.Schema, table.Name) || slices.ContainsFunc(table.Key, func(column string) bool { return hides(table.Alias, column) }) {
			return true
		}
	}
	for _, join := range m.definition.Joins {
		for _, pair := range join.On {
			if hides(join.Left, pair.Left) || hides(join.Right, pair.Right) {
				return true
			}
		}
	}

	return len(m.Hidden(rows)) > 0
}

func (m *Model) hides(rows *RowScope, name string, uses func(string) bool) bool {
	if field := m.fields[name]; field != nil {
		if node := m.nodes[name]; node != nil {
			return slices.ContainsFunc(expr.Fields(node), uses)
		}
		table := m.tables[field.Table]

		return table != nil && rows.Hides(table.Schema, table.Name, field.Column)
	}
	metric := m.metrics[name]
	if metric == nil {
		return false
	}
	if node := m.formulas[name]; node != nil {
		return slices.ContainsFunc(expr.Fields(node), uses)
	}

	return metric.Field != "" && uses(metric.Field) ||
		slices.ContainsFunc(metric.Filter, func(f model.Filter) bool { return uses(f.Field) })
}

// Shows tells whether a person may know of a table, written as name or schema.name.
func (s *RowScope) Shows(table string) bool { return s.Visible(split(table)) }

// ShowsColumn tells the same of one of its columns.
func (s *RowScope) ShowsColumn(table, column string) bool {
	schema, name := split(table)

	return !s.Hides(schema, name, column)
}
