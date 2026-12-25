package kit

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"

	"app/engine/meaning"
	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/widget"
)

// Subject is what an X-ray looks at: a model, and what is known of its columns.
type Subject struct {
	Fields  []model.Field
	Metrics []model.Metric
	Columns map[string]Seen // by field, for the ones that were looked at
	// SampleSQL reads the first rows of a table. Without it the sample groups the fields.
	SampleSQL string
}

// Seen is what a sample of a column had. A nil says that nobody knows.
type Seen struct {
	Native   string
	Key      bool
	Empty    bool // no row had a value
	Distinct *int64
	Min, Max any
}

type XrayLimits struct {
	Cards         int
	Measures      int
	TimeSeries    int
	Breakdowns    int
	BreakdownRows int
	SampleRows    int
	Distinct      int64 // values of a column that is worth a chart
}

// XrayWords name the charts. The empty ones are in English.
type XrayWords struct{ KPIs, RowCount, OverTime, By, Sample string }

// Xray plans a first dashboard: the main numbers, how they moved, what they are made of,
// and some rows. The same subject always gives the same dashboard. There are no cards when
// the subject has nothing to show.
func Xray(subject Subject, words XrayWords, limits XrayLimits) []Card {
	words = XrayWords{
		cmp.Or(words.KPIs, "KPIs"), cmp.Or(words.RowCount, "Rows"), cmp.Or(words.OverTime, "over time"),
		cmp.Or(words.By, "by"), cmp.Or(words.Sample, "Sample"),
	}
	var cards []Card
	add := func(width, height int, spec widget.Spec) {
		cards = append(cards, Card{spec.Display.Style.Title, width, height, &spec})
	}

	numbers := subject.measures(limits.Measures)
	rows := slices.IndexFunc(subject.Metrics, func(m model.Metric) bool { return m.Agg == model.Count && m.Field == model.AllRows })
	if rows >= 0 {
		count := subject.Metrics[rows]
		count.Label = words.RowCount
		numbers = append([]model.Metric{count}, numbers...)
	}
	if len(numbers) > 0 {
		names, items := make([]string, len(numbers)), make([]widget.KPI, len(numbers))
		for i, metric := range numbers {
			names[i], items[i] = metric.Name, widget.KPI{Label: metric.Label, Col: metric.Name}
		}
		add(columns, 2, spec(widget.KPIs, words.KPIs, sqlgen.Question{Metrics: names}, &widget.Map{Items: items}))

		main := numbers[0]
		if rows >= 0 {
			main = subject.Metrics[rows]
			if len(numbers) > 1 {
				main = numbers[1]
			}
		}
		for _, date := range subject.dates(limits.TimeSeries) {
			add(columns, 4, spec(widget.Area, main.Label+" "+words.OverTime, sqlgen.Question{
				Dimensions: []sqlgen.Dimension{{Field: date.Name, Bucket: grain(subject.Columns[date.Name])}},
				Metrics:    []string{main.Name}, OrderBy: []sqlgen.Order{{Ref: date.Name}},
			}, &widget.Map{XCol: date.Name, Series: []widget.Series{{Name: main.Label, Col: main.Name, Area: true}}}))
		}
		for _, field := range subject.categories(limits.Breakdowns, limits.Distinct) {
			kind := widget.Bar
			if distinct := subject.Columns[field.Name].Distinct; distinct != nil && *distinct <= 6 {
				kind = widget.Donut
			}
			add(4, 4, spec(kind, main.Label+" "+words.By+" "+strings.ToLower(field.Label), sqlgen.Question{
				Dimensions: []sqlgen.Dimension{{Field: field.Name}}, Metrics: []string{main.Name},
				OrderBy: []sqlgen.Order{{Ref: main.Name, Descending: true}}, Limit: limits.BreakdownRows,
			}, &widget.Map{LabelCol: field.Name, ValueCol: main.Name}))
		}
	}

	// The rows close the dashboard, however many charts there are.
	cards = cards[:min(len(cards), max(0, limits.Cards-1))]
	question := sqlgen.Question{Limit: limits.SampleRows}
	for _, field := range subject.Fields[:min(len(subject.Fields), 4)] {
		question.Dimensions = append(question.Dimensions, sqlgen.Dimension{Field: field.Name})
	}
	if rows >= 0 {
		question.Metrics = []string{subject.Metrics[rows].Name}
	}
	switch {
	case subject.SampleSQL != "":
		add(columns, 5, widget.Spec{
			Kind: widget.SQL, SQL: subject.SampleSQL, Limit: limits.SampleRows,
			Display: widget.Display{Type: widget.Table, Style: widget.Style{Title: words.Sample}},
		})
	case question.Dimensions != nil || question.Metrics != nil:
		add(columns, 5, spec(widget.Table, words.Sample, question, nil))
	}

	return cards
}

