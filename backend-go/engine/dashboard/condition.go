package dashboard

import (
	"cmp"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
)

// conditions is what a filter bound to a field adds to the question of a widget.
func (f *Filter) conditions(binding Binding, value any, w Widget, zone *time.Location) ([]model.Filter, error) {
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
	switch {
	case f.Type == DateRange && (op == "" || op == "between"):
		ends := split(value, "..")
		if len(ends) != 2 {
			return nil, failure.New(failure.InvalidParams, "A date range requires a start and end.", failure.Details("param", f.Key))
		}

		return period(binding.Field, kind, ends[0], ends[1], zone), nil
	case f.Type == Date && op == "" && kind == model.Datetime:
		return period(binding.Field, kind, value, value, zone), nil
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

// period goes from the start of the first day to the end of the last one. Either may be
// missing.
func period(field string, kind model.FieldType, from, to any, zone *time.Location) []model.Filter {
	var conditions []model.Filter
	if from != nil && from != "" {
		if kind == model.Datetime {
			from, _ = midnight(from, 0, zone)
		}
		conditions = append(conditions, model.Filter{Field: field, Op: ">=", Value: from})
	}
	if to != nil && to != "" {
		op := "<="
		if kind == model.Datetime {
			var isDay bool
			if to, isDay = midnight(to, 1, zone); isDay {
				op = "<"
			}
		}
		conditions = append(conditions, model.Filter{Field: field, Op: op, Value: to})
	}

	return conditions
}

// midnight is when the day, or one some days later, begins in the zone. What is not a day
// is left as it is, for whoever builds the query to judge.
func midnight(value any, later int, zone *time.Location) (any, bool) {
	text, _ := value.(string)
	day, err := time.ParseInLocation(time.DateOnly, text, cmp.Or(zone, time.UTC))
	if err != nil {
		return value, false
	}
	day = day.AddDate(0, 0, later)
	if _, offset := day.Zone(); offset == 0 {
		return day.Format(time.DateOnly), true
	}

	return day.UTC().Format(time.DateTime), true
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
