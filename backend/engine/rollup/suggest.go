package rollup

import (
	"cmp"
	"encoding/json/v2"
	"slices"
	"time"

	"app/engine/sqlgen"
)

const (
	maxSuggestions = 3
	maxNamed       = 5
)

// Chart is a chart of the model: its question, and how many times it was seen lately.
// Only the groups and the metrics of the question count here. The reader changes the rest.
type Chart struct {
	ID       string
	Name     string
	Question sqlgen.Question
	Renders  int
}

// Existing is a rollup of the model. The fingerprint is empty when it was never made.
type Existing struct {
	ID          string
	Definition  Definition
	Fingerprint string
}

// Advice is what the charts of a model say about its rollups.
type Advice struct {
	Suggestions []Suggestion
	Verdicts    map[string]Verdict // by the ID of each rollup
}

// Suggestion is a rollup that would answer some charts none answers yet.
type Suggestion struct {
	Definition      Definition `json:"definition"`
	Charts          []Named    `json:"widgets"` // the first ones
	ChartCount      int        `json:"widgetCount"`
	RenderCount     int        `json:"renderCount"`
	DimensionLabels []string   `json:"dimensionLabels"`
	MetricLabels    []string   `json:"metricLabels"`
	TimeLabel       *string    `json:"timeLabel"`
	Grain           *string    `json:"grain"`
}

type Named struct {
	ID   string `json:"ulid"`
	Name string `json:"name"`
}

// Verdict counts the different questions of the charts that a rollup answers. When there
// is none, Reason is the most common one.
type Verdict struct {
	Matches int     `json:"matches"`
	Reason  *Reason `json:"reason"`
}

// reasons breaks the ties of a verdict.
var reasons = []Reason{
	DefinitionChanged, TimeDimensionRaw, DimensionMissing, BucketOnPlainDimension, BucketNotDerivable,
	MetricMissing, MetricNotAdditive, RowsDiffer, TextComparison, EmptyTotal, RollupFilterNotApplied,
}

// shape is one question, however many charts ask it.
type shape struct {
	question   sqlgen.Question
	suggestion Suggestion
	new        bool // no rollup answers it, and one could
}

func Advise(source Source, charts []Chart, existing []Existing) (*Advice, error) {
	rollups := make([]*Rollup, len(existing))
	for i, e := range existing {
		// One that the model cannot make any more stays nil.
		rollups[i], _ = New(source, e.Definition)
	}

	var shapes []*shape
	byKey := map[string]*shape{}
	for _, chart := range charts {
		definition, ok := shapeOf(source.Model, chart.Question)
		if !ok {
			continue
		}
		text, err := json.Marshal(definition)
		if err != nil {
			return nil, err
		}
		s := byKey[string(text)]
		if s == nil {
			s = &shape{question: questionOf(definition), suggestion: suggestion(source.Model, definition)}
			own, err := New(source, definition)
			s.new = err == nil && own.shapeReason(s.question) == "" &&
				!slices.ContainsFunc(rollups, func(r *Rollup) bool { return r != nil && r.shapeReason(s.question) == "" })
			byKey[string(text)] = s
			shapes = append(shapes, s)
		}
		s.suggestion.ChartCount++
		s.suggestion.RenderCount += chart.Renders
		if len(s.suggestion.Charts) < maxNamed {
			s.suggestion.Charts = append(s.suggestion.Charts, Named{chart.ID, chart.Name})
		}
	}

	advice := &Advice{Verdicts: map[string]Verdict{}}
	for i, e := range existing {
		advice.Verdicts[e.ID] = verdict(rollups[i], e.Fingerprint, shapes)
	}
	for _, s := range shapes {
		if s.new {
			advice.Suggestions = append(advice.Suggestions, s.suggestion)
		}
	}
	slices.SortStableFunc(advice.Suggestions, func(a, b Suggestion) int {
		return cmp.Or(cmp.Compare(b.ChartCount, a.ChartCount), cmp.Compare(b.RenderCount, a.RenderCount))
	})
	advice.Suggestions = advice.Suggestions[:min(len(advice.Suggestions), maxSuggestions)]

	return advice, nil
}

func verdict(r *Rollup, fingerprint string, shapes []*shape) Verdict {
	var out Verdict
	counts := map[Reason]int{}
	for _, s := range shapes {
		reason := DefinitionChanged
		if r != nil && (fingerprint == "" || fingerprint == r.fingerprint) {
			reason = r.shapeReason(s.question)
		}
		if reason == "" {
			out.Matches++
		} else {
			counts[reason]++
		}
	}
	if out.Matches == 0 {
		for _, reason := range reasons {
			if counts[reason] > 0 && (out.Reason == nil || counts[reason] > counts[*out.Reason]) {
				out.Reason = &reason
			}
		}
	}

	return out
}

// shapeReason is why a rollup, as it is made today, does not answer a question.
func (r *Rollup) shapeReason(question sqlgen.Question) Reason {
	_, reason, err := r.Ask(Stored{"t", r.fingerprint}, question, r.options(1, time.Unix(0, 0)))
	if err != nil {
		return DefinitionChanged
	}

	return reason
}

// shapeOf is the rollup that stores just what a question asks. There is none for one
// without metrics or groups, or with two dates by period, nor for one with steps or with
// columns of its own, which only the source answers.
func shapeOf(m *sqlgen.Model, question sqlgen.Question) (Definition, bool) {
	var d Definition
	if question.HasSteps() || question.IsWritten() {
		return d, false
	}
	for _, dimension := range question.Dimensions {
		switch {
		case m.Field(dimension.Field) == nil:
			return d, false
		case dimension.Bucket == "":
			d.Dimensions = append(d.Dimensions, dimension.Field)
		case d.Time != nil || coarser[dimension.Bucket] == nil:
			return d, false
		default:
			d.Time = &Time{dimension.Field, dimension.Bucket}
		}
	}
	for _, name := range question.Metrics {
		if m.Metric(name) == nil {
			return d, false
		}
		d.Metrics = append(d.Metrics, name)
	}
	slices.Sort(d.Dimensions)
	slices.Sort(d.Metrics)
	d.Dimensions, d.Metrics = slices.Compact(d.Dimensions), slices.Compact(d.Metrics)

	return d, len(d.Metrics) > 0 && (len(d.Dimensions) > 0 || d.Time != nil) &&
		len(d.Metrics) <= maxMetrics && len(d.Dimensions) <= maxDimensions &&
		(d.Time == nil || !slices.Contains(d.Dimensions, d.Time.Field))
}

func questionOf(d Definition) sqlgen.Question {
	question := sqlgen.Question{Metrics: d.Metrics}
	for _, name := range d.Dimensions {
		question.Dimensions = append(question.Dimensions, sqlgen.Dimension{Field: name})
	}
	if d.Time != nil {
		question.Dimensions = append(question.Dimensions, sqlgen.Dimension{Field: d.Time.Field, Bucket: d.Time.Grain})
	}

	return question
}

func suggestion(m *sqlgen.Model, d Definition) Suggestion {
	s := Suggestion{Definition: d}
	for _, name := range d.Dimensions {
		s.DimensionLabels = append(s.DimensionLabels, m.Field(name).Label)
	}
	for _, name := range d.Metrics {
		s.MetricLabels = append(s.MetricLabels, m.Metric(name).Label)
	}
	if d.Time != nil {
		s.TimeLabel, s.Grain = &m.Field(d.Time.Field).Label, &d.Time.Grain
	}

	return s
}
