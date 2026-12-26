package block

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"app/engine/model"
	"app/engine/result"
	"app/engine/widget"
)

// Waterfall has the steps from zero to a total.
type Waterfall struct {
	Header
	Steps      []Step        `json:"steps"`
	Total      float64       `json:"total"`
	TotalLabel string        `json:"totalLabel,omitzero"`
	Title      string        `json:"title,omitzero"`
	Unit       string        `json:"unit,omitzero"`
	Format     *model.Format `json:"format,omitzero"`
	Axes       *widget.Axes  `json:"axes,omitzero"`
	Shown
}

// Step is drawn from the sum of the ones before it to the sum with it.
type Step struct {
	Item
	From float64     `json:"from"`
	To   float64     `json:"to"`
	Tone widget.Tone `json:"tone"`
}

func (b *builder) waterfall(items []Item, format *model.Format) Block {
	block := &Waterfall{
		TotalLabel: b.style.TotalLabel, Title: b.style.Title, Unit: b.style.Unit, Format: format, Shown: b.shown(),
	}
	if b.style.Axes != nil { // its bars begin where others end, and only add up on an even scale
		axes := *b.style.Axes
		axes.Scale = ""
		block.Axes = &axes
	}
	for _, item := range items {
		step := Step{Item: item, From: block.Total, Tone: widget.Positive}
		block.Total = result.Tidy(block.Total + item.Value)
		step.To = block.Total
		if item.Value < 0 != b.style.Invert {
			step.Tone = widget.Negative
		}
		block.Steps = append(block.Steps, step)
	}
	block.Header = b.header

	return block
}

// Radar has an axis for each category.
type Radar struct {
	Header
	Categories []string      `json:"categories"`
	Series     []ValueSeries `json:"series"`
	Max        float64       `json:"max"`
	Title      string        `json:"title,omitzero"`
	Unit       string        `json:"unit,omitzero"`
	Shown
}

func (b *builder) radar(m *widget.Map) (Block, error) {
	if m.LabelCol == "" || len(m.Series) == 0 {
		return nil, refuse("map.labelCol and map.series[{name, col}] are required for radar.")
	}
	chosen, err := b.split(m.LabelCol, m)
	if err != nil {
		return nil, err
	}
	label := b.find(m.LabelCol)
	if label < 0 {
		return nil, nothing()
	}
	b.arrange(label)
	all, err := b.series(chosen)
	if err != nil {
		return nil, err
	}
	block := &Radar{Categories: b.name(label), Title: b.style.Title, Unit: b.style.Unit, Shown: b.shown()}
	for _, s := range all {
		block.Series = append(block.Series, s.values())
		block.Max = max(block.Max, slices.Max(s.numbers))
	}
	if limit := b.style.Max; limit != nil {
		block.Max = *limit
	}
	block.Header = b.header

	return block, nil
}

// Heatmap has a cell for each pair of labels.
type Heatmap struct {
	Header
	XLabels []string      `json:"xLabels"`
	YLabels []string      `json:"yLabels"`
	Values  [][]Cell      `json:"values"` // by the vertical label, then by the horizontal one
	Shades  [][]*Look     `json:"shades"` // in the places of Values
	Title   string        `json:"title,omitzero"`
	Unit    string        `json:"unit,omitzero"`
	Format  *model.Format `json:"format,omitzero"`
	YFormat *model.Format `json:"yFormat,omitzero"`
	// The filters that a click fills with the labels.
	XKey string `json:"xKey,omitzero"`
	YKey string `json:"yKey,omitzero"`
	// XPoint and YPoint say it for who asks for points.
	XPoint string `json:"xPoint,omitzero"`
	YPoint string `json:"yPoint,omitzero"`
	Shown
}

