// Package widget holds what somebody chose for one chart, table or number of a
// dashboard: the question and how the answer is shown.
package widget

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"app/engine/model"
)

// Type is how the answer is drawn.
type Type string

const (
	KPIs     Type = "kpis"
	Bar      Type = "bar"
	Bars     Type = "bars"
	Line     Type = "line"
	Area     Type = "area"
	Donut    Type = "donut"
	Gauge    Type = "gauge"
	Funnel   Type = "funnel"
	Table    Type = "table"
	List     Type = "list"
	Progress Type = "progress"
	Scatter  Type = "scatter"
	Combo    Type = "combo"
	Trend    Type = "trend"
	Stages   Type = "stages"
	// Histogram counts the numbers of a field by ranges.
	Histogram Type = "histogram"
)

type (
	Tone string
	Side string
	Role string // of a series in a combo
)

const (
	Positive Tone = "pos"
	Warning  Tone = "warn"
	Negative Tone = "neg"
	Neutral  Tone = "neutral"

	Left  Side = "left"
	Right Side = "right"

	BarRole  Role = "bar"
	LineRole Role = "line"
)

// Display is how the answer is shown. In all of it an empty text or a nil pointer means
// that nobody chose, and every color is safe to write in a style.
type Display struct {
	Type  Type   `json:"type,omitzero"` // empty for a pivot, which has only one
	Style Style  `json:"style"`
	Drill *Drill `json:"drill,omitzero"`
	// CacheTTL is how many seconds an answer may be reused, zero for never.
	CacheTTL *int `json:"cacheTtl,omitzero"`
}

// Style holds the choices of every type. Each type reads the ones it knows.
type Style struct {
	Title       string        `json:"title,omitzero"`
	ReaderNotes *ReaderNotes  `json:"readerNotes,omitzero"`
	Unit        string        `json:"unit,omitzero"`
	Format      *model.Format `json:"format,omitzero"` // instead of the one of the column
	Colors      []string      `json:"colors,omitzero"` // one for each item or series, repeated
	Info        string        `json:"info,omitzero"`
	Label       string        `json:"label,omitzero"`

	// Only the browser reads these.
	Legend     string            `json:"legend,omitzero"` // auto, bottom, right, off
	ShowValues bool              `json:"showValues,omitzero"`
	Labels     map[string]string `json:"labels,omitzero"` // of the dimensions, by field

	Horizontal  bool            `json:"horizontal,omitzero"`
	Stacked     bool            `json:"stacked,omitzero"`
	CenterValue string          `json:"centerValue,omitzero"`
	CenterLabel string          `json:"centerLabel,omitzero"`
	DualAxis    bool            `json:"dualAxis,omitzero"`
	ComboRoles  map[string]Role `json:"comboRoles,omitzero"` // by column
	XLabel      string          `json:"xLabel,omitzero"`
	YLabel      string          `json:"yLabel,omitzero"`
	PointSize   *float64        `json:"pointSize,omitzero"`

	Min         *float64 `json:"min,omitzero"`
	Max         *float64 `json:"max,omitzero"`
	Zones       []Zone   `json:"zones,omitzero"`
	Target      *float64 `json:"target,omitzero"` // the Max of a progress
	ShowPercent bool     `json:"showPercent,omitzero"`

	Caption   string `json:"caption,omitzero"`
	Accent    string `json:"accent,omitzero"`
	Variant   string `json:"variant,omitzero"` // plain, kpi (trend), boxed (kpis)
	Spark     string `json:"spark,omitzero"`   // line, area, none
	Invert    bool   `json:"invert,omitzero"`  // a rise is bad
	Columns   int    `json:"columns,omitzero"` // of a grid of numbers, zero to fit
	EmptyText string `json:"emptyText,omitzero"`

	Annotate   *Annotate `json:"annotate,omitzero"`
	StageNotes []string  `json:"stageNotes,omitzero"` // one for each gap
	WidthMode  string    `json:"widthMode,omitzero"`  // ladder, value
	IndentPct  *int      `json:"indentPct,omitzero"`

	Note       string          `json:"note,omitzero"`
	GroupBy    string          `json:"groupBy,omitzero"`
	Totals     []string        `json:"totals,omitzero"`
	GrandTotal *bool           `json:"grandTotal,omitzero"`
	Align      map[string]Side `json:"align,omitzero"` // by column
}

// ReaderNotes tell the reader of a dashboard what a number means.
type ReaderNotes struct {
	Definition string `json:"definition,omitzero"`
	Source     string `json:"source,omitzero"`
}

// Zone colors a gauge up to a value.
type Zone struct {
	UpTo float64 `json:"upTo"`
	Tone Tone    `json:"tone"`
}

// Annotation is how the gap between two stages is measured.
type Annotation string

