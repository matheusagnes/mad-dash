package block

import (
	"cmp"
	"slices"
	"strings"

	"app/engine/result"
	"app/engine/widget"
)

// AutoMap chooses the columns when nobody did: a text or a date names the values, and
// numbers are the values. A table needs no map, since it shows every column.
func AutoMap(t widget.Type, columns []Column) *widget.Map {
	var names, texts, dates, numbers []string
	for _, column := range columns {
		names = append(names, column.Name)
		if column.Format.IsName() {
			texts = append(texts, column.Name)

			continue
		}
		switch column.Type {
		case result.String, result.Boolean, result.JSON:
			texts = append(texts, column.Name)
		case result.Date, result.Datetime:
			dates = append(dates, column.Name)
		case result.Number:
			numbers = append(numbers, column.Name)
		}
	}
	label := first(texts, dates, names)
	x := first(dates, texts, names)

	switch t {
	case widget.PointsMap:
		return located(columns, texts, numbers)
	case widget.Heatmap, widget.Calendar, widget.Treemap, widget.Sunburst, widget.Sankey, widget.BoxPlot, widget.Gantt, widget.Brazil:
		return grouped(t, columns)
	case widget.Bar, widget.Histogram, widget.Donut, widget.Funnel, widget.Progress, widget.Stages, widget.Pie, widget.Waterfall:
		return &widget.Map{LabelCol: label, ValueCol: valueFor(label, numbers, names)}
	case widget.Bars, widget.Combo, widget.Radar:
		if main, split := splitsOf(columns); split != "" && t != widget.Combo {
			return &widget.Map{LabelCol: main, SplitCol: split, Series: seriesFor(main, without(numbers, split), names, columns)}
		}

		return &widget.Map{LabelCol: label, Series: seriesFor(label, numbers, names, columns)}
	case widget.Line, widget.Area:
		if main, split := splitsOf(columns); split != "" {
			return &widget.Map{XCol: main, SplitCol: split, Series: seriesFor(main, without(numbers, split), names, columns)}
		}

		return &widget.Map{XCol: x, Series: seriesFor(x, numbers, names, columns)}
	case widget.Trend:
		value := valueFor(x, numbers, names)

		return &widget.Map{XCol: x, ValueCol: value, Comparisons: comparisonsOf(value, columns)}
	case widget.KPIs:
		if len(numbers) == 0 {
			numbers = names
		}
		m := &widget.Map{}
		for _, name := range numbers {
			column := columns[slices.Index(names, name)]
			if column.Of == "" || !slices.Contains(names, column.Of) {
				m.Items = append(m.Items, widget.KPI{Label: labelOf(name, columns), Col: name, Comparisons: comparisonsOf(name, columns)})
			}
		}

		return m
	case widget.Gauge:
		return &widget.Map{ValueCol: first(numbers, names)}
	case widget.Scatter:
		m := &widget.Map{XCol: first(numbers), LabelCol: first(texts)}
		if len(numbers) > 1 {
			m.YCol = numbers[1]
		}

		return m
	case widget.List:
		m := &widget.Map{TitleCol: label}
		if len(texts) > 1 {
			m.SubCol = texts[1]
		}
		if len(numbers) > 0 {
			m.RightCol = valueFor(label, numbers, nil)
		}

		return m
	}

	return &widget.Map{}
}

