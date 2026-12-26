package block

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/places"
	"app/engine/result"
	"app/engine/target"
	"app/engine/widget"
)

// Data is the answer of a query, normalized: its cells are nil, bool, int64, float64,
// string and result.Binary.
type Data struct {
	Columns []Column
	Rows    [][]any
}

type Column struct {
	Name   string
	Label  string // empty for the name
	Of     string // the column that this one is a calculation about
	Group  bool   // it is a dimension of a model
	Bucket string // of a dimension with dates: day, week, month, quarter, year
	Hidden bool   // it is only there for a goal
	Type   result.Type
	Format *model.Format // nil when nothing is known about it
}

// InferFormats gives one to the numbers whose name and values prove what they are, and to the
// texts that are all dates, for a query that has no model to say it. Amounts are in this
// currency, empty for unknown.
func (d *Data) InferFormats(currency string) {
	for i := range d.Columns {
		column := &d.Columns[i]
		if column.Format != nil {
			continue
		}
		if column.Type == result.String {
			switch areDays, areMonths := result.Dates(d.Rows, i); {
			case areDays:
				column.Format = &model.Format{Kind: "date"}
			case areMonths:
				column.Format = &model.Format{Kind: "date", FormatOptions: model.FormatOptions{Date: "month"}}
			}

			continue
		}
		field := model.Field{SemanticType: result.Meaning(column.Name, column.Type, d.Rows, i)}
		column.Format = field.Format()
		if field.SemanticType == "currency" {
			column.Format.Currency = currency
		}
	}
}

// FirstDay puts the rows that go along the days of a week from the first one that the
// organization chose. The databases know them from Monday.
func (d *Data) FirstDay() {
	at := slices.IndexFunc(d.Columns, func(column Column) bool { return column.Format != nil && column.Format.First != 0 })
	if at < 0 {
		return
	}
	compare := func(place func(float64) float64) func(a, b []any) int {
		return func(a, b []any) int {
			one, hasOne := number(a[at])
			other, hasOther := number(b[at])
			if !hasOne || !hasOther { // null is below every value
				return cmp.Compare(map[bool]int{true: 1}[hasOne], map[bool]int{true: 1}[hasOther])
			}

			return cmp.Compare(place(one), place(other))
		}
	}
	monday, first := compare(func(day float64) float64 { return day }), compare(d.Columns[at].Format.Place)
	if slices.IsSortedFunc(d.Rows, monday) {
		d.Rows = slices.Clone(d.Rows) // the ones of a kept answer are shared
		slices.SortStableFunc(d.Rows, first)
	} else if slices.IsSortedFunc(d.Rows, func(a, b []any) int { return monday(b, a) }) {
		d.Rows = slices.Clone(d.Rows)
		slices.SortStableFunc(d.Rows, func(a, b []any) int { return first(b, a) })
	}
}

// Spec is what somebody chose for the answer.
type Spec struct {
	Type  widget.Type
	Style widget.Style
	Map   *widget.Map   // nil to choose the columns by their types
	Goal  *widget.Goal  // of a gauge
	Today time.Time     // for the pace of the goal
	Emit  []widget.Emit // the columns a click sends to the filters
	// Totals are the ones of a table, or nil when its rows are enough or cannot give them.
	Totals *Totals
	// Notices are the ones of who asks, before the ones of the chart.
	Notices []Notice
	// Points are the columns that say which point of the chart was clicked, by names that
	// begin with @. A number also says which metric it is of.
	Points []widget.Emit
	// Region is the map of the organization that Style.Region is of.
	Region *places.Region
	// Postal finds the postal codes of a map of points. Without it there is no table of them.
	Postal *places.Postal
}

// Totals are the metrics of an answer again, for all of its rows and for the ones with each
// value of the column that a table is grouped by. The first Dimensions columns of the
// answer are not metrics.
type Totals struct {
	Dimensions int
	All        []any
	Groups     [][]any // each with the value first
}

