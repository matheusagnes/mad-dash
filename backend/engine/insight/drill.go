package insight

import (
	"cmp"
	"context"
	"math"
	"reflect"
	"slices"
	"time"

	"app/engine/model"
)

// Drill splits a movement into its parts, those that moved the most first.
type Drill struct {
	Widget    string    `json:"widget"`
	Metric    string    `json:"metric"`
	At        string    `json:"at"`
	Source    string    `json:"source"` // "series" of the chart, or a "filter" of the dashboard
	Dimension string    `json:"dimension,omitzero"`
	Leader    string    `json:"leader"`
	Segments  []Segment `json:"segments"`

	Format *model.Format `json:"-"`
}

// Segment has nil where there was no data, which is not zero.
type Segment struct {
	Label    string   `json:"label"`
	Current  *float64 `json:"current"`
	Baseline *float64 `json:"baseline"`
	Delta    *float64 `json:"delta"`
	DeltaPct *float64 `json:"deltaPct"`
	// Share is the part of the whole movement, in percent. It is nil for what does not add
	// up, such as rates.
	Share *float64 `json:"share"`
}

// Filter is one of the dashboard, with the values its readers can choose.
type Filter struct {
	Key, Label string
	Values     []string
}

// Ask runs the widget again with one value in a filter, with the access of whoever the
// report is for. It is an error when the filter does nothing to that widget.
type Ask func(ctx context.Context, widgetULID, filter, value string) (Answer, error)

// Budget is what looking for the reasons may cost, for all of a report.
type Budget struct {
	Questions int
	Time      time.Duration
}

// Explain looks for the part that made each number move: in the other series of the chart
// when they are parts of the same thing, or by asking again with each value of a filter.
func Explain(ctx context.Context, findings []Finding, widgets []Widget, filters []Filter, ask Ask, budget Budget) []Drill {
	if budget.Questions <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, budget.Time)
	defer cancel()

	var drills []Drill
	explained := map[[2]string]bool{}
	for _, finding := range findings {
		i := slices.IndexFunc(widgets, func(w Widget) bool { return w.ULID == finding.WidgetULID })
		name := [2]string{finding.WidgetULID, finding.Metric}
		if i < 0 || finding.before == "" || finding.Kind == Gap || explained[name] {
			continue
		}
		explained[name] = true

		all := seriesOf(widgets[i].Block)
		drill := Drill{Widget: finding.Widget, Metric: finding.Metric, At: finding.At, Format: finding.Format}
		if len(all) > 1 && !slices.ContainsFunc(all, func(s series) bool { return !reflect.DeepEqual(s.format, all[0].format) }) {
			drill.Source = "series"
			for _, s := range all {
				drill.add(s.name, &s, finding)
			}
		} else if filter := slices.IndexFunc(filters, func(f Filter) bool { return len(f.Values) > 1 }); filter >= 0 {
			drill.Source, drill.Dimension = "filter", cmp.Or(filters[filter].Label, filters[filter].Key)
			for _, value := range filters[filter].Values {
				if budget.Questions == 0 || ctx.Err() != nil {
					break
				}
				budget.Questions--
				answer, err := ask(ctx, finding.WidgetULID, filters[filter].Key, value)
				if err != nil || answer.Truncated {
					continue // the others still tell something
				}
				s, err := find(answer.Block, finding.Metric)
				if err != nil {
					s = &series{} // no rows at all
				}
				drill.add(value, s, finding)
			}
		}
		if drill.finish(all, finding) {
			drills = append(drills, drill)
		}
	}

	return drills
}

// add compares the same two periods the finding does, wherever they are in this series:
// a part that sold nothing on the last day has no row for it.
func (d *Drill) add(label string, s *series, finding Finding) {
	segment := Segment{Label: label, Current: s.at(finding.At), Baseline: s.at(finding.before)}
	if segment.Current == nil && segment.Baseline == nil {
		return
	}
	if segment.Current != nil && segment.Baseline != nil {
		segment.Delta = new(*segment.Current - *segment.Baseline)
		segment.DeltaPct = percent(*segment.Baseline, *segment.Current)
	}
	d.Segments = append(d.Segments, segment)
}

func (s *series) at(label string) *float64 {
	if i := slices.Index(s.labels, label); i >= 0 && i < len(s.values) && isThere(s.values[i]) {
		return &s.values[i]
	}

	return nil
}

// finish puts the segments in order and gives each its share. One segment explains
// nothing.
func (d *Drill) finish(all []series, finding Finding) bool {
	if len(d.Segments) < 2 {
		return false
	}
	slices.SortStableFunc(d.Segments, func(a, b Segment) int { return cmp.Compare(b.weight(), a.weight()) })
	d.Leader = d.Segments[0].Label

	// Two series may be revenue and cost, whose movements do not add up to anything. The
	// values of a filter that were not asked for moved too, so the whole is what the
	// widget itself shows.
	i := slices.IndexFunc(all, func(s series) bool { return s.name == finding.Metric })
	to, from := all[i].at(finding.At), all[i].at(finding.before)
	if d.Source != "filter" || to == nil || from == nil {
		return true
	}
	whole := *to - *from
	if whole == 0 || d.Format != nil && (d.Format.Kind == "percent" || d.Format.NoSum) {
		return true
	}
	for i := range d.Segments {
		if delta := d.Segments[i].Delta; delta != nil {
			d.Segments[i].Share = new(math.Round(*delta/whole*1000) / 10)
		}
	}

	return true
}

// weight is how much a segment moved, or all of it when it came from nothing or is gone.
func (s Segment) weight() float64 {
	switch {
	case s.Delta != nil:
		return math.Abs(*s.Delta)
	case s.Current != nil:
		return math.Abs(*s.Current)
	}

	return math.Abs(*s.Baseline)
}
