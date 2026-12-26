// Package widget holds what somebody chose for one chart, table or number of a
// dashboard: the question and how the answer is shown.
package widget

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"

	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/target"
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

	Pie       Type = "pie"
	Waterfall Type = "waterfall"
	Heatmap   Type = "heatmap"
	Calendar  Type = "calendar"
	Brazil    Type = "map_br" // or another region, by Style.Region
	PointsMap Type = "map_points"
	Radar     Type = "radar"
	Treemap   Type = "treemap"
	Sunburst  Type = "sunburst"
	Sankey    Type = "sankey"
	BoxPlot   Type = "boxplot"
	Gantt     Type = "gantt"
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
	// Report is for a table that goes on pages in its own way.
	Report *Report `json:"report,omitzero"`
	// Points is what a click on a number may open besides the Drill.
	Points *Points `json:"points,omitzero"`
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

	Legend     string `json:"legend,omitzero"` // auto, bottom, right, off
	ShowValues bool   `json:"showValues,omitzero"`
	// Labels of the dimensions, by field. Only the browser reads them.
	Labels map[string]string `json:"labels,omitzero"`

	// Formats of the columns, instead of Format.
	Formats    map[string]*model.Format `json:"formats,omitzero"`
	Conditions []Condition              `json:"conditions,omitzero"`
	Goals      []GoalLine               `json:"goals,omitzero"`
	// Mix is for a number that is made with the ones of other widgets.
	Mix       *Mix  `json:"mix,omitzero"`
	TrendLine bool  `json:"trendLine,omitzero"`
	Axes      *Axes `json:"axes,omitzero"`
	// ByYear draws each year of a chart over time as a series.
	ByYear bool `json:"byYear,omitzero"`
	// Percent stacks the part that each series is of the whole.
	Percent bool `json:"percent,omitzero"`
	// Order has the labels that come first, in their order.
	Order      []string `json:"order,omitzero"`
	TotalLabel string   `json:"totalLabel,omitzero"` // of a waterfall
	Scale      Scale    `json:"scale,omitzero"`      // of a heat map, a calendar or a map
	Middle     *float64 `json:"middle,omitzero"`     // of a Scale with two sides
	// Region of a map: the UF of the municipalities to show, one of the others of the package
	// places, or the ULID of a map of the organization. The states of Brazil when empty.
	Region string `json:"region,omitzero"`
	// Cells is how many squares go across a map of points, instead of a pin for each one.
	Cells int `json:"cells,omitzero"`
	// Panels draws each series in its own chart, one next to the other.
	Panels bool `json:"panels,omitzero"`
	// Tooltip has columns that are only written when somebody points at the chart.
	Tooltip []string `json:"tooltip,omitzero"`
	// Template is how each row of a list is written, in Markdown, with {{column}} for its values
	// and {{#}} for its place.
	Template string `json:"template,omitzero"`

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
	Grid       *Grid           `json:"grid,omitzero"`  // of a table
	// HTML draws the rows of a table in its own way, with scripts. The page of the reader only has it
	// inside of a frame, and package owncode says whether it runs.
	HTML string `json:"html,omitzero"`
}

// Grid is how the rows and the columns of a table are laid out.
type Grid struct {
	// Freeze is how many columns stay in place when the others move, or nil for the first.
	Freeze  *int           `json:"freeze,omitzero"`
	Stripes bool           `json:"stripes,omitzero"`
	Numbers bool           `json:"numbers,omitzero"` // of the rows, from the first one of the table
	Wrap    bool           `json:"wrap,omitzero"`    // a long text goes on in the next line
	List    bool           `json:"list,omitzero"`    // each row as a card
	Widths  map[string]int `json:"widths,omitzero"`  // in pixels, by column
}

const maxFrozen, minWidth, maxWidth = 5, 48, 800

// Of is the grid of a table that has only these columns.
func (g *Grid) Of(columns []string) *Grid {
	if g == nil {
		return nil
	}
	grid := *g
	grid.Widths = only(g.Widths, func(name string) bool { return !slices.Contains(columns, name) })

	return &grid
}

