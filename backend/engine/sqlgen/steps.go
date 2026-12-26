package sqlgen

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
)

// step is the question that a model reads the answer of. Whatever it does not answer with
// does not exist for the model.
type step struct {
	model    *Model
	question Question
	// mark begins the names of its columns. Each step has its own, or a database could take
	// the column of one for the column of another.
	mark string
}

// Fill completes the filters of a step, with the model that the step asks.
type Fill func(*Model, []model.Filter) []model.Filter

// HasSteps tells whether some question is about the answer to another.
func (q *Question) HasSteps() bool { return len(q.Steps) > 0 }

// IsWritten tells whether the question has something that its model does not.
func (q *Question) IsWritten() bool {
	return q.Source != nil || len(q.Joins) > 0 || len(q.Columns) > 0 || len(q.Measures) > 0
}

// Last goes through the steps of a question. It gives the last one, whose filters are still
// to be completed, and the model that answers it. That one reads the answers of the steps
// before from the database, all in one query.
//
// The rows that a person may read, and the columns that they may know of, are decided where
// the first step reads its tables: m has to be the model as they know it.
func Last(m *Model, question Question, engine string, fill Fill) (*Model, Question, error) {
	steps := question.Steps
	question.Steps = nil
	m, question, err := m.Written(question)
	for i, next := range steps {
		if err == nil {
			if fill != nil {
				question.Filters = fill(m, question.Filters)
			}
			m, err = m.after(question, engine)
		}
		if err != nil {
			return nil, Question{}, atStep(err, i)
		}
		m, question, err = m.Written(next)
	}
	if err != nil {
		return nil, Question{}, atStep(err, len(steps))
	}

	return m, question, nil
}

// atStep says in which step something was refused. The first one is 0, and says nothing.
func atStep(err error, at int) error {
	refused, ok := err.(*failure.Error)
	if !ok || at == 0 || err == ErrHidden {
		return err
	}
	same := *refused
	details := &ordered.Map{}
	if refused.Details != nil {
		for key, value := range refused.Details.All() {
			details.Set(key, value)
		}
	}
	details.Set("step", at)
	same.Details = details

	return &same
}

// Written gives the model with what a question joins, and the columns and the measures that it
// has of its own, and the question without them.
func (m *Model) Written(question Question) (*Model, Question, error) {
	columns, measures, joins, source := question.Columns, question.Measures, question.Joins, question.Source
	question.Columns, question.Measures, question.Joins, question.Source = nil, nil, nil, nil
	if source != nil {
		from, err := m.source(*source)
		if err != nil {
			return nil, Question{}, err
		}
		m = from.Among(m.sources)
	}
	if len(joins) > 0 {
		var err error
		if m, err = m.joining(joins); err != nil {
			return nil, Question{}, err
		}
	}
	if len(columns) > 0 || len(measures) > 0 {
		var err error
		if m, err = m.adding(columns, measures); err != nil {
			return nil, Question{}, err
		}
	}
	if m.step == nil && !m.entire || len(question.Dimensions) > 0 || len(question.Metrics) > 0 {
		return m, question, nil
	}
	if len(question.Calculations) > 0 {
		return nil, Question{}, failure.New(failure.Calculation,
			"This step puts nothing together. Choose what it is grouped by and its metrics, and the calculations are about them.",
			failure.Details("reason", "nothing_together"))
	}
	question.Every = true
	for _, field := range m.definition.Fields {
		if slices.Contains(m.traits.numbers, field.Name) {
			question.Metrics = append(question.Metrics, field.Name)
		} else {
			question.Dimensions = append(question.Dimensions, Dimension{Field: field.Name})
		}
	}

	return m, question, nil
}

func (m *Model) adding(columns []model.Field, measures []model.Metric) (*Model, error) {
	columns, measures, err := m.spread(columns, measures)
	if err != nil {
		return nil, err
	}
	// Refusing the name of what is hidden would tell that it is there.
	seen := *m
	seen.veiled = slices.DeleteFunc(slices.Clone(m.veiled), func(name string) bool {
		return slices.ContainsFunc(columns, func(c model.Field) bool { return c.Name == name }) ||
			slices.ContainsFunc(measures, func(c model.Metric) bool { return c.Name == name })
	})
	m = &seen
	free := func(name string) error {
		if m.fields[name] != nil || m.metrics[name] != nil {
			return refuse(name, "The name '%s' is already taken.", name)
		}

		return nil
	}
	reads := map[string][]string{}
	for _, column := range columns {
		if err := free(column.Name); err != nil {
			return nil, err
		}
		if node, err := expr.Parse(column.Expression); err == nil { // or the check says what is wrong
			reads[column.Name] = expr.Fields(node)
		}
	}
	for _, measure := range measures {
		if err := free(measure.Name); err != nil {
			return nil, err
		}
		names := []string{measure.Field}
		if node, err := expr.ParseMetric(measure.Expression); measure.Expression != "" && err == nil {
			names = expr.Fields(node)
		}
		for _, filter := range measure.Filter {
			if slices.Contains(m.veiledSegments, filter.Segment) {
				return nil, ErrHidden
			}
			names = append(names, filter.Field)
		}
		reads[measure.Name] = names
	}
	for _, names := range reads {
		if slices.ContainsFunc(names, func(name string) bool { return name != "" && slices.Contains(m.veiled, name) }) {
			return nil, ErrHidden
		}
	}

	more, err := m.with(columns, measures)
	if err != nil {
		return nil, err
	}
	own := m.traits.clone()
	for range columns { // one may read another that comes after it
		for _, column := range columns {
			for _, name := range reads[column.Name] {
				own.loose[column.Name] = own.loose[column.Name] || own.loose[name]
				own.repeated[column.Name] = own.repeated[column.Name] || own.repeated[name]
				own.local[column.Name] = own.local[column.Name] || own.local[name]
			}
		}
	}
	for _, column := range columns {
		if column.Type == model.Number {
			own.numbers = append(own.numbers, column.Name)
		}
	}
	more.traits = own
	for _, measure := range measures {
		called := measure.Name
		if strings.HasPrefix(called, hiddenPrefix) {
			called = measure.Label
		}
		if own.loose[measure.Field] && (measure.Agg == model.Sum || measure.Agg == model.Avg) {
			return nil, failure.New(failure.Calculation, fmt.Sprintf(
				"Metric '%s': '%s' of several groups does not add up to the one of all, so its sum and its average would be wrong. "+
					"Take it from the first step with larger groups, or use the smallest, the largest or the median.", called, measure.Field),
				failure.Details("reason", "summarized_twice", "calculation", called, "field", measure.Field))
		}
		if own.repeated[measure.Field] && measure.Agg != model.Min && measure.Agg != model.Max && measure.Agg != model.CountDistinct {
			return nil, failure.New(failure.Calculation, fmt.Sprintf(
				"Metric '%s': what is joined repeats the values of '%s', so they would count more than once. "+
					"Summarize it in a question of its own, and join the answer.", called, measure.Field),
				failure.Details("reason", "repeated", "calculation", called, "field", measure.Field))
		}
	}

	return more, nil
}

