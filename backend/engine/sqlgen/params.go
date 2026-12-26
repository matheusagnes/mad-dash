package sqlgen

import (
	"fmt"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/period"
)

// ResolveParams gives each parameter of the SQL of a model the value somebody sent, or its
// default. Nil stands for no filter, as in "where (:country is null or country = :country)".
func ResolveParams(m *Model, sent map[string]any, today time.Time) (map[string]any, error) {
	values := map[string]any{}
	for _, param := range m.definition.Params {
		v, ok := sent[param.Name]
		if !ok {
			v = param.Default
		}
		given, problem := FillParam(values, param.Name, param.Type, v, today)
		if !given && param.Required && problem == "" {
			problem = "is required"
		}
		if problem != "" {
			return nil, failure.New(failure.InvalidParams,
				fmt.Sprintf(`Param "%s" %s.`, param.Name, problem), failure.Details("param", param.Name))
		}
	}

	return values, nil
}

// FillParam puts what v means for a parameter in values, by its :names. It tells whether
// that is a filter, which for a range takes both ends, and what is wrong with it, if
// anything.
func FillParam(values map[string]any, name string, kind model.FieldType, v any, today time.Time) (given bool, problem string) {
	names := model.ParamNames(name, kind)
	written := []any{v}
	if kind == model.DateRange {
		const expected = "must be a period, or two dates as in 2026-01-01..2026-01-31"
		text, ok := v.(string)
		if !ok && v != nil {
			return false, expected
		}
		text = strings.TrimSpace(text)
		from, to, ok := period.Range(text, today)
		if !ok && text != "" {
			return false, expected
		}
		written = []any{from, to}
		for _, end := range written {
			if _, problem := paramValue(model.Date, end, today); problem != "" {
				return false, expected
			}
		}
		kind = model.Date
	}

	given = true
	for i, name := range names {
		if values[name], problem = paramValue(kind, written[i], today); problem != "" {
			return false, problem
		}
		given = given && values[name] != nil
	}

	return given, ""
}

// CheckParam says what is wrong with a value for a parameter of a type, if anything.
func CheckParam(kind model.FieldType, v any) (problem string) {
	_, problem = FillParam(map[string]any{}, "", kind, v, time.Unix(0, 0).UTC())

	return problem
}

func paramValue(kind model.FieldType, v any, today time.Time) (value any, problem string) {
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
		day, clock, ok := splitDate(period.First(strings.TrimSpace(written), today))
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
