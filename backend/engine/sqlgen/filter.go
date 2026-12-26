package sqlgen

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
)

const (
	maxListValues = 200
	maxTextBytes  = 512
)

var comparisons = map[string]string{"=": "=", "!=": "<>", ">": ">", ">=": ">=", "<": "<", "<=": "<="}

// where writes a condition on a field.
func (w *writer) where(filter model.Filter) (operand, error) {
	if filter.Segment != "" {
		if slices.Contains(w.model.veiledSegments, filter.Segment) {
			return operand{}, ErrHidden
		}

		return operand{}, failure.New(failure.UnknownField, fmt.Sprintf("Unknown segment '%s'.", filter.Segment),
			failure.Details("segment", filter.Segment, "suggestion", model.Suggest(filter.Segment, slices.Collect(maps.Keys(w.model.segments)))))
	}
	field := w.model.fields[filter.Field]
	if field == nil {
		return operand{}, w.unknownField("Filter references unknown field '%s'.", filter.Field, w.model.fieldNames())
	}
	if !slices.Contains(model.FilterOps, filter.Op) {
		return operand{}, refuse(filter.Field, "Unknown filter op '%s'.", filter.Op)
	}
	out, err := w.field(filter.Field)
	if err != nil {
		return operand{}, err
	}
	kind := field.Type
	if filter.Bucket != "" {
		var column Column
		if out.fragment, column, err = w.bucket(out.fragment, field, Dimension{Field: filter.Field, Bucket: filter.Bucket}); err != nil {
			return operand{}, err
		}
		kind = column.Type
	}
	if w.model.isLocal(filter.Field) {
		if filter, err = w.options.Dated(filter); err != nil {
			return operand{}, err
		}
		local := *w
		local.options.Timezone = ""
		w = &local
	}
	out.fragment, err = w.compare(out.fragment, kind, filter)

	return out, err
}

// conditions writes the filters on fields that must all hold, and notes the tables they read.
func (w *writer) conditions(filters []model.Filter, used *operand) ([]fragment, error) {
	var all []fragment
	for _, filter := range w.model.Conditions(filters) {
		where, err := w.where(filter)
		if err != nil {
			return nil, err
		}
		all = append(all, where.fragment)
		used.reads(where.tables...)
	}

	return all, nil
}

// having writes a condition on the result of a metric.
func (w *writer) having(aggregated fragment, filter model.Filter) (fragment, error) {
	if !slices.Contains(model.MetricOps, filter.Op) {
		return fragment{}, failure.New(failure.Invalid,
			fmt.Sprintf("Op '%s' cannot apply to metric '%s' (numeric ops only).", filter.Op, filter.Field),
			failure.Details("metric", filter.Field))
	}

	return w.compare(aggregated, model.Number, filter)
}

func (w *writer) compare(left fragment, kind model.FieldType, filter model.Filter) (fragment, error) {
	ref, op := filter.Field, filter.Op
	mark := func(v any) (fragment, error) {
		v, err := checkValue(v, kind, ref)
		if err == nil && kind == model.Date {
			return w.dated(value(v)), nil
		}
		if err != nil || (kind != model.Number && kind != model.Boolean) {
			return value(v), err
		}

		return w.comparable(v), nil
	}

	if kind == model.Date || kind == model.Datetime {
		var err error
		if filter, err = w.options.Dated(filter); err != nil {
			return fragment{}, err
		}
		op = filter.Op
	}
	if kind == model.Datetime && filter.Value != nil && slices.Contains(model.MetricOps, op) {
		return w.compareMoments(left, filter)
	}

	if kind == model.String && w.emptyText {
		if others, rest, found := withoutEmpty(filter); found {
			null := format("({0} is {1}null)", left, negation(op == "!=" || op == "not_in"))
			if !others {
				return null, nil
			}
			out, err := w.compare(left, kind, rest)
			if op == "in" {
				out = format("({0} or {1})", out, null)
			}

			return out, err // what is not in a list is not null either
		}
	}

	switch op {
	case "is_null":
		return format("({0} is null)", left), nil
	case "is_not_null":
		return format("({0} is not null)", left), nil

	case "in", "not_in":
		values, err := operands(filter)
		if err != nil {
			return fragment{}, err
		}
		marks := make([]fragment, len(values))
		for i, v := range values {
			if marks[i], err = mark(v); err != nil {
				return fragment{}, err
			}
		}

		return format("({0} {1}in ({2}))", left, negation(op == "not_in"), joinAll(marks, ", ")), nil

	case "between":
		values, err := operands(filter)
		if err != nil {
			return fragment{}, err
		}
		low, err := mark(values[0])
		if err != nil {
			return fragment{}, err
		}
		high, err := mark(values[1])

		return format("({0} between {1} and {2})", left, low, high), err

	case "contains", "starts_with", "ends_with":
		if kind != model.String {
			return fragment{}, refuse(ref, "Op '%s' only applies to string fields ('%s' is %s).", op, ref, kind)
		}
		v, err := checkValue(filter.Value, kind, ref)
		if err != nil {
			return fragment{}, err
		}
		pattern := w.wildcards.Replace(v.(string))
		if op != "starts_with" {
			pattern = "%" + pattern
		}
		if op != "ends_with" {
			pattern += "%"
		}

		template := "({0} {1} {2}{3})"
		if w.lowered {
			template = "(lower({0}) {1} lower({2}){3})"
		}

		return format(template, left, raw(w.ignoreCase), value(pattern), raw(w.likeEscape)), nil
	}

	if filter.Value == nil {
		return fragment{}, refuse(ref, "Op '%s' on '%s' requires a value.", op, ref)
	}
	if kind == model.Boolean && op != "=" && op != "!=" {
		return fragment{}, refuse(ref, "Op '%s' cannot apply to boolean field '%s'.", op, ref)
	}
	right, err := mark(filter.Value)

	return format("({0} {1} {2})", left, raw(comparisons[op]), right), err
}

