// Package pivot plans the query behind a pivot table: one grouped SELECT with the rows,
// then the columns, then the values, which the table is folded from.
package pivot

import (
	"fmt"
	"slices"

	"app/engine/calculation"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
)

const (
	maxRows    = 3
	maxColumns = 2
	maxValues  = 5
)

// Spec is the pivot of a widget.
type Spec struct {
	Rows    []sqlgen.Dimension `json:"rows"`
	Columns []sqlgen.Dimension `json:"cols"`
	Values  []Value            `json:"values"`
	Filters []model.Filter     `json:"filters"`
	Totals  Totals             `json:"options,omitzero"`
	// Calculations come after the values.
	Calculations []sqlgen.Calculation `json:"calculations,omitzero"`
	// From is a question whose answer the table is made from, and not the rows of the model.
	From *sqlgen.Question `json:"from,omitzero"`
	// These are as in a question.
	Source   *sqlgen.Source `json:"source,omitzero"`
	Joins    []sqlgen.Join  `json:"joins,omitzero"`
	Written  []model.Field  `json:"columns,omitzero"`
	Measures []model.Metric `json:"measures,omitzero"`
}

// Before are the steps that end where the table begins.
func (s *Spec) Before() sqlgen.Question {
	own := sqlgen.Question{Source: s.Source, Joins: s.Joins, Columns: s.Written, Measures: s.Measures}
	if s.From == nil {
		return own
	}
	from := *s.From
	from.Steps = append(slices.Clone(from.Steps), own)

	return from
}

// Over is the table for the model that Before ends in.
func (s *Spec) Over() Spec {
	table := *s
	table.From, table.Source, table.Joins, table.Written, table.Measures = nil, nil, nil, nil, nil

	return table
}

type Value struct {
	Metric string `json:"metric"`
	Label  string `json:"label,omitzero"` // instead of the one of the metric
}

// Totals says which ones to show. Nil means nobody chose.
type Totals struct {
	Rows      *bool `json:"rowTotals,omitzero"`
	Columns   *bool `json:"colTotals,omitzero"`
	Grand     *bool `json:"grandTotal,omitzero"`
	Subtotals *bool `json:"rowSubtotals,omitzero"`
}

// Plan is the query and what each of its columns is for.
type Plan struct {
	Query *sqlgen.Query
	// Question is what the query answers, and Weights the metrics it has besides the ones
	// of the model.
	Question sqlgen.Question
	Weights  []model.Metric
	// The first Rows columns of the result go down the table, the next Columns across it.
	Rows, Columns int
	Measures      []Measure
	Totals        Totals
	// Shown are the columns that the table is made from.
	Shown []sqlgen.Column
	// NoPeriod: something is compared with a period that no filter says.
	NoPeriod bool
	// Asked are the questions for the totals, when some of them cannot be made from the
	// cells, and for the cells themselves when there are calculations. Incomplete: some cannot, and cannot be asked for either.
	Asked      []Group
	Incomplete bool
}

// Group is a question for the totals by the first Rows fields down the table and all, or
// none, of the ones across it.
type Group struct {
	Rows, Columns int
	Question      sqlgen.Question
	// Plan is instead of the question, when there are calculations.
	Plan *calculation.Plan
}

type Measure struct {
	Key   string
	Label string
	Agg   model.Aggregation
	// Value is the column with its cells, or -1 for a calculation.
	Value  int
	Format *model.Format
	// Weights is set for an average, whose totals cannot be made from the averages.
	Weights *Weights
	// Folds: its totals can be made from the cells, with the weights.
	Folds bool
}

// Weights are the columns with the sum and the count an average comes from.
type Weights struct{ Sum, Count int }

