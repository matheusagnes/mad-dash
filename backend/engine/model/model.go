// Package model holds the definition of a semantic model: the tables, fields and metrics
// people build charts from, as stored in the database.
package model

import (
	"encoding/json/v2"
	"regexp"
	"slices"

	"app/engine/ordered"
)

// Definition reads either tables joined from Primary, or the SELECT in SQL.
type Definition struct {
	Base    string   `json:"base,omitzero"` // "sql", or empty for tables
	Primary string   `json:"primary,omitzero"`
	Tables  []Table  `json:"tables,omitzero"`
	Joins   []Join   `json:"joins,omitzero"`
	SQL     string   `json:"sql,omitzero"`
	Params  []Param  `json:"params,omitzero"`
	Fields  []Field  `json:"fields"`
	Metrics []Metric `json:"metrics"`
	// Segments are conditions with a name, for the questions and the metrics to share.
	Segments []Segment `json:"segments,omitzero"`
}

func (d *Definition) IsSQL() bool { return d.Base == "sql" }

type Table struct {
	Alias  string `json:"alias"`
	Name   string `json:"name"`
	Schema string `json:"schema,omitzero"`
	// Key is the columns that identify one row. Without it, rows a join repeats cannot
	// be told apart.
	Key []string `json:"key,omitzero"`
}

type Join struct {
	Left  string   `json:"left"`
	Right string   `json:"right"`
	Type  JoinType `json:"type"`
	On    []Pair   `json:"on"`
	// Cardinality is how many rows of Right exist for one of Left. Empty: nobody said.
	Cardinality Cardinality `json:"cardinality,omitzero"`
}

type Pair struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

type (
	JoinType    string
	Cardinality string
	FieldType   string
	Aggregation string
)

const (
	LeftJoin  JoinType = "left"
	InnerJoin JoinType = "inner"

	One  Cardinality = "one"
	Many Cardinality = "many"

	String   FieldType = "string"
	Number   FieldType = "number"
	Date     FieldType = "date"
	Datetime FieldType = "datetime"
	Boolean  FieldType = "boolean"

	// DateRange is only for parameters.
	DateRange FieldType = "date_range"

	Sum           Aggregation = "sum"
	Avg           Aggregation = "avg"
	Count         Aggregation = "count"
	Min           Aggregation = "min"
	Max           Aggregation = "max"
	CountDistinct Aggregation = "countDistinct"

	Median     Aggregation = "median"
	Percentile Aggregation = "percentile"
	// StdDev and Variance are the ones of a sample.
	StdDev   Aggregation = "stddev"
	Variance Aggregation = "variance"
)

// Field is a column of a table, a column of the SELECT (no Table), or an expression over
// other fields.
type Field struct {
	Name          string         `json:"name"`
	Label         string         `json:"label"`
	Description   string         `json:"description,omitzero"`
	Type          FieldType      `json:"type"`
	SemanticType  string         `json:"semanticType,omitzero"`
	FormatOptions *FormatOptions `json:"formatOptions,omitzero"`
	Table         string         `json:"table,omitzero"`
	Column        string         `json:"column,omitzero"`
	Expression    string         `json:"expression,omitzero"`
}

// AllRows is the field of a metric that counts rows.
const AllRows = "*"

// Metric puts the rows of a group together: Agg of the values of Field, in the rows that
// meet Filter. One with an Expression is calculated with other metrics instead, once they
// have been put together.
type Metric struct {
	Name        string      `json:"name"`
	Label       string      `json:"label"`
	Description string      `json:"description,omitzero"`
	Agg         Aggregation `json:"agg,omitzero"`
	// Percentile is which one, between 0 and 100.
	Percentile    float64        `json:"percentile,omitzero"`
	Field         string         `json:"field,omitzero"`
	Filter        []Filter       `json:"filter"`
	Expression    string         `json:"expression,omitzero"`
	SemanticType  string         `json:"semanticType,omitzero"`
	FormatOptions *FormatOptions `json:"formatOptions,omitzero"`
}

// Segment is a group of rows that has a name, as the customers who are active: the ones that
// meet every condition of Filter.
type Segment struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Description string   `json:"description,omitzero"`
	Filter      []Filter `json:"filter"`
}

