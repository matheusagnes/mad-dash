// Package target is about the numbers that somebody wants to reach, or not to pass, in a year,
// a month or a day, and how far along one is.
package target

import (
	"time"

	"app/engine/period"
)

// Kind is what a number is for.
type Kind string

const (
	Reach   Kind = "reach"   // as much as it, or more
	Limit   Kind = "limit"   // no more than it, as an expense
	Minimum Kind = "minimum" // never less than it, as a stock
)

var Kinds = []Kind{Reach, Limit, Minimum}

// Units are the periods that a number may be written for.
var Units = []string{"year", "month", "day"}

// Values are the numbers of each unit, by the first day of their period, as 2026-12-01.
type Values map[string]map[string]float64

// Set writes one, for the period that a day is in.
func (v Values) Set(unit string, day time.Time, value float64) {
	if v[unit] == nil {
		v[unit] = map[string]float64{}
	}
	v[unit][period.Week(0).Start(day, unit).Format(time.DateOnly)] = value
}

// For is the number of the period that begins in a day. Without one of its own, a period has the
// sum of the smaller ones, if the numbers add up and all of them are there: eleven months are
// not the goal of a year. A goal of a year says nothing about each month.
func (v Values) For(unit string, start time.Time, adds bool) (float64, bool) {
	if value, ok := v[unit][start.Format(time.DateOnly)]; ok {
		return value, true
	}
	if !adds {
		return 0, false
	}
	parts := map[string][]string{"year": {"month"}, "quarter": {"month"}, "month": {"day"}, "week": {"day"}}[unit]
	for _, part := range parts {
		sum, end := 0.0, period.Add(start, unit, 1)
		for day := start; ; day = period.Add(day, part, 1) {
			if !day.Before(end) {
				return sum, true
			}
			value, ok := v.For(part, day, adds)
			if !ok {
				break
			}
			sum += value
		}
	}

	return 0, false
}

// Span is a period of whole days, both included.
type Span struct{ From, To time.Time }

// Of is the period of a unit that a day is in.
func Of(unit string, day time.Time) Span {
	start := period.Week(0).Start(day, unit)

	return Span{start, period.Add(start, unit, 1).AddDate(0, 0, -1)}
}

func (s Span) days() int { return daysTo(s.From, s.To) }

// elapsed counts today, whose rows are already in the number.
func (s Span) elapsed(today time.Time) int {
	return min(max(daysTo(s.From, today), 0), s.days())
}

func daysTo(from, to time.Time) int { return int(to.Sub(from).Hours()/24) + 1 }

// State is how a number is doing.
type State string

const (
	NotStarted State = "not_started"

	Reached State = "reached"
	OnPace  State = "on_pace"
	Behind  State = "behind"
	Missed  State = "missed" // the period is over

	Within   State = "within"
	AtRisk   State = "at_risk" // at this pace it will pass the limit
	Exceeded State = "exceeded"

	Above State = "above"
	Below State = "below"
)

// IsBad tells whether somebody has to do something about it.
func (s State) IsBad() bool {
	return s == Behind || s == Missed || s == AtRisk || s == Exceeded || s == Below
}

// Progress is a number against its target.
type Progress struct {
	State State `json:"state"`
	// Expected is what there would be by now with the same every day, and Projection what there
	// will be in the end at this pace. Only numbers that add up have them, and a projection
	// waits for some days.
	Expected   *float64 `json:"expected,omitzero"`
	Projection *float64 `json:"projection,omitzero"`
}

// Look compares a number with its target today.
func Look(kind Kind, value, target float64, span Span, today time.Time, adds bool) Progress {
	days, elapsed := span.days(), span.elapsed(today)
	if elapsed == 0 {
		return Progress{State: NotStarted}
	}
	isOver := today.After(span.To)
	var made Progress
	isPaced := adds && kind != Minimum && !isOver
	if isPaced {
		made.Expected = new(target * float64(elapsed) / float64(days))
		// One expense on the first day says nothing about the others.
		if elapsed >= max(3, (days+9)/10) {
			made.Projection = new(value / float64(elapsed) * float64(days))
		}
	}
	switch kind {
	case Limit:
		made.State = Within
		if value > target {
			made.State = Exceeded
		} else if made.Projection != nil && *made.Projection > target {
			made.State = AtRisk
		}
	case Minimum:
		made.State = Above
		if value < target {
			made.State = Below
		}
	default:
		switch {
		case value >= target:
			made.State = Reached
		case isOver:
			made.State = Missed
		// Today is not over: a day that begins at zero is not behind.
		case isPaced && value >= target*float64(elapsed-1)/float64(days):
			made.State = OnPace
		default:
			made.State = Behind
		}
	}

	return made
}
