// Package block turns the rows of an answer into what the studio draws. The names and
// the shapes in JSON are the ones of frontend/src/shared/blocks/types.ts.
package block

import (
	"encoding/json/jsontext"
	"math"

	"app/engine/model"
	"app/engine/target"
	"app/engine/widget"
)

// The types nobody chooses: a pivot has its own spec, and a callout says why there is
// nothing to draw.
const (
	PivotType   widget.Type = "pivot"
	CalloutType widget.Type = "callout"
)

// Block is a pointer to one of the structs that have a Header.
type Block interface{ header() Header }

type Header struct {
	Type widget.Type `json:"type"`
	// LabelFormat is how to write the labels, when they are dates or numbers that stand for a
	// name.
	LabelFormat *model.Format `json:"labelFormat,omitzero"`
	// SeriesFormat is the same for the names of the series, up to their " · ".
	SeriesFormat *model.Format `json:"seriesFormat,omitzero"`
	Notices      []Notice      `json:"notices,omitzero"`
	Extras       []Extra       `json:"extras,omitzero"`
	// Partial says that rows without a number were left out. The studio does not draw
	// that, but nobody may take the first or the last item for the first or last row.
	Partial bool `json:"-"`
}

func (h Header) header() Header { return h }

// HasNames tells whether the labels of a block are numbers that stand for a name.
func HasNames(b Block) bool { return b != nil && b.header().LabelFormat.IsName() }

// LabelFormats are how to write each group of a block, from the outermost, and across is for
// the ones on the top of a heat map. Nil is for as they are.
func LabelFormats(b Block) (groups []*model.Format, across *model.Format) {
	if b == nil {
		return nil, nil
	}
	first := b.header().LabelFormat
	switch b := b.(type) {
	case *Heatmap:
		return []*model.Format{b.YFormat}, first
	case *Tree:
		return append([]*model.Format{first}, b.LevelFormats...), nil
	case *Sankey:
		return []*model.Format{first, b.ToFormat}, nil
	}

	return []*model.Format{first}, nil
}

// Callout is a message in place of a chart.
type Callout struct {
	Header
	Intent string `json:"intent"`
	Text   string `json:"text"`
}

type KPIs struct {
	Header
	Items     []KPI  `json:"items"`
	Variant   string `json:"variant,omitzero"`
	EmptyText string `json:"emptyText,omitzero"`
	Columns   int    `json:"columns,omitzero"`
}

// KPI is one number, as text. An empty Value is drawn as missing.
type KPI struct {
	Label  string        `json:"label"`
	Col    string        `json:"-"` // as in ValueSeries
	Value  string        `json:"value"`
	Sub    string        `json:"sub,omitzero"`
	Delta  string        `json:"delta,omitzero"`
	Dir    string        `json:"dir,omitzero"`
	Tone   widget.Tone   `json:"tone,omitzero"`
	Format *model.Format `json:"format,omitzero"`
	Info   string        `json:"info,omitzero"`
	Color  string        `json:"color,omitzero"`
	Look   *Look         `json:"look,omitzero"`
	K      Keys          `json:"k,omitzero"`

	Comparisons []Comparison `json:"comparisons,omitzero"`
}

// Comparison is under a number. Dir and Tone are for the ones that say how much it changed.
type Comparison struct {
	Label  string        `json:"label"`
	Value  string        `json:"value"` // empty when there is nothing to compare with
	Format *model.Format `json:"format,omitzero"`
	Dir    string        `json:"dir,omitzero"` // up, down
	Tone   widget.Tone   `json:"tone,omitzero"`
	// Goal says that Value is one, and Reached how much of it there is: 1 for all.
	Goal    bool     `json:"goal,omitzero"`
	Reached *float64 `json:"reached,omitzero"`
}

// Item is one labeled number: a bar, a slice or a step.
type Item struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Color string  `json:"color,omitzero"`
	K     Keys    `json:"k,omitzero"`
}

type Bar struct {
	Header
	Horizontal bool          `json:"horizontal"`
	Data       []Item        `json:"data"`
	Title      string        `json:"title,omitzero"`
	Unit       string        `json:"unit,omitzero"`
	Format     *model.Format `json:"format,omitzero"`
	// Histogram: the bars are ranges that follow one another, without space between them.
	Histogram bool `json:"histogram,omitzero"`
	Marks
	Shown
	Guides
}

// Marks are the events of the timelines that happened along a time axis.
type Marks struct {
	Events        []Event `json:"events,omitzero"`
	EventsDropped int     `json:"eventsDropped,omitzero"` // how many more there were
}

