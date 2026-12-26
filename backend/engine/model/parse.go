package model

import (
	"fmt"
	"slices"
	"strings"

	"app/engine/failure"
	"app/engine/ordered"
)

// Parse reads the decoded JSON of a definition into its normal form, the one to store.
// It refuses what is not of the right kind and leaves the rules to Check. Keys it does
// not know are dropped.
func Parse(value any) (Definition, error) {
	r := &reader{}
	object := r.object(value, "The definition")

	d := Definition{
		Base:    r.text(object, "base", "base"),
		Primary: r.text(object, "primary", "primary"),
	}
	if d.Base == "tables" {
		d.Base = ""
	}
	if d.Base == "" || given(object, "tables") {
		d.Tables = list(r, object, "tables", "", r.table)
	}
	if d.Base == "" || given(object, "joins") {
		d.Joins = list(r, object, "joins", "", r.join)
	}
	if d.IsSQL() {
		d.SQL = strings.TrimSpace(r.text(object, "sql", "sql"))
		d.Params = list(r, object, "params", "", r.param)
	}
	d.Fields = list(r, object, "fields", "", r.field)
	d.Metrics = list(r, object, "metrics", "", r.metric)
	if given(object, "segments") {
		d.Segments = list(r, object, "segments", "", r.segment)
	}

	return d, r.err
}

func (r *reader) table(object *ordered.Map, at string) Table {
	table := Table{
		Alias:  r.text(object, "alias", at+".alias"),
		Name:   r.text(object, "name", at+".name"),
		Schema: r.text(object, "schema", at+".schema"),
	}
	if schema, name, dotted := strings.Cut(table.Name, "."); dotted {
		if table.Schema != "" {
			r.refuse(nil, "%s: use either a dotted name or a schema key, not both.", at)
		}
		if strings.Contains(name, ".") {
			r.refuse(nil, "%s.name may have at most two dot-separated segments.", at)
		}
		table.Schema, table.Name = schema, name
	}

	if !given(object, "key") {
		return table
	}
	columns, _ := object.Get("key")
	if name, ok := columns.(string); ok {
		columns = []any{name}
	}
	names, ok := columns.([]any)
	if !ok || len(names) == 0 {
		r.refuse(nil, "%s.key must be a column name or a non-empty list of column names.", at)
	}
	for i, name := range names {
		column, ok := name.(string)
		if !ok {
			r.refuse(nil, "%s.key[%d] must be a text.", at, i)
		}
		table.Key = append(table.Key, column)
	}

	return table
}

func (r *reader) join(object *ordered.Map, at string) Join {
	join := Join{
		Left:        r.text(object, "left", at+".left"),
		Right:       r.text(object, "right", at+".right"),
		Type:        JoinType(r.text(object, "type", at+".type")),
		Cardinality: Cardinality(r.text(object, "cardinality", at+".cardinality")),
		On: list(r, object, "on", at+".", func(pair *ordered.Map, at string) Pair {
			return Pair{r.text(pair, "left", at+".left"), r.text(pair, "right", at+".right")}
		}),
	}
	if join.Type == "" {
		join.Type = LeftJoin
	}

	return join
}

// ParseParam reads a parameter that is not in a model yet.
func ParseParam(object *ordered.Map) (Param, error) {
	r := &reader{}
	param := r.param(object, "params")
	if part, problem := param.Problem(); problem != "" {
		r.refuse(failure.Details("param", param.Name), "params.%s %s", part, problem)
	}

	return param, r.err
}

// ParseColumn reads a field that is made of others, and says nothing of a table.
func ParseColumn(value any, at string) (Field, error) {
	r := &reader{}
	field := r.field(r.object(value, at), at)
	if field.Expression == "" || field.Table != "" || field.Column != "" || field.Read != "" || field.Path != "" {
		r.refuse(failure.Details("field", field.Name), "%s must have an expression, and no table or column.", at)
	}

	return field, r.err
}