const (
	Ratio Annotation = "ratio"
	Pct   Annotation = "pct"
	Delta Annotation = "delta"
	Off   Annotation = "off"
)

// Annotate is one annotation for every gap, or a list with one for each.
type Annotate struct {
	Every Annotation
	Gaps  []Annotation // when Every is empty
}

// At is the annotation of a gap, counted from zero.
func (a *Annotate) At(gap int) Annotation {
	switch {
	case a == nil:
		return Off
	case a.Every != "":
		return a.Every
	case gap < 0 || gap >= len(a.Gaps):
		return Off
	}

	return a.Gaps[gap]
}

func (a Annotate) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if a.Every != "" {
		return json.MarshalEncode(encoder, a.Every)
	}

	return json.MarshalEncode(encoder, a.Gaps)
}

func (a *Annotate) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	*a = Annotate{}
	if decoder.PeekKind() == '[' {
		return json.UnmarshalDecode(decoder, &a.Gaps)
	}

	return json.UnmarshalDecode(decoder, &a.Every)
}

// Map says which column of a result goes where. Without one the columns are chosen by
// their types.
type Map struct {
	LabelCol  string   `json:"labelCol,omitzero"`
	ValueCol  string   `json:"valueCol,omitzero"`
	XCol      string   `json:"xCol,omitzero"`
	YCol      string   `json:"yCol,omitzero"`
	SizeCol   string   `json:"sizeCol,omitzero"`
	ColorCol  string   `json:"colorCol,omitzero"`
	MaxCol    string   `json:"maxCol,omitzero"`
	TargetCol string   `json:"targetCol,omitzero"` // the MaxCol of a progress
	SubCol    string   `json:"subCol,omitzero"`
	TitleCol  string   `json:"titleCol,omitzero"`
	RightCol  string   `json:"rightCol,omitzero"`
	Series    []Series `json:"series,omitzero"`
	Items     []KPI    `json:"items,omitzero"`
	// Comparisons of a trend. The ones of kpis are in each number.
	Comparisons []Comparison `json:"comparisons,omitzero"`
	Columns     []Column     `json:"columns,omitzero"`
}

type Series struct {
	Col    string `json:"col"`
	Name   string `json:"name,omitzero"` // empty for the one of the column
	Role   Role   `json:"role,omitzero"`
	Color  string `json:"color,omitzero"`
	Dashed bool   `json:"dashed,omitzero"`
	Area   bool   `json:"area,omitzero"`
}

// KPI is one number. Value, Sub and Delta are texts written by hand, used where there is
// no column.
type KPI struct {
	Label    string `json:"label,omitzero"` // empty for the name of the column
	Col      string `json:"col,omitzero"`
	Value    string `json:"value,omitzero"`
	SubCol   string `json:"subCol,omitzero"`
	Sub      string `json:"sub,omitzero"`
	DeltaCol string `json:"deltaCol,omitzero"`
	Delta    string `json:"delta,omitzero"`
	Dir      string `json:"dir,omitzero"` // up, down
	Tone     Tone   `json:"tone,omitzero"`
	Info     string `json:"info,omitzero"`
	Color    string `json:"color,omitzero"`
	// Invert: going down is good.
	Invert      bool         `json:"invert,omitzero"`
	Comparisons []Comparison `json:"comparisons,omitzero"`
}

// Comparison is a column to show under a number: how much it was, or how much it changed.
type Comparison struct {
	Col   string `json:"col"`
	Label string `json:"label,omitzero"` // empty for the name of the column
}

// Column of a table.
type Column struct {
	Key    string        `json:"key"`
	Label  string        `json:"label"`
	Align  Side          `json:"align,omitzero"`
	Mono   bool          `json:"mono,omitzero"`
	Strong bool          `json:"strong,omitzero"`
	Type   string        `json:"type,omitzero"` // badge
	Format *model.Format `json:"format,omitzero"`
}

// Goal is a target for a period of whole days, both included.
type Goal struct {
	Field  string  `json:"field"`
	From   string  `json:"from"` // YYYY-MM-DD
	To     string  `json:"to"`
	Target float64 `json:"target"`
}

// Drill is what a click on the chart does.
type Drill struct {
	Enabled bool         `json:"enabled"`
	Mode    string       `json:"mode"`          // filter, dashboard, url
	Emit    []Emit       `json:"emit,omitzero"` // empty for every dimension
	Target  *DrillTarget `json:"target,omitzero"`
}

// Emit sends the value of a dimension or column to a filter.
type Emit struct {
	From string `json:"from"`
	As   string `json:"as,omitzero"` // empty for the same name
}

type DrillTarget struct {
	Dashboard   string            `json:"dashboard,omitzero"`
	Params      map[string]string `json:"params,omitzero"`
	URLTemplate string            `json:"urlTemplate,omitzero"`
	NewTab      bool              `json:"newTab,omitzero"`
}