type Event struct {
	ID          string `json:"id"`
	X           int    `json:"x"` // the position on the axis
	Title       string `json:"title"`
	Date        string `json:"date"` // on the clock of the organization, never without a time
	AllDay      bool   `json:"allDay"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
	Timeline    string `json:"timeline"`
	Description string `json:"description,omitzero"`
	// Number is what a card showed then, or how a goal ended.
	Number *EventNumber `json:"number,omitzero"`
}

type EventNumber struct {
	Label  string        `json:"label"`
	Value  float64       `json:"value"`
	Format *model.Format `json:"format,omitzero"`
	Target *float64      `json:"target,omitzero"`
}

// Donut is a pie too, by its type.
type Donut struct {
	Header
	Data        []Item        `json:"data"`
	Title       string        `json:"title,omitzero"`
	Format      *model.Format `json:"format,omitzero"`
	CenterValue string        `json:"centerValue,omitzero"`
	CenterLabel string        `json:"centerLabel,omitzero"`
	Shown
}

type Funnel struct {
	Header
	Steps  []Item        `json:"steps"`
	Title  string        `json:"title,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Format *model.Format `json:"format,omitzero"`
	Shown
}

type Stages struct {
	Header
	Steps       []Item        `json:"steps"`
	Title       string        `json:"title,omitzero"`
	Unit        string        `json:"unit,omitzero"`
	Format      *model.Format `json:"format,omitzero"`
	WidthMode   string        `json:"widthMode,omitzero"`
	IndentPct   *int          `json:"indentPct,omitzero"`
	Annotations []Gap         `json:"annotations,omitzero"`
}

// Gap is what is written between a step and the next one.
type Gap struct {
	After  int               `json:"after"`
	Kind   widget.Annotation `json:"kind"`
	Value  float64           `json:"value"`
	Note   string            `json:"note,omitzero"`
	Dir    string            `json:"dir,omitzero"`
	Tone   widget.Tone       `json:"tone,omitzero"`
	Format *model.Format     `json:"format,omitzero"`
}

// Bars has a value of each series for each category.
type Bars struct {
	Header
	Categories []string      `json:"categories"`
	Series     []ValueSeries `json:"series"`
	Stacked    bool          `json:"stacked,omitzero"`
	Percent    bool          `json:"percent,omitzero"` // the bars are the Shares
	Horizontal bool          `json:"horizontal,omitzero"`
	Title      string        `json:"title,omitzero"`
	Unit       string        `json:"unit,omitzero"`
	K          []Keys        `json:"k,omitzero"`
	Marks
	Shown
	Guides
}

type ValueSeries struct {
	Name    string        `json:"name"`
	Col     string        `json:"-"` // which stays when somebody changes the name
	Color   string        `json:"color"`
	Values  []float64     `json:"values"`
	Missing []int         `json:"missing,omitzero"` // the values that are zero because there was none
	Shares  []float64     `json:"shares,omitzero"`  // of the whole of each category, from 0 to 1
	Format  *model.Format `json:"format,omitzero"`
	K       Keys          `json:"k,omitzero"` // the group and the metric of the series, in a point
}

// Line is a line or an area chart.
type Line struct {
	Header
	XLabels []string      `json:"xLabels"`
	Series  []PointSeries `json:"series"`
	Title   string        `json:"title,omitzero"`
	Unit    string        `json:"unit,omitzero"`
	Percent bool          `json:"percent,omitzero"` // as in Bars
	K       []Keys        `json:"k,omitzero"`
	Marks
	Shown
	Guides
}

// PointSeries has nil where the chart gives no such choice.
type PointSeries struct {
	Name    string        `json:"name"`
	Col     string        `json:"-"` // as in ValueSeries
	Color   string        `json:"color"`
	Points  []float64     `json:"points"`
	Missing []int         `json:"missing,omitzero"` // as in ValueSeries
	Shares  []float64     `json:"shares,omitzero"`
	Dashed  *bool         `json:"dashed,omitzero"`
	Area    *bool         `json:"area,omitzero"`
	Format  *model.Format `json:"format,omitzero"`
	K       Keys          `json:"k,omitzero"` // as in ValueSeries
}

type Combo struct {
	Header
	Categories []string      `json:"categories"`
	Bars       []ValueSeries `json:"bars"`
	Lines      []PointSeries `json:"lines"`
	DualAxis   bool          `json:"dualAxis"`
	Title      string        `json:"title,omitzero"`
	Unit       string        `json:"unit,omitzero"`
	K          []Keys        `json:"k,omitzero"`
	Marks
	Shown
	Guides
}

