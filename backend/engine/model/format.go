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
}

var formatKinds = map[string]string{
	"currency": "currency",
	"percent":  "percent",
	"quantity": "number",
	"url":      "url",
	"email":    "email",
}

// Format is nil when the meaning of the field asks for no special presentation.
func (f *Field) Format() *Format {
	kind, ok := formatKinds[f.SemanticType]
	if !ok {
		return nil
	}
	format := &Format{Kind: kind}
	if f.FormatOptions != nil {
		format.FormatOptions = *f.FormatOptions
	}

	return format
}

// Format follows the field the metric reads, nil for all rows: the average of an amount
// is an amount. A count is always a plain number.
func (m *Metric) Format(field *Field) *Format {
	switch {
	case m.Agg == Count || m.Agg == CountDistinct:
		return &Format{Kind: "number"}
	case field == nil:
		return nil
	}

	return field.Format()
}
