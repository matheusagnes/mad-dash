// Package calculation adds columns to the answer of a question: the same metric a year
// before, what is accumulated in the month, the place of each group.
//
// The numbers come from more questions to the same model, over other days, and are put
// together here by the dates and the groups they are of. So every database gives the same,
// a month without rows does not move the ones after it, and the month before the first one
// of a chart is known although the chart does not show it.
package calculation

import (
	"cmp"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/period"
	"app/engine/result"
	"app/engine/sqlgen"
)

// Plan is what to ask, and how to make the answer.
type Plan struct {
	// Questions are answered with every row, but for the limit that the first one may have.
	// It is the one of the answer, without its calculations.
	Questions []sqlgen.Question
	// Whole tells which of them cannot miss a row.
	Whole []bool
	// NoPeriod: there is nothing to compare with, because no filter says which period it is.
	NoPeriod bool

	question sqlgen.Question
	kinds    []model.FieldType // of the dimensions
	every    []int             // the places of all of them
	time     int               // the dimension with the dates, or -1
	bucket   string
	week     period.Week
	parts    []part
	sorted   bool // here, by a calculation
}

type part struct {
	sqlgen.Calculation
	now  source // the metric as the question sees it
	from source // what it is made from
	none bool
	// terms are what is accumulated, and how many times each. adds: a period without rows
	// is a zero.
	terms []term
	adds  bool
	// within are the places of the dimensions that make a whole.
	within []int
}

type term struct {
	source
	times float64
}

// source is a metric in the answer to one of the questions.
type source struct{ question, metric int }

// TooManyGroups refuses to calculate over a part of the groups.
func TooManyGroups(most int) error {
	return failure.New(failure.TooManyGroups, "There are too many groups to calculate over. Add a filter, or group by something larger.",
		failure.Details("max", most))
}

// New plans the answer to a question with calculations. Its filters have their values.
func New(m *sqlgen.Model, question sqlgen.Question, options sqlgen.Options) (*Plan, error) {
	question, err := resolve(m, question)
	if err != nil {
		return nil, err
	}

	return plan(m, question, options)
}

// Totals plans the same calculations for fewer groups, as the total of a table has. The ones
// that a total does not have, as the place of a group, are empty.
func Totals(m *sqlgen.Model, question sqlgen.Question, dimensions []sqlgen.Dimension, options sqlgen.Options) (*Plan, error) {
	question, err := resolve(m, question)
	if err != nil {
		return nil, err
	}
	groups := len(question.Dimensions)
	question.Dimensions, question.OrderBy, question.Limit = dimensions, nil, 0
	question.Calculations = slices.Clone(question.Calculations)
	p, err := plan(m, question, options)
	if err != nil {
		return nil, err
	}
	for i := range p.parts {
		if p.parts[i].Kind == sqlgen.Rank && len(dimensions) < groups {
			p.parts[i].none = true
		}
	}

	return p, nil
}

