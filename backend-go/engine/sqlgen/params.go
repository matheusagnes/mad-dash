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
		value, err := paramValue(param, v)
		if err != nil {
			return nil, err
		}
		if value == nil && param.Required {
			return nil, invalidParam(param.Name, "is required")
		}
		values[param.Name] = value
	}

	return values, nil
}

func paramValue(param model.Param, v any) (any, error) {
	if v == nil || v == "" {
		return nil, nil
	}

	switch param.Type {
	case model.Number:
		if n, ok := toNumber(v); ok {
			return n, nil
		}

		return nil, invalidParam(param.Name, "must be a number")
	case model.Date:
		written, _ := v.(string)
		day, clock, ok := splitDate(strings.TrimSpace(written))
		if _, err := time.Parse(time.DateOnly, day); !ok || err != nil {
			return nil, invalidParam(param.Name, "must be an ISO date (YYYY-MM-DD)")
		}

		return strings.TrimSpace(day + " " + clock), nil
	}

	switch v {
	case true:
		return "1", nil
	case false:
		return "0", nil
	}
	if s, ok := toText(v); ok {
		return s, nil
	}

	return nil, invalidParam(param.Name, "must be a scalar value")
}

func invalidParam(name, problem string) error {
	return failure.New(failure.InvalidParams, fmt.Sprintf(`Param "%s" %s.`, name, problem), failure.Details("param", name))
}