// Build draws the answer. Every row that has a number is drawn, even without a label.
func Build(data Data, spec Spec) (Block, error) {
	if len(data.Rows) == 0 && spec.Type != widget.Table {
		return NoResults(), nil
	}
	data.Columns = dated(data.Columns)
	if spec.Map == nil {
		spec.Map = AutoMap(spec.Type, drawn(data.Columns, &spec.Style))
	}
	b := &builder{Data: data, style: &spec.Style, header: Header{Type: spec.Type, Notices: spec.Notices}, totals: spec.Totals, own: spec.Region, postal: spec.Postal}
	for _, emit := range spec.Emit {
		if column := b.find(emit.From); column >= 0 {
			b.emit = append(b.emit, emitted{column, emit.As})
		}
	}
	if spec.Points != nil {
		b.points = map[string]Keys{}
		for _, point := range spec.Points {
			b.emit = append(b.emit, emitted{b.find(point.From), point.As})
		}
	}

	switch spec.Type {
	case widget.KPIs:
		return b.kpis(spec.Map)
	case widget.Bar, widget.Donut, widget.Pie, widget.Funnel, widget.Stages, widget.Waterfall:
		return b.items(spec.Map)
	case widget.Histogram:
		return b.histogram(spec.Map)
	case widget.Bars:
		return b.bars(spec.Map)
	case widget.Line, widget.Area:
		return b.line(spec.Map)
	case widget.Combo:
		return b.combo(spec.Map)
	case widget.Gauge:
		return b.gauge(spec.Map, spec.Goal, spec.Today)
	case widget.Table:
		return b.table(spec.Map)
	case widget.List:
		return b.list(spec.Map)
	case widget.Progress:
		return b.progress(spec.Map)
	case widget.Scatter:
		return b.scatter(spec.Map)
	case widget.Trend:
		return b.trend(spec.Map)
	case widget.Radar:
		return b.radar(spec.Map)
	case widget.Heatmap:
		return b.heatmap(spec.Map)
	case widget.Calendar:
		return b.calendar(spec.Map)
	case widget.Brazil:
		return b.brazil(spec.Map)
	case widget.PointsMap:
		return b.pins(spec.Map)
	case widget.Treemap, widget.Sunburst:
		return b.tree(spec.Map)
	case widget.Sankey:
		return b.sankey(spec.Map)
	case widget.BoxPlot:
		return b.boxPlot(spec.Map)
	case widget.Gantt:
		return b.gantt(spec.Map)
	}

	return nil, failure.New(failure.InvalidWidget, fmt.Sprintf("Unsupported block type %q.", spec.Type),
		failure.Details("reason", "map", "type", string(spec.Type)))
}

// NoResults takes the place of a chart when the filters leave nothing.
func NoResults() *Callout {
	return &Callout{Header{Type: CalloutType}, "info", "No results for the current filters."}
}

type builder struct {
	Data
	style  *widget.Style
	header Header
	emit   []emitted
	totals *Totals
	own    *places.Region
	postal *places.Postal
	// points are what each series is of, by its column, or nil when nobody asks for points.
	points map[string]Keys
}

type emitted struct {
	column int
	as     string
}

func refuse(format string, args ...any) error {
	return failure.New(failure.InvalidWidget, fmt.Sprintf(format, args...), failure.Details("reason", "map"))
}

// nothing says that the columns are not there, or have nothing to draw.
func nothing() error {
	return refuse("The mapping did not produce a valid block — check that map/display reference columns present in the result.")
}

func (b *builder) find(name string) int {
	if name == "" {
		return -1
	}

	return slices.IndexFunc(b.Columns, func(column Column) bool { return column.Name == name })
}

// pair finds two columns a chart cannot do without.
func (b *builder) pair(first, second, message string) (int, int, error) {
	if first == "" || second == "" {
		return 0, 0, refuse(message, b.header.Type)
	}
	i, j := b.find(first), b.find(second)
	if i < 0 || j < 0 {
		return 0, 0, nothing()
	}

	return i, j, nil
}

func at(row []any, column int) any {
	if column < 0 {
		return nil
	}

	return row[column]
}

func (b *builder) format(column int) *model.Format {
	if column < 0 {
		return b.style.Format
	}
	c := b.Columns[column]
	if format := b.style.Formats[c.Name]; format != nil {
		return chosen(format, c.Format)
	}
	// One format for the whole widget is about its numbers, or about its dates.
	if format := b.style.Format; format != nil && (format.Kind == "date") == isDate(c) {
		return chosen(format, c.Format)
	}

	return c.Format
}

// amount is the format of a number that is sent as text. Only what counts something gets one:
// who shows it cannot tell 1379 seats from the year 1379.
func (b *builder) amount(column int) *model.Format {
	format := b.format(column)
	if column < 0 || format != nil {
		return format
	}
	if c := b.Columns[column]; c.Type == result.Number && !c.Group && !result.Names(c.Name) {
		return &model.Format{Kind: "number"}
	}

	return nil
}

func isDate(c Column) bool {
	return c.Type == result.Date || c.Type == result.Datetime || c.Format != nil && c.Format.Kind == "date"
}

// dated gives the dates that nobody formatted the look of their bucket.
func dated(columns []Column) []Column {
	columns = slices.Clone(columns)
	for i, c := range columns {
		if !isDate(c) || c.Format != nil {
			continue
		}
		columns[i].Format = &model.Format{Kind: "date"}
		switch c.Bucket {
		case "month", "quarter", "year":
			columns[i].Format.Date = model.DateStyle(c.Bucket)
		}
	}

	return columns
}

// name says that the labels of the chart are the ones of a column, and gives them.
func (b *builder) name(column int) []string {
	b.header.LabelFormat = b.labelFormat(column)

	return b.texts(column)
}

// labelFormat is how to write the labels of a column: only dates, and the numbers that stand
// for a name, are not written as they are.
func (b *builder) labelFormat(column int) *model.Format {
	if column < 0 || !isDate(b.Columns[column]) && !b.Columns[column].Format.IsName() {
		return nil
	}

	return b.format(column)
}

// chosen is the format that somebody chose for a column, or else its own. Whether the
// numbers can be added up is not a choice.
func chosen(format, own *model.Format) *model.Format {
	if format == nil || own.IsName() {
		return own
	}
	if own != nil && own.NoSum {
		same := *format
		same.NoSum = true

		return &same
	}

	return format
}

