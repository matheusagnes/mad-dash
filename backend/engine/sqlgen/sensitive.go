package sqlgen

import (
	"slices"

	"app/engine/expr"
	"app/engine/model"
)

// IsSensitive tells whether the last decimal of a sum can make a large difference in a
// metric. What was sold and given back is worth zero in a decimal, and nearly zero in a
// float64: a division by it is empty in one and huge in the other.
func (m *Model) IsSensitive(name string) bool { return m.sensitive(&expr.Field{Name: name}) }

func (m *Model) sensitive(node expr.Node) bool {
	switch node := node.(type) {
	case *expr.Field:
		if formula := m.formulas[node.Name]; formula != nil {
			return m.sensitive(formula)
		}
	case *expr.Binary:
		switch node.Op {
		case "/":
			if !m.whole(node.Right) {
				return true
			}
		case "%", "=", "<>", "<", "<=", ">", ">=":
			if !m.whole(node) {
				return true
			}
		}
	case *expr.In:
		if !m.whole(node) {
			return true
		}
	case *expr.Call:
		if slices.Contains([]string{"ceil", "floor", "nullif", "round"}, node.Name) && !m.whole(node) {
			return true
		}
	}

	return slices.ContainsFunc(expr.Children(node), m.sensitive)
}

// whole tells whether an expression only has whole numbers, which are the same everywhere.
func (m *Model) whole(node expr.Node) bool {
	switch node := node.(type) {
	case *expr.Number:
		_, integer := node.Value.(int64)

		return integer
	case *expr.Field:
		if formula := m.formulas[node.Name]; formula != nil {
			return m.whole(formula)
		}
		metric := m.metrics[node.Name]

		return metric != nil && (metric.Agg == model.Count || metric.Agg == model.CountDistinct)
	case *expr.Binary:
		if node.Op == "/" {
			return false
		}
	}

	return !slices.ContainsFunc(expr.Children(node), func(child expr.Node) bool { return !m.whole(child) })
}