func spec(kind widget.Type, title string, question sqlgen.Question, columns *widget.Map) widget.Spec {
	return widget.Spec{Kind: widget.Model, Query: &question, Map: columns, Display: widget.Display{Type: kind, Style: widget.Style{Title: title}}}
}

func (s *Subject) column(field string) meaning.Column {
	return meaning.Column{Name: field, Native: s.Columns[field].Native, Key: s.Columns[field].Key}
}

// measures are the metrics over numbers that mean something added up or averaged, with
// money and volumes first.
func (s *Subject) measures(most int) []model.Metric {
	numbers := map[string]bool{}
	for _, field := range s.Fields {
		numbers[field.Name] = field.Type == model.Number
	}
	var found []model.Metric
	for _, metric := range s.Metrics {
		if (metric.Agg == model.Sum || metric.Agg == model.Avg) && numbers[metric.Field] && !s.column(metric.Field).Identifies() {
			found = append(found, metric)
		}
	}
	slices.SortStableFunc(found, func(a, b model.Metric) int { return s.column(b.Field).Weight() - s.column(a.Field).Weight() })

	return found[:min(len(found), most)]
}

var eventName = regexp.MustCompile(`(?i)(created|criado|inserted|occurred|ocorr|emit|issue|order|pedido|paid|pago|start|inicio|início|event|data|date|_at$|^dt_|timestamp)`)

// dates puts first the one that reads like when it happened. An empty one goes last: only
// a sample of it was seen.
func (s *Subject) dates(most int) []model.Field {
	var found []model.Field
	for _, field := range s.Fields {
		if field.Type == model.Date || field.Type == model.Datetime {
			found = append(found, field)
		}
	}
	rank := func(field model.Field) int {
		rank := 0
		if s.Columns[field.Name].Empty {
			rank += 2
		}
		if !eventName.MatchString(field.Name) {
			rank++
		}

		return rank
	}
	slices.SortStableFunc(found, func(a, b model.Field) int { return rank(a) - rank(b) })

	return found[:min(len(found), most)]
}

// categories are the fields with few values. The ones that nobody looked at go last.
func (s *Subject) categories(most int, distinct int64) []model.Field {
	const few = 12

	rank := map[string]int{}
	var found []model.Field
	for _, field := range s.Fields {
		column := s.column(field.Name)
		if field.Type != model.String && field.Type != model.Boolean || column.Identifies() || column.IsProse() {
			continue
		}
		switch seen := s.Columns[field.Name].Distinct; {
		case seen == nil:
			rank[field.Name] = 2
		case *seen < 2 || *seen > distinct:
			continue
		case *seen > few:
			rank[field.Name] = 1
		}
		found = append(found, field)
	}
	slices.SortStableFunc(found, func(a, b model.Field) int { return rank[a.Name] - rank[b.Name] })

	return found[:min(len(found), most)]
}

// grain chooses the bucket by how long the dates go, to have some tens of points.
func grain(seen Seen) string {
	first, last := day(seen.Min), day(seen.Max)
	if first.IsZero() || last.Before(first) {
		return "month"
	}
	switch days := last.Sub(first).Hours() / 24; {
	case days <= 45:
		return "day"
	case days <= 200:
		return "week"
	case days <= 1100:
		return "month"
	case days <= 4000:
		return "quarter"
	}

	return "year"
}

// day reads what a database wrote, which always starts with the date.
func day(value any) time.Time {
	text, _ := value.(string)
	at, err := time.Parse(time.DateOnly, text[:min(len(text), len(time.DateOnly))])
	if err != nil {
		return time.Time{}
	}

	return at
}

// Place is where a card goes in the grid of a dashboard.
type Place struct{ X, Y, W, H int }

const columns = 12

// Layout puts the cards one after the other, and starts another line when one does not fit.
func Layout(cards []Card) []Place {
	places := make([]Place, len(cards))
	x, y, tallest := 0, 0, 0
	for i, card := range cards {
		if x+card.Width > columns {
			x, y, tallest = 0, y+tallest, 0
		}
		places[i] = Place{x, y, card.Width, card.Height}
		x, tallest = x+card.Width, max(tallest, card.Height)
	}

	return places
}
