package widget

import (
	"fmt"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/sqlgen"
)

// Values gives each parameter of the widget the value somebody sent, or its default. Nil
// stands for no filter.
func (s *Spec) Values(sent map[string]any) (map[string]any, error) {
	values := map[string]any{}
	for i := range s.Params {
		param := &s.Params[i]
		given, ok := sent[param.Name]
		if !ok {
			given = param.Default
		}
		value, problem := sqlgen.ParamValue(param.Type, given)
		switch {
		case problem != "":
		case value == nil && param.Required:
			problem = "is required"
		case param.Kind == "select" && !param.offers(value):
			problem = "is not one of the allowed options"
		}
		if problem != "" {
			return nil, failure.New(failure.InvalidParams,
				fmt.Sprintf(`Param "%s" %s.`, param.Name, problem), failure.Details("param", param.Name))
		}
		values[param.Name] = value
	}

	return values, nil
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
			if filter.Op == "in" || filter.Op == "not_in" {
				value = []any{value}
			}
			filter.Value = value
		}
		filter.Param = ""
		filled = append(filled, filter)
	}

	return filled
}
