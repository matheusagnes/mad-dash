// Package timeline puts dated events on the charts that have a time axis, and reads the
// dates people write for them.
package timeline

import (
	"cmp"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"app/engine/block"
)

// Axis is the time axis of a chart. Its times are the ones on the clock of the
// organization, written as if they were in UTC, as the labels are.
type Axis struct {
	starts []time.Time
	end    time.Time
}

// AxisOf reads the axis of a block. It is nil for what has no time axis: a marker on any
// other chart would say something that is not true.
func AxisOf(b block.Block) *Axis {
	labels := labels(b)
	if len(labels) < 2 {
		return nil
	}
	starts := make([]time.Time, len(labels))
	for i, label := range labels {
		at, ok := start(label)
		if !ok || i > 0 && !at.After(starts[i-1]) {
			return nil
		}
		starts[i] = at
	}

	return &Axis{starts, end(starts[len(starts)-2], starts[len(starts)-1])}
}

// labels of the horizontal axis. Bars that lie down have none.
func labels(b block.Block) []string {
	if block.LabelsOf(b) != nil {
		return nil // from 2000 to 2500 is not a year
	}
	switch b := b.(type) {
	case *block.Line:
		return b.XLabels
	case *block.Trend:
		return b.XLabels
	case *block.Combo:
		return b.Categories
	case *block.Bars:
		if !b.Horizontal {
			return b.Categories
		}
	case *block.Bar:
		if !b.Horizontal {
			labels := make([]string, len(b.Data))
			for i, item := range b.Data {
				labels[i] = item.Label
			}

			return labels
		}
	}

	return nil
}

var label = regexp.MustCompile(`^(\d{4}(?:-\d{2}(?:-\d{2}(?:[ T]\d{2}:\d{2}(?::\d{2})?)?)?)?)(?:[\s.,:+\-Z(\[].*)?$`)

func start(text string) (time.Time, bool) {
	found := label.FindStringSubmatch(strings.TrimSpace(text))
	if found == nil {
		return time.Time{}, false
	}
	date := strings.Replace(found[1], " ", "T", 1)
	at, err := time.Parse("2006-01-02T15:04:05"[:len(date)], date)

	return at, err == nil && plausible(at)
}

// plausible tells years from other numbers, such as the ranges of a price.
func plausible(at time.Time) bool { return at.Year() >= 1900 && at.Year() <= 2200 }

// end makes the last step as long as the one before it. Months are counted in months, or
// the last days of March would be lost after February.
func end(before, last time.Time) time.Time {
	day := func(t time.Time) bool { return t.Day() == 1 && t.Equal(t.Truncate(24*time.Hour)) }
	if day(before) && day(last) {
		return last.AddDate(last.Year()-before.Year(), int(last.Month()-before.Month()), 0)
	}

	return last.Add(last.Sub(before))
}

// Between is wide enough to have, in any time zone, every event the axis shows.
func (a *Axis) Between() (from, to time.Time) {
	return a.starts[0].AddDate(0, 0, -1), a.end.AddDate(0, 0, 1)
}

// Event is one that may be drawn. X and Date are filled here. At is the midnight in UTC of
// one that takes a whole day.
type Event struct {
	block.Event
	At time.Time
}

// on is when the event is, on the clock of the zone.
func (e *Event) on(zone *time.Location) time.Time {
	if e.AllDay {
		return e.At
	}

	return wall(e.At, zone)
}

// Mark returns the block with the events that fall in its axis, as many as most. The
// block it gets stays as it was, because it may be kept to answer others.
func (a *Axis) Mark(b block.Block, events []Event, zone *time.Location, most int) block.Block {
	var marks block.Marks
	for _, event := range slices.SortedStableFunc(slices.Values(events), func(a, b Event) int { return a.on(zone).Compare(b.on(zone)) }) {
		at := event.on(zone)
		if at.Before(a.starts[0]) || !at.Before(a.end) {
			continue
		}
		if len(marks.Events) >= most {
			marks.EventsDropped++

			continue
		}
		event.X = sort.Search(len(a.starts), func(i int) bool { return a.starts[i].After(at) }) - 1
		event.Date = at.Format("2006-01-02T15:04:05")
		marks.Events = append(marks.Events, event.Event)
	}
	if len(marks.Events) == 0 {
		return b
	}
	// When the clocks go back, what comes later may show an earlier time.
	slices.SortStableFunc(marks.Events, func(a, b block.Event) int {
		return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Date, b.Date))
	})

	switch b := b.(type) {
	case *block.Line:
		return with(*b, func(b *block.Line) { b.Marks = marks })
	case *block.Trend:
		return with(*b, func(b *block.Trend) { b.Marks = marks })
	case *block.Combo:
		return with(*b, func(b *block.Combo) { b.Marks = marks })
	case *block.Bars:
		return with(*b, func(b *block.Bars) { b.Marks = marks })
	case *block.Bar:
		return with(*b, func(b *block.Bar) { b.Marks = marks })
	}

	return b
}

func with[B any](b B, change func(*B)) *B {
	change(&b)

	return &b
}

// wall is what the clocks of the zone show, as if it were in UTC.
func wall(at time.Time, zone *time.Location) time.Time {
	at = at.In(zone)
	_, offset := at.Zone()

	return at.UTC().Add(time.Duration(offset) * time.Second)
}
