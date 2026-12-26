package widget

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"app/engine/model"
	"app/engine/places"
	"app/engine/sqlgen"
)

// Types are all of them, in the order they are offered.
var Types = []Type{KPIs, Bar, Bars, Line, Area, Donut, Gauge, Funnel, Table, List, Progress, Scatter, Combo, Trend, Stages, Histogram,
	Pie, Waterfall, Heatmap, Calendar, Brazil, PointsMap, Radar, Treemap, Sunburst, Sankey, BoxPlot, Gantt}

var (
	tones       = []Tone{Positive, Warning, Negative, Neutral}
	formatKinds = []string{"number", "currency", "percent", "duration", "date", "url", "email", "image"}
	annotations = []Annotation{Ratio, Pct, Delta, Off}
	webAddress  = regexp.MustCompile(`(?i)\Ahttps?://`)
)

// MaxHTML is how much code a card may have, in bytes.
const MaxHTML = 100_000

const (
	maxDecimals  = 6
	maxColumns   = 6
	maxIndent    = 20
	maxTicks     = 20
	maxGaps      = 20
	maxStageNote = 80
	maxGroups    = 20
	maxTooltip   = 8
	maxTemplate  = 2000
	minCells     = 10 // of a map of points
	maxCells     = 100
)

func (n node) display(kind Kind) Display {
	var display Display
	if kind == Pivot {
		n.object("must be an object.")
	} else {
		if !n.isObject() {
			n.refuse("must be an object with a block type.")
		}
		display.Type = choice(n.at("type"), "", Types...)
		if display.Type == "" {
			n.at("type").refuse("must be one of: " + join(Types) + ".")
		}
	}
	display.Style = n.at("style").style()
	switch code := n.at("style").at("html"); {
	case display.Style.HTML == "":
	case display.Type != Table:
		code.refuse("is only for a table.")
	case len(display.Style.HTML) > MaxHTML:
		code.refuse(fmt.Sprintf("must have at most %d bytes.", MaxHTML))
	}
	display.Drill = n.at("drill").drill(false)
	display.Points = n.at("points").points()
	display.Report = n.at("report").report()

	if ttl := n.at("cacheTtl"); ttl.given() {
		seconds := ttl.number()
		if seconds == nil || *seconds != math.Trunc(*seconds) || *seconds < 0 || *seconds > math.MaxInt32 {
			ttl.refuse("must be a number of seconds.")
		} else {
			whole := int(*seconds)
			display.CacheTTL = &whole
		}
	}

	return display
}

