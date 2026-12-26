package block

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/result"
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
	Type   result.Type
	Format *model.Format // nil when nothing is known about it
}

// InferFormats gives one to the numbers whose name and values prove what they are, for a
// query that has no model to say it. Amounts are in this currency, empty for unknown.
func (d *Data) InferFormats(currency string) {
	for i := range d.Columns {
		column := &d.Columns[i]
		if column.Format != nil {
			continue
		}
		field := model.Field{SemanticType: result.Meaning(column.Name, column.Type, d.Rows, i)}
		column.Format = field.Format()
		if field.SemanticType == "currency" {
			column.Format.Currency = currency
		}
	}
}

// Spec is what somebody chose for the answer.
type Spec struct {
	Type  widget.Type
	Style widget.Style
	Map   *widget.Map   // nil to choose the columns by their types
	Goal  *widget.Goal  // of a gauge
	Emit  []widget.Emit // the columns a click sends to the filters
	// Totals are the ones of a table, or nil when its rows are enough or cannot give them.
	Totals *Totals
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
	if spec.Map == nil {
		spec.Map = AutoMap(spec.Type, data.Columns)
	}
	b := &builder{Data: data, style: &spec.Style, header: Header{Type: spec.Type}, totals: spec.Totals}
	for _, emit := range spec.Emit {
		if column := b.find(emit.From); column >= 0 {
			b.emit = append(b.emit, emitted{column, emit.As})
		}
	}

	switch spec.Type {
	case widget.KPIs:
		return b.kpis(spec.Map)
	case widget.Bar, widget.Donut, widget.Funnel, widget.Stages:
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
		return b.gauge(spec.Map, spec.Goal)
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

	return chosen(b.style.Format, b.Columns[column].Format)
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
		switch value := row[emit.column].(type) {
		case nil, result.Binary:
		default:
			keys = append(keys, Key{emit.as, value})
		}
	}

	return keys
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

// labeled gives the texts of a column that names what is drawn.
func (b *builder) labeled(column int) {
	if column >= 0 && b.Columns[column].Format.IsName() {
		b.header.Labels = b.Columns[column].Format
	}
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
			Label: cmp.Or(chosen.Label, b.label(column), chosen.Col), Value: chosen.Value, Sub: chosen.Sub, Delta: chosen.Delta,
			Dir: chosen.Dir, Tone: chosen.Tone, Info: chosen.Info, Format: b.format(column),
			Color: cmp.Or(chosen.Color, b.color(i)), Comparisons: b.comparisons(chosen.Comparisons, row, chosen.Invert || b.style.Invert),
		}
		if chosen.Col != "" {
			item.Value = text(at(row, column))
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
		block.Items = append(block.Items, item)
	}

	return block, nil
}