// Parse reads the decoded JSON of a pivot: {rows, cols?, values, filters?, options?}.
func Parse(value any) (Spec, error) {
	object, _ := value.(*ordered.Map)
	if object == nil {
		object = &ordered.Map{}
	}

	var spec Spec
	var err error
	if spec.Rows, err = axis(object, "rows", 1, maxRows); err != nil {
		return Spec{}, err
	}
	if spec.Columns, err = axis(object, "cols", 0, maxColumns); err != nil {
		return Spec{}, err
	}
	if spec.Values, err = values(object); err != nil {
		return Spec{}, err
	}
	if spec.Totals, err = totals(object); err != nil {
		return Spec{}, err
	}
	calculations, _ := object.Get("calculations")
	if spec.Calculations, err = sqlgen.ParseCalculations(calculations); err != nil {
		return Spec{}, err
	}
	filters, _ := object.Get("filters")
	if spec.Filters, err = sqlgen.ParseFilters(filters); err != nil {
		return Spec{}, err
	}
	written, err := sqlgen.ParseWritten(object)
	if err != nil {
		return Spec{}, err
	}
	spec.Joins, spec.Written, spec.Measures = written.Joins, written.Columns, written.Measures
	if spec.Source, err = sqlgen.ParseSourceOf(object); err != nil {
		return Spec{}, err
	}
	if from, _ := object.Get("from"); from != nil {
		question, err := sqlgen.ParseQuestion(from)
		if err != nil {
			return Spec{}, err
		}
		if spec.Source != nil {
			return Spec{}, refuse("source", "spec.pivot.source goes in spec.pivot.from when there is one.")
		}
		spec.From = &question
	}

	// The order of the rows is asked by field, so one on both axes would be ambiguous.
	seen := map[string]bool{}
	for _, dimension := range spec.Dimensions() {
		if seen[dimension.Field] {
			return Spec{}, failure.New(failure.InvalidWidget,
				fmt.Sprintf("Field '%s' appears on both pivot axes; each field may be used once.", dimension.Field),
				failure.Details("field", dimension.Field))
		}
		seen[dimension.Field] = true
	}

	return spec, nil
}

// Dimensions are the rows, then the columns.
func (s *Spec) Dimensions() []sqlgen.Dimension {
	return append(append([]sqlgen.Dimension{}, s.Rows...), s.Columns...)
}

func axis(object *ordered.Map, key string, fewest, most int) ([]sqlgen.Dimension, error) {
	items, err := list(object, key, "dimensions", fewest, most)
	if err != nil {
		return nil, err
	}
	var dimensions []sqlgen.Dimension
	for i, item := range items {
		dimension, ok := sqlgen.ParseDimension(item)
		if !ok || dimension.Field == "" {
			return nil, refuse(fmt.Sprintf("%s.%d", key, i), "spec.pivot.%s[%d] must be a field name or {field, bucket?}.", key, i)
		}
		dimensions = append(dimensions, dimension)
	}

	return dimensions, nil
}

func values(object *ordered.Map) ([]Value, error) {
	items, err := list(object, "values", "{metric} entries", 1, maxValues)
	if err != nil {
		return nil, err
	}
	var out []Value
	seen := map[string]bool{}
	for i, item := range items {
		var value Value
		if entry, ok := item.(*ordered.Map); ok {
			metric, _ := entry.Get("metric")
			value.Metric, _ = metric.(string)
			if label, _ := entry.Get("label"); label != nil {
				if value.Label, ok = label.(string); !ok {
					return nil, refuse(fmt.Sprintf("values.%d.label", i), "spec.pivot.values[%d].label must be a string.", i)
				}
			}
		} else {
			value.Metric, _ = item.(string)
		}
		if value.Metric == "" {
			return nil, refuse(fmt.Sprintf("values.%d", i), "spec.pivot.values[%d] must be a metric name or {metric}.", i)
		}
		if seen[value.Metric] {
			return nil, failure.New(failure.InvalidWidget,
				fmt.Sprintf("Duplicate pivot value metric '%s' (measure keys must be unique).", value.Metric),
				failure.Details("metric", value.Metric))
		}
		seen[value.Metric] = true
		out = append(out, value)
	}

	return out, nil
}