func (b *builder) label(column int) string {
	if column < 0 {
		return ""
	}

	return b.Columns[column].Label
}

func (b *builder) color(i int) string {
	if len(b.style.Colors) == 0 {
		return ""
	}

	return b.style.Colors[i%len(b.style.Colors)]
}

func (b *builder) keys(row []any) Keys {
	keys := make(Keys, 0, len(b.emit))
	for _, emit := range b.emit {
		if key, ok := emit.key(row); ok {
			keys = append(keys, key)
		}
	}

	return keys
}

// key is not ok without a value, but for a point: the rows without one are a group too.
func (e emitted) key(row []any) (Key, bool) {
	value := row[e.column]
	_, isBinary := value.(result.Binary)

	return Key{e.as, value}, !isBinary && (value != nil || strings.HasPrefix(e.as, "@"))
}

// metricKey names the metric of a number, for who asks for points.
const metricKey = "#"

// of says which metric the keys of a number are about.
func (b *builder) of(keys Keys, column string) Keys {
	if b.points == nil || column == "" {
		return keys
	}

	return append(keys, Key{metricKey, column})
}

// everyKeys is aligned with the rows.
func (b *builder) everyKeys() []Keys {
	if len(b.emit) == 0 {
		return nil
	}
	every := make([]Keys, len(b.Rows))
	for i, row := range b.Rows {
		every[i] = b.keys(row)
	}

	return every
}

func (b *builder) texts(column int) []string {
	texts := make([]string, len(b.Rows))
	for i, row := range b.Rows {
		texts[i] = text(row[column])
	}

	return texts
}

// numbers has one for each row, zero where there is none, to stay aligned with the
// labels. It is not ok when the column does not hold numbers.
func (b *builder) numbers(column int) (numbers []float64, missing []int, ok bool) {
	numbers = make([]float64, len(b.Rows))
	for i, row := range b.Rows {
		n, isNumber := number(row[column])
		numbers[i] = n
		if !isNumber {
			missing = append(missing, i)
		}
		ok = ok || isNumber || row[column] == nil
	}

	return numbers, missing, ok
}

func (b *builder) kpis(m *widget.Map) (Block, error) {
	if len(m.Items) == 0 {
		return nil, refuse("map.items[{label, col}] is required for kpis.")
	}
	row := b.Rows[0]
	block := &KPIs{
		Header: b.header, Variant: b.style.Variant, EmptyText: b.style.EmptyText, Columns: b.style.Columns,
	}
	for i, chosen := range m.Items {
		column := b.find(chosen.Col)
		item := KPI{
			K:     b.of(nil, chosen.Col),
			Label: cmp.Or(chosen.Label, b.label(column), chosen.Col), Col: chosen.Col, Value: chosen.Value, Sub: chosen.Sub, Delta: chosen.Delta,
			Dir: chosen.Dir, Tone: chosen.Tone, Info: chosen.Info, Format: b.amount(column),
			Color: cmp.Or(chosen.Color, b.color(i)), Comparisons: b.comparisons(chosen.Comparisons, row, chosen.Invert || b.style.Invert),
		}
		if chosen.Col != "" {
			item.Value = text(at(row, column))
		}
		if looks := b.looks(chosen.Col, b.Rows[:1]); looks != nil {
			item.Look = looks[0]
		}
		if item.Format == nil && len(item.Comparisons) > 0 { // written like the ones under it
			item.Format = &model.Format{Kind: "number"}
		}
		if chosen.SubCol != "" {
			item.Sub = text(at(row, b.find(chosen.SubCol)))
		}
		if chosen.DeltaCol != "" {
			item.Delta = text(at(row, b.find(chosen.DeltaCol)))
		}
		item.Comparisons = append(item.Comparisons, b.goals(chosen.Col, i == 0, item.Value, item.Format, row)...)
		block.Items = append(block.Items, item)
	}

	return block, nil
}

func (b *builder) comparisons(chosen []widget.Comparison, row []any, invert bool) []Comparison {
	var list []Comparison
	for _, c := range chosen {
		column := b.find(c.Col)
		comparison := Comparison{Label: cmp.Or(c.Label, b.label(column), c.Col), Value: text(at(row, column)), Format: b.amount(column)}
		if n, ok := number(at(row, column)); ok && n != 0 && comparison.Format != nil && comparison.Format.Signed {
			comparison.Dir, comparison.Tone = "up", widget.Positive
			if n < 0 {
				comparison.Dir = "down"
			}
			if n < 0 != invert {
				comparison.Tone = widget.Negative
			}
		}
		list = append(list, comparison)
	}

	return list
}

// looks are the ones of a column in some rows.
func (b *builder) looks(col string, rows [][]any) []*Look {
	column := b.find(col)
	if column < 0 {
		return nil
	}
	cells := func(column int) []any {
		cells := make([]any, len(rows))
		for i, row := range rows {
			cells[i] = row[column]
		}

		return cells
	}

	return paint(b.style.Conditions, col, cells(column), func(other string) []any {
		if column := b.find(other); column >= 0 {
			return cells(column)
		}

		return nil
	})
}

