package widget

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"

	"app/engine/model"
)

// Types are all of them, in the order they are offered.
var Types = []Type{KPIs, Bar, Bars, Line, Area, Donut, Gauge, Funnel, Table, List, Progress, Scatter, Combo, Trend, Stages, Histogram}

var (
	tones       = []Tone{Positive, Warning, Negative, Neutral}
	annotations = []Annotation{Ratio, Pct, Delta, Off}
	webAddress  = regexp.MustCompile(`(?i)\Ahttps?://`)
)

const (
	maxDecimals  = 6
	maxColumns   = 6
	maxIndent    = 20
	maxGaps      = 20
	maxStageNote = 80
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
	display.Drill = n.at("drill").drill()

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
	}

	for _, color := range n.at("colors").items("must be a list of colors.") {
		style.Colors = append(style.Colors, color.color())
	}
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
		upTo, tone := zone.at("upTo").number(), choice(zone.at("tone"), "", tones...)
		if upTo == nil || tone == "" {
			zone.refuse("must be {upTo, tone}.")

			continue
		}
		style.Zones = append(style.Zones, Zone{*upTo, tone})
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
	format := &model.Format{Kind: choice(n.at("kind"), "", "number", "currency", "percent", "url", "email")}
	if format.Kind == "" {
		n.at("kind").refuse("must be one of: number, currency, percent, url, email.")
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

	return format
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

// columns is the map of a widget. Without a single choice in it there is none.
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

func (n node) columns() *Map {
	if !n.object("must be an object.") {
		return nil
	}
	m := Map{
		LabelCol:  n.at("labelCol").column(),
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

		Comparisons: n.at("comparisons").comparisons(),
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

func (n node) drill() *Drill {
	if !n.object("must be an object.") {
		return nil
	}
	drill := &Drill{
		Enabled: n.at("enabled").flag(),
		Mode:    choice(n.at("mode"), "", "filter", "dashboard", "url"),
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

	return drill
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