func (b *builder) heatmap(m *widget.Map) (Block, error) {
	x, y, err := b.pair(m.XCol, m.YCol, "map.xCol, map.yCol and map.valueCol are required for %s: it needs two groups and a number.")
	if err != nil {
		return nil, err
	}
	value := b.find(m.ValueCol)
	if value < 0 {
		return nil, nothing()
	}
	b.keep(value)
	if len(b.Rows) == 0 {
		return nil, nothing()
	}
	across, down := b.labelsOf(x), b.labelsOf(y)
	block := &Heatmap{
		XLabels: across, YLabels: down, Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value), Shown: b.shown(),
		XKey: b.key(x), YKey: b.key(y), XPoint: b.point(x), YPoint: b.point(y),
	}
	for range down {
		block.Values = append(block.Values, empty(len(across)))
	}
	for _, row := range b.Rows {
		n, _ := number(row[value])
		cell := &block.Values[slices.Index(down, text(row[y]))][slices.Index(across, text(row[x]))]
		*cell = Cell(b.both(float64(*cell), n, block.Format))
	}
	b.header.LabelFormat, block.YFormat = b.labelFormat(x), b.labelFormat(y)
	var flat []float64
	for _, line := range block.Values {
		for _, cell := range line {
			flat = append(flat, float64(cell))
		}
	}
	shades := b.shades(flat)
	for i := range down {
		block.Shades = append(block.Shades, shades[i*len(across):(i+1)*len(across)])
	}
	block.Header = b.header

	return block, nil
}

// both adds two numbers of the same place. The ones that do not add up, as averages, leave
// it with the first, and the chart says that rows were left out.
func (b *builder) both(there, more float64, format *model.Format) float64 {
	if math.IsNaN(there) {
		return more
	}
	if format != nil && format.NoSum {
		b.header.Partial = true

		return there
	}

	return result.Tidy(there + more)
}

// shades are the colors of numbers that are all of one kind, NaN for the ones that are not
// there.
func (b *builder) shades(numbers []float64) []*Look {
	values := make([]any, len(numbers))
	for i, n := range numbers {
		if !math.IsNaN(n) {
			values[i] = n
		}
	}
	shades := make([]*Look, len(numbers))
	scaled(widget.Condition{
		Scale: b.style.Scale, Min: b.style.Min, Max: b.style.Max, Middle: b.style.Middle, Invert: b.style.Invert,
	}, values, nil, shades)

	return shades
}

// labelsOf has each label of a column once: dates, and the days of a week, in their order, and the others in the
// order of the answer, or the one that somebody chose.
func (b *builder) labelsOf(column int) []string {
	var labels []string
	seen := map[string]bool{}
	for _, row := range b.Rows {
		if label := text(row[column]); !seen[label] {
			seen[label] = true
			labels = append(labels, label)
		}
	}
	if isDate(b.Columns[column]) {
		slices.Sort(labels)
	} else if order := b.style.Order; len(order) == 0 && b.Columns[column].Format.IsName() {
		slices.SortStableFunc(labels, func(one, other string) int {
			first, isFirst := number(one)
			second, isSecond := number(other)
			if isFirst != isSecond { // the ones without a value go last
				return map[bool]int{true: -1, false: 1}[isFirst]
			}

			return cmp.Compare(b.Columns[column].Format.Place(first), b.Columns[column].Format.Place(second))
		})
	} else if len(order) > 0 {
		place := func(label string) int {
			if i := slices.Index(order, label); i >= 0 {
				return i
			}

			return len(order)
		}
		slices.SortStableFunc(labels, func(one, other string) int { return cmp.Compare(place(one), place(other)) })
	}

	return labels
}

// key is the filter that a click on a label of the column fills, or nothing.
func (b *builder) key(column int) string {
	for _, emit := range b.emit {
		if emit.column == column && !strings.HasPrefix(emit.as, "@") {
			return emit.as
		}
	}

	return ""
}

// point is the name of a column in a point, or nothing.
func (b *builder) point(column int) string {
	for _, emit := range b.emit {
		if emit.column == column && strings.HasPrefix(emit.as, "@") {
			return emit.as
		}
	}

	return ""
}

