package sqlgen

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
)

const (
	maxDimensions = 20
	maxMetrics    = 50
	maxFilters    = 50
	maxOrders     = 10
	maxWritten    = 20 // columns, and metrics, that a question has of its own
	maxSteps      = 5  // after the first one
)

// Question is what to read from a model. A filter on a metric applies after grouping.
type Question struct {
	Dimensions []Dimension    `json:"dimensions"`
	Metrics    []string       `json:"metrics"`
	Filters    []model.Filter `json:"filters"`
	OrderBy    []Order        `json:"orderBy"`
	Limit      int            `json:"limit,omitzero"` // 0 for as many rows as allowed
	// Calculations are more columns, made from the answers. Package calculation adds them:
	// Build refuses a question that has some.
	Calculations []Calculation `json:"calculations,omitzero"`
	// Columns are fields that somebody wrote for this question only, each an expression over
	// the ones of the model. Measures are metrics of the same kind.
	Columns  []model.Field  `json:"columns,omitzero"`
	Measures []model.Metric `json:"measures,omitzero"`
	// Source is what it reads in place of the model. Only the first question has one.
	Source *Source `json:"source,omitzero"`
	Joins  []Join  `json:"joins,omitzero"`
	// Steps are more questions, each about the answer to the one before it. Last goes through
	// them: Build refuses a question that has some, or columns or measures of its own.
	Steps []Question `json:"steps,omitzero"`
	// Any keeps the rows that pass all the filters of one of its lists, besides Filters. No
	// list is empty.
	Any [][]model.Filter `json:"-"`
	// Every: it is a step that puts nothing together, and so has every column of the one
	// before. Metrics are the numbers among them.
	Every bool `json:"-"`
	// Records, when not nil, lists rows in place of groups. The Dimensions are then the fields
	// to show of each one.
	Records *Records `json:"-"`
}

// Records are the rows that a metric puts together in the answer to a question, each of them
// once.
type Records struct {
	Metric string
	// Among are the fields and the metrics of that question. They are there for its joins,
	// which may leave rows out.
	Among []string
}

// Dimension groups by a field, or by a bucket of a date or of a number.
type Dimension struct {
	Field  string `json:"field"`
	Bucket string `json:"bucket,omitzero"`
	// Step is how wide the ranges of a number are, zero to choose it from the numbers.
	Step  float64 `json:"step,omitzero"`
	Label string  `json:"label,omitzero"` // instead of the one of the field
}

// Order names a dimension or a metric of the same question.
type Order struct {
	Ref        string
	Descending bool
}

func (o Order) MarshalJSONTo(encoder *jsontext.Encoder) error {
	written := struct {
		Ref string `json:"ref"`
		Dir string `json:"dir"`
	}{o.Ref, "asc"}
	if o.Descending {
		written.Dir = "desc"
	}

	return json.MarshalEncode(encoder, written)
}

// ParseQuestion reads the decoded JSON of a request:
// {dimensions?, metrics?, filters?, orderBy?, limit?, calculations?, source?, joins?, columns?, measures?, steps?}.
func ParseQuestion(value any) (Question, error) {
	q, err := parseStep(value)
	if err != nil {
		return q, err
	}
	object, _ := value.(*ordered.Map)
	if object == nil {
		return q, nil
	}
	if q.Source, err = ParseSourceOf(object); err != nil {
		return Question{}, err
	}
	steps, err := list(object, "steps", maxSteps)
	if err != nil {
		return Question{}, err
	}
	for i, item := range steps {
		written, _ := item.(*ordered.Map)
		if none, isList := item.([]any); isList && len(none) == 0 {
			written = &ordered.Map{} // what ordered.Decode makes of {}, which keeps every column
		}
		if written == nil {
			return Question{}, failure.New(failure.Invalid, fmt.Sprintf("steps[%d] must be an object.", i), nil)
		}
		for _, key := range []string{"steps", "source"} {
			if inner, _ := written.Get(key); inner != nil {
				return Question{}, failure.New(failure.Invalid, fmt.Sprintf("steps[%d] cannot have %q.", i, key), nil)
			}
		}
		step, err := parseStep(written)
		if err != nil {
			return Question{}, atStep(err, i+1)
		}
		q.Steps = append(q.Steps, step)
	}

	return q, nil
}