// resolve checks the calculations, and writes what each one left to the question to say.
func resolve(m *sqlgen.Model, question sqlgen.Question) (sqlgen.Question, error) {
	question.Filters, question.Calculations = m.Conditions(question.Filters), slices.Clone(question.Calculations)
	at, bucket := dates(m, question.Dimensions)
	taken := map[string]bool{}
	for i := range question.Calculations {
		c := &question.Calculations[i]
		refuse := func(reason, message string, args ...any) (sqlgen.Question, error) {
			return question, failure.New(failure.Calculation, fmt.Sprintf("Calculation '%s': ", c.Name)+fmt.Sprintf(message, args...),
				failure.Details("reason", reason, "calculation", c.Name))
		}
		switch {
		case !model.IsName(c.Name):
			return refuse("name", "the name must have letters, digits and _, and not begin with a digit.")
		case taken[c.Name] || m.Metric(c.Name) != nil || m.Field(c.Name) != nil:
			return refuse("name", "the name is already taken.")
		case m.Metric(c.Metric) == nil:
			return question, m.UnknownMetric(c.Metric)
		}
		taken[c.Name] = true
		_, adds := m.Terms(c.Metric)

		switch {
		case c.Kind == sqlgen.RunningTotal && at < 0, c.Kind == sqlgen.MovingAverage && at < 0:
			return refuse("needs_date", "it goes along time, so the question has to be grouped by a date.")
		case c.Kind == sqlgen.RunningTotal && (!adds || overlaps(m, question.Dimensions[at], c.Metric)):
			return refuse("not_additive", "'%s' of two periods is not the sum of the ones of each, so it cannot be accumulated.", c.Metric)
		case c.Kind == sqlgen.Share && !adds:
			return refuse("not_additive", "'%s' of two groups is not the sum of the ones of each, so a group is not a part of it.", c.Metric)
		case c.Restart != "" && !fits(bucket, c.Restart):
			return refuse("unit", "it cannot go back to zero each %s, with groups of one %s.", c.Restart, bucket)
		}
		for _, name := range c.Within {
			if place(question.Dimensions, name) < 0 {
				return refuse("within", "'%s' is not one of the groups of the question.", name)
			}
		}
		if !c.Kind.Compares() {
			continue
		}

		if slices.ContainsFunc(question.Dimensions, func(d sqlgen.Dimension) bool { return d.Bucket == "hour" }) {
			return refuse("unit", "groups of one hour cannot be compared with another period. Group by the hour of the day.")
		}
		if at >= 0 {
			if c.Date = question.Dimensions[at].Field; c.Unit == "" {
				c.Back, c.Unit = 1, bucket
			}
			if !fits(bucket, c.Unit) {
				return refuse("unit", "groups of one %s cannot be compared with %d %s before.", bucket, c.Back, c.Unit)
			}
			// The weeks of last year began on other days.
			if weeks := map[string]int{"month": 4, "quarter": 13, "year": 52}[c.Unit]; bucket == "week" && weeks > 0 {
				c.Back, c.Unit = c.Back*weeks, "week"
			}

			continue
		}
		if c.Date != "" {
			if !isDate(m, c.Date) {
				return refuse("needs_date", "'%s' is not a date.", c.Date)
			}

			continue
		}
		for _, filter := range question.Filters {
			if isDate(m, filter.Field) && filter.Field != c.Date {
				if c.Date != "" {
					return refuse("date", "there are filters on '%s' and on '%s'. Say which one is the period.", c.Date, filter.Field)
				}
				c.Date = filter.Field
			}
		}
	}

	return question, nil
}

// dates finds the first dimension with dates, and how much time each of its groups has.
func dates(m *sqlgen.Model, dimensions []sqlgen.Dimension) (at int, bucket string) {
	at = slices.IndexFunc(dimensions, func(d sqlgen.Dimension) bool {
		field := m.Field(d.Field)

		return field != nil && d.Type(field.Type) == model.Date
	})
	if at < 0 {
		return at, ""
	}

	return at, cmp.Or(dimensions[at].Bucket, "day")
}

func isDate(m *sqlgen.Model, name string) bool {
	field := m.Field(name)

	return field != nil && (field.Type == model.Date || field.Type == model.Datetime)
}

func place(dimensions []sqlgen.Dimension, field string) int {
	return slices.IndexFunc(dimensions, func(d sqlgen.Dimension) bool { return d.Field == field })
}

// overlaps tells whether a row may be in two periods, as an order with two deliveries is in
// the days of both.
func overlaps(m *sqlgen.Model, date sqlgen.Dimension, metric string) bool {
	question := sqlgen.Question{Dimensions: []sqlgen.Dimension{date}, Metrics: []string{metric}}
	query, err := sqlgen.Build(m, question, sqlgen.SQLite, sqlgen.Options{Rows: sqlgen.EveryRow, Now: time.Unix(0, 0)})

	return err == nil && query.Overlaps // or the question itself says what is wrong
}

// fits tells whether some of the groups make a whole unit.
func fits(bucket, unit string) bool {
	order := []string{"day", "week", "month", "quarter", "year"}
	if unit == "week" {
		return bucket == "day" || bucket == "week"
	}

	return slices.Index(order, bucket) <= slices.Index(order, unit)
}

