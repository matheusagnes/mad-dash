package rollup

import (
	"fmt"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
)

const (
	maxDimensions = 12
	maxMetrics    = 20
	maxFilters    = 20
)

// Definition is what a rollup stores: metrics by the values of some fields and, when Time
// is set, by the periods of a date. Only the rows that meet Filters are in it.
type Definition struct {
	Dimensions []string       `json:"dimensions"`
	Time       *Time          `json:"timeDimension"`
	Metrics    []string       `json:"metrics"`
	Filters    []model.Filter `json:"filters"`
}

type Time struct {
	Field string `json:"field"`
	Grain string `json:"grain"`
}

// coarser are the periods that can be made from the ones of a grain. A week can be in two
// months.
var coarser = map[string][]string{
	"day":     {"day", "week", "month", "quarter", "year"},
	"week":    {"week"},
	"month":   {"month", "quarter", "year"},
	"quarter": {"quarter", "year"},
	"year":    {"year"},
}

// Parse reads the decoded JSON of a definition. Whether the model has its fields and
// metrics is for New.
func Parse(value any) (Definition, error) {
	var d Definition
	object, ok := value.(*ordered.Map)
	if !ok {
		return d, invalid("definition", "A rollup definition is required.")
	}

	var err error
	if d.Dimensions, err = names(object, "dimensions", "dimension", maxDimensions); err != nil {
		return d, err
	}
	if d.Time, err = parseTime(object, d.Dimensions); err != nil {
		return d, err
	}
	if d.Metrics, err = names(object, "metrics", "metric", maxMetrics); err != nil {
		return d, err
	}
	if len(d.Metrics) == 0 {
		return d, invalid("metrics", "A rollup must store at least one metric.")
	}
	if len(d.Dimensions) == 0 && d.Time == nil {
		return d, invalid("dimensions", "A rollup needs at least one dimension or a time dimension.")
	}
	d.Filters, err = parseFilters(object)

	return d, err
}

func names(object *ordered.Map, key, one string, most int) ([]string, error) {
	value, _ := object.Get(key)
	items, ok := value.([]any)
	if value != nil && !ok {
		return nil, invalid(key, "The %ss of a rollup must be a list of names.", one)
	}
	var out []string
	for _, item := range items {
		name, ok := item.(string)
		if !ok || name == "" {
			return nil, invalid(key, "The %ss of a rollup must be a list of names.", one)
		}
		if slices.Contains(out, name) {
			return nil, invalid(key, "A %s may only be listed once.", one)
		}
		out = append(out, name)
	}
	if len(out) > most {
		return nil, invalid(key, "A rollup may store at most %d %ss.", most, one)
	}

	return out, nil
}

func parseTime(object *ordered.Map, dimensions []string) (*Time, error) {
	value, _ := object.Get("timeDimension")
	if value == nil {
		return nil, nil
	}
	given, ok := value.(*ordered.Map)
	if !ok {
		given = &ordered.Map{}
	}
	field, _ := given.Get("field")
	grain, _ := given.Get("grain")
	time := &Time{}
	if time.Field, _ = field.(string); time.Field == "" {
		return nil, invalid("timeDimension.field", "The time dimension needs a field.")
	}
	if time.Grain, _ = grain.(string); coarser[time.Grain] == nil {
		return nil, invalid("timeDimension.grain", "The time grain must be one of: %s.", strings.Join(coarser["day"], ", "))
	}
	if slices.Contains(dimensions, time.Field) {
		return nil, invalid("timeDimension.field", "The time dimension cannot also be listed as a plain dimension.")
	}

	return time, nil
}

func parseFilters(object *ordered.Map) ([]model.Filter, error) {
	value, _ := object.Get("filters")
	items, ok := value.([]any)
	if value != nil && !ok {
		return nil, invalid("filters", "The filters of a rollup must be a list.")
	}
	if len(items) > maxFilters {
		return nil, invalid("filters", "A rollup may bake in at most %d filters.", maxFilters)
	}
	var filters []model.Filter
	for i, item := range items {
		filter := model.ParseFilter(item)
		if filter.Segment != "" {
			filters = append(filters, filter)

			continue
		}
		if filter.Field == "" {
			return nil, invalid(fmt.Sprintf("filters.%d.field", i), "Every baked-in filter needs a field.")
		}
		if filter.Op == "" {
			return nil, invalid(fmt.Sprintf("filters.%d.op", i), "Every baked-in filter needs an operator.")
		}
		filters = append(filters, filter)
	}

	return filters, nil
}

func invalid(field, message string, args ...any) error {
	return failure.New(failure.InvalidRollup, fmt.Sprintf(message, args...), failure.Details("field", field))
}

func refuse(field, reason, message string, details ...any) error {
	return failure.New(failure.InvalidRollup, message,
		failure.Details(append([]any{"field", field, "reason", reason}, details...)...))
}