func parseStep(value any) (Question, error) {
	var q Question
	object, _ := value.(*ordered.Map)
	if object == nil {
		object = &ordered.Map{}
	}

	dimensions, err := list(object, "dimensions", maxDimensions)
	if err != nil {
		return Question{}, err
	}
	for i, item := range dimensions {
		dimension, ok := ParseDimension(item)
		if !ok {
			return Question{}, failure.New(failure.Invalid,
				fmt.Sprintf("dimensions[%d] must be a field name or {field, bucket?, step?}.", i), nil)
		}
		q.Dimensions = append(q.Dimensions, dimension)
	}

	metrics, err := list(object, "metrics", maxMetrics)
	if err != nil {
		return Question{}, err
	}
	for i, item := range metrics {
		name, ok := item.(string)
		if !ok {
			return Question{}, failure.New(failure.Invalid, fmt.Sprintf("metrics[%d] must be a metric name string.", i), nil)
		}
		q.Metrics = append(q.Metrics, name)
	}

	filters, _ := object.Get("filters")
	if q.Filters, err = ParseFilters(filters); err != nil {
		return Question{}, err
	}

	orders, err := list(object, "orderBy", maxOrders)
	if err != nil {
		return Question{}, err
	}
	for _, item := range orders {
		ref, ok := text(item, "ref")
		if !ok {
			return Question{}, failure.New(failure.Invalid, "orderBy entries must be {ref, dir?}.", nil)
		}
		direction, _ := text(item, "dir")
		q.OrderBy = append(q.OrderBy, Order{ref, strings.EqualFold(direction, "desc")})
	}

	if limit, _ := object.Get("limit"); limit != nil {
		number, _ := toNumber(limit)
		n, ok := number.(int64)
		if !ok {
			return Question{}, failure.New(failure.Invalid, `"limit" must be a whole number.`, nil)
		}
		q.Limit = int(max(1, n))
	}

	calculations, _ := object.Get("calculations")
	if q.Calculations, err = ParseCalculations(calculations); err != nil {
		return Question{}, err
	}
	written, err := ParseWritten(object)
	q.Joins, q.Columns, q.Measures = written.Joins, written.Columns, written.Measures

	return q, err
}

// ParseWritten reads what somebody wrote for one question: its joins, columns and measures.
func ParseWritten(object *ordered.Map) (written Question, err error) {
	if written.Joins, err = parseJoins(object); err != nil {
		return Question{}, err
	}
	items, err := list(object, "columns", maxWritten)
	if err != nil {
		return Question{}, err
	}
	for i, item := range items {
		column, err := model.ParseColumn(item, fmt.Sprintf("columns[%d]", i))
		if err != nil {
			return Question{}, err
		}
		written.Columns = append(written.Columns, column)
	}
	if items, err = list(object, "measures", maxWritten); err != nil {
		return Question{}, err
	}
	for i, item := range items {
		measure, err := model.ParseMeasure(item, fmt.Sprintf("measures[%d]", i))
		if err != nil {
			return Question{}, err
		}
		written.Measures = append(written.Measures, measure)
	}

	return written, nil
}

// ParseSourceOf reads the saved question that a question asks in place of the model, if any.
func ParseSourceOf(object *ordered.Map) (*Source, error) {
	written, _ := object.Get("source")
	if written == nil {
		return nil, nil
	}
	source, ok := ParseSource(written)
	if !ok || source.Widget == "" {
		return nil, failure.New(failure.Invalid, `"source" must be {widget}, a saved question.`, nil)
	}

	return &source, nil
}

// ParseDimension reads a field name or {field, bucket?, step?, label?}.
func ParseDimension(value any) (Dimension, bool) {
	if name, ok := value.(string); ok {
		return Dimension{Field: name}, true
	}
	field, ok := text(value, "field")
	label, _ := text(value, "label")
	bucket, step := "", 0.0
	if object, isObject := value.(*ordered.Map); isObject {
		if written, _ := object.Get("bucket"); written != nil {
			bucket = fmt.Sprint(written) // what is not a bucket is refused by name
		}
		if written, _ := object.Get("step"); written != nil {
			switch number, _ := toNumber(written); n := number.(type) {
			case int64:
				step = float64(n)
			case float64:
				step = n
			}
			ok = ok && step > 0 && bucket == Range
		}
	}

	return Dimension{field, bucket, step, label}, ok
}

// ParseFilters reads a list of {field, op, value?}. Nil is an empty one.
func ParseFilters(value any) ([]model.Filter, error) {
	object := &ordered.Map{}
	object.Set("filters", value)
	items, err := list(object, "filters", maxFilters)
	if err != nil {
		return nil, err
	}
	var filters []model.Filter
	for i, item := range items {
		if _, ok := item.(*ordered.Map); !ok {
			return nil, failure.New(failure.Invalid, fmt.Sprintf("filters[%d] must be an object.", i), nil)
		}
		filters = append(filters, model.ParseFilter(item))
	}

	return filters, nil
}

func list(object *ordered.Map, key string, most int) ([]any, error) {
	value, _ := object.Get(key)
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, failure.New(failure.Invalid, fmt.Sprintf("%q must be a list.", key), nil)
	}
	if len(items) > most {
		return nil, failure.New(failure.Invalid, fmt.Sprintf("Too many %s (max %d).", key, most), nil)
	}

	return items, nil
}

func text(value any, key string) (string, bool) {
	object, ok := value.(*ordered.Map)
	if !ok {
		return "", false
	}
	item, _ := object.Get(key)
	s, ok := item.(string)

	return s, ok
}