// ParseMeasure reads a metric that is not in a model.
func ParseMeasure(value any, at string) (Metric, error) {
	r := &reader{}

	return r.metric(r.object(value, at), at), r.err
}

func (r *reader) param(object *ordered.Map, at string) Param {
	param := Param{
		Name:     r.text(object, "name", at+".name"),
		Type:     FieldType(r.text(object, "type", at+".type")),
		Required: r.flag(object, "required", at+".required"),
		Multiple: r.flag(object, "multiple", at+".multiple"),
		Column:   r.text(object, "column", at+".column"),
		Op:       r.text(object, "op", at+".op"),
		Time:     r.flag(object, "time", at+".time"),
	}
	param.Default, _ = object.Get("default")
	if param.Type == "" {
		param.Type = String
	}

	return param
}

func (r *reader) field(object *ordered.Map, at string) Field {
	field := Field{
		Name:         r.text(object, "name", at+".name"),
		Description:  r.text(object, "description", at+".description"),
		Type:         FieldType(r.text(object, "type", at+".type")),
		SemanticType: r.text(object, "semanticType", at+".semanticType"),
		Table:        r.text(object, "table", at+".table"),
		Column:       r.text(object, "column", at+".column"),
		Read:         Reading(r.text(object, "read", at+".read")),
		Path:         r.text(object, "path", at+".path"),
		Expression:   r.text(object, "expression", at+".expression"),
	}
	field.Label = label(object, field.Name)
	field.FormatOptions = r.optionsOf(object, at, "field", field.Name)

	return field
}

// optionsOf reads how the numbers of a field or a metric are written.
func (r *reader) optionsOf(object *ordered.Map, at, kind, name string) *FormatOptions {
	if !given(object, "formatOptions") {
		return nil
	}
	r.of = failure.Details(kind, name)
	defer func() { r.of = nil }()
	value, _ := object.Get("formatOptions")

	return r.formatOptions(value, at+".formatOptions")
}

var optionNames = []string{"currency", "decimals", "compact", "prefix", "suffix", "scale", "unit"}

// formatOptions is nil for an empty object.
func (r *reader) formatOptions(value any, at string) *FormatOptions {
	object := r.object(value, at)
	options := &FormatOptions{Currency: r.text(object, "currency", at+".currency")}
	if given(object, "decimals") {
		decimals, _ := object.Get("decimals")
		n, ok := decimals.(int64)
		if !ok || n < 0 || n > maxDecimals {
			n = -1 // refused by Check, as any other number out of range
		}
		options.Decimals = new(int(n))
	}
	if given(object, "compact") {
		options.Compact = new(r.flag(object, "compact", at+".compact"))
	}
	options.Prefix = r.text(object, "prefix", at+".prefix")
	options.Suffix = r.text(object, "suffix", at+".suffix")
	options.Unit = TimeUnit(r.text(object, "unit", at+".unit"))
	switch scale, _ := object.Get("scale"); scale := scale.(type) {
	case nil:
	case int64:
		options.Scale = new(float64(scale))
	case float64:
		options.Scale = &scale
	default:
		options.Scale = new(0.0) // refused by Check
	}

	unknown := []any{}
	var names []string
	for name := range object.All() {
		if !slices.Contains(optionNames, name) {
			unknown = append(unknown, name)
			names = append(names, name)
		}
	}
	if names != nil {
		details := &ordered.Map{}
		if r.of != nil {
			for key, value := range r.of.All() {
				details.Set(key, value)
			}
		}
		details.Set("unknown", unknown)
		r.refuse(details, "%s has unknown keys: %s.", at, strings.Join(names, ", "))
	}
	if object.Len() == 0 {
		return nil
	}

	return options
}

// ParseFormatOptions reads the options of something that is not a field of a model, and
// checks them for its semantic type.
func ParseFormatOptions(value any, semanticType string) (*FormatOptions, error) {
	r := &reader{}
	options := r.formatOptions(value, "formatOptions")
	if r.err != nil || options == nil {
		return nil, r.err
	}

	return options, checkOptions(options, semanticType, "formatOptions", nil, nil)
}