// goals are the ones of a number, to show under it.
func (b *builder) goals(col string, isFirst bool, value string, format *model.Format, row []any) []Comparison {
	var list []Comparison
	for _, goal := range b.style.Goals {
		if goal.Of != col && (goal.Of != "" || !isFirst) {
			continue
		}
		target, ok := b.target(goal, row)
		if !ok {
			continue
		}
		c := Comparison{Label: goal.Label, Value: text(target), Format: format, Goal: true}
		if n, ok := number(value); ok && target != 0 {
			c.Reached = new(round(n/target, 4))
		}
		list = append(list, c)
	}

	return list
}

// reached puts next to a number how much of its goal it is, as a ratio.
func (b *builder) reached(columns []widget.Column, from []int) ([]widget.Column, []int) {
	for _, goal := range b.style.Goals {
		i := slices.IndexFunc(from, func(column int) bool {
			if column < 0 {
				return false
			}
			c := b.Columns[column]

			return cmp.Or(goal.Of, c.Name) == c.Name && c.Name != goal.Col && c.Type == result.Number
		})
		if i < 0 {
			continue
		}
		column := Column{
			Name: columns[i].Key + " %", Label: strings.TrimSpace("% " + goal.Label), Type: result.Number,
			Format: &model.Format{Kind: "percent", NoSum: true},
		}
		for b.find(column.Name) >= 0 {
			column.Name += "%"
		}
		b.Rows = slices.Clone(b.Rows)
		for r, row := range b.Rows {
			var ratio any
			n, isNumber := number(row[from[i]])
			if target, ok := b.target(goal, row); isNumber && ok && target != 0 {
				ratio = round(n/target, 4)
			}
			b.Rows[r] = append(slices.Clone(row), ratio)
		}
		b.Columns = append(b.Columns, column)
		columns = slices.Insert(columns, i+1, widget.Column{Key: column.Name, Label: column.Label, Align: widget.Right})
		from = slices.Insert(from, i+1, len(b.Columns)-1)
	}

	return columns, from
}

func (b *builder) target(goal widget.GoalLine, row []any) (float64, bool) {
	if goal.Value != nil {
		return *goal.Value, true
	}

	return number(at(row, b.find(goal.Col)))
}

func (b *builder) items(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	b.arrange(label)
	b.keep(value)
	labels, color := b.name(label), b.find(m.ColorCol)
	items := make([]Item, 0, len(b.Rows))
	for i, row := range b.Rows {
		n, _ := number(row[value])
		item := Item{Label: labels[i], Value: n, Color: widget.SafeColor(text(at(row, color)))}
		if item.Color == "" {
			item.Color = b.color(i)
		}
		if keys := b.of(b.keys(row), m.ValueCol); len(keys) > 0 {
			item.K = keys
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, nothing()
	}

	style, format := b.style, b.format(value)
	b.header.Extras = b.extras(len(items))
	switch b.header.Type {
	case widget.Donut, widget.Pie:
		b.positive(items)

		return &Donut{b.header, items, style.Title, format, style.CenterValue, style.CenterLabel, b.shown()}, nil
	case widget.Funnel:
		return &Funnel{b.header, items, style.Title, style.Unit, format, b.shown()}, nil
	case widget.Waterfall:
		return b.waterfall(items, format), nil
	case widget.Stages:
		return &Stages{
			b.header, items, style.Title, style.Unit, format, style.WidthMode, style.IndentPct, b.gaps(items, format),
		}, nil
	}

	numbers := make([]float64, len(items))
	for i, item := range items {
		numbers[i] = item.Value
	}
	guides := b.guides([]series{{numbers: numbers, format: format}}, false)

	return &Bar{
		Header: b.header, Horizontal: style.Horizontal, Data: items, Title: style.Title, Unit: style.Unit, Format: format,
		Shown: b.shown(), Guides: guides,
	}, nil
}

// arrange puts the labels that somebody ordered first, in their order.
func (b *builder) arrange(label int) {
	if len(b.style.Order) == 0 {
		return
	}
	place := func(row []any) int {
		if i := slices.Index(b.style.Order, text(row[label])); i >= 0 {
			return i
		}

		return len(b.style.Order)
	}
	b.Rows = slices.Clone(b.Rows)
	slices.SortStableFunc(b.Rows, func(one, other []any) int { return cmp.Compare(place(one), place(other)) })
}

// keep leaves out the rows without a number.
func (b *builder) keep(value int) {
	kept := slices.DeleteFunc(slices.Clone(b.Rows), func(row []any) bool {
		_, ok := number(row[value])

		return !ok
	})
	b.header.Partial = b.header.Partial || len(kept) < len(b.Rows)
	b.Rows = kept
}

// positive warns about the slices that a pie cannot draw.
func (b *builder) positive(items []Item) {
	for _, item := range items {
		if item.Value < 0 {
			b.notice(NotPositive, item.Label)
		}
	}
}

// maxRanges is how many bars a histogram has at most. One number far from the others can
// leave thousands of empty ranges between them.
const maxRanges = 500

// histogram draws every range from the first to the last, also the ones with nothing: a gap
// in the numbers is what somebody looks for in it.
func (b *builder) histogram(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	ranges := b.Columns[label].Format
	if ranges == nil || ranges.Kind != model.Range || ranges.Step <= 0 {
		return nil, refuse("A histogram needs a number grouped by ranges.")
	}
	counted, keys := map[int]float64{}, map[int]Keys{}
	first, last := math.MaxInt, math.MinInt
	for _, row := range b.Rows {
		start, isRange := number(row[label])
		n, ok := number(row[value])
		if !isRange || !ok {
			b.header.Partial = true

			continue
		}
		at := int(math.Round(start / ranges.Step))
		counted[at] = n
		if b.points != nil {
			keys[at] = b.of(b.keys(row), m.ValueCol)
		}
		first, last = min(first, at), max(last, at)
	}
	if len(counted) == 0 {
		return nil, nothing()
	}
	if last-first >= maxRanges {
		return nil, refuse("The histogram has too many ranges (max %d). Choose wider ones or filter the numbers far from the others.", maxRanges)
	}

	b.header.Type = widget.Bar
	b.header.LabelFormat = b.labelFormat(label)
	block := &Bar{Header: b.header, Histogram: true, Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value)}
	for at := first; at <= last; at++ {
		block.Data = append(block.Data, Item{Label: text(round(float64(at)*ranges.Step, 12)), Value: counted[at], Color: b.color(0), K: keys[at]})
	}

	return block, nil
}

