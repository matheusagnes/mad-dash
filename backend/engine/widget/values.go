package widget

import (
	"fmt"
	"slices"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/period"
	"app/engine/sqlgen"
)

// Values gives each parameter of the widget the value somebody sent, or its default. Nil
// stands for no filter.
func (s *Spec) Values(sent map[string]any, today period.Day) (map[string]any, error) {
	values := map[string]any{}
	for i := range s.Params {
		param := &s.Params[i]
		given, ok := sent[param.Name]
		if !ok {
			given = param.Default
		}
		if param.Type == ByTable {
			name, _ := given.(string)
			if name == "" {
				name, _ = param.Default.(string)
			}
			if !slices.Contains(param.Options, any(name)) {
				return nil, failure.New(failure.InvalidParams,
					fmt.Sprintf(`Param "%s" is not one of the allowed options.`, param.Name), failure.Details("param", param.Name))
			}
			values[param.Name] = sqlgen.Table(name)

			continue
		}
		filled, problem := sqlgen.FillParam(values, param.InSQL(), given, today)
		switch {
		case problem != "":
		case !filled && param.Required:
			problem = "is required"
		case param.Kind == "select" && !param.offers(values[param.Name]) && !param.offers(given):
			problem = "is not one of the allowed options"
		}
		if problem != "" {
			return nil, failure.New(failure.InvalidParams,
				fmt.Sprintf(`Param "%s" %s.`, param.Name, problem), failure.Details("param", param.Name))
		}
	}

	return values, nil
}

// With completes the filters of the steps of a question with values.
func With(values map[string]any) sqlgen.Fill {
	return func(_ *sqlgen.Model, filters []model.Filter) []model.Filter { return Filled(filters, values) }
}

// Filled gives the filters that wait for a parameter its value. One without a value is
// left out.
func Filled(filters []model.Filter, values map[string]any) []model.Filter {
	var filled []model.Filter
	for _, filter := range filters {
		if filter.Param != "" && filter.Op != "is_null" && filter.Op != "is_not_null" {
			value := values[filter.Param]
			if value == nil {
				continue
			}
			_, isList := value.([]any)
			switch {
			case isList && filter.Op == "=":
				filter.Op = "in"
			case isList && filter.Op == "!=":
				filter.Op = "not_in"
			case !isList && (filter.Op == "in" || filter.Op == "not_in"):
				value = []any{value}
			}
			filter.Value = value
		}
		filter.Param = ""
		filled = append(filled, filter)
	}

	return filled
}