// Mix makes one number with the ones that the card asks for and the ones that other widgets show.
type Mix struct {
	Formula string `json:"formula"` // in the language of a metric made of others
	// Cards have the ULID of each other widget, by its name in the formula.
	Cards  map[string]string `json:"cards"`
	Label  string            `json:"label,omitzero"`
	Format *model.Format     `json:"format,omitzero"`
}

// Limits are the ULIDs of the other widgets whose numbers the card is read against: as a goal, as
// the end of a band or in a rule of color.
func (s *Style) Limits() []string {
	var cards []string
	add := func(card string) {
		if card != "" && !slices.Contains(cards, card) {
			cards = append(cards, card)
		}
	}
	for _, line := range s.Goals {
		add(line.Card)
	}
	for _, zone := range s.Zones {
		add(zone.Card)
	}
	for _, condition := range s.Conditions {
		add(condition.Card)
	}

	return cards
}

// Settle puts the numbers of other widgets in the places of their names, and tells how many places
// had none. A band without its number takes the others with it, and so does a rule with the ones of
// its column: the next one would take its place, and say something else.
func (s *Style) Settle(numbers map[string]float64) (left int) {
	var goals []GoalLine
	for _, line := range s.Goals {
		if line.Card != "" {
			number, ok := numbers[line.Card]
			if !ok {
				left++
				continue
			}
			line.Card, line.Value = "", &number
		}
		goals = append(goals, line)
	}
	zones, hasZones := slices.Clone(s.Zones), true
	for i := range zones {
		if card := zones[i].Card; card != "" {
			number, ok := numbers[card]
			hasZones = hasZones && ok
			zones[i].Card, zones[i].UpTo = "", &number
		}
	}
	if !hasZones {
		zones, left = nil, left+1
	}
	conditions, unknown := slices.Clone(s.Conditions), map[string]bool{}
	for i := range conditions {
		if c := &conditions[i]; c.Card != "" {
			number, ok := numbers[c.Card]
			if !ok {
				unknown[c.Col] = true
			}
			c.Card, c.Value = "", number
		}
	}
	conditions = slices.DeleteFunc(conditions, func(c Condition) bool { return c.Kind == RuleCondition && unknown[c.Col] })
	s.Goals, s.Zones, s.Conditions = goals, zones, conditions

	return left + len(unknown)
}

// Borrowed are the ones of Limits, and the ones that the card makes a number with.
func (s *Style) Borrowed() []string {
	cards := s.Limits()
	if s.Mix != nil {
		for _, name := range slices.Sorted(maps.Keys(s.Mix.Cards)) {
			cards = append(cards, s.Mix.Cards[name])
		}
	}

	return cards
}

// Condition colors the numbers of a column.
type Condition struct {
	Col  string        `json:"col"`
	Kind ConditionKind `json:"kind"`

	// A rule compares the number with Value, a number or a text, with another column, or with the
	// number that another widget shows.
	Op       string   `json:"op,omitzero"`
	Value    any      `json:"value,omitzero"`
	To       *float64 `json:"to,omitzero"` // the end of between
	ValueCol string   `json:"valueCol,omitzero"`
	Card     string   `json:"card,omitzero"` // the ULID of the other widget
	Tone     Tone     `json:"tone,omitzero"`
	Label    string   `json:"label,omitzero"` // what the color means

	// A scale and a bar go from Min to Max, or from the least to the most there is.
	Scale  Scale    `json:"scale,omitzero"`
	Min    *float64 `json:"min,omitzero"`
	Max    *float64 `json:"max,omitzero"`
	Middle *float64 `json:"middle,omitzero"` // of a scale with two sides, zero when nil
	Invert bool     `json:"invert,omitzero"` // the least is the best
}

type ConditionKind string

const (
	RuleCondition  ConditionKind = "rule"
	ScaleCondition ConditionKind = "scale"
	BarCondition   ConditionKind = "bar"
)

// Scale is how the size of a number becomes a color.
type Scale string

const (
	Intensity Scale = "intensity" // one color, stronger for more
	GoodBad   Scale = "good_bad"  // two, on the sides of a middle
)

// RuleOps are how a rule may compare.
var RuleOps = []string{"=", "!=", ">", ">=", "<", "<=", "between", "contains", "is_null", "is_not_null"}

// numberOps are the ones that compare with one number.
var numberOps = []string{"=", "!=", ">", ">=", "<", "<="}

