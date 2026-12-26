// Package sqlgen turns a semantic model and a question into one SELECT for the database
// the data is in.
//
// Names in a question are only looked up in the model, never written. What is written is
// text of ours, identifiers in the quotes of the database, and ? marks: a value of a user
// always travels apart from the text.
package sqlgen

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/model"
)

// baseAlias names the SELECT of a model that has one instead of tables.
const baseAlias = "__md_base"

// Model is a definition ready to answer questions. It does not change, so requests can
// share it.
type Model struct {
	definition model.Definition
	tables     map[string]*model.Table
	fields     map[string]*model.Field
	nodes      map[string]expr.Node // of calculated fields
	metrics    map[string]*model.Metric
	formulas   map[string]expr.Node // of the metrics that are made of others
	segments   map[string]*model.Segment
	primary    string
	parents    map[string]edge // the join that brings each table but the primary
	order      []string        // tables but the primary, each after its parent
	veiled     []string        // names that are hidden from who asks, and in none of the maps
	// veiledSegments are the same of the segments.
	veiledSegments []string
	// step is what it reads in place of a table or a SELECT: the answer to another question.
	step *step
	// entire is a SELECT that is asked as the answer of a step is: with nothing chosen, all of it.
	entire bool
	// declared are the :names of that SELECT, whose values are already chosen.
	declared []model.Param
	// sources are what the joins of a question can name.
	sources map[Source]*Model
	// params are the values for its SELECT, when they are not the ones of the question.
	params map[string]any
	traits traits
}

// traits are what a definition does not say of the fields that come from an answer.
type traits struct {
	// formats are the ones that no field has, as the names of the months.
	formats map[string]*model.Format
	// loose are the numbers that do not add up, as averages do not.
	loose map[string]bool
	// repeated are the values that come in several rows of what is joined.
	repeated map[string]bool
	// local are the moments that are already on the clocks of the organization, as the hours
	// of a group are.
	local map[string]bool
	// numbers are the fields that are amounts, and not groups.
	numbers []string
}

