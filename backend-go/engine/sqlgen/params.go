package sqlgen

import (
	"fmt"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
)

// ResolveParams gives each parameter of the SQL of a model the value somebody sent, or its
// default. Nil stands for no filter, as in "where (:country is null or country = :country)".
func ResolveParams(m *Model, sent map[string]any) (map[string]any, error) {
	values := map[string]any{}
	for _, param := range m.definition.Params {
		v, ok := sent[param.Name]
		if !ok {
			v = param.Default
		}
		value, problem := ParamValue(param.Type, v)
		if value == nil && param.Required && problem == "" {
			problem = "is required"
		}
		if problem != "" {
			return nil, failure.New(failure.InvalidParams,
				fmt.Sprintf(`Param "%s" %s.`, param.Name, problem), failure.Details("param", param.Name))
		}
		values[param.Name] = value
	}

	return values, nil
}

// ParamValue is what a value means for a parameter of a type, nil for no filter. It also
// says what is wrong with it, if anything.
func ParamValue(kind model.FieldType, v any) (value any, problem string) {
	if v == nil || v == "" {
		return nil, ""
	}

	switch kind {
	case model.Number:
		if n, ok := toNumber(v); ok {
			return n, ""
		}

		return nil, "must be a number"
	case model.Date:
		written, _ := v.(string)
		day, clock, ok := splitDate(strings.TrimSpace(written))
		if _, err := time.Parse(time.DateOnly, day); !ok || err != nil {
			return nil, "must be an ISO date (YYYY-MM-DD)"
		}

		return strings.TrimSpace(day + " " + clock), ""
	}

	switch v {
	case true:
		return "1", ""
	case false:
		return "0", ""
	}
	if s, ok := toText(v); ok {
		return s, ""
	}

	return nil, "must be a scalar value"
}