func (n node) style() Style {
	if !n.object("must be an object.") {
		return Style{}
	}
	style := Style{
		Title:       n.at("title").words(),
		ReaderNotes: n.at("readerNotes").readerNotes(),
		Unit:        n.at("unit").words(),
		Format:      n.at("format").format(),
		Info:        n.at("info").words(),
		Label:       n.at("label").words(),

		Legend:     choice(n.at("legend"), "", "auto", "bottom", "right", "off"),
		ShowValues: n.at("showValues").flag(),

		Horizontal:  n.at("horizontal").flag(),
		Stacked:     n.at("stacked").flag(),
		CenterValue: n.at("centerValue").words(),
		CenterLabel: n.at("centerLabel").words(),
		DualAxis:    n.at("dualAxis").flag(),
		XLabel:      n.at("xLabel").words(),
		YLabel:      n.at("yLabel").words(),
		PointSize:   n.at("pointSize").number(),

		Min:         n.at("min").number(),
		Max:         n.at("max").number(),
		Target:      n.at("target").number(),
		ShowPercent: n.at("showPercent").flag(),

		Caption:   n.at("caption").words(),
		Accent:    n.at("accent").color(),
		Variant:   choice(n.at("variant"), "", "plain", "kpi", "boxed"),
		Spark:     choice(n.at("spark"), "", "line", "area", "none"),
		Invert:    n.at("invert").flag(),
		Columns:   n.at("columns").whole(1, maxColumns, "must be a whole number between 1 and 6."),
		EmptyText: n.at("emptyText").words(),

		Annotate:  n.at("annotate").annotate(),
		WidthMode: choice(n.at("widthMode"), "must be ladder or value.", "ladder", "value"),

		Note:    n.at("note").words(),
		GroupBy: n.at("groupBy").column(),
		HTML:    n.at("html").code(),

		Formats:    each(n.at("formats"), "must map column names to formats.", node.format),
		TrendLine:  n.at("trendLine").flag(),
		ByYear:     n.at("byYear").flag(),
		Axes:       n.at("axes").axes(),
		Percent:    n.at("percent").flag(),
		TotalLabel: n.at("totalLabel").words(),
		Scale:      choice(n.at("scale"), "", Intensity, GoodBad),
		Middle:     n.at("middle").number(),
		Panels:     n.at("panels").flag(),
		Template:   n.at("template").words(),
	}
	if len(style.Template) > maxTemplate {
		n.at("template").refuse("is too long.")
	}
	for _, column := range n.at("tooltip").items("must be a list of columns.") {
		style.Tooltip = append(style.Tooltip, column.column())
	}
	if len(style.Tooltip) > maxTooltip {
		n.at("tooltip").refuse("may have at most 8 columns.")
	}
	for _, label := range n.at("order").items("must be a list of labels.") {
		style.Order = append(style.Order, label.words())
	}
	for _, condition := range n.at("conditions").items("must be a list of conditions.") {
		style.Conditions = append(style.Conditions, condition.condition())
	}
	style.Mix = n.at("mix").mix()
	for _, goal := range n.at("goals").items("must be a list of {value, label}, {col, label}, {set, label} or {card, label}.") {
		style.Goals = append(style.Goals, goal.goalLine())
	}
	if style.Axes != nil && style.Axes.Scale != "" && (style.Stacked || style.Percent) {
		n.at("axes").at("scale").refuse("does not go with a stack: its heights would not add up.")
	}

	for _, color := range n.at("colors").items("must be a list of colors.") {
		style.Colors = append(style.Colors, color.color())
	}
	if region, _ := n.at("region").value.(string); ulid.MatchString(region) {
		style.Region = strings.ToLower(region)
	} else {
		style.Region = choice(n.at("region"), "", places.Keys()...)
	}
	style.Cells = n.at("cells").whole(minCells, maxCells, "must be a whole number between 10 and 100.")
	style.Labels = each(n.at("labels"), "must map fields to labels.", node.words)
	roles := n.at("comboRoles")
	style.ComboRoles = map[string]Role{}
	if roles.given() && !roles.isObject() {
		roles.refuse("must be an object mapping column → role.", "reason", "combo_roles")
	}
	for _, column := range roles.entries() {
		role, _ := roles.at(column).value.(string)
		if role := Role(role); role != BarRole && role != LineRole {
			roles.refuse("values must be one of: bar, line.", "reason", "combo_roles")
		}
		style.ComboRoles[column] = Role(role)
	}
	if len(style.ComboRoles) == 0 {
		style.ComboRoles = nil
	}
	for _, zone := range n.at("zones").items("must be a list of {upTo, tone}.") {
		style.Zones = append(style.Zones, zone.zone())
	}
	if len(style.Limits()) > maxBorrowed {
		n.refuse(fmt.Sprintf("may take the numbers of at most %d other cards.", maxBorrowed))
	}
	if indent := n.at("indentPct"); indent.given() {
		percent, _ := indent.numberIn(0, maxIndent)
		if percent == nil {
			indent.refuse("must be a number between 0 and 20.")
		} else {
			whole := int(*percent)
			style.IndentPct = &whole
		}
	}

	notes := n.at("stageNotes")
	const captions = "must be a list of at most 20 captions."
	written := notes.items(captions)
	if len(written) > maxGaps {
		notes.refuse(captions)
	}
	for _, note := range written {
		text, ok := note.value.(string)
		if !ok || len([]rune(text)) > maxStageNote {
			notes.refuse(captions)
		}
		style.StageNotes = append(style.StageNotes, text)
	}

	totals := n.at("totals")
	const columns = "must be a list of column names."
	for _, total := range totals.items(columns) {
		column, ok := total.value.(string)
		if !ok {
			totals.refuse(columns)
		}
		style.Totals = append(style.Totals, strings.TrimSpace(column))
	}
	if grand := n.at("grandTotal"); grand.given() {
		shown := grand.flag()
		style.GrandTotal = &shown
	}
	style.Grid = n.at("grid").grid()
	align := n.at("align")
	const sides = "must map column names to left or right."
	style.Align = each(align, sides, func(side node) Side {
		written, _ := side.value.(string)
		if side := Side(written); side != Left && side != Right {
			align.refuse(sides)
		}

		return Side(written)
	})

	return style
}