func (r *reader) metric(object *ordered.Map, at string) Metric {
	metric := Metric{
		Name:         r.text(object, "name", at+".name"),
		Description:  r.text(object, "description", at+".description"),
		Agg:          Aggregation(r.text(object, "agg", at+".agg")),
		Field:        r.text(object, "field", at+".field"),
		Expression:   r.text(object, "expression", at+".expression"),
		SemanticType: r.text(object, "semanticType", at+".semanticType"),
	}
	if value, _ := object.Get("percentile"); value != nil {
		switch n := value.(type) {
		case int64:
			metric.Percentile = float64(n)
		case float64:
			metric.Percentile = n
		default:
			metric.Percentile = -1 // refused by Check, as any other number out of range
		}
	}
	metric.Label = label(object, metric.Name)
	metric.FormatOptions = r.optionsOf(object, at, "metric", metric.Name)
	metric.Filter = r.conditions(object, at, failure.Details("metric", metric.Name))

	return metric
}

func (r *reader) segment(object *ordered.Map, at string) Segment {
	segment := Segment{Name: r.text(object, "name", at+".name"), Description: r.text(object, "description", at+".description")}
	segment.Label = label(object, segment.Name)
	segment.Filter = r.conditions(object, at, failure.Details("segment", segment.Name))

	return segment
}

func (r *reader) conditions(object *ordered.Map, at string, details *ordered.Map) []Filter {
	written, _ := object.Get("filter")
	if _, one := written.(*ordered.Map); one {
		written = []any{written}
	}
	conditions, ok := written.([]any)
	if written != nil && !ok {
		r.refuse(details, "%s.filter must be a list of {field, op, value?}.", at)
	}
	var filters []Filter
	for _, condition := range conditions {
		filters = append(filters, ParseFilter(condition))
	}

	return filters
}

// label falls back to the name: every field and metric is shown somewhere.
func label(object *ordered.Map, name string) string {
	if label, _ := text(object, "label"); label != "" {
		return label
	}

	return name
}

// reader keeps the first thing that was of the wrong kind.
type reader struct {
	err error
	of  *ordered.Map // details of every error, when set
}

func (r *reader) refuse(details *ordered.Map, message string, args ...any) {
	if r.err == nil {
		r.err = invalid(details, message, args...)
	}
}

// object takes an empty list for an empty object, which is what ordered.Decode makes of it.
func (r *reader) object(value any, at string) *ordered.Map {
	object, ok := value.(*ordered.Map)
	if ok {
		return object
	}
	if items, ok := value.([]any); !ok || len(items) > 0 {
		r.refuse(r.of, "%s must be an object.", at)
	}

	return &ordered.Map{}
}

func (r *reader) text(object *ordered.Map, key, at string) string {
	value, _ := object.Get(key)
	written, ok := value.(string)
	if value != nil && !ok {
		r.refuse(r.of, "%s must be a text.", at)
	}

	return written
}

func (r *reader) flag(object *ordered.Map, key, at string) bool {
	value, _ := object.Get(key)
	on, ok := value.(bool)
	if value != nil && !ok {
		r.refuse(r.of, "%s must be a boolean.", at)
	}

	return on
}

func list[T any](r *reader, object *ordered.Map, key, in string, item func(*ordered.Map, string) T) []T {
	value, _ := object.Get(key)
	values, ok := value.([]any)
	if value != nil && !ok {
		r.refuse(r.of, `"%s%s" must be a list.`, in, key)
	}
	items := make([]T, len(values))
	for i, value := range values {
		at := fmt.Sprintf("%s%s[%d]", in, key, i)
		items[i] = item(r.object(value, at), at)
	}

	return items
}

func given(object *ordered.Map, key string) bool {
	value, _ := object.Get(key)

	return value != nil
}