// gaps measures each step against the one before, here and not in the browser, so that
// an alert and an exported file have the same numbers.
func (b *builder) gaps(steps []Item, format *model.Format) []Gap {
	var gaps []Gap
	for i, step := range steps[1:] {
		gap := Gap{After: i, Kind: b.style.Annotate.At(i)}
		from, baseline := steps[i].Value, 0.0
		switch gap.Kind {
		case widget.Delta:
			gap.Value, gap.Format = round(step.Value-from, 6), format
		case widget.Pct:
			change := percentChange(from, step.Value)
			if change == nil {
				continue
			}
			gap.Value = *change
		case widget.Ratio:
			if from == 0 {
				continue
			}
			gap.Value, baseline = round(step.Value/from*100, 2), 100
		default:
			continue
		}
		if gap.Value != baseline {
			up := gap.Value > baseline
			gap.Dir, gap.Tone = "down", widget.Negative
			if up {
				gap.Dir = "up"
			}
			if up != b.style.Invert {
				gap.Tone = widget.Positive
			}
		}
		if i < len(b.style.StageNotes) {
			gap.Note = b.style.StageNotes[i]
		}
		gaps = append(gaps, gap)
	}

	return gaps
}

// series is one column of numbers with its name and color.
type series struct {
	widget.Series
	numbers []float64
	missing []int
	shares  []float64
	format  *model.Format
	keys    Keys
}

func (b *builder) series(chosen []widget.Series) ([]series, error) {
	var all []series
	var taken []string
	for i, s := range chosen {
		column := b.find(s.Col)
		if column < 0 {
			return nil, nothing()
		}
		numbers, missing, ok := b.numbers(column)
		if !ok {
			continue
		}
		s.Name = cmp.Or(s.Name, b.Columns[column].Label, s.Col)
		s.Color = cmp.Or(s.Color, b.color(i), freeColor(s.Name, taken))
		taken = append(taken, s.Color)
		all = append(all, series{Series: s, numbers: numbers, missing: missing, format: b.format(column), keys: b.seriesKeys(s.Col)})
	}
	if len(all) == 0 {
		return nil, nothing()
	}

	return all, nil
}

func (b *builder) seriesKeys(column string) Keys {
	if keys, isGroup := b.points[column]; isGroup {
		return keys
	}

	return b.of(nil, column)
}

// freeColor is the one of the name, or the next that nothing before it has.
func freeColor(name string, taken []string) string {
	first := colorOf(name)
	for color := first; ; {
		if !slices.Contains(taken, color) {
			return color
		}
		if color = colorAfter(color); color == first {
			return first
		}
	}
}

// named has the colors of the names seen so far.
type named map[string]string

func (n named) color(name string) string {
	if _, seen := n[name]; !seen {
		n[name] = freeColor(name, slices.Collect(maps.Values(n)))
	}

	return n[name]
}

func (s *series) values() ValueSeries {
	return ValueSeries{s.Name, s.Col, s.Color, s.numbers, s.missing, s.shares, s.format, s.keys}
}

func (b *builder) bars(m *widget.Map) (Block, error) {
	if m.LabelCol == "" || len(m.Series) == 0 {
		return nil, refuse("map.labelCol and map.series[{name, col}] are required for bars.")
	}
	chosen, err := b.split(m.LabelCol, m)
	if err != nil {
		return nil, err
	}
	all, err := b.series(b.years(m.LabelCol, chosen))
	label := b.find(m.LabelCol)
	if err != nil || label < 0 {
		return nil, cmp.Or(err, nothing())
	}
	percent := b.style.Percent
	stacked := b.style.Stacked || percent
	if percent {
		share(all)
	}
	guides, labels := b.guides(all, stacked), b.name(label)
	b.header.Extras = b.extras(len(labels))
	block := &Bars{
		Header: b.header, Categories: labels, Stacked: stacked, Percent: percent, Horizontal: b.style.Horizontal,
		Title: b.style.Title, Unit: b.style.Unit, K: b.everyKeys(), Shown: b.shown(), Guides: guides,
	}
	for _, s := range all {
		block.Series = append(block.Series, s.values())
	}

	return block, nil
}