func plan(m *sqlgen.Model, question sqlgen.Question, options sqlgen.Options) (*Plan, error) {
	p := &Plan{question: question, week: options.Week}
	p.time, p.bucket = dates(m, question.Dimensions)
	for i, dimension := range question.Dimensions {
		kind := model.String
		if field := m.Field(dimension.Field); field != nil {
			kind = dimension.Type(field.Type)
		}
		p.kinds, p.every = append(p.kinds, kind), append(p.every, i)
	}

	first := question
	first.Metrics, first.Calculations = slices.Clone(question.Metrics), nil
	p.sorted = slices.ContainsFunc(question.OrderBy, func(o sqlgen.Order) bool { return calculated(question, o.Ref) })
	if p.sorted {
		first.Limit = 0
		first.OrderBy = slices.DeleteFunc(slices.Clone(question.OrderBy), func(o sqlgen.Order) bool { return calculated(question, o.Ref) })
	}
	p.Questions, p.Whole = []sqlgen.Question{first}, []bool{p.sorted}

	// What a condition on a metric leaves out is still a part of the total, and has a place.
	conditions := slices.DeleteFunc(slices.Clone(question.Filters), func(f model.Filter) bool { return m.Metric(f.Field) != nil })
	ask := func(dimensions []sqlgen.Dimension, filters []model.Filter, metric string) source {
		at := slices.IndexFunc(p.Questions, func(q sqlgen.Question) bool {
			return q.Limit == 0 && same(q.Dimensions, dimensions) && same(q.Filters, filters)
		})
		if at < 0 {
			at = len(p.Questions)
			p.Questions, p.Whole = append(p.Questions, sqlgen.Question{Dimensions: dimensions, Filters: filters}), append(p.Whole, true)
		}
		p.Whole[at] = true

		return p.source(at, metric)
	}

	for _, c := range question.Calculations {
		terms, adds := m.Terms(c.Metric)
		part := part{Calculation: c, now: p.source(0, c.Metric), adds: adds}
		switch c.Kind {
		case sqlgen.Previous, sqlgen.Change, sqlgen.ChangePercent:
			filters, ok, err := p.before(&part.Calculation, conditions, options)
			if err != nil {
				return nil, err
			}
			if part.none = !ok; ok {
				part.from = ask(question.Dimensions, filters, c.Metric)
			} else {
				p.NoPeriod = true
			}
		case sqlgen.RunningTotal:
			if part.none = p.time < 0; part.none {
				break
			}
			filters := conditions
			if c.Restart != "" {
				var err error
				if filters, err = since(conditions, question.Dimensions[p.time].Field, options, func(day time.Time) time.Time {
					return options.Week.Start(day, c.Restart)
				}); err != nil {
					return nil, err
				}
			}
			for name, times := range terms {
				part.terms = append(part.terms, term{ask(question.Dimensions, filters, name), times})
			}
		case sqlgen.MovingAverage:
			if part.none = p.time < 0; part.none {
				break
			}
			filters, err := since(conditions, question.Dimensions[p.time].Field, options, func(day time.Time) time.Time {
				return period.Add(options.Week.Start(day, p.bucket), p.bucket, 1-c.Periods)
			})
			if err != nil {
				return nil, err
			}
			part.from = ask(question.Dimensions, filters, c.Metric)
		case sqlgen.Share:
			var whole []sqlgen.Dimension
			for _, name := range c.Within {
				if at := place(question.Dimensions, name); at >= 0 {
					whole, part.within = append(whole, question.Dimensions[at]), append(part.within, at)
				}
			}
			part.from = ask(whole, conditions, c.Metric)
		case sqlgen.Rank:
			for _, name := range c.Within {
				if at := place(question.Dimensions, name); at >= 0 {
					part.within = append(part.within, at)
				}
			}
			part.from = ask(question.Dimensions, conditions, c.Metric)
		}
		p.parts = append(p.parts, part)
	}

	return p, nil
}

func same[T any](a, b []T) bool { return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b) }

func calculated(question sqlgen.Question, name string) bool {
	return slices.ContainsFunc(question.Calculations, func(c sqlgen.Calculation) bool { return c.Name == name })
}

// source adds a metric to a question, unless it is there.
func (p *Plan) source(question int, metric string) source {
	q := &p.Questions[question]
	at := slices.Index(q.Metrics, metric)
	if at < 0 {
		at, q.Metrics = len(q.Metrics), append(q.Metrics, metric)
	}

	return source{question, at}
}

// Columns describes the answer, from the columns of the first question.
func (p *Plan) Columns(columns []sqlgen.Column) []sqlgen.Column {
	dimensions := len(p.question.Dimensions)
	out := slices.Clone(columns[:dimensions+len(p.question.Metrics)])
	for i, part := range p.parts {
		format := model.Format{Kind: "number"}
		if own := columns[dimensions+part.now.metric].Format; own != nil {
			format = *own
		}
		switch part.Kind {
		case sqlgen.ChangePercent, sqlgen.Share:
			format = model.Format{Kind: "percent", FormatOptions: model.FormatOptions{Decimals: new(1)}}
		case sqlgen.Rank:
			format = model.Format{Kind: "number", FormatOptions: model.FormatOptions{Decimals: new(0)}}
		}
		format.NoSum, format.Signed = true, part.Kind == sqlgen.Change || part.Kind == sqlgen.ChangePercent
		out = append(out, sqlgen.Column{
			Key: fmt.Sprintf("c%d", i), Ref: part.Name, Label: cmp.Or(part.Label, part.Name), Type: model.Number, Format: &format,
		})
	}

	return out
}