// Calendar has a color for each day.
type Calendar struct {
	Header
	Days   []Day         `json:"days"`
	Title  string        `json:"title,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Format *model.Format `json:"format,omitzero"`
}

type Day struct {
	Date  string  `json:"date"` // YYYY-MM-DD
	Value float64 `json:"value"`
	Shade *Look   `json:"shade,omitzero"`
	K     Keys    `json:"k,omitzero"`
}

func (b *builder) calendar(m *widget.Map) (Block, error) {
	x, value, err := b.pair(m.XCol, m.ValueCol, "map.xCol (dates) and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	b.keep(value)
	block := &Calendar{Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value)}
	days := map[string]*Day{}
	for _, row := range b.Rows {
		written := text(row[x])
		date, ok := dayOf(written)
		if !ok {
			b.notice(NoDates, written)
			continue
		}
		n, _ := number(row[value])
		if day := days[date]; day != nil {
			day.Value = b.both(day.Value, n, block.Format)
			continue
		}
		days[date] = &Day{Date: date, Value: n}
		if keys := b.keys(row); len(keys) > 0 {
			days[date].K = keys
		}
	}
	if len(days) == 0 {
		return nil, nothing()
	}
	var numbers []float64
	for _, date := range slices.Sorted(maps.Keys(days)) {
		block.Days = append(block.Days, *days[date])
		numbers = append(numbers, days[date].Value)
	}
	for i, shade := range b.shades(numbers) {
		block.Days[i].Shade = shade
	}
	block.Header = b.header

	return block, nil
}

func dayOf(written string) (string, bool) {
	if len(written) < len(time.DateOnly) {
		return "", false
	}
	day := written[:len(time.DateOnly)]
	_, err := time.Parse(time.DateOnly, day)

	return day, err == nil
}

// Tree is a treemap or a sunburst.
type Tree struct {
	Header
	Nodes  []*Node       `json:"nodes"`
	Title  string        `json:"title,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Format *model.Format `json:"format,omitzero"`
	// LevelFormats are as LabelFormat, for each level under the first one.
	LevelFormats []*model.Format `json:"levelFormats,omitzero"`
	Shown
}

// Node has the sum of its children for a value.
type Node struct {
	Label    string  `json:"label"`
	Value    float64 `json:"value"`
	Color    string  `json:"color,omitzero"`
	Children []*Node `json:"children,omitzero"`
	K        Keys    `json:"k,omitzero"`
}

func (b *builder) tree(m *widget.Map) (Block, error) {
	if len(m.Levels) == 0 || m.ValueCol == "" {
		return nil, refuse("map.levels[column] and map.valueCol are required for %s.", b.header.Type)
	}
	value := b.find(m.ValueCol)
	levels := make([]int, len(m.Levels))
	for i, level := range m.Levels {
		levels[i] = b.find(level)
	}
	if value < 0 || slices.Contains(levels, -1) {
		return nil, nothing()
	}
	b.keep(value)
	under := make([]*model.Format, len(levels)-1)
	for i := range under {
		under[i] = b.labelFormat(levels[i+1])
	}
	if !slices.ContainsFunc(under, func(f *model.Format) bool { return f != nil }) {
		under = nil
	}
	b.header.LabelFormat = b.labelFormat(levels[0])
	groups := named{}
	block := &Tree{Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value), Shown: b.shown(), LevelFormats: under}
	for _, row := range b.Rows {
		n, _ := number(row[value])
		if n <= 0 { // it would have no area
			if n < 0 {
				b.notice(NotPositive, text(row[levels[len(levels)-1]]))
			}
			continue
		}
		nodes := &block.Nodes
		for depth, level := range levels {
			label := text(row[level])
			i := slices.IndexFunc(*nodes, func(node *Node) bool { return node.Label == label })
			if i < 0 {
				i = len(*nodes)
				node := &Node{Label: label, K: b.path(row, levels[:depth+1])}
				if depth == 0 {
					node.Color = cmp.Or(b.color(i), groups.color(label))
				}
				*nodes = append(*nodes, node)
			}
			node := (*nodes)[i]
			node.Value = result.Tidy(node.Value + n)
			nodes = &node.Children
		}
	}
	if len(block.Nodes) == 0 {
		return nil, nothing()
	}
	block.Header = b.header

	return block, nil
}