func totals(object *ordered.Map) (Totals, error) {
	var out Totals
	options, _ := object.Get("options")
	if items, ok := options.([]any); options == nil || ok && len(items) == 0 {
		return out, nil
	}
	chosen, ok := options.(*ordered.Map)
	if !ok {
		return out, refuse("options", "spec.pivot.options must be an object of booleans.")
	}
	for key, value := range chosen.All() {
		var target **bool
		switch key {
		case "rowTotals":
			target = &out.Rows
		case "colTotals":
			target = &out.Columns
		case "grandTotal":
			target = &out.Grand
		case "rowSubtotals":
			target = &out.Subtotals
		default:
			return out, refuse("options."+key,
				"Unknown pivot option \"%s\" (use: rowTotals, colTotals, grandTotal, rowSubtotals).", key)
		}
		on, ok := value.(bool)
		if !ok {
			return out, refuse("options."+key, "spec.pivot.options.%s must be a boolean.", key)
		}
		*target = &on
	}

	return out, nil
}

func list(object *ordered.Map, key, of string, fewest, most int) ([]any, error) {
	value, _ := object.Get(key)
	items, ok := value.([]any)
	if value != nil && !ok {
		return nil, refuse(key, "spec.pivot.%s must be a list of %s.", key, of)
	}
	if len(items) < fewest || len(items) > most {
		return nil, failure.New(failure.InvalidWidget,
			fmt.Sprintf("spec.pivot.%s must have between %d and %d entries.", key, fewest, most),
			failure.Details("field", "pivot."+key, "count", len(items), "max", most))
	}

	return items, nil
}

func refuse(field, message string, args ...any) error {
	return failure.New(failure.InvalidWidget, fmt.Sprintf(message, args...), failure.Details("field", "pivot."+field))
}

// New plans the query for one database.
func New(m *sqlgen.Model, spec Spec, engine string, options sqlgen.Options) (*Plan, error) {
	dimensions := spec.Dimensions()
	plan := &Plan{Rows: len(spec.Rows), Columns: len(spec.Columns), Totals: spec.Totals}
	question := &plan.Question
	question.Dimensions, question.Filters = dimensions, spec.Filters
	for _, dimension := range dimensions {
		question.OrderBy = append(question.OrderBy, sqlgen.Order{Ref: dimension.Field})
	}

	for i, value := range spec.Values {
		metric := m.Metric(value.Metric)
		if metric == nil {
			return nil, m.UnknownMetric(value.Metric)
		}
		question.Metrics = append(question.Metrics, value.Metric)
		measure := Measure{
			Key: value.Metric, Label: metric.Label, Agg: metric.Agg,
			Value: len(dimensions) + i,
		}
		if value.Label != "" {
			measure.Label = value.Label
		}
		if metric.Agg == model.Avg {
			at := len(dimensions) + len(spec.Values) + len(plan.Weights)
			measure.Weights = &Weights{Sum: at, Count: at + 1}
			// The same field and filter, so that they count the same rows.
			sum, count := *metric, *metric
			sum.Name, sum.Label, sum.Agg = free(m, "sum", i), metric.Label+" (sum)", model.Sum
			count.Name, count.Label, count.Agg = free(m, "count", i), metric.Label+" (count)", model.Count
			plan.Weights = append(plan.Weights, sum, count)
		}
		plan.Measures = append(plan.Measures, measure)
	}
	for _, metric := range plan.Weights {
		question.Metrics = append(question.Metrics, metric.Name)
	}

	weighted, err := m.With(plan.Weights...)
	if err != nil {
		return nil, err
	}
	if plan.Query, err = sqlgen.Build(weighted, *question, engine, options); err != nil {
		return nil, err
	}
	plan.Shown = plan.Query.Columns[:len(dimensions)+len(spec.Values)]
	for i := range plan.Measures {
		plan.Measures[i].Format = plan.Query.Columns[plan.Measures[i].Value].Format
	}
	cells, err := plan.calculate(m, spec, engine, options)
	if err != nil {
		return nil, err
	}

	return plan, plan.totals(m, spec, cells, options)
}