func (b *builder) comparisons(chosen []widget.Comparison, row []any, invert bool) []Comparison {
	var list []Comparison
	for _, c := range chosen {
		column := b.find(c.Col)
		comparison := Comparison{Label: cmp.Or(c.Label, b.label(column), c.Col), Value: text(at(row, column)), Format: b.format(column)}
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

func (b *builder) items(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	b.labeled(label)
	color := b.find(m.ColorCol)
	items := make([]Item, 0, len(b.Rows))
	for i, row := range b.Rows {
		n, ok := number(row[value])
		if !ok {
			b.header.Partial = true
			continue
		}
		item := Item{Label: text(row[label]), Value: n, Color: widget.SafeColor(text(at(row, color)))}
		if item.Color == "" {
			item.Color = b.color(i)
		}
		if keys := b.keys(row); len(keys) > 0 {
			item.K = keys
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, nothing()
	}

	style, format := b.style, b.format(value)
	switch b.header.Type {
	case widget.Donut:
		return &Donut{b.header, items, style.Title, format, style.CenterValue, style.CenterLabel}, nil
	case widget.Funnel:
		return &Funnel{b.header, items, style.Title, style.Unit, format}, nil
	case widget.Stages:
		return &Stages{
			b.header, items, style.Title, style.Unit, format, style.WidthMode, style.IndentPct, b.gaps(items, format),
		}, nil
	}

	return &Bar{Header: b.header, Horizontal: style.Horizontal, Data: items, Title: style.Title, Unit: style.Unit, Format: format}, nil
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
	counted := map[int]float64{}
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
		first, last = min(first, at), max(last, at)
	}
	if len(counted) == 0 {
		return nil, nothing()
	}
	if last-first >= maxRanges {
		return nil, refuse("The histogram has too many ranges (max %d). Choose wider ones or filter the numbers far from the others.", maxRanges)
	}

	b.header.Type = widget.Bar
	b.labeled(label)
	block := &Bar{Header: b.header, Histogram: true, Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value)}
	for at := first; at <= last; at++ {
		block.Data = append(block.Data, Item{Label: text(round(float64(at)*ranges.Step, 12)), Value: counted[at], Color: b.color(0)})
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
	format  *model.Format
}

func (b *builder) series(chosen []widget.Series) ([]series, error) {
	var all []series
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
		s.Color = cmp.Or(s.Color, b.color(i), freeColor(s.Name, all))
		all = append(all, series{s, numbers, missing, b.format(column)})
	}
	if len(all) == 0 {
		return nil, nothing()
	}

	return all, nil
}

// freeColor is the one of the name, or the next that no series before it has.
func freeColor(name string, before []series) string {
	first := colorOf(name)
	for color := first; ; {
		if !slices.ContainsFunc(before, func(s series) bool { return s.Color == color }) {
			return color
		}
		if color = colorAfter(color); color == first {
			return first
		}
	}
}

func (s *series) values() ValueSeries {
	return ValueSeries{s.Name, s.Color, s.numbers, s.missing, s.format}
}

func (b *builder) bars(m *widget.Map) (Block, error) {
	if m.LabelCol == "" || len(m.Series) == 0 {
		return nil, refuse("map.labelCol and map.series[{name, col}] are required for bars.")
	}
	label := b.find(m.LabelCol)
	all, err := b.series(m.Series)
	if err != nil || label < 0 {
		return nil, cmp.Or(err, nothing())
	}
	b.labeled(label)
	block := &Bars{
		Header: b.header, Categories: b.texts(label), Stacked: b.style.Stacked, Horizontal: b.style.Horizontal,
		Title: b.style.Title, Unit: b.style.Unit, K: b.everyKeys(),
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
	x := b.find(m.XCol)
	all, err := b.series(m.Series)
	if err != nil || x < 0 {
		return nil, cmp.Or(err, nothing())
	}
	b.labeled(x)
	block := &Line{Header: b.header, XLabels: b.texts(x), Title: b.style.Title, Unit: b.style.Unit, K: b.everyKeys()}
	for _, s := range all {
		points := PointSeries{Name: s.Name, Color: s.Color, Points: s.numbers, Missing: s.missing, Format: s.format}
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

	b.labeled(label)
	block := &Combo{
		Header: b.header, Categories: b.texts(label), DualAxis: b.style.DualAxis, Title: b.style.Title, Unit: b.style.Unit,
	}
	for _, s := range all {
		if s.Role == widget.BarRole {
			block.Bars = append(block.Bars, s.values())
		} else {
			block.Lines = append(block.Lines, PointSeries{
				Name: s.Name, Color: s.Color, Points: s.numbers, Missing: s.missing, Dashed: new(s.Dashed), Format: s.format,
			})
		}
	}
	if block.Bars == nil || block.Lines == nil {
		return nil, nothing()
	}

	return block, nil
}

func (b *builder) gauge(m *widget.Map, goal *widget.Goal) (Block, error) {
	if m.ValueCol == "" {
		return nil, refuse("map.valueCol is required for gauge.")
	}
	row, column := b.Rows[0], b.find(m.ValueCol)
	limit, most := b.style.Min, b.style.Max
	if n, ok := number(at(row, b.find(m.MaxCol))); ok {
		most = &n
	}
	if goal != nil {
		limit, most = new(0.0), &goal.Target
	}
	if most == nil {
		return nil, refuse("gauge requires a maximum: set style.max or map.maxCol.")
	}
	value, ok := number(at(row, column))
	if !ok {
		return nil, nothing()
	}

	return &Gauge{
		Header: b.header, Value: value, Max: *most, Min: limit, Title: b.style.Title, Unit: b.style.Unit,
		Label: b.style.Label, Format: b.format(column), Zones: b.style.Zones, Goal: goal,
	}, nil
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

	keys, summed := make([]string, len(columns)), make([]bool, len(columns))
	for i := range columns {
		column := &columns[i]
		keys[i], summed[i] = column.Key, slices.Contains(b.style.Totals, column.Key)
		column.Align = cmp.Or(b.style.Align[column.Key], column.Align)
		if from[i] >= 0 {
			column.Format = chosen(column.Format, b.Columns[from[i]].Format)
		}
	}
	block := &Table{
		Header: b.header, Columns: columns, Rows: TableRows{b.cells(from, summed), keys},
		Title: b.style.Title, Note: b.style.Note, K: b.everyKeys(),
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
	b.labeled(title)
	block := &List{Header: b.header, Title: b.style.Title}
	for _, row := range b.Rows {
		block.Items = append(block.Items, ListItem{text(row[title]), text(at(row, sub)), text(at(row, right))})
	}

	return block, nil
}

func (b *builder) progress(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	b.labeled(label)
	most, sub := b.find(cmp.Or(m.MaxCol, m.TargetCol)), b.find(m.SubCol)
	block := &Progress{Header: b.header, Title: b.style.Title, Format: b.format(value)}
	for _, row := range b.Rows {
		n, ok := number(row[value])
		if !ok {
			block.Partial = true
			continue
		}
		item := ProgressItem{Label: text(row[label]), Value: n, Max: cmp.Or(b.style.Max, b.style.Target), Sub: text(at(row, sub))}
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
	b.labeled(label)
	block := &Scatter{
		Header: b.header, Title: b.style.Title, PointSize: b.style.PointSize,
		XLabel: cmp.Or(b.style.XLabel, m.XCol), YLabel: cmp.Or(b.style.YLabel, m.YCol),
	}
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
			point.Color = colorOf(name)
			point.Label = cmp.Or(point.Label, name)
		}
		block.Points = append(block.Points, point)
	}
	if len(block.Points) == 0 {
		return nil, nothing()
	}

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
	style := b.style
	b.labeled(x)
	block := &Trend{
		Header: b.header, Value: points[last], Points: points, Missing: missing, XLabels: b.texts(x), Invert: style.Invert,
		Title: style.Title, Label: style.Label, Unit: style.Unit, Format: b.format(value),
		Info: style.Info, Caption: style.Caption, Accent: style.Accent, Variant: style.Variant, Spark: style.Spark,
	}
	block.Comparisons = b.comparisons(m.Comparisons, b.Rows[last], style.Invert)
	if last > 0 {
		block.PreviousValue = &points[last-1]
		block.DeltaPct = percentChange(points[last-1], points[last])
	}

	return block, nil
}