// Rows puts the answers together. They come in the order of Questions.
func (p *Plan) Rows(answers [][][]any) (rows [][]any, truncated bool) {
	shown := len(p.question.Dimensions) + len(p.question.Metrics)
	rows = make([][]any, len(answers[0]))
	for i, row := range answers[0] {
		rows[i] = append(make([]any, 0, shown+len(p.parts)), row[:shown]...)
	}
	for _, part := range p.parts {
		value := p.values(&part, answers)
		for i, row := range answers[0] {
			var cell any
			if !part.none {
				cell = value(row)
			}
			rows[i] = append(rows[i], cell)
		}
	}
	if !p.sorted {
		return rows, false
	}

	slices.SortStableFunc(rows, p.compare)
	if limit := p.question.Limit; limit > 0 && len(rows) > limit {
		return rows[:limit], true
	}

	return rows, false
}

// compare is the order of the question, with nothing below everything, as in a query.
func (p *Plan) compare(a, b []any) int {
	for _, order := range p.question.OrderBy {
		at := place(p.question.Dimensions, order.Ref)
		if at < 0 {
			if at = slices.Index(p.question.Metrics, order.Ref); at >= 0 {
				at += len(p.question.Dimensions)
			} else {
				at = len(p.question.Dimensions) + len(p.question.Metrics) +
					slices.IndexFunc(p.parts, func(part part) bool { return part.Name == order.Ref })
			}
		}
		if by := compare(a[at], b[at]); by != 0 {
			if order.Descending {
				return -by
			}

			return by
		}
	}

	return 0
}

