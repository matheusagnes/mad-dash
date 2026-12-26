package insight

import (
	"cmp"
	"math"
	"slices"
	"time"

	"app/engine/model"
)

type Kind string

const (
	// Moved is against the period before, or the same day of the week before.
	Moved Kind = "pop"
	// Unusual is against all of the past, and UnusualDay against the same day of the week.
	Unusual    Kind = "zscore"
	UnusualDay Kind = "seasonal"
	// Crossed is for an alert that is met, and Gap for periods without data.
	Crossed Kind = "threshold"
	Gap     Kind = "gap"
)

// Finding is something a reader should look at, with the numbers that say so.
type Finding struct {
	Widget     string  `json:"widget"`
	WidgetULID string  `json:"widgetUlid"`
	Metric     string  `json:"metric"`
	Kind       Kind    `json:"kind"`
	Direction  string  `json:"direction"`
	At         string  `json:"at,omitzero"`
	Value      float64 `json:"value"`
	// Baseline is what the value was expected to be near, and ComparedTo where it was
	// seen: a period, a day of the week in English, or the operator of an alert.
	Baseline   *float64 `json:"baseline"`
	ComparedTo string   `json:"comparedTo,omitzero"`
	Delta      *float64 `json:"delta"`
	// DeltaPct is nil from zero.
	DeltaPct     *float64 `json:"deltaPct"`
	Seasonal     bool     `json:"seasonal,omitzero"`
	Observations int      `json:"observations,omitzero"`
	// Missing are the latest of the periods without data.
	Missing      []string    `json:"missing,omitzero"`
	MissingCount int         `json:"missingCount,omitzero"`
	Aggregation  Aggregation `json:"aggregation,omitzero"`
	Comparison   *Comparison `json:"comparison,omitzero"`
	// Severity only puts them in order.
	Severity float64 `json:"severity"`

	Format *model.Format `json:"-"`
	// before is the period that explains the movement.
	before string
}

// Limits say what is worth telling.
type Limits struct {
	Change    float64 // the part of the number that has to move, as 0.25
	Deviation float64 // how many times the usual distance from the median
	History   int     // the fewest points the usual can be known from
	Findings  int     // the most to tell
}

// Alert is a rule somebody made for a widget.
type Alert struct {
	WidgetULID string
	Rule       Rule
}

// Find looks at every series that follows time, and at the alerts. The most important
// come first. The day of now is taken in its own zone.
func Find(widgets []Widget, alerts []Alert, now time.Time, limits Limits) []Finding {
	var found []Finding
	for _, widget := range widgets {
		for _, alert := range alerts {
			if alert.WidgetULID != widget.ULID {
				continue
			}
			// The alert itself tells its owner when it cannot be evaluated.
			if reading, met, err := alert.Rule.Evaluate(widget.Answer, now); err == nil && met {
				found = append(found, named(widget, crossed(alert.Rule, reading)))
			}
		}
		if widget.Truncated {
			continue // the last period may have been left out
		}
		for _, s := range seriesOf(widget.Block) {
			for _, finding := range limits.inspect(s, now) {
				found = append(found, named(widget, finding))
			}
		}
	}
	slices.SortStableFunc(found, func(a, b Finding) int {
		if a.Kind == Crossed || b.Kind == Crossed {
			return cmp.Compare(rank(a), rank(b))
		}

		return cmp.Compare(b.Severity, a.Severity)
	})

	return found[:min(len(found), limits.Findings)]
}

// Inspected counts the series Find looks at.
func Inspected(widgets []Widget) int {
	count := 0
	for _, widget := range widgets {
		for _, s := range seriesOf(widget.Block) {
			if _, _, ok := s.points(time.Time{}); ok {
				count++
			}
		}
	}

	return count
}

func rank(f Finding) int {
	if f.Kind == Crossed {
		return 0
	}

	return 1
}

func named(widget Widget, finding Finding) Finding {
	finding.Widget, finding.WidgetULID = widget.Name, widget.ULID

	return finding
}

func crossed(rule Rule, reading Reading) Finding {
	finding := against(rule.Threshold, reading.Value)
	finding.Metric, finding.Kind, finding.ComparedTo = rule.Metric, Crossed, string(rule.Operator)
	finding.Aggregation, finding.Comparison, finding.Severity = rule.Aggregation, reading.Comparison, 100

	return finding
}

func against(baseline, value float64) Finding {
	delta := value - baseline
	finding := Finding{Direction: "flat", Value: value, Baseline: &baseline, Delta: &delta, DeltaPct: percent(baseline, value)}
	if delta > 0 {
		finding.Direction = "up"
	} else if delta < 0 {
		finding.Direction = "down"
	}

	return finding
}

func percent(from, to float64) *float64 {
	if from == 0 {
		return nil
	}

	return new(math.Round((to-from)/math.Abs(from)*10000) / 100)
}

// point is a value of a series with its place in time.
type point struct {
	label string
	day   time.Time
	value float64
}