func (n node) grid() *Grid {
	if !n.object("must be an object.") {
		return nil
	}
	grid := &Grid{Stripes: n.at("stripes").flag(), Numbers: n.at("numbers").flag(), Wrap: n.at("wrap").flag(), List: n.at("list").flag()}
	if freeze := n.at("freeze"); freeze.given() {
		grid.Freeze = new(freeze.whole(0, maxFrozen, "must be a whole number between 0 and 5."))
	}
	grid.Widths = each(n.at("widths"), "must map column names to pixels.", func(width node) int {
		return width.whole(minWidth, maxWidth, "must be a whole number between 48 and 800.")
	})
	if grid.Freeze == nil && !grid.Stripes && !grid.Numbers && !grid.Wrap && !grid.List && len(grid.Widths) == 0 {
		return nil
	}

	return grid
}

func (n node) condition() Condition {
	if !n.isObject() {
		n.refuse("must be an object.")
	}
	c := Condition{
		Col:      n.at("col").column(),
		Kind:     choice(n.at("kind"), "", RuleCondition, ScaleCondition, BarCondition),
		Op:       choice(n.at("op"), "", RuleOps...),
		To:       n.at("to").number(),
		ValueCol: n.at("valueCol").column(),
		Card:     n.at("card").widget(),
		Tone:     choice(n.at("tone"), "", tones...),
		Label:    n.at("label").words(),
		Scale:    choice(n.at("scale"), "", Intensity, GoodBad),
		Min:      n.at("min").number(),
		Max:      n.at("max").number(),
		Middle:   n.at("middle").number(),
		Invert:   n.at("invert").flag(),
	}
	if c.Col == "" {
		n.at("col").refuse("must be a column name.")
	}
	if c.Kind == "" {
		n.at("kind").refuse("must be one of: rule, scale, bar.")
	}
	switch value := n.at("value").value.(type) {
	case nil:
	case string:
		c.Value = value
	default:
		if number := n.at("value").number(); number != nil {
			c.Value = *number
		}
	}
	n.ascend(c.Min, c.Max)
	if c.Card != "" && (c.Kind != RuleCondition || c.ValueCol != "" || c.Value != nil || !slices.Contains(numberOps, c.Op)) {
		n.at("card").refuse("goes with =, !=, >, >=, < or <=, and with no value and no valueCol.")
	}
	if c.Kind != RuleCondition {
		return c
	}

	number, isNumber := c.Value.(float64)
	switch {
	case c.Op == "":
		n.at("op").refuse("must be one of: " + join(RuleOps) + ".")
	case c.Tone == "":
		n.at("tone").refuse("must be one of: " + join(tones) + ".")
	case c.Card != "" || c.Op == "is_null" || c.Op == "is_not_null" || c.ValueCol != "" && c.Op != "between":
	case c.Op == "between":
		if !isNumber || c.To == nil || number > *c.To {
			n.at("value").refuse("must be the first of two numbers, and to the last.")
		}
	case c.Value == nil:
		n.at("value").refuse("is required.")
	case !isNumber && slices.Contains([]string{">", ">=", "<", "<="}, c.Op):
		n.at("value").refuse("must be a number.")
	}

	return c
}

// ascend refuses a range that ends before it begins.
func (n node) ascend(low, high *float64) {
	if low != nil && high != nil && *low >= *high {
		n.at("max").refuse("must be more than min.")
	}
}

func (n node) goalLine() GoalLine {
	if !n.isObject() {
		n.refuse("must be an object.")
	}
	goal := GoalLine{
		Value: n.at("value").number(), Col: n.at("col").column(), Label: n.at("label").words(), Of: n.at("of").column(),
		Set: n.at("set").text("must be a goal."), Card: n.at("card").widget(),
	}
	ways := 0
	for _, isThere := range []bool{goal.Value != nil, goal.Col != "", goal.Set != "", goal.Card != ""} {
		if isThere {
			ways++
		}
	}
	if ways != 1 {
		n.refuse("must have one of value, col, set and card.")
	}
	if goal.Set != "" && !ulid.MatchString(goal.Set) {
		n.at("set").refuse("must be a goal.")
	}

	return goal
}

// widget is the ULID of one.
func (n node) widget() string {
	card := n.text("must be a widget.")
	if card != "" && !ulid.MatchString(card) {
		n.refuse("must be a widget.")
	}

	return card
}