func (b *builder) line(m *widget.Map) (Block, error) {
	if m.XCol == "" || len(m.Series) == 0 {
		return nil, refuse("map.xCol and map.series[{name, col}] are required for %s.", b.header.Type)
	}
	chosen, err := b.split(m.XCol, m)
	if err != nil {
		return nil, err
	}
	all, err := b.series(b.years(m.XCol, chosen))
	x := b.find(m.XCol)
	if err != nil || x < 0 {
		return nil, cmp.Or(err, nothing())
	}
	isArea := b.header.Type == widget.Area
	percent := isArea && b.style.Percent
	if percent {
		share(all)
	}
	guides, labels := b.guides(all, isArea), b.name(x)
	b.header.Extras = b.extras(len(labels))
	block := &Line{
		Header: b.header, XLabels: labels, Title: b.style.Title, Unit: b.style.Unit, Percent: percent, K: b.everyKeys(),
		Shown: b.shown(), Guides: guides,
	}
	for _, s := range all {
		points := PointSeries{Name: s.Name, Col: s.Col, Color: s.Color, Points: s.numbers, Missing: s.missing, Shares: s.shares, Format: s.format, K: s.keys}
		if b.header.Type == widget.Line {
			points.Dashed, points.Area = new(s.Dashed), new(s.Area)
		}
		block.Series = append(block.Series, points)
	}

	return block, nil
}

func (b *builder) combo(m *widget.Map) (Block, error) {
	if m.LabelCol == "" || len(m.Series) == 0 {
		return nil, refuse("map.labelCol and map.series[{name, col, role}] are required for combo.")
	}
	// The palette goes through the bars first and then through the lines.
	var bars, lines []widget.Series
	for i, s := range m.Series {
		s.Role = cmp.Or(s.Role, b.style.ComboRoles[s.Col])
		if s.Role == "" && i == 0 {
			s.Role = widget.BarRole
		}
		if s.Role == widget.BarRole {
			bars = append(bars, s)
		} else {
			lines = append(lines, s)
		}
	}
	if len(bars) == 0 || len(lines) == 0 {
		return nil, failure.New(failure.InvalidWidget,
			`combo requires at least one series with role "bar" and one with role "line".`,
			failure.Details("reason", "combo_roles"))
	}
	label := b.find(m.LabelCol)
	all, err := b.series(append(bars, lines...))
	if err != nil || label < 0 {
		return nil, cmp.Or(err, nothing())
	}

	guides, labels := b.guides(all, false), b.name(label)
	b.header.Extras = b.extras(len(labels))
	block := &Combo{
		Shown: b.shown(), Guides: guides,
		Header: b.header, Categories: labels, DualAxis: b.style.DualAxis, Title: b.style.Title, Unit: b.style.Unit, K: b.everyKeys(),
	}
	for _, s := range all {
		if s.Role == widget.BarRole {
			block.Bars = append(block.Bars, s.values())
		} else {
			block.Lines = append(block.Lines, PointSeries{
				Name: s.Name, Col: s.Col, Color: s.Color, Points: s.numbers, Missing: s.missing, Dashed: new(s.Dashed), Format: s.format, K: s.keys,
			})
		}
	}
	if block.Bars == nil || block.Lines == nil {
		return nil, nothing()
	}

	return block, nil
}

func (b *builder) gauge(m *widget.Map, goal *widget.Goal, today time.Time) (Block, error) {
	if m.ValueCol == "" {
		return nil, refuse("map.valueCol is required for gauge.")
	}
	row, column := b.Rows[0], b.find(m.ValueCol)
	limit, most := b.style.Min, b.style.Max
	if n, ok := number(at(row, b.find(m.MaxCol))); ok {
		most = &n
	}
	if len(b.style.Goals) > 0 && most == nil {
		if n, ok := b.target(b.style.Goals[0], row); ok {
			most = &n
		}
	}
	if goal != nil {
		limit, most = new(0.0), &goal.Target
	}
	if most == nil {
		return nil, refuse("gauge requires a maximum: set style.max or map.maxCol.")
	}
	if column < 0 {
		return nil, nothing()
	}
	format := b.Columns[column].Format
	adds := format == nil || !format.NoSum
	value, ok := number(at(row, column))
	if !ok {
		return nil, nothing()
	}

	var pace *target.Progress
	if goal != nil && !today.IsZero() {
		from, err := time.Parse(time.DateOnly, goal.From)
		if err != nil {
			return nil, err
		}
		to, err := time.Parse(time.DateOnly, goal.To)
		if err != nil {
			return nil, err
		}
		pace = new(target.Look(cmp.Or(goal.Kind, target.Reach), value, goal.Target, target.Span{From: from, To: to}, today, adds))
	}

	zones := b.zones(row, *most)

	return &Gauge{
		Header: b.header, Value: value, Max: *most, Min: limit, Title: b.style.Title, Unit: b.style.Unit,
		Label: b.style.Label, Format: b.format(column), Zones: zones, Goal: goal, Pace: pace,
	}, nil
}