// Zone colors a gauge up to a number.
type Zone struct {
	UpTo float64     `json:"upTo"`
	Tone widget.Tone `json:"tone"`
}

type Gauge struct {
	Header
	Value  float64       `json:"value"`
	Max    float64       `json:"max"`
	Title  string        `json:"title,omitzero"`
	Min    *float64      `json:"min,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Label  string        `json:"label,omitzero"`
	Format *model.Format `json:"format,omitzero"`
	Zones  []Zone        `json:"zones,omitzero"`
	Goal   *widget.Goal  `json:"goal,omitzero"`
	// Pace is how far along the goal is today.
	Pace *target.Progress `json:"pace,omitzero"`
}

type Table struct {
	Header
	Columns    []widget.Column `json:"columns"`
	Rows       TableRows       `json:"rows"`
	Title      string          `json:"title,omitzero"`
	Note       string          `json:"note,omitzero"`
	K          []Keys          `json:"k,omitzero"`
	GroupBy    string          `json:"groupBy,omitzero"`
	Totals     []string        `json:"totals,omitzero"`
	GrandTotal *bool           `json:"grandTotal,omitzero"`
	// Sums are the totals of every row, when these are only some of them.
	Sums map[string]any `json:"sums,omitzero"`
	// TotalRow and SubtotalRows are the totals of the columns whose numbers do not add up. One
	// that is not there is not known, and is left empty.
	TotalRow     Keys          `json:"totalRow,omitzero"`
	SubtotalRows []SubtotalRow `json:"subtotalRows,omitzero"`
	Looks        []ColumnLooks `json:"looks,omitzero"`
	Grid         *widget.Grid  `json:"grid,omitzero"`
	// HTML draws the rows in place of the table. It is for who may run it: see package owncode.
	HTML string `json:"html,omitzero"`
}

// SubtotalRow is of the rows with one value of GroupBy.
type SubtotalRow struct {
	Group  string `json:"group"`
	Values Keys   `json:"values"`
}

// TableRows has the cells in the order of the columns of the table: string, int64 or
// float64. In JSON each row is an object.
type TableRows struct {
	Cells [][]any
	keys  []string
}

// RowsOf are the ones of a table that is not the answer of a query. The keys are the ones of its columns.
func RowsOf(keys []string, cells [][]any) TableRows { return TableRows{cells, keys} }

func (r TableRows) MarshalJSONTo(encoder *jsontext.Encoder) error {
	names := make([]jsontext.Token, len(r.keys))
	seen := map[string]bool{}
	for i, key := range r.keys {
		if !seen[key] {
			names[i] = jsontext.String(key)
		}
		seen[key] = true
	}

	if err := encoder.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, cells := range r.Cells {
		if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		for i, name := range names {
			if name.Kind() != '"' {
				continue // the same column again
			}
			if err := write(encoder, name, scalar(cells[i])); err != nil {
				return err
			}
		}
		if err := encoder.WriteToken(jsontext.EndObject); err != nil {
			return err
		}
	}

	return encoder.WriteToken(jsontext.EndArray)
}

type List struct {
	Header
	Items  []ListItem    `json:"items"`
	Title  string        `json:"title,omitzero"`
	Format *model.Format `json:"format,omitzero"` // of the numbers on the right
	// Template is as in widget.Style, and Fields are the columns that it has.
	Template string      `json:"template,omitzero"`
	Fields   []ListField `json:"fields,omitzero"`
}

type ListField struct {
	Key    string        `json:"key"`
	Format *model.Format `json:"format,omitzero"`
}

type ListItem struct {
	Title string `json:"title"`
	Sub   string `json:"sub,omitzero"`
	Right string `json:"right,omitzero"`
	// Values are the ones of the fields of a template, in their order.
	Values []any `json:"values,omitzero"`
}

type Progress struct {
	Header
	Items  []ProgressItem `json:"items"`
	Title  string         `json:"title,omitzero"`
	Format *model.Format  `json:"format,omitzero"`
}

type ProgressItem struct {
	Label string   `json:"label"`
	Value float64  `json:"value"`
	Max   *float64 `json:"max,omitzero"`
	Sub   string   `json:"sub,omitzero"`
}

type Scatter struct {
	Header
	Points    []Point      `json:"points"`
	Title     string       `json:"title,omitzero"`
	XLabel    string       `json:"xLabel,omitzero"`
	YLabel    string       `json:"yLabel,omitzero"`
	PointSize *float64     `json:"pointSize,omitzero"`
	Axes      *widget.Axes `json:"axes,omitzero"`
	Goals     []Target     `json:"goals,omitzero"`
	// TrendLine is from the first point to the last.
	TrendLine *[2][2]float64 `json:"trendLine,omitzero"`
}

type Point struct {
	X     float64  `json:"x"`
	Y     float64  `json:"y"`
	Label string   `json:"label,omitzero"`
	Size  *float64 `json:"size,omitzero"`
	Color string   `json:"color,omitzero"`
}

// Trend is the last value of a series next to the one before it.
type Trend struct {
	Header
	Value         float64       `json:"value"`
	Points        []float64     `json:"points"`
	Missing       []int         `json:"missing,omitzero"` // as in ValueSeries
	Invert        bool          `json:"invert"`
	Title         string        `json:"title,omitzero"`
	Label         string        `json:"label,omitzero"`
	Unit          string        `json:"unit,omitzero"`
	Format        *model.Format `json:"format,omitzero"`
	PreviousValue *float64      `json:"previousValue,omitzero"`
	DeltaPct      *float64      `json:"deltaPct,omitzero"`
	XLabels       []string      `json:"xLabels,omitzero"`
	Info          string        `json:"info,omitzero"`
	Caption       string        `json:"caption,omitzero"`
	Accent        string        `json:"accent,omitzero"`
	Variant       string        `json:"variant,omitzero"`
	Spark         string        `json:"spark,omitzero"`
	Comparisons   []Comparison  `json:"comparisons,omitzero"`
	Look          *Look         `json:"look,omitzero"`
	Marks
}

// Pivot is a dense matrix. A line of cells has every measure of the first column group,
// then every one of the second, and so on.
type Pivot struct {
	Header
	RowFields  []string   `json:"rowFields"`
	ColFields  []string   `json:"colFields"`
	RowHeaders [][]string `json:"rowHeaders"`
	ColHeaders [][]string `json:"colHeaders"`
	Measures   []Measure  `json:"measures"`
	Cells      [][]Cell   `json:"cells"`
	Title      string     `json:"title,omitzero"`
	// The filter a click on a header fills, nil for none.
	KRowKeys     []*string  `json:"kRowKeys,omitzero"`
	KColKeys     []*string  `json:"kColKeys,omitzero"`
	RowTotals    [][]Cell   `json:"rowTotals,omitzero"`
	ColTotals    []Cell     `json:"colTotals,omitzero"`
	GrandTotal   []Cell     `json:"grandTotal,omitzero"`
	RowSubtotals []Subtotal `json:"rowSubtotals,omitzero"`
	// RowFormats and ColFormats are as LabelFormat, for the headers of each field.
	RowFormats []*model.Format `json:"rowFormats,omitzero"`
	ColFormats []*model.Format `json:"colFormats,omitzero"`
	Looks      [][]*Look       `json:"looks,omitzero"` // in the places of Cells
}

type Measure struct {
	Key    string        `json:"key"`
	Label  string        `json:"label"`
	Format *model.Format `json:"format,omitzero"`
}

// Subtotal is of the rows whose headers start with Path.
type Subtotal struct {
	Path  []string `json:"path"`
	Cells []Cell   `json:"cells"`
	Total []Cell   `json:"total"`
}

// Cell is a number, or NaN where there is nothing.
type Cell float64

func (c Cell) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if math.IsNaN(float64(c)) {
		return encoder.WriteToken(jsontext.Null)
	}

	return encoder.WriteToken(jsontext.Float(float64(c)))
}

// Keys are the values a click sends to the filters, and what says which point it is on. It is
// an object in JSON.
type Keys []Key

type Key struct {
	Name  string
	Value any // bool, int64, float64 or string
}

func (k Keys) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, key := range k {
		if err := write(encoder, jsontext.String(key.Name), scalar(key.Value)); err != nil {
			return err
		}
	}

	return encoder.WriteToken(jsontext.EndObject)
}

func write(encoder *jsontext.Encoder, name, value jsontext.Token) error {
	if err := encoder.WriteToken(name); err != nil {
		return err
	}

	return encoder.WriteToken(value)
}

func scalar(value any) jsontext.Token {
	switch value := value.(type) {
	case string:
		return jsontext.String(value)
	case int64:
		return jsontext.Int(value)
	case float64:
		return jsontext.Float(value)
	case bool:
		return jsontext.Bool(value)
	}

	return jsontext.Null
}