func (n node) zone() Zone {
	if !n.isObject() {
		n.refuse("must be an object.")
	}
	zone := Zone{
		UpTo: n.at("upTo").number(), Share: n.at("share").number(), Col: n.at("col").column(), Card: n.at("card").widget(),
		Tone: choice(n.at("tone"), "", tones...),
	}
	ways := 0
	for _, isThere := range []bool{zone.UpTo != nil, zone.Share != nil, zone.Col != "", zone.Card != ""} {
		if isThere {
			ways++
		}
	}
	if ways != 1 || zone.Tone == "" {
		n.refuse("must have a tone and one of upTo, share, col and card.")
	}
	if zone.Share != nil && !(*zone.Share > 0 && *zone.Share <= 1) {
		n.at("share").refuse("must be more than 0 and at most 1.")
	}

	return zone
}

func (n node) axes() *Axes {
	if !n.object("must be an object.") {
		return nil
	}
	axes := Axes{
		X: n.at("x").words(), Y: n.at("y").words(), Min: n.at("min").number(), Max: n.at("max").number(),
		Scale: choice(n.at("scale"), "", Logarithm, Power), Ticks: n.at("ticks").whole(2, maxTicks, "must be a whole number between 2 and 20."),
	}
	if zero := n.at("zero"); zero.given() {
		axes.Zero = new(zero.flag())
	}
	n.ascend(axes.Min, axes.Max)
	if axes.Scale == Logarithm && axes.Min != nil && *axes.Min <= 0 {
		n.at("min").refuse("must be more than zero on a logarithmic axis.")
	}
	if axes == (Axes{}) {
		return nil
	}

	return &axes
}

func (n node) readerNotes() *ReaderNotes {
	if !n.given() {
		return nil
	}
	if !n.isObject() {
		n.fail("Reader notes must be an object.")
	}
	read := func(key string, limit int) string {
		note := n.at(key)
		text, ok := note.value.(string)
		text = strings.TrimSpace(text)
		if note.given() && (!ok || len([]rune(text)) > limit) {
			note.fail("Reader note must be text within its length limit.")
		}

		return text
	}
	notes := ReaderNotes{Definition: read("definition", 2000), Source: read("source", 300)}
	if notes == (ReaderNotes{}) {
		return nil
	}

	return &notes
}

var currency = regexp.MustCompile(`\A[A-Z]{3}\z`)

func (n node) format() *model.Format {
	if !n.object("must be an object.") || len(n.entries()) == 0 {
		return nil
	}
	format := &model.Format{Kind: choice(n.at("kind"), "", formatKinds...)}
	if format.Kind == "" {
		n.at("kind").refuse("must be one of: " + join(formatKinds) + ".")
	}
	code := n.at("currency")
	format.Currency = strings.ToUpper(code.text("must be a currency code, such as USD."))
	if format.Currency != "" && !currency.MatchString(format.Currency) {
		code.refuse("must be a currency code, such as USD.")
	}
	if decimals := n.at("decimals"); decimals.given() {
		whole := decimals.whole(0, maxDecimals, "must be a whole number between 0 and 6.")
		format.Decimals = &whole
	}
	if compact := n.at("compact"); compact.given() {
		on := compact.flag()
		format.Compact = &on
	}
	format.Prefix, format.Suffix = n.at("prefix").affix(), n.at("suffix").affix()
	if format.Scale = n.at("scale").number(); format.Scale != nil && !model.Scales(*format.Scale) {
		n.at("scale").refuse("must be a number other than zero.")
	}
	format.Unit = choice(n.at("unit"), "", model.TimeUnits...)
	format.Date = choice(n.at("date"), "", model.DateStyles...)

	return format
}

func (n node) affix() string {
	text := n.text("must be a text.")
	if len([]rune(text)) > model.MaxAffix {
		n.refuse(fmt.Sprintf("must have at most %d characters.", model.MaxAffix))
	}

	return text
}

func (n node) annotate() *Annotate {
	if !n.given() {
		return nil
	}
	list, many := n.value.([]any)
	if !many {
		list = []any{n.value}
	}
	if len(list) > maxGaps {
		n.refuse(fmt.Sprintf("must have at most %d entries.", maxGaps))
	}
	var gaps []Annotation
	for _, value := range list {
		gaps = append(gaps, choice(node{n.r, n.path, value}, "", annotations...))
		if value == nil {
			n.refuse("must be one of: " + join(annotations) + ".")
		}
	}
	if !many {
		return &Annotate{Every: gaps[0]}
	}

	return &Annotate{Gaps: gaps}
}

func (n node) comparisons() []Comparison {
	var list []Comparison
	for _, item := range n.items("must be a list of {col, label}.") {
		if !item.isObject() {
			item.refuse("must be an object.")
		}
		comparison := Comparison{Col: item.at("col").column(), Label: item.at("label").words()}
		if comparison.Col == "" {
			item.at("col").refuse("must be a column name.")
		}
		list = append(list, comparison)
	}

	return list
}