// path has the keys of some columns only: the ones that all the rows of a group share.
func (b *builder) path(row []any, columns []int) Keys {
	var keys Keys
	for _, emit := range b.emit {
		if key, ok := emit.key(row); ok && slices.Contains(columns, emit.column) {
			keys = append(keys, key)
		}
	}

	return keys
}

// Sankey has flows between two groups.
type Sankey struct {
	Header
	Links  []Link        `json:"links"`
	Title  string        `json:"title,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Format *model.Format `json:"format,omitzero"`
	// ToFormat is how to write where the flows go to. LabelFormat is for where they come from.
	ToFormat *model.Format `json:"toFormat,omitzero"`
}

type Link struct {
	From  string  `json:"from"`
	To    string  `json:"to"`
	Value float64 `json:"value"`
	K     Keys    `json:"k,omitzero"`
}

func (b *builder) sankey(m *widget.Map) (Block, error) {
	from, to, err := b.pair(m.LabelCol, m.ToCol, "map.labelCol, map.toCol and map.valueCol are required for %s: it needs two groups and a number.")
	if err != nil {
		return nil, err
	}
	value := b.find(m.ValueCol)
	if value < 0 {
		return nil, nothing()
	}
	b.keep(value)
	block := &Sankey{Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value)}
	b.header.LabelFormat, block.ToFormat = b.labelFormat(from), b.labelFormat(to)
	// 1 for Monday and 1 for January are not the same place.
	kinds := [2]string{}
	for i, format := range []*model.Format{b.header.LabelFormat, block.ToFormat} {
		if format.IsName() {
			kinds[i] = format.Kind + " "
		}
	}
	next := map[string][]string{}
	for _, row := range b.Rows {
		link := Link{From: text(row[from]), To: text(row[to]), K: b.path(row, []int{from, to})}
		link.Value, _ = number(row[value])
		if link.Value <= 0 {
			if link.Value < 0 {
				b.notice(NotPositive, link.From+" → "+link.To)
			}
			continue
		}
		same := func(l Link) bool { return l.From == link.From && l.To == link.To }
		if i := slices.IndexFunc(block.Links, same); i >= 0 {
			block.Links[i].Value = b.both(block.Links[i].Value, link.Value, block.Format)
			continue
		}
		// The chart goes one way. A flow that came back would have no place in it.
		start, end := kinds[0]+link.From, kinds[1]+link.To
		if reaches(next, end, start) {
			b.notice(Loop, link.From+" → "+link.To)
			continue
		}
		next[start] = append(next[start], end)
		block.Links = append(block.Links, link)
	}
	if len(block.Links) == 0 {
		return nil, nothing()
	}
	block.Header = b.header

	return block, nil
}

func reaches(next map[string][]string, from, to string) bool {
	seen := map[string]bool{}
	for left := []string{from}; len(left) > 0; {
		at := left[len(left)-1]
		left = left[:len(left)-1]
		if at == to {
			return true
		}
		if !seen[at] {
			seen[at] = true
			left = append(left, next[at]...)
		}
	}

	return false
}

// BoxPlot shows how the numbers of the rows with each label are spread.
type BoxPlot struct {
	Header
	Boxes  []Box         `json:"boxes"`
	Title  string        `json:"title,omitzero"`
	Unit   string        `json:"unit,omitzero"`
	Format *model.Format `json:"format,omitzero"`
	Axes   *widget.Axes  `json:"axes,omitzero"`
}

// Box has the quartiles. Low and High are the last numbers that are not Outliers.
type Box struct {
	Label    string    `json:"label"`
	Count    int       `json:"count"`
	Low      float64   `json:"low"`
	Q1       float64   `json:"q1"`
	Median   float64   `json:"median"`
	Q3       float64   `json:"q3"`
	High     float64   `json:"high"`
	Outliers []float64 `json:"outliers,omitzero"`
	K        Keys      `json:"k,omitzero"`
}

// maxOutliers are drawn on each side: more of them are one blot.
const maxOutliers = 50

func (b *builder) boxPlot(m *widget.Map) (Block, error) {
	label, value, err := b.pair(m.LabelCol, m.ValueCol, "map.labelCol and map.valueCol are required for %s.")
	if err != nil {
		return nil, err
	}
	b.keep(value)
	if len(b.Rows) == 0 {
		return nil, nothing()
	}
	block := &BoxPlot{Title: b.style.Title, Unit: b.style.Unit, Format: b.format(value)}
	labels := b.labelsOf(label)
	numbers, keys, all := map[string][]float64{}, map[string]Keys{}, []float64{}
	for _, row := range b.Rows {
		name := text(row[label])
		n, _ := number(row[value])
		numbers[name], all = append(numbers[name], n), append(all, n)
		keys[name] = b.path(row, []int{label})
	}
	for _, name := range labels {
		box := boxOf(numbers[name])
		box.Label, box.K = name, keys[name]
		block.Boxes = append(block.Boxes, box)
	}
	b.header.LabelFormat = b.labelFormat(label)
	block.Axes = b.measured(all)
	block.Header = b.header

	return block, nil
}

func boxOf(numbers []float64) Box {
	slices.Sort(numbers)
	box := Box{
		Count: len(numbers),
		Q1:    quantile(numbers, 0.25), Median: quantile(numbers, 0.5), Q3: quantile(numbers, 0.75),
	}
	reach := 1.5 * (box.Q3 - box.Q1)
	first := slices.IndexFunc(numbers, func(n float64) bool { return n >= box.Q1-reach })
	last := len(numbers) - 1
	for numbers[last] > box.Q3+reach {
		last--
	}
	box.Low, box.High = numbers[first], numbers[last]
	below, above := numbers[:first], numbers[last+1:]
	box.Outliers = append(box.Outliers, below[:min(len(below), maxOutliers)]...)
	box.Outliers = append(box.Outliers, above[max(0, len(above)-maxOutliers):]...)

	return box
}

// quantile is between the two closest numbers, as percentile_cont is in a database.
func quantile(sorted []float64, part float64) float64 {
	place := part * float64(len(sorted)-1)
	before := int(place)
	if before == len(sorted)-1 {
		return sorted[before]
	}

	return result.Tidy(sorted[before] + (place-float64(before))*(sorted[before+1]-sorted[before]))
}

// Gantt has a line for each task.
type Gantt struct {
	Header
	Tasks []Task `json:"tasks"`
	From  string `json:"from"` // the first day of all
	To    string `json:"to"`   // the last one
	Title string `json:"title,omitzero"`
}

// Task lasts until the end of the day of End, or has no end yet when it is empty.
type Task struct {
	Label string `json:"label"`
	Start string `json:"start"`
	End   string `json:"end,omitzero"`
	Group string `json:"group,omitzero"`
	Color string `json:"color,omitzero"`
	K     Keys   `json:"k,omitzero"`
}

func (b *builder) gantt(m *widget.Map) (Block, error) {
	start, end, err := b.pair(m.StartCol, m.EndCol, "map.labelCol, map.startCol and map.endCol are required for %s: it needs a name and two dates.")
	if err != nil {
		return nil, err
	}
	label, group := b.find(m.LabelCol), b.find(m.ColorCol)
	if label < 0 {
		return nil, nothing()
	}
	block := &Gantt{Title: b.style.Title}
	groups := named{}
	for _, row := range b.Rows {
		task := Task{Label: text(row[label]), Group: text(at(row, group))}
		if keys := b.keys(row); len(keys) > 0 {
			task.K = keys
		}
		from, ok := dayOf(text(row[start]))
		until := text(row[end])
		to, isDay := dayOf(until)
		if !ok || until != "" && !isDay || isDay && to < from {
			b.notice(NoDates, task.Label)
			continue
		}
		task.Start, task.End = from, to
		task.Color = cmp.Or(b.color(len(block.Tasks)), groups.color(task.Group))
		block.From = min(cmp.Or(block.From, from), from)
		block.To = max(block.To, from, to)
		block.Tasks = append(block.Tasks, task)
	}
	if len(block.Tasks) == 0 {
		return nil, nothing()
	}
	b.header.LabelFormat = b.format(start)
	block.Header = b.header

	return block, nil
}