// Param is a :name in the SQL of the model.
type Param struct {
	Name     string    `json:"name"`
	Type     FieldType `json:"type"`
	Default  any       `json:"default"`
	Required bool      `json:"required"`
}

// ParamNames are the :names that a parameter fills in the SQL: its own, or one for each end
// of a range of dates.
func ParamNames(name string, kind FieldType) []string {
	if kind == DateRange {
		return []string{name + "_from", name + "_to"}
	}

	return []string{name}
}

// Clashes tells whether a parameter would take a name from the ones in seen, and adds it.
func Clashes(seen map[string]bool, name string, kind FieldType) bool {
	names := append(ParamNames(name, kind), name)
	clashes := slices.ContainsFunc(names, func(name string) bool { return seen[name] })
	for _, name := range names {
		seen[name] = true
	}

	return clashes
}

// Filter is one condition as somebody wrote it. The value is checked against the type of
// the field when the query is built. One with a Segment is the conditions of it, and has
// nothing else.
type Filter struct {
	Segment string `json:"segment,omitzero"`
	Field   string `json:"field,omitzero"`
	Op      string `json:"op,omitzero"`
	Value   any    `json:"value,omitzero"`
	// Param is where the value will come from, in a chart. Whoever asks the question
	// replaces it by a value.
	Param string `json:"param,omitzero"`
	// Period is the one that the days in Value were made from, as "month-to-date".
	Period string `json:"-"`
}

// ParseFilter reads a decoded JSON object. What is missing or not a text stays empty and
// is refused when the query is built.
func ParseFilter(value any) Filter {
	var filter Filter
	if object, ok := value.(*ordered.Map); ok {
		if filter.Segment, _ = text(object, "segment"); filter.Segment != "" {
			return filter
		}
		filter.Field, _ = text(object, "field")
		filter.Op, _ = text(object, "op")
		if filter.Param, _ = text(object, "param"); filter.Param == "" {
			filter.Value, _ = object.Get("value")
		}
	}

	return filter
}

// Values keep the difference between 1 and 1.0, which encoding/json loses.
func (f *Filter) UnmarshalJSON(data []byte) error {
	value, err := ordered.Decode(data)
	if err != nil {
		return err
	}
	*f = ParseFilter(value)

	return nil
}

func (p *Param) UnmarshalJSON(data []byte) error {
	type plain Param
	if err := json.Unmarshal(data, (*plain)(p)); err != nil {
		return err
	}
	value, err := ordered.Decode(data)
	if err != nil {
		return err
	}
	if object, ok := value.(*ordered.Map); ok {
		p.Default, _ = object.Get("default")
	}

	return nil
}

func text(object *ordered.Map, key string) (string, bool) {
	value, _ := object.Get(key)
	s, ok := value.(string)

	return s, ok
}

var identifier = regexp.MustCompile(`\A[A-Za-z_][A-Za-z0-9_]{0,63}\z`)

// IsIdentifier tells whether a table, column, field or metric may have this name.
func IsIdentifier(name string) bool { return identifier.MatchString(name) }

// IsName tells whether a text can name a field or a metric.
func IsName(text string) bool { return identifier.MatchString(text) }

// Take puts here the metric, the field or the segment that has the name in another definition,
// in place of the one that there is. It is not ok when the other has none.
func (d *Definition) Take(from *Definition, name string) (ok bool) {
	return take(&d.Metrics, from.Metrics, func(m Metric) bool { return m.Name == name }) ||
		take(&d.Fields, from.Fields, func(f Field) bool { return f.Name == name }) ||
		take(&d.Segments, from.Segments, func(s Segment) bool { return s.Name == name })
}

func take[T any](to *[]T, from []T, is func(T) bool) bool {
	i := slices.IndexFunc(from, is)
	if i < 0 {
		return false
	}
	*to = slices.Clone(*to)
	if at := slices.IndexFunc(*to, is); at >= 0 {
		(*to)[at] = from[i]
	} else {
		*to = append(*to, from[i])
	}

	return true
}
