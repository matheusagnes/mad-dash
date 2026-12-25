package dashboard

import (
	"cmp"
	"strings"

	"app/engine/failure"
	"app/engine/model"
)

// conditions is what a filter bound to a field adds to the question of a widget.
func (f *Filter) conditions(binding Binding, value any, w Widget) ([]model.Filter, error) {
	if f.blank(value) {
		return nil, nil
	}
	if w.Model == nil {
		return nil, failure.New(failure.InvalidWidget, "Field bindings require a dataset-backed widget.", failure.Details("param", f.Key))
	}
	var kind model.FieldType
	if field := w.Model.Field(binding.Field); field != nil {
		kind = field.Type
	}

	op := binding.Op
	if f.Type == DateRange && (op == "" || op == "between") {
		ends := split(value, "..")
		if len(ends) != 2 {
			return nil, failure.New(failure.InvalidParams, "A date range requires a start and end.", failure.Details("param", f.Key))
		}

		return period(binding.Field, ends[0], ends[1]), nil
	}

	_, isList := value.([]any)
	if op == "" && (f.Multiple || isList) {
		op = "in"
	}
	switch op {
	case "in", "not_in":
		value = split(value, ",")
	case "between":
		separator := ","
		if text, ok := value.(string); ok && strings.Contains(text, "..") {
			separator = ".."
		}
		value = split(value, separator)
	}
	if kind == model.Boolean {
		value = truth(value)
	}

	return []model.Filter{{Field: binding.Field, Op: cmp.Or(op, "="), Value: value}}, nil
}

// period goes from the first day to the last one, which is part of it. Either may be
// missing. The query knows in which zone a day begins.
func period(field string, from, to any) []model.Filter {
	var conditions []model.Filter
	if from != nil && from != "" {
		conditions = append(conditions, model.Filter{Field: field, Op: ">=", Value: from})
	}
	if to != nil && to != "" {
		conditions = append(conditions, model.Filter{Field: field, Op: "<=", Value: to})
	}

	return conditions
}

func split(value any, separator string) []any {
	text, ok := value.(string)
	if !ok {
		if values, ok := value.([]any); ok {
			return values
		}

		return []any{value}
	}
	var values []any
	for part := range strings.SplitSeq(text, separator) {
		values = append(values, part)
	}

	return values
}

// truth reads the 1 and 0 that the studio sends as texts.
func truth(value any) any {
	if values, ok := value.([]any); ok {
		out := make([]any, len(values))
		for i, value := range values {
			out[i] = truth(value)
		}

		return out
	}
	switch value {
	case "1", "true":
		return true
	case "0", "false":
		return false
	}

	return value
}