// zones are the bands with their numbers, or none when one is not known: the next band would take
// its place, with the color of something else. One that ends before the band under it is empty.
func (b *builder) zones(row []any, most float64) []Zone {
	var zones []Zone
	for _, zone := range b.style.Zones {
		var end float64
		switch {
		case zone.UpTo != nil:
			end = *zone.UpTo
		case zone.Share != nil:
			end = result.Tidy(*zone.Share * most)
		default:
			n, ok := number(at(row, b.find(zone.Col)))
			if !ok {
				b.notice(NoGoal, "")

				return nil
			}
			end = n
		}
		if len(zones) > 0 {
			end = max(end, zones[len(zones)-1].UpTo)
		}
		zones = append(zones, Zone{end, zone.Tone})
	}

	return zones
}

func (b *builder) table(m *widget.Map) (Block, error) {
	// from is the column of the answer behind each one of the table.
	columns, from := slices.Clone(m.Columns), []int{}
	for i := range columns {
		from = append(from, b.find(columns[i].Key))
	}
	if len(columns) == 0 {
		used := map[string]bool{}
		for i, column := range b.Columns {
			if column.Hidden {
				continue
			}
			// An answer may have the same name twice, and the rows are read by key.
			key := column.Name
			for n := 2; used[key]; n++ {
				key = column.Name + " " + strconv.Itoa(n)
			}
			used[key] = true
			chosen := widget.Column{Key: key, Label: cmp.Or(column.Label, column.Name)}
			if column.Type == result.Number && !column.Format.IsName() {
				chosen.Align = widget.Right
			}
			columns, from = append(columns, chosen), append(from, i)
		}
	}
	if len(columns) == 0 {
		return nil, nothing()
	}
	columns, from = b.reached(columns, from)

	keys, summed := make([]string, len(columns)), make([]bool, len(columns))
	for i := range columns {
		column := &columns[i]
		keys[i], summed[i] = column.Key, slices.Contains(b.style.Totals, column.Key)
		column.Align = cmp.Or(b.style.Align[column.Key], column.Align)
		if from[i] >= 0 {
			format := b.format(from[i])
			if column.Format != nil {
				format = chosen(column.Format, format)
			}
			column.Format = format
		}
	}
	block := &Table{
		Header: b.header, Columns: columns, Rows: TableRows{b.cells(from, summed), keys},
		Title: b.style.Title, Note: b.style.Note, K: b.everyKeys(),
		Grid: b.style.Grid.Of(keys),
	}
	for i, column := range columns {
		if from[i] < 0 {
			continue
		}
		if looks := b.looks(b.Columns[from[i]].Name, b.Rows); looks != nil {
			block.Looks = append(block.Looks, ColumnLooks{column.Key, looks})
		}
	}
	if slices.Contains(keys, b.style.GroupBy) {
		block.GroupBy = b.style.GroupBy
	}
	for _, key := range b.style.Totals {
		if slices.Contains(keys, key) {
			block.Totals = append(block.Totals, key)
		}
	}
	if total := b.style.GrandTotal; total != nil && !*total {
		block.GrandTotal = total
	}
	if b.totals != nil {
		block.TotalRow = b.totalRow(block, from, b.totals.All)
		if block.GroupBy != "" {
			seen := map[string]int{}
			for _, group := range b.totals.Groups {
				seen[text(group[0])]++
			}
			for _, group := range b.totals.Groups {
				// An empty text and no value are one group on the screen, and two here.
				if name := text(group[0]); seen[name] == 1 {
					block.SubtotalRows = append(block.SubtotalRows, SubtotalRow{name, b.totalRow(block, from, group[1:])})
				}
			}
		}
	}

	return block, nil
}

// totalRow has the totals that the rows do not add up to, by column.
func (b *builder) totalRow(block *Table, from []int, metrics []any) Keys {
	row := Keys{}
	for i, column := range block.Columns {
		metric := from[i] - b.totals.Dimensions
		if column.Format == nil || !column.Format.NoSum || metric < 0 || metric >= len(metrics) || !slices.Contains(block.Totals, column.Key) {
			continue
		}
		if n, ok := number(metrics[metric]); ok {
			row = append(row, Key{column.Key, n})
		}
	}

	return row
}

func (b *builder) cells(from []int, summed []bool) [][]any {
	rows := make([][]any, len(b.Rows))
	every := make([]any, len(rows)*len(from))
	for r, row := range b.Rows {
		cells := every[r*len(from) : (r+1)*len(from)]
		for i, column := range from {
			value := at(row, column)
			switch written := value.(type) {
			case int64, float64:
				cells[i] = value
			case string:
				cells[i] = value
				// The browser adds up numbers, not text.
				if n, ok := number(written); ok && summed[i] {
					cells[i] = n
				}
			default:
				cells[i] = text(value)
			}
		}
		rows[r] = cells
	}

	return rows
}

