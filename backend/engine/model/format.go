package model

// FormatOptions says how a number is written. Nil means nobody chose.
type FormatOptions struct {
	Currency string `json:"currency,omitzero"`
	Decimals *int   `json:"decimals,omitzero"`
	Compact  *bool  `json:"compact,omitzero"`
}

// Format is what a chart or a table column needs to know to present a value.
type Format struct {
	Kind          string `json:"kind"`
	FormatOptions `json:",inline"`
	// NoSum: several of them do not add up to the one of all, as averages do not.
	NoSum bool `json:"noSum,omitzero"`
	// Signed: it is a difference, which is better or worse than nothing.
	Signed bool `json:"signed,omitzero"`
	// Step is how far a range goes: 20 is from 20 to 30 when it is 10.
	Step float64 `json:"step,omitzero"`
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
	"url":      "url",
	"email":    "email",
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