// after is a model over the answer to a question, with a field for each of its columns.
func (m *Model) after(question Question, engine string) (*Model, error) {
	if len(question.Calculations) > 0 {
		return nil, failure.New(failure.Calculation, "Calculations are made with the answer, so only the last step has them.",
			failure.Details("reason", "not_last"))
	}
	query, err := Build(m, question, engine, Options{Rows: EveryRow, Now: time.Unix(0, 0)}) // nothing is run
	if err != nil {
		return nil, err
	}

	before := &step{m, question, fmt.Sprintf("s%d", m.height())}
	about := traits{}.clone()
	// The SELECT is only there for the rules of a model: from writes the question.
	definition := model.Definition{Base: "sql", SQL: "select 1", Fields: []model.Field{}, Metrics: []model.Metric{}}
	taken := map[string]bool{}
	for i, column := range query.Columns {
		name := column.Ref
		for n := 2; taken[name]; n++ { // by month and by year
			name = fmt.Sprintf("%s_%d", column.Ref, n)
		}
		taken[name] = true
		field := model.Field{Name: name, Label: column.Label, Type: column.Type, Column: before.mark + column.Key}
		field.SemanticType, field.FormatOptions = column.Format.Meaning()
		if column.Format.IsName() {
			about.formats[name] = column.Format
		}
		if i >= len(question.Dimensions) {
			if field.Type = m.typeOf(column.Ref); field.Type == model.Number {
				about.numbers = append(about.numbers, name)
			} else {
				field.SemanticType, field.FormatOptions = "", nil
			}
			about.loose[name] = !m.adds(column, query.Overlaps)
		} else {
			about.local[name] = column.Bucket == "hour" || column.Bucket == "" && m.isLocal(column.Ref)
		}
		definition.Fields = append(definition.Fields, field)
	}
	next, err := Prepare(definition)
	if err != nil {
		return nil, err
	}
	next.step, next.sources, next.traits = before, m.sources, about

	return next, nil
}

// typeOf is the type of the values of a metric, or of a number that a step passes on. The
// first day of a group is a day.
func (m *Model) typeOf(name string) model.FieldType {
	metric := m.metrics[name]
	if metric == nil || metric.Agg != model.Min && metric.Agg != model.Max {
		return model.Number
	}

	return m.fields[metric.Field].Type
}

// adds tells whether the numbers of a column make the one of all when they are added. A
// difference of two sums does, unless the same row is in two groups.
func (m *Model) adds(column Column, overlaps bool) bool {
	if format := column.Format; format == nil || !format.NoSum {
		return true
	}
	if m.formulas[column.Ref] == nil || overlaps {
		return false
	}
	_, ok := m.Terms(column.Ref)

	return ok
}

func (m *Model) isLocal(name string) bool { return m.traits.local[name] }

// format is how the values of a field are written.
func (m *Model) format(field *model.Field) *model.Format {
	if format := m.traits.formats[field.Name]; format != nil {
		return format
	}

	return field.Format()
}

// number describes a number that a step passes on.
func (m *Model) number(name, key string) Column {
	field := m.fields[name]
	column := Column{Key: key, Ref: name, Label: field.Label, Type: field.Type, Format: m.format(field)}
	if m.traits.loose[name] {
		if column.Format == nil {
			column.Format = &model.Format{Kind: "number"}
		}
		column.Format.NoSum = true
	}

	return column
}

// before writes the question that the model reads the answer of.
func (w *writer) before(query *Query) (fragment, error) {
	step := w.model.step
	options := w.options
	options.Listing = nil
	inner, err := newWriter(step.model, w.name, options)
	if err != nil {
		return fragment{}, err
	}
	inner.mark = step.mark
	asked, rows, order, err := inner.answer(step.question)
	if err != nil {
		return fragment{}, err
	}
	// Without a limit the order changes nothing, and SQL Server refuses it.
	if rows.limit = step.question.Limit; rows.limit > 0 {
		rows.order = inner.sorted(order)
	}
	if err := w.inside(rows); err != nil {
		return fragment{}, err
	}
	query.include(asked)

	return w.numbered(format("({0})", inner.selection(rows)), baseAlias), nil
}
