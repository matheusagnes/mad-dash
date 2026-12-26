package sqlgen

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/model"
)

// spread makes a metric of each summary that is written in the expression of another, such as
// the two of "sum(total) / count(*)", and a column of what it summarizes when it is not a
// field. From then on they follow the rules of any metric. A question that writes a name like
// theirs is refused, as with any name that is taken.
func (m *Model) spread(columns []model.Field, measures []model.Metric) ([]model.Field, []model.Metric, error) {
	columns, all := slices.Clone(columns), make([]model.Metric, 0, len(measures))
	made := map[string]string{} // the metric of each summary, by its text
	kind := func(name string) string {
		for _, column := range columns {
			if column.Name == name {
				return string(column.Type)
			}
		}
		if field := m.fields[name]; field != nil {
			return string(field.Type)
		}

		return ""
	}
	for _, measure := range measures {
		if measure.Expression == "" {
			all = append(all, measure)
			continue
		}
		node, err := expr.ParseSummary(measure.Expression)
		if err != nil {
			return nil, nil, about(err, measure)
		}
		summaries := expr.Aggregates(node)
		for _, summary := range summaries {
			for _, name := range expr.Fields(summary) {
				if kind(name) == "" && !slices.Contains(m.veiled, name) {
					return nil, nil, about(failure.New(failure.UnknownField, fmt.Sprintf("Unknown field '%s'.", name),
						failure.Details("field", name, "suggestion", model.Suggest(name, m.names()))), measure)
				}
			}
			text := expr.Write(summary)
			if summary.As = made[text]; summary.As != "" {
				continue
			}
			one := model.Metric{Name: fmt.Sprintf("%sm%d", hiddenPrefix, len(made)), Label: cmp.Or(measure.Label, measure.Name), Agg: aggregationOf(summary.Function), Field: model.AllRows}
			if field, ok := summary.Operand.(*expr.Field); ok {
				one.Field = field.Name
			} else if summary.Operand != nil {
				column := model.Field{Name: fmt.Sprintf("%sf%d", hiddenPrefix, len(made)), Label: cmp.Or(measure.Label, measure.Name), Type: model.Number, Expression: expr.Write(summary.Operand)}
				if given := expr.TypeOf(summary.Operand, kind); given != "" {
					column.Type = model.FieldType(given)
				}
				columns = append(columns, column)
				one.Field = column.Name
			}
			if given := kind(one.Field); given != "" && given != string(model.Number) && one.Agg != model.Count && one.Agg != model.CountDistinct {
				return nil, nil, about(expr.Refuse(summary.Operand, "needs_number",
					fmt.Sprintf("%s(…) needs numbers here.", summary.Function)), measure)
			}
			all = append(all, one)
			summary.As, made[text] = one.Name, one.Name
		}
		if len(summaries) > 0 {
			measure.Expression = expr.Write(node)
		}
		all = append(all, measure)
	}

	return columns, all, nil
}

func (m *Model) names() []string {
	names := make([]string, len(m.definition.Fields))
	for i, field := range m.definition.Fields {
		names[i] = field.Name
	}

	return names
}

const hiddenPrefix = "__md_"

// about says whose expression an error is of.
func about(err error, measure model.Metric) error {
	if refused, ok := errors.AsType[*failure.Error](err); ok {
		refused.Message = fmt.Sprintf("Metric '%s': %s", measure.Name, refused.Message)
		refused.Details.Set("metric", measure.Name)
	}

	return err
}

func aggregationOf(function string) model.Aggregation {
	if function == "count_distinct" {
		return model.CountDistinct
	}

	return model.Aggregation(function)
}