// columns is the map of a widget. Without a single choice in it there is none.
func (n node) columns() *Map {
	if !n.object("must be an object.") {
		return nil
	}
	m := Map{
		LabelCol:  n.at("labelCol").column(),
		LatCol:    n.at("latCol").column(),
		LngCol:    n.at("lngCol").column(),
		PostalCol: n.at("postalCol").column(),
		ValueCol:  n.at("valueCol").column(),
		XCol:      n.at("xCol").column(),
		YCol:      n.at("yCol").column(),
		SizeCol:   n.at("sizeCol").column(),
		ColorCol:  n.at("colorCol").column(),
		MaxCol:    n.at("maxCol").column(),
		TargetCol: n.at("targetCol").column(),
		SubCol:    n.at("subCol").column(),
		TitleCol:  n.at("titleCol").column(),
		RightCol:  n.at("rightCol").column(),
		ToCol:     n.at("toCol").column(),
		SplitCol:  n.at("splitCol").column(),
		StartCol:  n.at("startCol").column(),
		EndCol:    n.at("endCol").column(),

		Comparisons: n.at("comparisons").comparisons(),
	}
	for _, level := range n.at("levels").items("must be a list of column names.") {
		m.Levels = append(m.Levels, level.column())
	}
	for _, item := range n.at("series").items("must be a list of {name, col}.") {
		role, _ := item.at("role").value.(string)
		if item.at("role").given() && Role(role) != BarRole && Role(role) != LineRole {
			node{n.r, "map.series.role", nil}.fail("spec.map.series[].role must be one of: bar, line.", "reason", "combo_roles")
		}
		series := Series{
			Col:    item.at("col").column(),
			Name:   item.at("name").words(),
			Role:   Role(role),
			Color:  item.at("color").color(),
			Dashed: item.at("dashed").flag(),
			Area:   item.at("area").flag(),
		}
		if series.Col == "" {
			item.at("col").refuse("must be a column name.")
		}
		m.Series = append(m.Series, series)
	}
	for _, item := range n.at("items").items("must be a list of {label, col}.") {
		if !item.isObject() {
			item.refuse("must be an object.")
		}
		m.Items = append(m.Items, KPI{
			Label:    item.at("label").words(),
			Col:      item.at("col").column(),
			Value:    item.at("value").words(),
			SubCol:   item.at("subCol").column(),
			Sub:      item.at("sub").words(),
			DeltaCol: item.at("deltaCol").column(),
			Delta:    item.at("delta").words(),
			Dir:      choice(item.at("dir"), "", "up", "down"),
			Tone:     choice(item.at("tone"), "", tones...),
			Info:     item.at("info").words(),
			Color:    item.at("color").color(),

			Invert:      item.at("invert").flag(),
			Comparisons: item.at("comparisons").comparisons(),
		})
	}
	for _, item := range n.at("columns").items("must be a list of {key, label}.") {
		column := Column{
			Key:    item.at("key").column(),
			Label:  item.at("label").words(),
			Align:  choice(item.at("align"), "", Left, Right),
			Mono:   item.at("mono").flag(),
			Strong: item.at("strong").flag(),
			Type:   choice(item.at("type"), "", "badge"),
			Format: item.at("format").format(),
		}
		if column.Key == "" {
			item.at("key").refuse("must be a column name.")
		}
		if column.Label == "" {
			column.Label = column.Key
		}
		m.Columns = append(m.Columns, column)
	}

	if reflect.ValueOf(m).IsZero() {
		return nil
	}

	return &m
}

