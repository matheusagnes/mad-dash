// Package insight reads the numbers of a widget: whether an alert is to be sent, what
// moved, and which part of it did. A number that is not there is never taken for zero,
// since somebody would act on it.
package insight

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/block"
	"app/engine/model"
)

// Answer is what a widget shows, and whether all of it is there.
type Answer struct {
	Block block.Block
	Rows  int
	// Truncated is for rows that were left out, and CellsCut for long cells.
	Truncated, CellsCut bool
}

// Widget is one of a dashboard.
type Widget struct {
	ULID, Name string
	Answer
}

// series is a list of numbers with a name.
type series struct {
	name string
	// col is the column of the numbers, for a rule written with it or before the name changed.
	col    string
	values []float64 // NaN where there is nothing
	// labels has one for each value, or is nil when they are not of the same thing.
	labels []string
	// ordered is for labels that follow time, however they are written.
	ordered bool
	format  *model.Format
}

func (s *series) isEmpty() bool {
	return !slices.ContainsFunc(s.values, isThere)
}

// adds tells whether the sum of the values means something. The one of averages does not.
func (s *series) adds() bool { return s.format == nil || !s.format.NoSum }

func isThere(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

// seriesOf are the ones somebody can name in an alert, by what the reader sees.
func seriesOf(b block.Block) []series {
	all := listed(b)
	if !block.HasNames(b) {
		return all
	}
	// Sunday is not the last of the days, and nobody chooses a series called "7".
	switch b.(type) {
	case *block.Bar, *block.Donut, *block.Funnel, *block.Stages, *block.Progress, *block.Waterfall, *block.Tree:
		all = all[:1]
	}
	for i := range all {
		all[i].labels, all[i].ordered = nil, false
	}

	return all
}

func listed(b block.Block) []series {
	switch b := b.(type) {
	case *block.KPIs:
		var all []series
		for _, item := range b.Items {
			if value, ok := numbers([]any{item.Value}); ok && item.Label != "" {
				all = append(all, series{name: item.Label, col: item.Col, values: value, format: item.Format})
			}
			for _, c := range item.Comparisons {
				if value, ok := numbers([]any{c.Value}); ok {
					all = append(all, series{name: item.Label + ": " + c.Label, values: value, format: c.Format})
				}
			}
		}

		return all
	case *block.Bar:
		return items(b.Data, b.Partial, b.Format)
	case *block.Donut:
		return items(b.Data, b.Partial, b.Format)
	case *block.Funnel:
		return items(b.Steps, b.Partial, b.Format)
	case *block.Stages:
		return items(b.Steps, b.Partial, b.Format)
	case *block.Progress:
		same := make([]block.Item, len(b.Items))
		for i, item := range b.Items {
			same[i] = block.Item{Label: item.Label, Value: item.Value}
		}

		return items(same, b.Partial, b.Format)
	case *block.Bars:
		return bars(b.Series, b.Categories)
	case *block.Line:
		return lines(b.Series, b.XLabels, true)
	case *block.Combo:
		return append(bars(b.Bars, b.Categories), lines(b.Lines, b.Categories, false)...)
	case *block.Waterfall:
		steps := make([]block.Item, len(b.Steps))
		for i, step := range b.Steps {
			steps[i] = step.Item
		}

		return items(steps, b.Partial, b.Format)
	case *block.Radar:
		return bars(b.Series, b.Categories)
	case *block.BrazilMap:
		places := make([]block.Item, len(b.Data))
		for i, place := range b.Data {
			places[i] = block.Item{Label: place.Label(), Value: place.Value}
		}

		return items(places, b.Partial || len(b.Notices) > 0, b.Format)
	case *block.PointsMap:
		var pins []block.Item
		for _, pin := range b.Pins {
			if pin.Value != nil {
				pins = append(pins, block.Item{Label: pin.Label, Value: *pin.Value})
			}
		}

		return items(pins, b.Partial || len(b.Notices) > 0, b.Format)
	case *block.Calendar:
		days := series{name: "value", ordered: true, format: b.Format}
		for _, day := range b.Days {
			days.values, days.labels = append(days.values, day.Value), append(days.labels, day.Date)
		}

		return []series{days}
	case *block.Tree:
		tops := make([]block.Item, len(b.Nodes))
		for i, node := range b.Nodes {
			tops[i] = block.Item{Label: node.Label, Value: node.Value}
		}

		return items(tops, b.Partial || len(b.Notices) > 0, b.Format)
	case *block.Gauge:
		return []series{{name: "value", values: []float64{b.Value}, format: b.Format}}
	case *block.Trend:
		return []series{{"value", "", without(b.Points, b.Missing), b.XLabels, true, b.Format}}
	case *block.List:
		right := make([]any, len(b.Items))
		for i, item := range b.Items {
			right[i] = item.Right
		}
		if values, ok := numbers(right); ok {
			return []series{{name: "right", values: values}}
		}
	case *block.Table:
		return table(b)
	case *block.Pivot:
		return pivot(b)
	}

	return nil
}

// items has all of them as "value", and each one by its label.
func items(list []block.Item, partial bool, format *model.Format) []series {
	whole := series{name: "value", format: format}
	if partial {
		// Nobody knows where the row without a number was.
		whole.values, whole.labels = []float64{math.NaN()}, []string{""}
	}
	each := []series{}
	for _, item := range list {
		whole.values, whole.labels = append(whole.values, item.Value), append(whole.labels, item.Label)
		if item.Label == "" || item.Label == whole.name {
			continue
		}
		i := slices.IndexFunc(each, func(s series) bool { return s.name == item.Label })
		if i < 0 {
			i = len(each)
			each = append(each, series{name: item.Label, format: format})
		}
		each[i].values = append(each[i].values, item.Value)
	}

	return append([]series{whole}, each...)
}

func bars(list []block.ValueSeries, labels []string) []series {
	all := make([]series, len(list))
	for i, s := range list {
		all[i] = series{s.Name, s.Col, without(s.Values, s.Missing), labels, false, s.Format}
	}

	return all
}

func lines(list []block.PointSeries, labels []string, ordered bool) []series {
	all := make([]series, len(list))
	for i, s := range list {
		all[i] = series{s.Name, s.Col, without(s.Points, s.Missing), labels, ordered, s.Format}
	}

	return all
}

func without(values []float64, missing []int) []float64 {
	values = slices.Clone(values)
	for _, i := range missing {
		values[i] = math.NaN()
	}

	return values
}

// table has a series for each column of numbers. The labels are the dates of the rows,
// when one column has them and no other does.
func table(b *block.Table) []series {
	var all []series
	var labels []string
	dated := 0
	for i, column := range b.Columns {
		if column.Format.IsName() {
			continue
		}
		cells := cellsOf(b, i)
		if values, ok := numbers(cells); ok {
			all = append(all, series{name: column.Key, values: values, format: column.Format})
		} else if texts, ok := dates(cells); ok {
			labels = texts
			dated++
		}
	}
	if dated == 1 {
		for i := range all {
			all[i].labels = labels
		}
	}

	return all
}

func cellsOf(b *block.Table, column int) []any {
	cells := make([]any, len(b.Rows.Cells))
	for i, row := range b.Rows.Cells {
		cells[i] = row[column]
	}

	return cells
}

func dates(cells []any) ([]string, bool) {
	texts := make([]string, len(cells))
	for i, cell := range cells {
		texts[i], _ = cell.(string)
		if _, ok := period(texts[i]); !ok {
			return nil, false
		}
	}

	return texts, len(texts) > 0
}

func pivot(b *block.Pivot) []series {
	all := make([]series, len(b.Measures))
	for i, measure := range b.Measures {
		all[i] = series{name: measure.Label, format: measure.Format}
	}
	for _, row := range b.Cells {
		for i, cell := range row {
			s := &all[i%len(all)]
			s.values = append(s.values, float64(cell))
		}
	}

	return all
}

// numbers reads cells that are all numbers or empty. One text among them and they are not
// a series: leaving it out would give the total of something else.
func numbers(cells []any) ([]float64, bool) {
	values := make([]float64, len(cells))
	for i, cell := range cells {
		switch cell := cell.(type) {
		case int64:
			values[i] = float64(cell)
		case float64:
			values[i] = cell
		case string:
			cell = strings.TrimSpace(cell)
			if cell == "" {
				values[i] = math.NaN()
				continue
			}
			value, err := strconv.ParseFloat(cell, 64)
			if err != nil || strings.Trim(cell, "0123456789+-.eE") != "" {
				return nil, false
			}
			values[i] = value
		default:
			values[i] = math.NaN()
		}
	}

	return values, true
}

// period reads the date of a label: a month, a day, or the midnight that starts one.
func period(label string) (time.Time, bool) {
	for _, layout := range []string{time.DateOnly, "2006-01", time.DateTime, "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05"} {
		if day, err := time.Parse(layout, label); err == nil {
			year, month, date := day.Date()

			return time.Date(year, month, date, 0, 0, 0, 0, time.UTC), day.Hour()+day.Minute()+day.Second() == 0
		}
	}

	return time.Time{}, false
}

// step is the distance between two dates that follow one another.
type step struct{ years, months, days int }

// steps goes from the shortest to the longest.
var steps = []step{{days: 1}, {days: 7}, {months: 1}, {months: 3}, {years: 1}}

func (s step) from(day time.Time) time.Time { return day.AddDate(s.years, s.months, s.days) }

func (s step) before(day time.Time) time.Time { return day.AddDate(-s.years, -s.months, -s.days) }

// cadence is the step that most dates are at from the one before. There is none when no
// step is.
func cadence(days []time.Time) (step, bool) {
	counts := make([]int, len(steps))
	for i := 1; i < len(days); i++ {
		for j, s := range steps {
			if s.from(days[i-1]).Equal(days[i]) {
				counts[j]++
				break
			}
		}
	}
	most := slices.Index(counts, slices.Max(counts))

	return steps[most], counts[most] > 0
}