// GoalLine is a number to reach: a fixed one, the one of a column, which is then not drawn as
// one more series, the one that a goal of the organization has for each period, or the one that
// another card shows.
type GoalLine struct {
	Value *float64 `json:"value,omitzero"`
	Col   string   `json:"col,omitzero"`
	Set   string   `json:"set,omitzero"`  // the ULID of the goal
	Card  string   `json:"card,omitzero"` // the ULID of the other widget
	Label string   `json:"label,omitzero"`
	Of    string   `json:"of,omitzero"` // the number it is for, where there are many
}

// AxisScale is how far apart two numbers are. Without one, twice the number is twice as far.
type AxisScale string

const (
	Logarithm AxisScale = "log"
	Power     AxisScale = "power" // the square root, which also takes zero and negatives
)

// Axes are how the numbers of a chart are measured.
type Axes struct {
	X     string    `json:"x,omitzero"` // titles
	Y     string    `json:"y,omitzero"`
	Min   *float64  `json:"min,omitzero"`
	Max   *float64  `json:"max,omitzero"`
	Zero  *bool     `json:"zero,omitzero"` // false to begin near the least number
	Scale AxisScale `json:"scale,omitzero"`
	Ticks int       `json:"ticks,omitzero"` // about how many marks
}

// ReaderNotes tell the reader of a dashboard what a number means.
type ReaderNotes struct {
	Definition string `json:"definition,omitzero"`
	Source     string `json:"source,omitzero"`
}

// Zone colors a gauge up to a number: a fixed one, a part of the end of the gauge, from 0 to 1,
// the one of a column, or the one that another widget shows.
type Zone struct {
	UpTo  *float64 `json:"upTo,omitzero"`
	Share *float64 `json:"share,omitzero"`
	Col   string   `json:"col,omitzero"`
	Card  string   `json:"card,omitzero"` // the ULID of the other widget
	Tone  Tone     `json:"tone"`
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
	ToCol     string   `json:"toCol,omitzero"`    // where a flow goes, from LabelCol
	SplitCol  string   `json:"splitCol,omitzero"` // each value of it is a series
	StartCol  string   `json:"startCol,omitzero"`
	EndCol    string   `json:"endCol,omitzero"`
	Levels    []string `json:"levels,omitzero"` // of a tree, from the outside
	LatCol    string   `json:"latCol,omitzero"` // of a map of points, with LngCol or with only PostalCol
	LngCol    string   `json:"lngCol,omitzero"`
	PostalCol string   `json:"postalCol,omitzero"`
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

// Goal is a target for a period of whole days, both included. Instead of all that, it may be
// the one that a goal of the organization has for the period of today.
type Goal struct {
	Field  string      `json:"field,omitzero"`
	From   string      `json:"from,omitzero"` // YYYY-MM-DD
	To     string      `json:"to,omitzero"`
	Target float64     `json:"target,omitzero"`
	Kind   target.Kind `json:"kind,omitzero"` // empty to reach it

	Set  string `json:"set,omitzero"`  // the ULID of the goal
	Unit string `json:"unit,omitzero"` // of target.Units
}

// Drill is what a click on the chart does.
type Drill struct {
	Enabled bool         `json:"enabled"`
	Mode    string       `json:"mode"`          // filter, dashboard, url, levels, none
	Emit    []Emit       `json:"emit,omitzero"` // empty for every dimension
	Target  *DrillTarget `json:"target,omitzero"`
	// Levels are the groups that a click goes through, one after the other.
	Levels []sqlgen.Dimension `json:"levels,omitzero"`
	// Columns of a table have a click of their own, by their names.
	Columns map[string]*Drill `json:"columns,omitzero"`
}

// Points is what the author lets a reader open from a point of the card. Members of the
// organization may also open the rest of the model, as far as they may read it.
type Points struct {
	Records []string           `json:"records,omitzero"` // the fields to show of the rows behind a number
	By      []sqlgen.Dimension `json:"by,omitzero"`      // the groups to break a number by
	Outside []Opening          `json:"outside,omitzero"` // what who has no account may do too
}

// Opening is one thing to do with a point.
type Opening string

const (
	OpenFilter  Opening = "filter"
	OpenRecords Opening = "records"
	OpenBy      Opening = "by"
	OpenZoom    Opening = "zoom"
)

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