func (n node) drill(on bool) *Drill {
	if !n.object("must be an object.") {
		return nil
	}
	drill := &Drill{
		Enabled: on || n.at("enabled").flag(),
		Mode:    choice(n.at("mode"), "", "filter", "dashboard", "url", "levels", "none"),
		Levels:  n.at("levels").groups(),
	}
	if drill.Mode == "" {
		drill.Mode = "filter"
	}
	entries := n.at("emit").items("must be an array.")
	if len(entries) > maxEmit {
		n.at("emit").fail(fmt.Sprintf("Too many drill emit entries (max %d).", maxEmit))
	}
	for _, entry := range entries {
		if !entry.isObject() {
			entry.refuse("must be an object.")
		}
		emit := Emit{From: entry.at("from").column(), As: entry.at("as").text("must be a text.")}
		if emit.From == "" {
			entry.at("from").refuse("must be a non-empty string.")
		}
		if entry.at("as").given() && !identifier.MatchString(emit.As) {
			entry.at("as").refuse(identifierRule)
		}
		drill.Emit = append(drill.Emit, emit)
	}

	target := n.at("target")
	if target.object("must be an object.") {
		drill.Target = &DrillTarget{
			Dashboard:   strings.TrimSpace(target.at("dashboard").text("must be a text.")),
			Params:      target.at("params").targetParams(),
			URLTemplate: strings.TrimSpace(target.at("urlTemplate").text("must be a text.")),
			NewTab:      target.at("newTab").flag(),
		}
	}
	var chosen DrillTarget
	if drill.Target != nil {
		chosen = *drill.Target
	}
	if drill.Enabled && drill.Mode == "dashboard" && chosen.Dashboard == "" {
		target.at("dashboard").refuse(`is required for mode "dashboard".`)
	}
	// Checked while it is off too: it opens in the browser of whoever turns it on.
	if (chosen.URLTemplate != "" || drill.Enabled && drill.Mode == "url") && !webAddress.MatchString(chosen.URLTemplate) {
		target.at("urlTemplate").refuse(`must be an http(s) URL for mode "url".`)
	}
	if drill.Enabled && drill.Mode == "levels" && len(drill.Levels) == 0 {
		n.at("levels").refuse(`is required for mode "levels".`)
	}
	drill.Columns = each(n.at("columns"), "must map column names to clicks.", node.columnDrill)

	return drill
}

// columnDrill is the click on one column, which has no levels and no columns.
func (n node) columnDrill() *Drill {
	drill := n.drill(true)
	switch {
	case drill == nil:
		n.refuse("must be an object.")
	case drill.Mode == "levels" || drill.Mode == "none" || drill.Columns != nil:
		n.at("mode").refuse("must be one of: filter, dashboard, url.")
	case len(drill.Emit) == 0:
		n.at("emit").refuse("is required for the click on a column.")
	default:
		drill.Emit = named(drill.Emit)
	}

	return drill
}

func (n node) groups() []sqlgen.Dimension {
	items := n.items("must be a list of dimensions.")
	if len(items) > maxGroups {
		n.fail(fmt.Sprintf("Too many entries in spec.%s (max %d).", n.path, maxGroups))
	}
	var groups []sqlgen.Dimension
	for _, item := range items {
		dimension, ok := sqlgen.ParseDimension(item.value)
		if !ok || dimension.Field == "" {
			item.refuse("must be a field name or {field, bucket?, step?}.")
		}
		groups = append(groups, dimension)
	}

	return groups
}

func (n node) points() *Points {
	if !n.object("must be an object.") {
		return nil
	}
	points := &Points{By: n.at("by").groups()}
	records := n.at("records").items("must be a list of field names.")
	if len(records) > maxGroups {
		n.at("records").fail(fmt.Sprintf("Too many entries in spec.%s.records (max %d).", n.path, maxGroups))
	}
	for _, item := range records {
		name := item.column()
		if name == "" {
			item.refuse("must be a field name.")
		}
		points.Records = append(points.Records, name)
	}
	for _, item := range n.at("outside").items("must be a list.") {
		opening := choice(item, "", OpenFilter, OpenRecords, OpenBy, OpenZoom)
		// Whoever has no account sees what somebody chose to show, and never the whole model.
		if opening == OpenRecords && points.Records == nil || opening == OpenBy && points.By == nil {
			item.refuse(fmt.Sprintf("needs the fields to show, in spec.%s.%s.", n.path, opening))
		}
		if !slices.Contains(points.Outside, opening) {
			points.Outside = append(points.Outside, opening)
		}
	}

	return points
}

func (n node) targetParams() map[string]string {
	const rule = "must map filter keys to string templates."

	params := each(n, "must be an object.", func(value node) string {
		written, ok := value.value.(string)
		if !ok {
			n.refuse(rule)
		}

		return written
	})
	for key := range params {
		if !identifier.MatchString(key) {
			n.refuse(rule)
		}
	}

	return params
}

// each reads an object with one value for each name.
func each[T any](n node, problem string, read func(node) T) map[string]T {
	if !n.object(problem) {
		return nil
	}
	var out map[string]T
	for _, key := range n.entries() {
		if out == nil {
			out = map[string]T{}
		}
		out[key] = read(n.at(key))
	}

	return out
}
