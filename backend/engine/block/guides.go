package block

import (
	"math"
	"slices"

	"app/engine/model"
	"app/engine/result"
	"app/engine/widget"
)

// Shown is how a chart is written.
type Shown struct {
	Legend     string `json:"legend,omitzero"`
	ShowValues bool   `json:"showValues,omitzero"`
	// Panels is for charts with series: each one in its own.
	Panels bool `json:"panels,omitzero"`
}

// Extra is a column that is only written in the tooltip, with a number for each label.
type Extra struct {
	Name   string        `json:"name"`
	Values []Cell        `json:"values"`
	Format *model.Format `json:"format,omitzero"`
}

// extras are none when a label has many rows, which would each have their own number.
func (b *builder) extras(labels int) []Extra {
	if labels != len(b.Rows) {
		return nil
	}
	var extras []Extra
	for _, name := range b.style.Tooltip {
		column := b.find(name)
		if column < 0 {
			continue
		}
		extra := Extra{Name: labelOf(name, b.Columns), Values: empty(labels), Format: b.format(column)}
		for i, row := range b.Rows {
			if n, ok := number(row[column]); ok {
				extra.Values[i] = Cell(n)
			}
		}
		extras = append(extras, extra)
	}

	return extras
}

// Guides are what a chart is read against.
type Guides struct {
	Goals      []Target     `json:"goals,omitzero"`
	TrendLines []TrendLine  `json:"trendLines,omitzero"`
	Axes       *widget.Axes `json:"axes,omitzero"`
}

// Target is a number to reach, the same all along or one for each label. Without a Label its
// author gave it no name: the one of its column is not for readers, who do not see it.
type Target struct {
	Label   string        `json:"label,omitzero"`
	Value   *float64      `json:"value,omitzero"`
	Values  []float64     `json:"values,omitzero"`
	Missing []int         `json:"missing,omitzero"` // as in ValueSeries
	Format  *model.Format `json:"format,omitzero"`
}

// TrendLine is the straight line closest to the numbers of a series.
type TrendLine struct {
	Name   string    `json:"name"` // of the series, empty for the sum of a stack
	Color  string    `json:"color,omitzero"`
	Points []float64 `json:"points"`
}

// Notice says what was left out of a chart, or changed in it. Examples are the first ones.
type Notice struct {
	Reason   string   `json:"reason"`
	Count    int      `json:"count,omitzero"`
	Examples []string `json:"examples,omitzero"`
}

// The reasons of a notice.
const (
	UnknownState  = "unknown_state"
	RepeatedState = "repeated_state"
	UnknownCity   = "unknown_city"
	RepeatedCity  = "repeated_city"
	// A place that is not in the region of a map, by its name, or by where it is on Earth.
	UnknownPlace  = "unknown_place"
	RepeatedPlace = "repeated_place"
	NoPlace       = "no_place"
	OutsideMap    = "outside_map"
	NoPostalCodes = "no_postal_codes" // the installation has no table of them
	ManyPoints    = "many_points"
	NoNumber      = "no_number"
	NotPositive   = "not_positive"
	NoDates       = "no_dates"
	Loop          = "loop"
	LogScale      = "log_scale"
	OtherPeriod   = "other_period"
	ManySeries    = "many_series"
	NoGoal        = "no_goal"
	// MissingCards: numbers of other cards that could not be read are not in this one.
	MissingCards = "missing_cards"
	// Currencies: numbers in different currencies make no other.
	Currencies = "currencies"
	CutBefore  = "cut_before"
)

const maxExamples = 5

func (b *builder) notice(reason, example string) {
	i := slices.IndexFunc(b.header.Notices, func(n Notice) bool { return n.Reason == reason })
	if i < 0 {
		i = len(b.header.Notices)
		b.header.Notices = append(b.header.Notices, Notice{Reason: reason})
	}
	n := &b.header.Notices[i]
	n.Count++
	if example != "" && len(n.Examples) < maxExamples && !slices.Contains(n.Examples, example) {
		n.Examples = append(n.Examples, example)
	}
}