func compare(a, b any) int {
	if a == nil || b == nil {
		return boolean(a != nil) - boolean(b != nil)
	}
	x, isX := result.Float(a)
	y, isY := result.Float(b)
	if isX && isY {
		return cmp.Compare(x, y)
	}

	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

func boolean(value bool) int {
	if value {
		return 1
	}

	return 0
}

// values gives how to calculate a part for a row of the first question.
func (p *Plan) values(part *part, answers [][][]any) func(row []any) any {
	if part.none {
		return nil
	}
	dimensions := len(p.question.Dimensions)
	now := func(row []any) (float64, bool) { return result.Float(row[dimensions+part.now.metric]) }

	switch part.Kind {
	case sqlgen.Previous, sqlgen.Change, sqlgen.ChangePercent:
		groups := map[string]any{}
		for _, row := range answers[part.from.question] {
			groups[p.moved(row, 0, "")] = row[dimensions+part.from.metric]
		}

		return func(row []any) any {
			before := groups[p.moved(row, -part.Back, part.Unit)]
			if part.Kind == sqlgen.Previous {
				return before
			}
			x, isX := result.Float(before)
			y, isY := now(row)
			switch {
			case !isX || !isY, part.Kind == sqlgen.ChangePercent && x == 0:
				return nil
			case part.Kind == sqlgen.Change:
				return clean(y - x)
			}

			return clean((y - x) / math.Abs(x))
		}
	case sqlgen.RunningTotal:
		totals := p.accumulate(part, answers)

		return func(row []any) any { return totals[p.moved(row, 0, "")] }
	case sqlgen.MovingAverage:
		return p.moving(part, answers)
	case sqlgen.Share:
		wholes := map[string]float64{}
		for _, row := range answers[part.from.question] {
			whole, _ := result.Float(row[len(part.within)+part.from.metric])
			wholes[p.key(row, part.within)] = whole
		}

		return func(row []any) any {
			value, ok := now(row)
			if whole := wholes[p.key(at(row, part.within), part.within)]; ok && whole != 0 {
				return value / whole
			}

			return nil
		}
	}

	places := p.places(part, answers)

	return func(row []any) any { return places[p.moved(row, 0, "")] }
}

// clean takes the noise of a difference out, as in 0.30000000000000004 - 0.1.
func clean(value float64) float64 {
	const decimals = 1e9
	if rounded := math.Round(value*decimals) / decimals; math.Abs(value) < 1e6 {
		return rounded
	}

	return value
}

// accumulate adds the periods of each series up, in their order.
func (p *Plan) accumulate(part *part, answers [][][]any) map[string]any {
	dimensions := len(p.question.Dimensions)
	totals := map[string]any{}
	sums := map[string]float64{}
	for _, term := range part.terms {
		rows := slices.Clone(answers[term.question])
		slices.SortStableFunc(rows, func(a, b []any) int { return strings.Compare(p.date(a), p.date(b)) })
		type run struct {
			since time.Time
			total float64
			found bool
		}
		runs := map[string]*run{}
		for _, row := range rows {
			day, err := time.Parse(time.DateOnly, p.date(row))
			if err != nil {
				continue // without a date it is in no period
			}
			since := time.Time{}
			if part.Restart != "" {
				since = p.week.Start(day, part.Restart)
			}
			series := p.series(row)
			current := runs[series]
			if current == nil || !current.since.Equal(since) {
				current = &run{since: since}
				runs[series] = current
			}
			if n, ok := result.Float(row[dimensions+term.metric]); ok {
				current.total, current.found = current.total+n, true
			}
			if key := p.moved(row, 0, ""); current.found {
				sums[key] += current.total * term.times
				totals[key] = clean(sums[key])
			}
		}
	}

	return totals
}

// moving averages the last periods of the calendar, and not the last rows.
func (p *Plan) moving(part *part, answers [][][]any) func(row []any) any {
	dimensions := len(p.question.Dimensions)
	values, first := map[string]float64{}, map[string]string{}
	for _, row := range answers[part.from.question] {
		n, ok := result.Float(row[dimensions+part.from.metric])
		date := p.date(row)
		if !ok || date == "" {
			continue
		}
		values[p.moved(row, 0, "")] = n
		if series := p.series(row); first[series] == "" || date < first[series] {
			first[series] = date
		}
	}

	return func(row []any) any {
		day, err := time.Parse(time.DateOnly, p.date(row))
		if err != nil {
			return nil
		}
		began := first[p.series(row)]
		sum, count := 0.0, 0
		for back := range part.Periods {
			n, ok := values[p.moved(row, -back, p.bucket)]
			// Nothing was sold in a week without sales, once there were some.
			if ok || part.adds && began != "" && period.Add(day, p.bucket, -back).Format(time.DateOnly) >= began {
				sum, count = sum+n, count+1
			}
		}
		if count == 0 {
			return nil
		}

		return clean(sum / float64(count))
	}
}

// places numbers the groups from the best one. Two that are the same share a place.
func (p *Plan) places(part *part, answers [][][]any) map[string]any {
	dimensions := len(p.question.Dimensions)
	type entry struct {
		key   string
		value float64
	}
	wholes := map[string][]entry{}
	for _, row := range answers[part.from.question] {
		if n, ok := result.Float(row[dimensions+part.from.metric]); ok {
			whole := p.key(at(row, part.within), part.within)
			wholes[whole] = append(wholes[whole], entry{p.moved(row, 0, ""), n})
		}
	}
	places := map[string]any{}
	for _, entries := range wholes {
		slices.SortStableFunc(entries, func(a, b entry) int {
			if part.Ascending {
				a, b = b, a
			}

			return cmp.Compare(b.value, a.value)
		})
		for i, entry := range entries {
			place := any(int64(i + 1))
			if i > 0 && entries[i-1].value == entry.value {
				place = places[entries[i-1].key]
			}
			places[entry.key] = place
		}
	}

	return places
}

func at(row []any, places []int) []any {
	out := make([]any, len(places))
	for i, place := range places {
		out[i] = row[place]
	}

	return out
}

// date is the day that the period of a row begins, or empty.
func (p *Plan) date(row []any) string {
	if p.time < 0 {
		return ""
	}
	text, _ := row[p.time].(string)

	return text[:min(len(text), len(time.DateOnly))]
}

// series is the group of a row without its date.
func (p *Plan) series(row []any) string {
	groups := slices.Clone(row[:len(p.every)])
	groups[p.time] = nil

	return p.key(groups, p.every)
}

// moved is the key of the same group some units later.
func (p *Plan) moved(row []any, count int, unit string) string {
	groups := slices.Clone(row[:len(p.every)])
	if day, err := time.Parse(time.DateOnly, p.date(row)); err == nil && count != 0 {
		groups[p.time] = period.Add(day, unit, count).Format(time.DateOnly)
	}

	return p.key(groups, p.every)
}

// key tells the groups of the rows apart, by the values of some dimensions. A copy of a
// model may have answered one of the questions and the database another, and they do not
// write numbers and dates in the same way.
func (p *Plan) key(row []any, dimensions []int) string {
	var out strings.Builder
	for i, dimension := range dimensions {
		value := row[i]
		text := fmt.Sprint(value)
		switch p.kinds[dimension] {
		case model.Number:
			if n, ok := result.Float(value); ok {
				text = strconv.FormatFloat(n, 'g', -1, 64)
			}
		case model.Date:
			text = text[:min(len(text), len(time.DateOnly))]
		}
		fmt.Fprintf(&out, "%t %q ", value == nil, text)
	}

	return out.String()
}
