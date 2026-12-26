package sqlgen

import (
	"fmt"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/period"
)

// ResolveParams gives each parameter of the SQL of a model the value somebody sent, or its
// default. Nil stands for no filter, as in "where (:country is null or country = :country)".
func ResolveParams(m *Model, sent map[string]any, today period.Day) (map[string]any, error) {
	values := map[string]any{}
	for _, param := range m.definition.Params {
		v, ok := sent[param.Name]
		if !ok {
			v = param.Default
		}
		given, problem := FillParam(values, param, v, today)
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
func FillParam(values map[string]any, param model.Param, v any, today period.Day) (given bool, problem string) {
	switch {
	case param.Column != "":
		condition, problem := conditionOn(param, v, today)
		values[param.Name] = condition

		return condition.given(), problem
	case param.Multiple:
		list, problem := paramList(param.Type, v, today)
		if list == nil {
			values[param.Name] = nil

			return false, problem
		}
		values[param.Name] = list

		return true, ""
	}
	written := []any{v}
	kind := param.Type
	if kind == model.DateRange {
		from, to, problem := paramRange(v, today)
		if problem != "" {
			return false, problem
		}
		written, kind = []any{from, to}, model.Date
	}

	given = true
	for i, name := range param.Names() {
		if values[name], problem = paramValue(kind, written[i], today); problem != "" {
			return false, problem
		}
		given = given && values[name] != nil
	}

	return given, ""
}

// Defaults reads how the parameters of some SQL are declared, and gives them the values that
// they have when nobody sends one.
func Defaults(declared any, today period.Day) (map[string]any, error) {
	values := map[string]any{}
	for _, entry := range ordered.Entries(declared) {
		object, _ := entry.(*ordered.Map)
		if object == nil || object.Len() == 0 {
			continue
		}
		param, err := model.ParseParam(object)
		if err != nil {
			return nil, err
		}
		if _, problem := FillParam(values, param, param.Default, today); problem != "" {
			return nil, failure.New(failure.InvalidParams, fmt.Sprintf(`Param "%s" %s.`, param.Name, problem), failure.Details("param", param.Name))
		}
	}

	return values, nil
}

// CheckParam says what is wrong with a value for a parameter, if anything.
func CheckParam(param model.Param, v any) (problem string) {
	_, problem = FillParam(map[string]any{}, param, v, period.Day{Time: time.Unix(0, 0).UTC()})

	return problem
}

func paramRange(v any, today period.Day) (from, to any, problem string) {
	const expected = "must be a period, or two dates as in 2026-01-01..2026-01-31"
	text, ok := v.(string)
	if !ok && v != nil {
		return nil, nil, expected
	}
	text = strings.TrimSpace(text)
	first, last, ok := period.Range(text, today)
	if !ok && text != "" {
		return nil, nil, expected
	}
	if from, problem = paramValue(model.Date, first, today); problem != "" {
		return nil, nil, expected
	}
	if to, problem = paramValue(model.Date, last, today); problem != "" {
		return nil, nil, expected
	}

	return from, to, ""
}

// paramList is nil when there is no value in it. A text is one value, whatever it has inside.
func paramList(kind model.FieldType, v any, today period.Day) (list []any, problem string) {
	written, isList := v.([]any)
	if !isList {
		written = []any{v}
	}
	if len(written) > maxListValues {
		return nil, fmt.Sprintf("takes at most %d values", maxListValues)
	}
	for _, one := range written {
		value, problem := paramValue(kind, one, today)
		if problem != "" {
			return nil, problem
		}
		if value != nil {
			list = append(list, value)
		}
	}

	return list, ""
}

func paramValue(kind model.FieldType, v any, today period.Day) (value any, problem string) {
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
