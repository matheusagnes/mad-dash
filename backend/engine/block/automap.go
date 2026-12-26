package block

import (
	"cmp"
	"slices"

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
	case widget.Bar, widget.Histogram, widget.Donut, widget.Funnel, widget.Progress, widget.Stages:
		return &widget.Map{LabelCol: label, ValueCol: valueFor(label, numbers, names)}
	case widget.Bars, widget.Combo:
		return &widget.Map{LabelCol: label, Series: seriesFor(label, numbers, names, columns)}
	case widget.Line, widget.Area:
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

func seriesFor(label string, numbers, names []string, columns []Column) []widget.Series {
	others := slices.DeleteFunc(slices.Clone(numbers), func(name string) bool { return name == label })
	if len(others) == 0 {
		others = []string{valueFor(label, numbers, names)}
	}
	var series []widget.Series
	for _, name := range others {
		series = append(series, widget.Series{Name: labelOf(name, columns), Col: name})
	}

	return series
}
