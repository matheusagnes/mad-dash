package model

import "math"

// FormatOptions says how a number is written. Nil means nobody chose.
type FormatOptions struct {
	Currency string `json:"currency,omitzero"`
	Decimals *int   `json:"decimals,omitzero"`
	Compact  *bool  `json:"compact,omitzero"`
	Prefix   string `json:"prefix,omitzero"`
	Suffix   string `json:"suffix,omitzero"`
	// Scale multiplies the number as it is written, so that cents are read as an amount.
	Scale *float64 `json:"scale,omitzero"`
	// Unit is what a duration is counted in.
	Unit TimeUnit `json:"unit,omitzero"`
	// Date is how much of a date is written.
	Date DateStyle `json:"date,omitzero"`
}

type (
	TimeUnit  string
	DateStyle string
)

var (
	TimeUnits  = []TimeUnit{"milliseconds", "seconds", "minutes", "hours", "days"}
	DateStyles = []DateStyle{"short", "medium", "long", "weekday", "day_month", "month", "month_long", "quarter", "year"}
)

// MaxAffix is the longest prefix or suffix, in characters.
const MaxAffix = 12

// Scales tells whether a number may multiply others.
func Scales(by float64) bool { return by != 0 && !math.IsNaN(by) && !math.IsInf(by, 0) }

// Seconds of one of the unit. A duration without one is in seconds.
func (u TimeUnit) Seconds() float64 {
	switch u {
	case "milliseconds":
		return 0.001
	case "minutes":
		return 60
	case "hours":
		return 3600
	case "days":
		return 86400
	}

	return 1
}

// Format is what a chart or a table column needs to know to present a value. Kind is number,
// currency, percent, duration, date, url or email.
type Format struct {
	Kind          string `json:"kind"`
	FormatOptions `json:",inline"`
	// NoSum: several of them do not add up to the one of all, as averages do not.
	NoSum bool `json:"noSum,omitzero"`
	// Signed: it is a difference, which is better or worse than nothing.
	Signed bool `json:"signed,omitzero"`
	// Step is how far a range goes: 20 is from 20 to 30 when it is 10.
	Step float64 `json:"step,omitzero"`
	// First is where the days of a week begin, as the days after Monday.
	First int `json:"first,omitzero"`
}

// Place is where a number that stands for a name goes among the others: the days of a week
// come from the first one that the organization chose.
func (f *Format) Place(number float64) float64 {
	if f != nil && f.Kind == Weekday && number > float64(f.First) {
		return number - 7
	}

	return number
}

// Formats of numbers that stand for a name: 1 is Monday or January.
const (
	Hour    = "hour"
	Weekday = "weekday"
	Month   = "month"
	Range   = "range"
)

// IsName tells whether the numbers are names for groups, and no amount.
func (f *Format) IsName() bool {
	return f != nil && (f.Kind == Hour || f.Kind == Weekday || f.Kind == Month || f.Kind == Range)
}

var formatKinds = map[string]string{
	"currency": "currency",
	"percent":  "percent",
	"quantity": "number",
	"duration": "duration",
	"url":      "url",
	"email":    "email",
}

// Meaning is the semantic type of a field with values that are written like this, and the
// options that go with it. It is empty for the ones that no field has.
func (f *Format) Meaning() (semanticType string, options *FormatOptions) {
	if f == nil {
		return "", nil
	}
	for name, kind := range formatKinds {
		if kind == f.Kind {
			semanticType = name
		}
	}
	if semanticType != "" && f.FormatOptions != (FormatOptions{}) {
		options = &f.FormatOptions
	}

	return semanticType, options
}

// Format is nil when the meaning of the field asks for no special presentation.
func (f *Field) Format() *Format { return formatOf(f.SemanticType, f.FormatOptions) }

func formatOf(semanticType string, options *FormatOptions) *Format {
	kind, ok := formatKinds[semanticType]
	if !ok {
		return nil
	}
	format := &Format{Kind: kind}
	if options != nil {
		format.FormatOptions = *options
	}

	return format
}

// Format follows the field the metric reads, nil for all rows, unless the metric says how
// it is written: the average of an amount is an amount. A count is always a plain number.
func (m *Metric) Format(field *Field) *Format {
	format := formatOf(m.SemanticType, m.FormatOptions)
	counts := m.Agg == Count || m.Agg == CountDistinct || m.Agg == Variance // which is in squares of the unit
	if format == nil && field != nil && !counts {
		format = field.Format()
	}
	if format == nil && (counts || !m.Adds() && (field == nil || field.Type == Number)) {
		format = &Format{Kind: "number"}
	}
	if format != nil {
		format.NoSum = !m.Adds()
	}

	return format
}

// Adds tells whether the metric of several groups is the sum of theirs.
func (m *Metric) Adds() bool { return m.Agg == Sum || m.Agg == Count }

// measures tells whether it is about where the numbers of a group are, and how far apart.
func (a Aggregation) measures() bool {
	return a == Median || a == Percentile || a == StdDev || a == Variance
}
