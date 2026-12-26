package notify

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/lang"

	"app/engine/insight"
	"app/engine/locale"
	"app/engine/model"
	"app/engine/sheet"
)

// writer writes in the language of the context, that whoever sends sets to the one of the
// organization.
type writer struct {
	ctx context.Context
	locale.Locale
}

func write(ctx context.Context) writer { return writer{ctx, locale.Of(lang.Locale(ctx))} }

func (w writer) text(text string, pairs ...any) string { return lang.Get(w.ctx, text, pairs...) }

// line is for names, that may have any character: a subject has no second line.
func line(text string) string { return strings.Join(strings.Fields(text), " ") }

func (w writer) subject(m Message) string {
	title := line(m.Title)
	if m.Subject != "" {
		return line(m.Subject)
	}
	switch m.Kind {
	case Alert:
		return w.text("Alert: :title :condition", "title", title, "condition", w.condition(*m.Condition))
	case Insights:
		return title + " — " + w.summary(m.Report)
	case Digest:
		return title + " — " + w.text("dashboard digest")
	case Stopped:
		return w.text("Not sent any more: :name", "name", title)
	}

	return w.text(":name test notification", "name", m.Brand.Title())
}

var symbols = map[insight.Operator]string{
	insight.Above: ">", insight.AtLeast: ">=", insight.Below: "<", insight.AtMost: "<=", insight.Equal: "=",
}

// amount writes the number of a rule as exactly as somebody typed the threshold.
func (w writer) amount(value float64, of insight.Aggregation) string {
	switch of {
	case insight.PercentChange:
		return w.Percent(value)
	case insight.AgeHours:
		return w.Exact(value) + " h"
	}

	return w.Exact(value)
}

func (w writer) condition(c Condition) string {
	rule := c.Rule
	if rule.Aggregation == insight.Rows {
		count := lang.Choice(w.ctx, int(c.Reading.Value), ":count row", ":count rows")
		if rule.Operator == insight.Above && rule.Threshold == 0 {
			return count
		}

		return count + " " + symbols[rule.Operator] + " " + w.Exact(rule.Threshold)
	}
	text := w.amount(c.Reading.Value, rule.Aggregation) + " " + symbols[rule.Operator] + " " + w.amount(rule.Threshold, rule.Aggregation)
	if compared := c.Reading.Comparison; compared != nil {
		text += w.comparison(compared)
	}
	if fresh := c.Reading.Freshness; fresh != nil {
		text += " (" + w.text("latest date: :date", "date", w.Moment(fresh.LatestAt.UTC())) + ")"
	}

	return text
}

func (w writer) comparison(c *insight.Comparison) string {
	return " (" + w.Date(c.From) + ": " + w.Exact(c.Previous) + " → " + w.Date(c.To) + ": " + w.Exact(c.Current) + ")"
}

func (w writer) aggregation(aggregation insight.Aggregation) string {
	switch aggregation {
	case insight.First:
		return w.text("first row")
	case insight.Max:
		return w.text("maximum")
	case insight.Min:
		return w.text("minimum")
	case insight.Sum:
		return w.text("sum")
	case insight.PercentChange:
		return w.text("change from the period before")
	case insight.AgeHours:
		return w.text("time since the latest date")
	case insight.Rows:
		return w.text("count")
	}

	return string(aggregation)
}

// watched is the name of what the rule looks at.
func (w writer) watched(rule insight.Rule) string {
	if rule.Aggregation == insight.Rows {
		return w.text("rows")
	}

	return rule.Metric
}

type metric struct {
	Label     string  `json:"label"`
	Value     float64 `json:"value"`
	Display   string  `json:"display"`
	Aggregate string  `json:"aggregate"`
}

// metrics starts with the number of the alert.
func (w writer) metrics(m Message) []metric {
	all := []metric{}
	if c := m.Condition; c != nil {
		value := c.Reading.Value
		all = append(all, metric{w.watched(c.Rule), value, w.amount(value, c.Rule.Aggregation), string(c.Rule.Aggregation)})
	}
	for _, headline := range m.Headlines {
		label, aggregate := headline.Metric, "value"
		if m.Kind != Alert && headline.Widget != "" && label != "" {
			label = headline.Widget + " · " + label
		}
		if label == "" {
			label = headline.Widget
		}
		if headline.Summed {
			aggregate = "sum"
		}
		all = append(all, metric{line(label), headline.Value, w.Number(headline.Value, headline.Format), aggregate})
	}

	return all
}

// notes say what is missing from the files.
func (w writer) notes(m Message) []string {
	notes := []string{}
	if m.PDFFailed {
		notes = append(notes, w.text("The PDF could not be made this time. The dashboard is here: :url", "url", m.URL))
	}
	for _, file := range m.TooLarge {
		notes = append(notes, w.text(":file (:size) is over the limit of :limit and was not attached. It is in the dashboard: :url",
			"file", file.Name, "size", w.bytes(file.Size), "limit", w.bytes(m.Limit), "url", m.URL))
	}
	if len(m.Cut) > 0 && len(m.Files) > 0 {
		notes = append(notes, w.text("The files do not have all the rows of: :names", "names", line(strings.Join(m.Cut, ", "))))
	}

	return notes
}

