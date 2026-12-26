package insight

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"app/engine/block"
	"app/engine/failure"
	"app/engine/result"
	"app/engine/target"
)

// Rule is when somebody wants to be told about a number.
type Rule struct {
	Metric      string      `json:"metric"`
	Aggregation Aggregation `json:"aggregation"`
	Operator    Operator    `json:"operator"`
	Threshold   float64     `json:"threshold"`
}

// Aggregation makes one number out of a series.
type Aggregation string

const (
	First Aggregation = "first"
	Max   Aggregation = "max"
	Min   Aggregation = "min"
	Sum   Aggregation = "sum"
	// PercentChange is of the last period against the one before.
	PercentChange Aggregation = "percent_change"
	// AgeHours is how long ago the latest date of a column was.
	AgeHours Aggregation = "age_hours"
	// Rows is how many the answer has, whatever is in them.
	Rows Aggregation = "rows"
	// Goal is how the number of a gauge is doing against its goal. It has no threshold: who
	// waits for it is told when that changes.
	Goal Aggregation = "goal"
	// OfGoal is how much of its goal a number is, where 100 is all of it. Less than 100 is below
	// the goal, wherever the goal comes from.
	OfGoal Aggregation = "of_goal"
)

type Operator string

const (
	Above   Operator = "gt"
	AtLeast Operator = "gte"
	Below   Operator = "lt"
	AtMost  Operator = "lte"
	Equal   Operator = "eq"
)

var (
	Aggregations = []Aggregation{First, Max, Min, Sum, PercentChange, AgeHours, Rows, Goal, OfGoal}
	Operators    = []Operator{Above, AtLeast, Below, AtMost, Equal}
)

// Reading is the number a rule looks at, and where it comes from.
type Reading struct {
	Value      float64     `json:"value"`
	Comparison *Comparison `json:"comparison,omitzero"` // of a change
	Freshness  *Freshness  `json:"freshness,omitzero"`  // of an age
	Goal       *Standing   `json:"goal,omitzero"`
}

// Standing is a goal in one period.
type Standing struct {
	target.Progress
	Kind   target.Kind `json:"kind"`
	Target float64     `json:"target"`
	From   string      `json:"from"` // YYYY-MM-DD
	To     string      `json:"to"`
}

// Key is the same for as long as there is nothing new to tell.
func (s *Standing) Key() string { return s.From + " " + s.To + " " + string(s.State) }

// Tells whether somebody wants to know, after what was seen the last time. In a period that
// nobody looked at before, only bad news are news.
func (s *Standing) Tells(last string) bool {
	if !strings.HasPrefix(last, s.From+" "+s.To+" ") {
		return s.State.IsBad()
	}

	return last != s.Key()
}

type Comparison struct {
	Previous float64 `json:"previous"`
	Current  float64 `json:"current"`
	From     string  `json:"from"`
	To       string  `json:"to"`
}

type Freshness struct{ LatestAt, EvaluatedAt time.Time }

func (f Freshness) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		LatestAt    string `json:"latestAt"`
		EvaluatedAt string `json:"evaluatedAt"`
		Unit        string `json:"unit"`
	}{
		f.LatestAt.UTC().Format("2006-01-02T15:04:05.000000Z"),
		f.EvaluatedAt.UTC().Format("2006-01-02T15:04:05-07:00"),
		"hours",
	})
}

// Why a rule could not be evaluated. The studio has a text for each one.
const (
	MetricUnavailable  = "metric_unavailable"
	NumberUnavailable  = "numeric_unavailable"
	ChangeUnavailable  = "percent_change_unavailable"
	ResultTruncated    = "result_truncated"
	SumUnavailable     = "sum_unavailable"
	DateUnavailable    = "data_age_unavailable"
	DateInTheFuture    = "data_age_future"
	DateMaybeTruncated = "data_age_truncated"
	GoalUnavailable    = "goal_unavailable"
	PointUnavailable   = "point_unavailable"
)

func unavailable(reason, message string, details ...any) error {
	return failure.New(failure.MetricUnavailable, message, failure.Details(append([]any{"reason", reason}, details...)...))
}

// Reason is one of the constants above, or empty for any other error.
func Reason(err error) string {
	var refused *failure.Error
	if !errors.As(err, &refused) || refused.Code != failure.MetricUnavailable {
		return ""
	}
	reason, _ := refused.Details.Get("reason")
	text, _ := reason.(string)

	return text
}

// Metrics are the names a rule can use, and Dates the columns that have an age.
func Metrics(b block.Block) []string {
	names := []string{}
	for _, s := range seriesOf(b) {
		if !s.isEmpty() {
			names = append(names, s.name)
		}
	}
	slices.Sort(names)

	return slices.Compact(names)
}

func Dates(b block.Block) []string {
	names := []string{}
	if table, ok := b.(*block.Table); ok {
		for i, column := range table.Columns {
			if _, err := latest(cellsOf(table, i)); err == nil {
				names = append(names, column.Key)
			}
		}
	}
	slices.Sort(names)

	return slices.Compact(names)
}