func (b *builder) list(m *widget.Map) (Block, error) {
	if m.TitleCol == "" {
		return nil, refuse("map.titleCol is required for list.")
	}
	title, sub, right := b.find(m.TitleCol), b.find(m.SubCol), b.find(m.RightCol)
	if title < 0 {
		return nil, nothing()
	}
	b.header.LabelFormat = b.labelFormat(title)
	block := &List{Header: b.header, Title: b.style.Title, Format: b.amount(right)}
	block.Template = b.style.Template
	var fields []int
	for _, name := range widget.TemplateColumns(block.Template) {
		if column := b.find(name); column >= 0 {
			fields = append(fields, column)
			block.Fields = append(block.Fields, ListField{name, b.amount(column)})
		}
	}
	for _, row := range b.Rows {
		item := ListItem{Title: text(row[title]), Sub: text(at(row, sub)), Right: text(at(row, right))}
		for _, column := range fields {
			item.Values = append(item.Values, row[column])
		}
		block.Items = append(block.Items, item)
	}

	return block, nil
}

func (b *builder) progress(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	b.header.LabelFormat = b.labelFormat(label)
	most, sub := b.find(cmp.Or(m.MaxCol, m.TargetCol)), b.find(m.SubCol)
	block := &Progress{Header: b.header, Title: b.style.Title, Format: b.format(value)}
	for _, row := range b.Rows {
		n, ok := number(row[value])
		if !ok {
			block.Partial = true
			continue
		}
		item := ProgressItem{Label: text(row[label]), Value: n, Max: cmp.Or(b.style.Max, b.style.Target), Sub: text(at(row, sub))}
		if item.Max == nil && len(b.style.Goals) > 0 {
			if n, ok := b.target(b.style.Goals[0], row); ok {
				item.Max = &n
			}
		}
		if n, ok := number(at(row, most)); ok {
			item.Max = &n
		}
		if b.style.ShowPercent && item.Sub == "" && item.Max != nil && *item.Max != 0 {
			item.Sub = text(round(n / *item.Max * 100, 1)) + "%"
		}
		block.Items = append(block.Items, item)
	}
	if len(block.Items) == 0 {
		return nil, nothing()
	}

	return block, nil
}

func (b *builder) scatter(m *widget.Map) (Block, error) {
	x, y, err := b.pair(m.XCol, m.YCol, "map.xCol and map.yCol are required for %s.")
	if err != nil {
		return nil, err
	}
	size, label, category := b.find(m.SizeCol), b.find(m.LabelCol), b.find(m.ColorCol)
	b.header.LabelFormat = b.labelFormat(label)
	block := &Scatter{
		Header: b.header, Title: b.style.Title, PointSize: b.style.PointSize,
		XLabel: cmp.Or(b.style.XLabel, m.XCol), YLabel: cmp.Or(b.style.YLabel, m.YCol),
	}
	categories := named{}
	for _, row := range b.Rows {
		var point Point
		var isX, isY bool
		point.X, isX = number(row[x])
		point.Y, isY = number(row[y])
		if !isX || !isY {
			continue
		}
		point.Label = text(at(row, label))
		if n, ok := number(at(row, size)); ok {
			point.Size = &n
		}
		if name := text(at(row, category)); name != "" {
			point.Color = categories.color(name)
			point.Label = cmp.Or(point.Label, name)
		}
		block.Points = append(block.Points, point)
	}
	if len(block.Points) == 0 {
		return nil, nothing()
	}
	xs, ys := make([]float64, len(block.Points)), make([]float64, len(block.Points))
	for i, point := range block.Points {
		xs[i], ys[i] = point.X, point.Y
	}
	if slope, start, ok := leastSquares(xs, ys); ok && b.style.TrendLine {
		from, to := slices.Min(xs), slices.Max(xs)
		block.TrendLine = &[2][2]float64{{from, result.Tidy(start + slope*from)}, {to, result.Tidy(start + slope*to)}}
	}
	for _, goal := range b.style.Goals {
		if goal.Value != nil {
			block.Goals = append(block.Goals, Target{Label: goal.Label, Value: goal.Value, Format: b.format(y)})
		}
	}
	block.Axes = b.measured(ys)
	block.Header = b.header

	return block, nil
}

func (b *builder) trend(m *widget.Map) (Block, error) {
	x, value, err := b.pair(m.XCol, m.ValueCol, "map.xCol (temporal) and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	points, missing, ok := b.numbers(value)
	if !ok {
		return nil, nothing()
	}
	// Time goes up, so the last rows are the most recent.
	last := len(points) - 1
	style, labels := b.style, b.name(x)
	block := &Trend{
		Header: b.header, Value: points[last], Points: points, Missing: missing, XLabels: labels, Invert: style.Invert,
		Title: style.Title, Label: style.Label, Unit: style.Unit, Format: b.format(value),
		Info: style.Info, Caption: style.Caption, Accent: style.Accent, Variant: style.Variant, Spark: style.Spark,
	}
	block.Comparisons = append(
		b.comparisons(m.Comparisons, b.Rows[last], style.Invert),
		b.goals(m.ValueCol, true, text(b.Rows[last][value]), block.Format, b.Rows[last])...)
	if looks := b.looks(m.ValueCol, b.Rows[last:]); looks != nil {
		block.Look = looks[0]
	}
	if last > 0 {
		block.PreviousValue = &points[last-1]
		block.DeltaPct = percentChange(points[last-1], points[last])
	}

	return block, nil
}