func (w writer) bytes(size int) string {
	if size >= 1<<20 {
		tenths := float64(size*10>>20) / 10

		return w.Exact(tenths) + " MB"
	}

	return strconv.Itoa(max(1, (size+512)>>10)) + " KB"
}

// cells are for a reader. A machine takes the ones of the sheet.
func (w writer) cells(row []sheet.Cell) []string {
	cells := make([]string, len(row))
	for i, cell := range row {
		switch value := cell.Value.(type) {
		case int64:
			cells[i] = w.Number(float64(value), cell.Format)
			if value > 1<<53 || value < -1<<53 {
				cells[i] = cell.String()
			}
		case float64:
			cells[i] = w.Number(value, cell.Format)
		case string:
			if cells[i] = w.Date(value); cell.Format != nil && cell.Format.Kind == "date" {
				cells[i] = cell.Read(&w.Locale)
			}
		}
	}

	return cells
}

func (w writer) summary(r *Report) string {
	if len(r.Findings) == 0 {
		return w.text("No relevant change in the series analyzed.")
	}

	return lang.Choice(w.ctx, len(r.Findings), ":count change found.", ":count changes found.")
}

func label(widget, metric string) string {
	if line(widget) == line(metric) || metric == "value" {
		return line(widget)
	}

	return line(widget) + " · " + line(metric)
}

// finding says what is, and not that it happened now: an alert may be met for weeks.
func (w writer) finding(f insight.Finding) string {
	if f.Aggregation == insight.Rows {
		f.Metric = "value" // the condition says that it is about the rows
	}
	name, value, at := label(f.Widget, f.Metric), w.Number(f.Value, f.Format), w.Date(f.At)
	switch f.Kind {
	case insight.Crossed:
		rule := insight.Rule{Aggregation: f.Aggregation, Operator: insight.Operator(f.ComparedTo), Threshold: *f.Baseline}
		condition := w.condition(Condition{rule, insight.Reading{Value: f.Value, Comparison: f.Comparison}})

		return w.text(":name: :condition when this was written", "name", name, "condition", condition)
	case insight.Gap:
		return lang.Choice(w.ctx, f.MissingCount, ":name: :count period without data, :last", ":name: :count periods without data, the last one :last",
			"name", name, "last", w.Date(f.Missing[len(f.Missing)-1]))
	case insight.Unusual:
		return w.text(":name: :value on :at, when the usual is :usual", "name", name, "value", value, "at", at, "usual", w.Number(*f.Baseline, f.Format))
	case insight.UnusualDay:
		return w.text(":name: :value on :at, when the usual for that day of the week is :usual",
			"name", name, "value", value, "at", at, "usual", w.Number(*f.Baseline, f.Format))
	}

	return w.text(":name: :value on :at (:change from :before)", "name", name, "value", value, "at", at,
		"change", w.signed(*f.DeltaPct), "before", w.Date(f.ComparedTo))
}

func (w writer) signed(percent float64) string {
	if percent > 0 {
		return "+" + w.rough(percent)
	}

	return w.rough(percent)
}

// rough is enough for a percentage that nobody compares with another.
func (w writer) rough(percent float64) string {
	return w.Number(percent/100, &model.Format{Kind: "percent"})
}

func (w writer) findings(r *Report) []string {
	lines := make([]string, len(r.Findings))
	for i, finding := range r.Findings {
		lines[i] = w.finding(finding)
	}

	return lines
}

// reason has the parts that moved the most.
func (w writer) reason(d insight.Drill) string {
	var parts []string
	for _, s := range d.Segments[:min(len(d.Segments), 4)] {
		name := line(s.Label)
		switch {
		case s.Current == nil:
			parts = append(parts, w.text(":name without data, from :before", "name", name, "before", w.Number(*s.Baseline, d.Format)))
		case s.Baseline == nil:
			parts = append(parts, w.text(":name :value, from no data", "name", name, "value", w.Number(*s.Current, d.Format)))
		default:
			change := w.Number(*s.Delta, d.Format)
			if *s.Delta > 0 {
				change = "+" + change
			}
			if s.Share != nil {
				change += " (" + w.text(":percent of the change", "percent", w.rough(*s.Share)) + ")"
			}
			parts = append(parts, name+" "+change)
		}
	}
	name, list := label(d.Widget, d.Metric), strings.Join(parts, ", ")
	if d.Dimension == "" {
		return name + ": " + list
	}

	return w.text(":name by :dimension: :list", "name", name, "dimension", line(d.Dimension), "list", list)
}

func (w writer) reasons(r *Report) []string {
	lines := make([]string, len(r.Drills))
	for i, drill := range r.Drills {
		lines[i] = w.reason(drill)
	}

	return slices.Compact(lines)
}