// Evaluate reads the number and tells whether the rule is met. It is an error when the
// number is not there or may be wrong: nothing is to be sent then.
func (r Rule) Evaluate(a Answer, now time.Time) (Reading, bool, error) {
	switch r.Aggregation {
	case Rows:
		return r.count(a)
	case Goal:
		return standing(a)
	}
	reading, err := r.read(a, now)
	if err != nil {
		return Reading{}, false, err
	}
	// The column that keeps the last reading has room for no more.
	if !isThere(reading.Value) || math.Abs(reading.Value) >= 1e14 {
		return Reading{}, false, unavailable(NumberUnavailable, "The calculated value is not a number that can be used.")
	}
	met, err := r.isMet(reading.Value)

	return reading, met, err
}

func standing(a Answer) (Reading, bool, error) {
	gauge, _ := a.Block.(*block.Gauge)
	if gauge == nil || gauge.Goal == nil || gauge.Pace == nil {
		return Reading{}, false, unavailable(GoalUnavailable, "The widget has to be a gauge with a goal, which is set for this period.")
	}
	goal := gauge.Goal
	reading := Reading{Value: gauge.Value, Goal: &Standing{*gauge.Pace, cmp.Or(goal.Kind, target.Reach), goal.Target, goal.From, goal.To}}

	return reading, gauge.Pace.State.IsBad(), nil
}

// ofGoal is about the first goal of a number. The end of a gauge and of a bar of progress is its
// goal, and of many bars together it is the one that is the farthest from its own.
func ofGoal(a Answer, s *series) (Reading, error) {
	reached := math.Inf(1)
	look := func(comparisons []block.Comparison) {
		for _, c := range comparisons {
			if c.Goal && c.Reached != nil {
				reached = *c.Reached

				return
			}
		}
	}
	switch b := a.Block.(type) {
	case *block.KPIs:
		for _, item := range b.Items {
			if item.Label == s.name && item.Col == s.col {
				look(item.Comparisons)

				break
			}
		}
	case *block.Trend:
		look(b.Comparisons)
	case *block.Gauge:
		if b.Max != 0 {
			reached = b.Value / b.Max
		}
	case *block.Progress:
		isAll := s.name == "value"
		if isAll && (a.Truncated || b.Partial) {
			return Reading{}, unavailable(ResultTruncated, "Rows were left out of the result, so the number would not be of all of them.")
		}
		for _, item := range b.Items {
			if !isAll && item.Label != s.name {
				continue
			}
			if item.Max == nil || *item.Max == 0 {
				return Reading{}, noGoal()
			}
			reached = min(reached, item.Value / *item.Max)
		}
	}
	if math.IsInf(reached, 1) {
		return Reading{}, noGoal()
	}

	return Reading{Value: result.Tidy(reached * 100)}, nil
}

func noGoal() error {
	return unavailable(GoalUnavailable, "This number has no goal now. The goal may be of a widget that who made the alert does not see any more.")
}

func (r Rule) count(a Answer) (Reading, bool, error) {
	met, err := r.isMet(float64(a.Rows))
	// Rows that were left out only change the answer to whether there are enough.
	if more := r.Operator == Above || r.Operator == AtLeast; err == nil && a.Truncated && (!more || !met) {
		return Reading{}, false, unavailable(ResultTruncated, "Rows were left out of the result, so nobody knows how many there are.")
	}

	return Reading{Value: float64(a.Rows)}, met, err
}

func (r Rule) isMet(value float64) (bool, error) {
	switch r.Operator {
	case Above:
		return value > r.Threshold, nil
	case AtLeast:
		return value >= r.Threshold, nil
	case Below:
		return value < r.Threshold, nil
	case AtMost:
		return value <= r.Threshold, nil
	case Equal:
		// A sum such as 0.1+0.2 is not exactly 0.3.
		room := 1e-9 * max(1, math.Abs(value), math.Abs(r.Threshold))

		return math.Abs(value-r.Threshold) <= room, nil
	}

	return false, fmt.Errorf("insight: unknown operator %q", r.Operator)
}

func (r Rule) read(a Answer, now time.Time) (Reading, error) {
	if r.Aggregation == AgeHours {
		return age(a, r.Metric, now)
	}
	s, err := find(a.Block, r.Metric)
	if err != nil {
		return Reading{}, err
	}
	if r.Aggregation == OfGoal {
		return ofGoal(a, s)
	}
	if cards, ok := a.Block.(*block.KPIs); ok && slices.ContainsFunc(cards.Notices, func(n block.Notice) bool { return n.Reason == block.MissingCards }) {
		return Reading{}, unavailable(ResultTruncated, "Numbers of other widgets could not be read, so this one is not of all of them.")
	}
	if r.Aggregation == First {
		return Reading{Value: s.values[0]}, nil
	}
	if a.Truncated {
		return Reading{}, unavailable(ResultTruncated, "Rows were left out of the result, so the number would not be of all of them.")
	}
	if r.Aggregation == PercentChange {
		return change(s)
	}

	values := slices.DeleteFunc(slices.Clone(s.values), func(value float64) bool { return !isThere(value) })
	if len(values) == 0 {
		return Reading{Value: math.NaN()}, nil
	}
	switch r.Aggregation {
	case Max:
		return Reading{Value: slices.Max(values)}, nil
	case Min:
		return Reading{Value: slices.Min(values)}, nil
	case Sum:
		if len(values) > 1 && !s.adds() {
			return Reading{}, unavailable(SumUnavailable, "The numbers of this metric do not add up, as averages and ratios. Look at the first, the largest or the smallest one.")
		}

		return Reading{Value: total(values)}, nil
	}

	return Reading{}, fmt.Errorf("insight: unknown aggregation %q", r.Aggregation)
}