func (b *builder) shown() Shown { return Shown{b.style.Legend, b.style.ShowValues, b.style.Panels} }

// guides are the ones of a chart with these series.
func (b *builder) guides(all []series, stacked bool) Guides {
	guides := Guides{Axes: b.style.Axes}
	for _, goal := range b.style.Goals {
		target := Target{Label: goal.Label, Value: goal.Value, Format: b.format(-1)}
		if goal.Col != "" {
			column := b.find(goal.Col)
			if column < 0 {
				continue
			}
			numbers, missing, ok := b.numbers(column)
			if !ok {
				continue
			}
			target.Format = b.format(column)
			target.Values, target.Missing = numbers, missing
		} else if len(all) > 0 && target.Format == nil {
			target.Format = all[0].format
		}
		guides.Goals = append(guides.Goals, target)
	}
	if b.style.TrendLine && !b.style.Percent {
		lines := all
		if stacked {
			lines = []series{stackOf(all)}
		}
		for _, s := range lines {
			if points := trendLine(s.numbers, s.missing); points != nil {
				guides.TrendLines = append(guides.TrendLines, TrendLine{s.Name, s.Color, points})
			}
		}
	}
	if axes := guides.Axes; axes != nil && axes.Scale == widget.Logarithm {
		var numbers []float64
		for _, s := range all {
			for i, n := range s.numbers {
				if !slices.Contains(s.missing, i) {
					numbers = append(numbers, n)
				}
			}
		}
		guides.Axes = b.measured(numbers)
	}

	return guides
}

// measured are the axes for some numbers. There is no logarithm of zero nor of less, and
// leaving those numbers out would hide them.
func (b *builder) measured(numbers []float64) *widget.Axes {
	axes := b.style.Axes
	if axes == nil || axes.Scale != widget.Logarithm || !slices.ContainsFunc(numbers, func(n float64) bool { return n <= 0 }) {
		return axes
	}
	b.notice(LogScale, "")
	linear := *axes
	linear.Scale = ""

	return &linear
}

func stackOf(all []series) series {
	sum := series{numbers: make([]float64, len(all[0].numbers))}
	for _, s := range all {
		for i, n := range s.numbers {
			sum.numbers[i] += n
		}
	}

	return sum
}

// trendLine is the line of least squares over the positions, with a point for each of them.
func trendLine(numbers []float64, missing []int) []float64 {
	var x, y []float64
	for i, n := range numbers {
		if !slices.Contains(missing, i) {
			x, y = append(x, float64(i)), append(y, n)
		}
	}
	slope, start, ok := leastSquares(x, y)
	if !ok {
		return nil
	}
	points := make([]float64, len(numbers))
	for i := range points {
		points[i] = result.Tidy(start + slope*float64(i))
	}

	return points
}

// leastSquares is not ok when the points are not enough for a line.
func leastSquares(x, y []float64) (slope, start float64, ok bool) {
	n := float64(len(x))
	var middleX, middleY float64
	for i := range x {
		middleX += x[i] / n
		middleY += y[i] / n
	}
	var together, apart float64
	for i := range x {
		together += (x[i] - middleX) * (y[i] - middleY)
		apart += (x[i] - middleX) * (x[i] - middleX)
	}
	if apart == 0 {
		return 0, 0, false
	}
	slope = together / apart

	return slope, middleY - slope*middleX, true
}

// share gives each series the part it is of the whole of its category, from 0 to 1. What
// is below zero counts by its size, so that the parts still make one.
func share(all []series) {
	for i := range all {
		all[i].shares = make([]float64, len(all[i].numbers))
	}
	for i := range all[0].numbers {
		whole := 0.0
		for _, s := range all {
			whole += math.Abs(s.numbers[i])
		}
		if whole == 0 {
			continue
		}
		for _, s := range all {
			s.shares[i] = s.numbers[i] / whole
		}
	}
}