// withoutEmpty takes the empty texts out of a filter that looks for one, and says whether
// there are others.
func withoutEmpty(filter model.Filter) (others bool, rest model.Filter, found bool) {
	switch filter.Op {
	case "=", "!=":
		return false, filter, filter.Value == ""
	case "in", "not_in":
		values, _ := filter.Value.([]any)
		left := slices.DeleteFunc(slices.Clone(values), func(value any) bool { return value == "" })
		filter.Value = left

		return len(left) > 0, filter, len(left) < len(values)
	}

	return false, filter, false
}

// operands are the values of a filter: a list for in, two for between, one for the others.
func operands(filter model.Filter) ([]any, error) {
	ref, op := filter.Field, filter.Op
	values, _ := filter.Value.([]any)
	switch op {
	case "in", "not_in":
		if len(values) == 0 {
			return nil, refuse(ref, "Op '%s' on '%s' requires a non-empty list of values.", op, ref)
		}
		if len(values) > maxListValues {
			return nil, refuse(ref, "Op '%s' on '%s' exceeds %d values.", op, ref, maxListValues)
		}
	case "between":
		if len(values) != 2 {
			return nil, refuse(ref, "Op 'between' on '%s' requires a [min, max] pair.", ref)
		}
	default:
		return []any{filter.Value}, nil
	}

	return values, nil
}

func refuse(field, message string, args ...any) error {
	return failure.New(failure.Invalid, fmt.Sprintf(message, args...), failure.Details("field", field))
}

// checkValue gives a value the type of the field it is compared with, or refuses it.
func checkValue(v any, kind model.FieldType, ref string) (any, error) {
	switch kind {
	case model.Number:
		if n, ok := toNumber(v); ok {
			return n, nil
		}

		return nil, refuse(ref, "Value for '%s' must be numeric.", ref)

	case model.Boolean:
		switch v {
		case true, int64(1):
			return true, nil
		case false, int64(0):
			return false, nil
		}

		return nil, refuse(ref, "Value for '%s' must be a boolean.", ref)

	case model.Date, model.Datetime:
		text, ok := v.(string)
		if !ok {
			return nil, refuse(ref, "Value for '%s' must be an ISO date string.", ref)
		}
		day, clock, ok := splitDate(text)
		if !ok {
			return nil, refuse(ref, "Value for '%s' must be an ISO date (YYYY-MM-DD[ HH:MM[:SS]]).", ref)
		}
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return nil, refuse(ref, "Value for '%s' is not a valid calendar date.", ref)
		}
		if kind == model.Datetime && clock != "" {
			return day + " " + clock, nil
		}

		return day, nil
	}

	text, ok := toText(v)
	if !ok {
		return nil, refuse(ref, "Value for '%s' must be a string.", ref)
	}
	if len(text) > maxTextBytes {
		return nil, refuse(ref, "Value for '%s' exceeds %d bytes.", ref, maxTextBytes)
	}

	return text, nil
}

func toText(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case int64:
		return strconv.FormatInt(v, 10), true
	case float64:
		return ordered.FormatFloat(v), true
	}

	return "", false
}

var (
	number   = regexp.MustCompile(`\A[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?\z`)
	datetime = regexp.MustCompile(`\A([0-9]{4}-[0-9]{2}-[0-9]{2})(?:[ T]((?:[01][0-9]|2[0-3]):[0-5][0-9])(:[0-5][0-9])?)?\z`)
)

// toNumber gives an int64, or a float64 for what is not an integer or does not fit.
func toNumber(v any) (any, bool) {
	switch v := v.(type) {
	case int64:
		return v, true
	case float64:
		return v, !math.IsInf(v, 0) && !math.IsNaN(v)
	case string:
		v = strings.TrimSpace(v)
		if !number.MatchString(v) {
			return nil, false
		}
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n, true
		}
		f, err := strconv.ParseFloat(v, 64)

		return f, err == nil
	}

	return nil, false
}

// splitDate reads 2025-01-31, with or without a time, which gets its seconds.
func splitDate(text string) (day, clock string, ok bool) {
	match := datetime.FindStringSubmatch(text)
	if match == nil {
		return "", "", false
	}
	if clock = match[2]; clock != "" {
		if match[3] == "" {
			match[3] = ":00"
		}
		clock += match[3]
	}

	return match[1], clock, true
}