func total(values []float64) float64 {
	sum := 0.0
	for _, value := range values {
		sum += value
	}

	return sum
}

// find looks for the name as written, then for the column, and then for the name in any case,
// since drivers change it. A name that two series have is of neither.
func find(b block.Block, name string) (*series, error) {
	all := seriesOf(b)
	for _, is := range []func(s series) bool{
		func(s series) bool { return s.name == name },
		func(s series) bool { return s.col == name },
		func(s series) bool { return strings.EqualFold(s.name, name) },
	} {
		var found []*series
		for i := range all {
			if is(all[i]) && len(all[i].values) > 0 {
				found = append(found, &all[i])
			}
		}
		if len(found) == 1 {
			return found[0], nil
		}
		if len(found) > 1 {
			break
		}
	}

	return nil, unavailable(MetricUnavailable, fmt.Sprintf("The widget does not show one numeric metric named %q.", name),
		"metric", name, "available", Metrics(b))
}

func change(s *series) (Reading, error) {
	last := len(s.values) - 1
	refused := unavailable(ChangeUnavailable, "A percentage change needs dates in ascending order, that end in two periods that follow one another and have a number, with the first one not zero.")
	if last < 1 || len(s.labels) != len(s.values) {
		return Reading{}, refused
	}
	days, ascending := timeline(s.labels)
	every, ok := cadence(days)
	if !ok || !ascending || !every.from(days[last-1]).Equal(days[last]) {
		return Reading{}, refused
	}
	from, to := s.values[last-1], s.values[last]
	if !isThere(from) || !isThere(to) || from == 0 {
		return Reading{}, refused
	}

	return Reading{
		Value:      (to - from) / math.Abs(from) * 100,
		Comparison: &Comparison{from, to, s.labels[last-1], s.labels[last]},
	}, nil
}

// timeline has the date of each label, or nil when one is not. A month is not mixed with
// days.
func timeline(labels []string) (days []time.Time, ascending bool) {
	ascending = true
	for i, label := range labels {
		day, ok := period(label)
		if !ok || len(label) != len(labels[0]) {
			return nil, false
		}
		ascending = ascending && (i == 0 || day.After(days[i-1]))
		days = append(days, day)
	}

	return days, ascending
}

func age(a Answer, column string, now time.Time) (Reading, error) {
	const message = "The age needs a table with a column of dates, as YYYY-MM-DD or with the time. The latest cannot be in the future. Without an offset they are in UTC."
	if a.Truncated || a.CellsCut {
		return Reading{}, unavailable(DateMaybeTruncated, "Part of the result was left out, and the latest date may be in it.")
	}
	table, _ := a.Block.(*block.Table)
	if table == nil {
		return Reading{}, unavailable(DateUnavailable, message)
	}
	found := -1
	for i := range table.Columns {
		if strings.EqualFold(table.Columns[i].Key, column) {
			if found >= 0 {
				return Reading{}, unavailable(DateUnavailable, message)
			}
			found = i
		}
	}
	if found < 0 {
		return Reading{}, unavailable(DateUnavailable, message)
	}
	at, err := latest(cellsOf(table, found))
	if err != nil {
		return Reading{}, unavailable(DateUnavailable, message)
	}
	if at.After(now) {
		return Reading{}, unavailable(DateInTheFuture, message)
	}

	return Reading{Value: now.Sub(at).Hours(), Freshness: &Freshness{at, now}}, nil
}

// moment is a date, alone or with a time. Go takes other forms and any fraction.
var moment = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}:\d{2}(?:\.\d{1,6})?(?:Z|[+-]\d{2}:\d{2})?)?$`)

func latest(cells []any) (time.Time, error) {
	var last time.Time
	for _, cell := range cells {
		if cell == nil || cell == "" {
			continue
		}
		text, _ := cell.(string)
		if !moment.MatchString(text) {
			return time.Time{}, errors.New("insight: not a date")
		}
		layout := "2006-01-02T15:04:05Z07:00"
		switch {
		case len(text) == len(time.DateOnly):
			layout = time.DateOnly
		case !strings.ContainsAny(text[len(time.DateOnly):], "Z+-"):
			layout = "2006-01-02T15:04:05"
		}
		at, err := time.Parse(layout, strings.Replace(text, " ", "T", 1))
		if err != nil {
			return time.Time{}, err
		}
		last = cmp.Or(last, at)
		if at.After(last) {
			last = at
		}
	}
	if last.IsZero() {
		return last, errors.New("insight: no date")
	}

	return last, nil
}