// points are the values that are there, from the oldest to the newest. A series of
// something else than time has none: that one country sells less than the one before it in
// a chart is not news. Neither is that today, which is not over, is below yesterday.
func (s *series) points(now time.Time) (points []point, dated, ok bool) {
	if len(s.labels) != len(s.values) {
		return nil, false, false
	}
	days, ascending := timeline(s.labels)
	if days == nil && !s.ordered {
		return nil, false, false
	}
	for i, value := range s.values {
		p := point{label: s.labels[i], value: value}
		if days != nil {
			p.day = days[i]
		}
		points = append(points, p)
	}
	if days != nil && !ascending {
		slices.Reverse(points)
		for i := 1; i < len(points); i++ {
			if !points[i].day.After(points[i-1].day) {
				return nil, false, false // not one value for each period
			}
		}
	}

	points = slices.DeleteFunc(points, func(p point) bool { return !isThere(p.value) })
	if days != nil && !now.IsZero() {
		year, month, date := now.Date()
		today := time.Date(year, month, date, 0, 0, 0, 0, time.UTC)
		length, known := cadenceOf(points)
		if !known {
			length = steps[0]
		}
		for len(points) > 0 && length.from(points[len(points)-1].day).After(today) {
			points = points[:len(points)-1]
		}
	}

	return points, days != nil, true
}

func cadenceOf(points []point) (step, bool) {
	days := make([]time.Time, len(points))
	for i, p := range points {
		days[i] = p.day
	}

	return cadence(days)
}

func (l Limits) inspect(s series, now time.Time) []Finding {
	points, dated, ok := s.points(now)
	if !ok || len(points) < 2 {
		return nil
	}
	last := points[len(points)-1]
	past := points[:len(points)-1]
	length, regular := step{}, false
	if dated && len(points) > 2 {
		length, regular = cadenceOf(points)
	}

	// Sunday is compared with Sunday, once there are two weeks of them.
	before, weekly := past[len(past)-1], false
	if regular {
		back := length
		if weekly = length == steps[0] && len(points) > 14; weekly {
			back = steps[1]
		}
		i := slices.IndexFunc(past, func(p point) bool { return p.day.Equal(back.before(last.day)) })
		if i < 0 {
			before = point{value: math.NaN()} // the period before has no data
		} else {
			before = past[i]
		}
	}

	var found []Finding
	add := func(kind Kind, baseline float64, comparedTo string, seasonal bool, severity float64) *Finding {
		finding := against(baseline, last.value)
		finding.Metric, finding.Kind, finding.At, finding.ComparedTo = s.name, kind, last.label, comparedTo
		finding.Seasonal, finding.Severity, finding.Format, finding.before = seasonal, severity, s.format, before.label
		found = append(found, finding)

		return &found[len(found)-1]
	}
	if moved := math.Abs(last.value-before.value) / math.Abs(before.value); before.value != 0 && moved >= l.Change {
		add(Moved, before.value, before.label, weekly, moved)
	}

	kind, comparedTo, usual := Unusual, "", past
	if regular && length == steps[0] {
		same := slices.DeleteFunc(slices.Clone(past), func(p point) bool { return p.day.Weekday() != last.day.Weekday() })
		if len(same) >= 3 {
			kind, comparedTo, usual = UnusualDay, last.day.Weekday().String(), same
		}
	}
	if kind == UnusualDay || len(usual) >= l.History {
		if center, severity := l.unusual(usual, last.value); severity > 0 {
			add(kind, center, comparedTo, kind == UnusualDay, severity).Observations = len(usual)
		}
	}

	if regular {
		if missing := gaps(points, length); len(missing) > 0 {
			finding := add(Gap, 0, "", false, 0.5)
			finding.Direction, finding.Baseline, finding.Delta, finding.DeltaPct = "flat", nil, nil, nil
			finding.Missing, finding.MissingCount = missing[max(0, len(missing)-10):], len(missing)
		}
	}

	return found
}

// unusual gives the median of the past, and how far from it the value is when that is
// farther than usual. The median does not move with one peak of the past, as an average
// does.
func (l Limits) unusual(past []point, value float64) (center, severity float64) {
	values := make([]float64, len(past))
	for i, p := range past {
		values[i] = p.value
	}
	center = median(values)
	distance := math.Abs(value - center)
	for i := range values {
		values[i] = math.Abs(values[i] - center)
	}
	usual := median(values)
	if usual == 0 {
		// Nothing says how far is far when most of the past is the same number.
		if distance > 0 && distance >= l.Change*math.Abs(center) {
			return center, l.Deviation
		}

		return center, 0
	}
	// For a normal distribution this counts standard deviations.
	if times := 0.6745 * distance / usual; times >= l.Deviation {
		return center, times
	}

	return center, 0
}

func median(values []float64) float64 {
	sorted := slices.Sorted(slices.Values(values))
	middle := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[middle]
	}

	return (sorted[middle-1] + sorted[middle]) / 2
}

// gaps are the periods without data. A day of the week that is missing every time is one
// when nobody works.
func gaps(points []point, length step) []string {
	var missing []time.Time
	var times [7]int
	for i := 1; i < len(points); i++ {
		for day := length.from(points[i-1].day); day.Before(points[i].day); day = length.from(day) {
			missing = append(missing, day)
			times[day.Weekday()]++
		}
	}
	if length == steps[0] {
		for _, p := range points {
			times[p.day.Weekday()] = 0
		}
		missing = slices.DeleteFunc(missing, func(day time.Time) bool { return times[day.Weekday()] > 1 })
	}

	labels := make([]string, len(missing))
	for i, day := range missing {
		labels[i] = day.Format(time.DateOnly)
	}

	return labels
}