// calculate adds the measures that are calculations, and gives the question for the cells.
func (p *Plan) calculate(m *sqlgen.Model, spec Spec, engine string, options sqlgen.Options) (sqlgen.Question, error) {
	cells := sqlgen.Question{Dimensions: spec.Dimensions(), Filters: spec.Filters, Calculations: spec.Calculations}
	for _, value := range spec.Values {
		cells.Metrics = append(cells.Metrics, value.Metric)
	}
	if len(spec.Calculations) == 0 {
		return cells, nil
	}
	calculated, err := calculation.New(m, cells, options)
	if err != nil {
		return cells, err
	}
	query, err := sqlgen.Build(m, calculated.Questions[0], engine, options)
	if err != nil {
		return cells, err
	}
	columns := calculated.Columns(query.Columns)
	p.Shown = columns
	for _, column := range columns[len(columns)-len(spec.Calculations):] {
		p.Measures = append(p.Measures, Measure{Key: column.Ref, Label: column.Label, Value: -1, Format: column.Format})
	}
	p.Asked, p.NoPeriod = []Group{{Rows: p.Rows, Columns: p.Columns, Plan: calculated}}, calculated.NoPeriod

	return cells, nil
}

// Shows tells whether the table has a kind of total, which all of them have but the
// subtotals when nobody chose.
func Shows(chosen *bool) bool { return chosen == nil || *chosen }

// totals finds the ones that have to be asked for: the ticket of two groups is not made
// from their tickets, nor their different customers from two counts.
func (p *Plan) totals(m *sqlgen.Model, spec Spec, cells sqlgen.Question, options sqlgen.Options) error {
	folds := true
	for i := range p.Measures {
		measure := &p.Measures[i]
		switch measure.Agg {
		case model.Sum, model.Avg, model.Count, model.Min, model.Max:
			measure.Folds = !p.Query.Overlaps
		}
		folds = folds && measure.Folds
	}
	if folds {
		return nil
	}

	var groups []Group
	add := func(rows, columns int) {
		// The cells themselves are there already.
		if (rows != p.Rows || columns != p.Columns) &&
			!slices.ContainsFunc(groups, func(g Group) bool { return g.Rows == rows && g.Columns == columns }) {
			groups = append(groups, Group{Rows: rows, Columns: columns})
		}
	}
	if Shows(p.Totals.Rows) {
		add(p.Rows, 0)
	}
	if Shows(p.Totals.Columns) {
		add(0, p.Columns)
	}
	if Shows(p.Totals.Grand) {
		add(0, 0)
	}
	if p.Totals.Subtotals != nil && *p.Totals.Subtotals {
		for depth := 1; depth < p.Rows; depth++ {
			add(depth, p.Columns)
			add(depth, 0)
		}
	}
	// A condition on a metric chooses cells, and would choose totals instead.
	if slices.ContainsFunc(spec.Filters, func(f model.Filter) bool { return m.Metric(f.Field) != nil }) {
		p.Incomplete = len(groups) > 0

		return nil
	}
	for _, group := range groups {
		dimensions := append(slices.Clone(spec.Rows[:group.Rows]), spec.Columns[:group.Columns]...)
		if len(spec.Calculations) > 0 {
			var err error
			if group.Plan, err = calculation.Totals(m, cells, dimensions, options); err != nil {
				return err
			}
		} else {
			group.Question = cells
			group.Question.Dimensions = dimensions
		}
		p.Asked = append(p.Asked, group)
	}

	return nil
}

// free is a metric name the model does not use.
func free(m *sqlgen.Model, agg string, i int) string {
	name := fmt.Sprintf("__pivot_%s_%d", agg, i)
	for m.Metric(name) != nil || m.Field(name) != nil {
		name += "_"
	}

	return name
}