func (t traits) clone() traits {
	out := traits{map[string]*model.Format{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, slices.Clone(t.numbers)}
	maps.Copy(out.formats, t.formats)
	maps.Copy(out.loose, t.loose)
	maps.Copy(out.repeated, t.repeated)
	maps.Copy(out.local, t.local)

	return out
}

// edge is a join seen from the table nearer to the primary one.
type edge struct {
	parent string
	join   *model.Join
	// many: one row of the parent can meet several rows. declared: the model says so.
	many, declared bool
	// answer is what is there in place of a table, for a join of a question.
	answer *answer
}

// Prepare checks a definition and finds the way to each of its tables.
func Prepare(definition model.Definition) (*Model, error) {
	checked, err := model.Check(definition)
	if err != nil {
		return nil, err
	}
	m := &Model{
		definition: checked.Definition,
		tables:     checked.Tables,
		fields:     checked.Fields,
		nodes:      checked.Expressions,
		metrics:    checked.Metrics,
		formulas:   checked.Calculations,
		segments:   checked.Segments,
		primary:    definition.Primary,
		parents:    map[string]edge{},
	}
	if definition.IsSQL() {
		m.primary = baseAlias
	}
	for name, metric := range m.metrics {
		if slices.ContainsFunc(metric.Filter, func(f model.Filter) bool { return f.Segment != "" }) {
			written := *metric
			written.Filter = m.Conditions(metric.Filter)
			m.metrics[name] = &written
		}
	}
	m.walkJoins()

	return m, nil
}

// Parse reads the decoded JSON of a model somebody saves.
func Parse(value any, engine string) (*Model, error) {
	definition, err := model.Parse(value)
	if err != nil {
		return nil, err
	}

	return Accept(definition, engine)
}

// Accept prepares a model somebody saves. Each field and each metric is written once for
// the database it is for, so a model that is accepted can be used. When the engine is not
// known, and empty, a SELECT has to be harmless in all of them.
func Accept(definition model.Definition, engine string) (*Model, error) {
	m, err := Prepare(definition)
	if err != nil {
		return nil, err
	}

	for i, param := range definition.Params {
		if problem := CheckParam(param, param.Default); problem != "" {
			return nil, failure.New(failure.Invalid,
				fmt.Sprintf("params[%d].default %s.", i, problem), failure.Details("param", param.Name))
		}
	}
	over, options := *m, Options{Rows: EveryRow, Now: time.Unix(0, 0)} // nothing is run
	if definition.IsSQL() {
		if err := definition.CheckSQL(engine); err != nil {
			return nil, err
		}
		over.definition.SQL, over.definition.Params = "select 1", nil // checked above, once
	}
	if engine == "" {
		engine = SQLite // for the names and types, which are the same in all of them
	}
	for _, field := range definition.Fields {
		question := Question{Dimensions: []Dimension{{Field: field.Name}}}
		if _, err := Build(&over, question, engine, options); err != nil {
			return nil, err
		}
	}
	for _, segment := range definition.Segments {
		question := Question{Dimensions: []Dimension{{Field: definition.Fields[0].Name}}, Filters: segment.Filter}
		if _, err := Build(&over, question, engine, options); err != nil {
			return nil, of("Segment", "segment", segment.Name, err)
		}
	}
	for _, metric := range definition.Metrics {
		if _, err := Build(&over, Question{Metrics: []string{metric.Name}}, engine, options); err != nil {
			return nil, of("Metric", "metric", metric.Name, err)
		}
	}

	return m, nil
}

// of says which part of a model an error is about.
func of(what, key, name string, err error) error {
	if refused, ok := err.(*failure.Error); ok {
		refused.Message = fmt.Sprintf("%s '%s': %s", what, name, refused.Message)
		refused.Details.Set(key, name)
	}

	return err
}

// Definition is the normal form of the model, the one to store.
func (m *Model) Definition() model.Definition { return m.definition }

// walkJoins goes out from the primary table, nearest tables first.
func (m *Model) walkJoins() {
	for queue := []string{m.primary}; len(queue) > 0; queue = queue[1:] {
		for i := range m.definition.Joins {
			join := &m.definition.Joins[i]
			next := join.Right
			if next == queue[0] {
				next = join.Left
			} else if join.Left != queue[0] {
				continue
			}
			if _, seen := m.parents[next]; seen || next == m.primary {
				continue
			}
			// The cardinality says nothing about the way back, where many is the safe guess:
			// it costs a subquery, never a wrong number.
			declared := next == join.Right && join.Cardinality != ""
			m.parents[next] = edge{parent: queue[0], join: join, many: !declared || join.Cardinality != model.One, declared: declared}
			m.order = append(m.order, next)
			queue = append(queue, next)
		}
	}
}

// With is the model with more metrics.
func (m *Model) With(metrics ...model.Metric) (*Model, error) { return m.with(nil, metrics) }

func (m *Model) with(fields []model.Field, metrics []model.Metric) (*Model, error) {
	definition := m.definition
	definition.Fields = append(slices.Clone(definition.Fields), fields...)
	definition.Metrics = append(slices.Clone(definition.Metrics), metrics...)
	// A definition knows nothing of what a question joins, so its fields pass for the ones of
	// the first table while the rules are checked.
	joined := map[int]string{}
	for i := range definition.Fields {
		if field := &definition.Fields[i]; m.isAnswer(field.Table) {
			joined[i], field.Table = field.Table, definition.Primary
		}
	}
	more, err := Prepare(definition)
	if err != nil {
		return nil, err
	}
	for i, table := range joined {
		more.definition.Fields[i].Table = table
	}
	for _, table := range m.order {
		if m.isAnswer(table) {
			more.parents[table], more.order = m.parents[table], append(more.order, table)
		}
	}
	more.veiled, more.veiledSegments, more.step, more.entire, more.declared = m.veiled, m.veiledSegments, m.step, m.entire, m.declared
	more.sources, more.params, more.traits = m.sources, m.params, m.traits

	return more, nil
}

// PrepareRows is Prepare for the rows of a SELECT that somebody saved, which a question reads as
// the answer to another one. The values of its :names come with Filled.
func PrepareRows(definition model.Definition, declared []model.Param) (*Model, error) {
	m, err := Prepare(definition)
	if err != nil {
		return nil, err
	}
	m.entire, m.declared, m.traits = true, declared, traits{}.clone()
	for _, field := range definition.Fields {
		if field.Type == model.Number {
			m.traits.numbers = append(m.traits.numbers, field.Name)
		}
	}

	return m, nil
}

// Conditions are the filters with the conditions of each segment in its place. An unknown
// one stays, for Build to refuse it.
func (m *Model) Conditions(filters []model.Filter) []model.Filter {
	if !slices.ContainsFunc(filters, func(f model.Filter) bool { return f.Segment != "" }) {
		return filters
	}
	var written []model.Filter
	for _, filter := range filters {
		if segment := m.segments[filter.Segment]; segment != nil {
			written = append(written, segment.Filter...)
		} else {
			written = append(written, filter)
		}
	}

	return written
}

// Field and Metric are nil when the model has none of that name.
func (m *Model) Field(name string) *model.Field   { return m.fields[name] }
func (m *Model) Metric(name string) *model.Metric { return m.metrics[name] }

// Uses are the metrics in the expression of a metric, none for one that has no expression.
func (m *Model) Uses(name string) []string {
	if node := m.formulas[name]; node != nil {
		return expr.Fields(node)
	}

	return nil
}

// Moves tells whether some field depends on the day it is.
func (m *Model) Moves() bool {
	var reads func(expr.Node) bool
	reads = func(node expr.Node) bool {
		call, _ := node.(*expr.Call)

		return call != nil && call.Name == "today" || slices.ContainsFunc(expr.Children(node), reads)
	}
	for _, node := range m.nodes {
		if reads(node) {
			return true
		}
	}

	return false
}

// Parts are the metrics without an expression that a metric is made of, each once. One that
// has none is made of itself.
func (m *Model) Parts(name string) []*model.Metric {
	var parts []*model.Metric
	seen := map[string]bool{}
	var walk func(string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		if m.formulas[name] == nil {
			parts = append(parts, m.metrics[name])
		}
		for _, used := range m.Uses(name) {
			walk(used)
		}
	}
	walk(name)

	return parts
}

// Terms gives the metrics that a metric is a sum of, each with what it is multiplied by, as
// 1 and -1 for "revenue - cost". It is not ok when the metric of two periods is not the sum
// of the ones of each.
func (m *Model) Terms(name string) (terms map[string]float64, ok bool) {
	terms = map[string]float64{}
	var add func(expr.Node, float64) bool
	add = func(node expr.Node, times float64) bool {
		switch node := node.(type) {
		case *expr.Field:
			if formula := m.formulas[node.Name]; formula != nil {
				return add(formula, times)
			}
			terms[node.Name] += times

			return m.metrics[node.Name].Adds()
		case *expr.Unary:
			return add(node.Operand, -times)
		case *expr.Binary:
			left, isLeft := constant(node.Left)
			right, isRight := constant(node.Right)
			switch {
			case node.Op == "+":
				return add(node.Left, times) && add(node.Right, times)
			case node.Op == "-":
				return add(node.Left, times) && add(node.Right, -times)
			case node.Op == "*" && isLeft:
				return add(node.Right, times*left)
			case node.Op == "*" && isRight:
				return add(node.Left, times*right)
			case node.Op == "/" && isRight && right != 0:
				return add(node.Left, times/right)
			}
		}

		return false
	}

	return terms, add(&expr.Field{Name: name}, 1)
}

func constant(node expr.Node) (float64, bool) {
	if number, ok := node.(*expr.Number); ok {
		switch value := number.Value.(type) {
		case int64:
			return float64(value), true
		case float64:
			return value, true
		}
	}

	return 0, false
}

// UnknownMetric is the error for a name that is not of a metric.
func (m *Model) UnknownMetric(name string) error {
	if slices.Contains(m.veiled, name) {
		return ErrHidden
	}
	if m.fields[name] != nil {
		return failure.New(failure.UnknownField,
			fmt.Sprintf("'%s' is a field; use it as a dimension or define a metric over it.", name),
			failure.Details("metric", name))
	}

	return failure.New(failure.UnknownField, fmt.Sprintf("Unknown metric '%s'.", name), failure.Details(
		"metric", name, "suggestion", model.Suggest(name, append(m.metricNames(), m.fieldNames()...))))
}

func (m *Model) fieldNames() []string {
	names := make([]string, len(m.definition.Fields))
	for i, field := range m.definition.Fields {
		names[i] = field.Name
	}

	return names
}

func (m *Model) metricNames() []string {
	names := make([]string, len(m.definition.Metrics))
	for i, metric := range m.definition.Metrics {
		names[i] = metric.Name
	}

	return names
}

// leadsTo tells whether a table is on the way from the primary one to another, or is it.
func (m *Model) leadsTo(table, other string) bool {
	if other == table || other == m.primary {
		return other == table
	}

	return slices.ContainsFunc(m.parentsOf(other), func(parent string) bool { return m.leadsTo(table, parent) })
}
