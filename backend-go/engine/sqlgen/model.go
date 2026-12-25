// Package sqlgen turns a semantic model and a question into one SELECT for the database
// the data is in.
//
// Names in a question are only looked up in the model, never written. What is written is
// text of ours, identifiers in the quotes of the database, and ? marks: a value of a user
// always travels apart from the text.
package sqlgen

import (
	"fmt"
	"slices"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/model"
)

// baseAlias names the SELECT of a model that has one instead of tables.
const baseAlias = "__md_base"

// maxReferences is how many calculated fields may refer to one another in a chain.
const maxReferences = 5

// Model is a definition ready to answer questions. It does not change, so requests can
// share it.
type Model struct {
	definition model.Definition
	tables     map[string]*model.Table
	fields     map[string]*model.Field
	nodes      map[string]expr.Node // of calculated fields
	metrics    map[string]*model.Metric
	primary    string
	parents    map[string]edge // the join that brings each table but the primary
	order      []string        // tables but the primary, each after its parent
}

// edge is a join seen from the table nearer to the primary one.
type edge struct {
	parent string
	join   *model.Join
	// many: one row of the parent can meet several rows. declared: the model says so.
	many, declared bool
}

// Prepare reads the expressions of a definition and the tree of its joins. A definition
// is refused here if a query over it could not be written.
func Prepare(definition model.Definition) (*Model, error) {
	m := &Model{
		definition: definition,
		tables:     map[string]*model.Table{},
		fields:     map[string]*model.Field{},
		nodes:      map[string]expr.Node{},
		metrics:    map[string]*model.Metric{},
		primary:    definition.Primary,
		parents:    map[string]edge{},
	}
	if definition.IsSQL() {
		m.primary = baseAlias
	} else if err := m.addTables(); err != nil {
		return nil, err
	}

	for i := range definition.Fields {
		if err := m.addField(&definition.Fields[i]); err != nil {
			return nil, err
		}
	}
	for i := range definition.Metrics {
		if err := m.addMetric(&definition.Metrics[i]); err != nil {
			return nil, err
		}
	}

	return m, nil
}

func (m *Model) addTables() error {
	for i := range m.definition.Tables {
		table := &m.definition.Tables[i]
		names := append([]string{table.Alias, table.Name}, table.Key...)
		if table.Schema != "" {
			names = append(names, table.Schema)
		}
		if err := identifiers(names...); err != nil {
			return err
		}
		if m.tables[table.Alias] != nil {
			return invalid("table alias '%s' is repeated", table.Alias)
		}
		m.tables[table.Alias] = table
	}
	if m.tables[m.primary] == nil {
		return invalid("primary table '%s' does not exist", m.primary)
	}

	for _, join := range m.definition.Joins {
		if m.tables[join.Left] == nil || m.tables[join.Right] == nil {
			return invalid("the join of '%s' and '%s' needs two tables of the model", join.Left, join.Right)
		}
		if join.Type != model.LeftJoin && join.Type != model.InnerJoin {
			return invalid("unknown join type '%s'", join.Type)
		}
		if len(join.On) == 0 {
			return invalid("the join of '%s' and '%s' has no columns", join.Left, join.Right)
		}
		for _, pair := range join.On {
			if err := identifiers(pair.Left, pair.Right); err != nil {
				return err
			}
		}
	}
	m.walkJoins()
	if len(m.order) != len(m.tables)-1 || len(m.definition.Joins) != len(m.tables)-1 {
		return invalid("the joins must connect every table to '%s' in exactly one way", m.primary)
	}

	return nil
}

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
			m.parents[next] = edge{queue[0], join, !declared || join.Cardinality != model.One, declared}
			m.order = append(m.order, next)
			queue = append(queue, next)
		}
	}
}

func (m *Model) addField(field *model.Field) error {
	if err := identifiers(field.Name); err != nil {
		return err
	}
	if m.fields[field.Name] != nil {
		return invalid("field '%s' is repeated", field.Name)
	}
	switch field.Type {
	case model.String, model.Number, model.Date, model.Datetime, model.Boolean:
	default:
		return invalid("field '%s' has the unknown type '%s'", field.Name, field.Type)
	}
	m.fields[field.Name] = field

	if field.Expression != "" {
		node, err := expr.Parse(field.Expression)
		m.nodes[field.Name] = node

		return err
	}
	if !m.definition.IsSQL() && m.tables[field.Table] == nil {
		return invalid("field '%s' is of the unknown table '%s'", field.Name, field.Table)
	}

	return identifiers(field.Column)
}

func (m *Model) addMetric(metric *model.Metric) error {
	if err := identifiers(metric.Name); err != nil {
		return err
	}
	if m.metrics[metric.Name] != nil || m.fields[metric.Name] != nil {
		return invalid("the name of metric '%s' is repeated", metric.Name)
	}
	if _, ok := aggregates[metric.Agg]; !ok {
		return invalid("metric '%s' has the unknown aggregation '%s'", metric.Name, metric.Agg)
	}
	if metric.Field == model.AllRows {
		if metric.Agg != model.Count {
			return invalid("metric '%s' can only count all rows", metric.Name)
		}
	} else if m.fields[metric.Field] == nil {
		return invalid("metric '%s' is over the unknown field '%s'", metric.Name, metric.Field)
	}
	m.metrics[metric.Name] = metric

	return nil
}

func invalid(message string, args ...any) error {
	return failure.New(failure.Invalid, "The model is not valid: "+fmt.Sprintf(message, args...)+".", nil)
}

func identifiers(names ...string) error {
	for _, name := range names {
		if !model.IsIdentifier(name) {
			return invalid("%q is not a name", name)
		}
	}

	return nil
}

// With is the model with more metrics.
func (m *Model) With(metrics ...model.Metric) (*Model, error) {
	definition := m.definition
	definition.Metrics = append(slices.Clone(definition.Metrics), metrics...)

	return Prepare(definition)
}

// Field and Metric are nil when the model has none of that name.
func (m *Model) Field(name string) *model.Field   { return m.fields[name] }
func (m *Model) Metric(name string) *model.Metric { return m.metrics[name] }

// UnknownMetric is the error for a name that is not of a metric.
func (m *Model) UnknownMetric(name string) error {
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
	for other != table && other != m.primary {
		other = m.parents[other].parent
	}

	return other == table
}