// Shows are the columns that somebody reads in the chart. The others came in the answer, and
// nobody is told about them.
func Shows(columns []Column, spec Spec) []string {
	m := spec.Map
	if m == nil {
		m = AutoMap(spec.Type, drawn(dated(columns), &spec.Style))
	}
	var names []string
	add := func(more ...string) {
		for _, name := range more {
			if name != "" && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if spec.Type == widget.Table {
		for _, column := range m.Columns {
			add(column.Key)
		}
		for _, column := range columns {
			if len(m.Columns) == 0 {
				add(column.Name)
			}
		}

		return names
	}
	add(m.LabelCol, m.XCol, m.YCol, m.ToCol, m.TitleCol, m.SubCol, m.RightCol, m.StartCol, m.EndCol, m.SplitCol)
	add(m.Levels...)
	add(m.LatCol, m.LngCol, m.PostalCol)
	add(m.ValueCol)
	for _, series := range m.Series {
		add(series.Col)
	}
	for _, item := range m.Items {
		add(item.Col)
	}

	return names
}

// located finds where the points are by the names of the columns, or takes the first numbers.
func located(columns []Column, texts, numbers []string) *widget.Map {
	named := func(beginnings ...string) string {
		for _, column := range columns {
			for _, beginning := range beginnings {
				if strings.HasPrefix(strings.ToLower(column.Name), beginning) {
					return column.Name
				}
			}
		}

		return ""
	}
	m := &widget.Map{LatCol: named("lat"), LngCol: named("lng", "lon")}
	if m.LatCol == "" || m.LngCol == "" {
		m.LatCol, m.LngCol = "", ""
		if m.PostalCol = named("cep", "postal", "zip"); m.PostalCol == "" && len(numbers) > 1 {
			m.LatCol, m.LngCol = numbers[0], numbers[1]
		}
	}
	isFree := func(name string) bool { return name != m.LatCol && name != m.LngCol && name != m.PostalCol }
	if at := slices.IndexFunc(texts, isFree); at >= 0 {
		m.LabelCol = texts[at]
	} else {
		m.LabelCol = m.PostalCol
	}
	if at := slices.IndexFunc(numbers, isFree); at >= 0 {
		m.ValueCol = numbers[at]
	}

	return m
}

// grouped maps the charts that need more than one group, or where a number may be one: the
// columns that a model groups by, or else the ones that are not numbers.
func grouped(t widget.Type, columns []Column) *widget.Map {
	var groups, dates, values []string
	model := slices.ContainsFunc(columns, func(c Column) bool { return c.Group })
	for i, column := range columns {
		// A number in the first column of a SELECT is a group too when there are others.
		group := column.Group || !model && (column.Type != result.Number || i == 0 && len(columns) > 1)
		switch {
		case !group:
			values = append(values, column.Name)
		case isDate(column):
			dates = append(dates, column.Name)
			fallthrough
		default:
			groups = append(groups, column.Name)
		}
	}
	nth := func(list []string, i int) string {
		if i < len(list) {
			return list[i]
		}

		return ""
	}
	m := &widget.Map{ValueCol: nth(values, 0)}
	switch t {
	case widget.Heatmap:
		m.XCol, m.YCol = nth(groups, 0), nth(groups, 1)
		if m.YCol != "" && slices.Contains(dates, m.YCol) && !slices.Contains(dates, m.XCol) {
			m.XCol, m.YCol = m.YCol, m.XCol // time goes from left to right
		}
	case widget.Calendar:
		m.XCol = first(dates, groups)
	case widget.Treemap, widget.Sunburst:
		m.Levels = groups
	case widget.Sankey:
		m.LabelCol, m.ToCol = nth(groups, 0), nth(groups, 1)
	case widget.BoxPlot, widget.Brazil:
		m.LabelCol = nth(groups, 0)
	case widget.Gantt:
		others := slices.DeleteFunc(slices.Clone(groups), func(name string) bool { return slices.Contains(dates, name) })
		m = &widget.Map{LabelCol: nth(others, 0), ColorCol: nth(others, 1), StartCol: nth(dates, 0), EndCol: nth(dates, 1)}
	}

	return m
}

// drawn are the columns without the ones that are only goals of the others, or only in the tooltip.
func drawn(columns []Column, style *widget.Style) []Column {
	return slices.DeleteFunc(slices.Clone(columns), func(c Column) bool {
		return slices.Contains(style.Tooltip, c.Name) || slices.ContainsFunc(style.Goals, func(goal widget.GoalLine) bool { return goal.Col == c.Name })
	})
}

func comparisonsOf(name string, columns []Column) []widget.Comparison {
	var list []widget.Comparison
	for _, column := range columns {
		if column.Of == name {
			list = append(list, widget.Comparison{Col: column.Name})
		}
	}

	return list
}

func labelOf(name string, columns []Column) string {
	i := slices.IndexFunc(columns, func(c Column) bool { return c.Name == name })

	return cmp.Or(columns[i].Label, name)
}

func first(lists ...[]string) string {
	for _, list := range lists {
		if len(list) > 0 {
			return list[0]
		}
	}

	return ""
}

// valueFor is the first number that is not the label itself, unless there is no other.
func valueFor(label string, numbers, names []string) string {
	if len(numbers) == 0 {
		numbers = names
	}
	for _, name := range numbers {
		if name != label {
			return name
		}
	}

	return first(numbers)
}

func without(list []string, name string) []string {
	return slices.DeleteFunc(slices.Clone(list), func(other string) bool { return other == name })
}

func seriesFor(label string, numbers, names []string, columns []Column) []widget.Series {
	others := without(numbers, label)
	if len(others) == 0 {
		others = []string{valueFor(label, numbers, names)}
	}
	var series []widget.Series
	for _, name := range others {
		series = append(series, widget.Series{Name: labelOf(name, columns), Col: name})
	}

	return series
}
