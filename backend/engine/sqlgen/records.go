package sqlgen

import (
	"fmt"
	"slices"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/model"
)

// records lists the rows that a metric puts together. Each one is there once, whatever the
// joins repeat, and the ones that the metric does not count are not there: a sum of the list
// is the number of the metric.
func (w *writer) records(question Question) (*Query, error) {
	metric := w.model.metrics[question.Records.Metric]
	if metric == nil {
		return nil, w.model.UnknownMetric(question.Records.Metric)
	}
	if metric.Expression != "" {
		return nil, failure.New(failure.Invalid, fmt.Sprintf("Metric '%s' is made of other metrics, so it has no rows of its own.", metric.Name),
			failure.Details("metric", metric.Name))
	}
	counted, err := w.measure(metric)
	if err != nil {
		return nil, err
	}
	var used operand // for its tables
	used.reads(counted.value.tables...)
	used.reads(counted.condition.tables...)
	for _, name := range question.Records.Among {
		used.reads(w.model.tablesOf(name)...)
	}
	wheres, err := w.conditions(question.Filters, &used)
	if err != nil {
		return nil, err
	}
	if counted.condition.sql != "" {
		wheres = append(wheres, counted.condition.fragment)
	}
	if counted.value.sql != "" {
		wheres = append(wheres, format("({0} is not null)", counted.value.fragment))
	}
	needed := w.model.plan(used.tables).joined

	query := &Query{Rows: w.options.Rows}
	var columns []fragment
	for i, dimension := range question.Dimensions {
		out, column, err := w.dimension(dimension)
		if err != nil {
			return nil, err
		}
		column.Key = fmt.Sprintf("d%d", i)
		query.Columns = append(query.Columns, column)
		columns = append(columns, out.fragment)
		used.reads(out.tables...)
	}

	// What an average or a sum counts once is once in the list too, also for a metric that
	// does not mind the copies.
	p := w.model.plan(used.tables)
	for _, table := range p.joined {
		if !slices.Contains(needed, table) {
			w.outer = append(w.outer, table) // only to show something of it
		}
	}
	once := *counted
	once.metric, once.condition = &model.Metric{Agg: model.Sum}, operand{}
	windows, err := w.windows(p, nil, nil, []*measure{&once})
	if err != nil {
		return nil, err
	}
	query.Inflated, query.Deduplicated = windows.inflated, windows.deduplicated
	rows, err := w.read(p, query)
	if err != nil {
		return nil, err
	}
	rows.where = wheres
	for i, column := range columns {
		rows.columns = append(rows.columns, w.as(column, "d", i))
	}
	if once.window != "" {
		rows.columns = append(rows.columns, windows.columns...)
		rows = selection{
			from:  format("({0}) as {1}", w.selection(rows), raw(w.quote(derivedAlias))),
			where: []fragment{raw(w.quote(derivedAlias, once.window) + " = 1")},
		}
		for i := range columns {
			rows.columns = append(rows.columns, w.as(raw(w.quote(derivedAlias, fmt.Sprintf("d%d", i))), "d", i))
		}
	}
	var order []sorting
	for _, chosen := range question.OrderBy {
		by, err := w.order(chosen, question)
		if err != nil {
			return nil, err
		}
		order = append(order, by)
	}

	return query, w.end(query, rows, order, question.Limit)
}

// Behind are the fields with one value for each row that a metric puts together: of an order,
// its customer and not its products. There are none for a metric made of others, whose rows
// are not the same ones.
func (m *Model) Behind(name string) []string {
	metric := m.metrics[name]
	if metric == nil || metric.Expression != "" {
		return nil
	}
	read := []string{m.primary}
	if metric.Field != model.AllRows {
		if tables := m.tablesOf(metric.Field); len(tables) > 0 {
			read = tables
		}
	}
	var fields []string
	for _, field := range m.definition.Fields {
		if m.copies(m.plan(append(m.tablesOf(field.Name), read...)), read) == nil {
			fields = append(fields, field.Name)
		}
	}

	return fields
}

// tablesOf are the tables that a field or a metric is read from.
func (m *Model) tablesOf(name string) []string {
	if m.metrics[name] != nil {
		var tables []string
		for _, part := range m.Parts(name) {
			if part.Field != model.AllRows {
				tables = append(tables, m.tablesOf(part.Field)...)
			}
			for _, filter := range m.Conditions(part.Filter) {
				tables = append(tables, m.tablesOf(filter.Field)...)
			}
		}

		return tables
	}
	field := m.fields[name]
	if field == nil {
		return nil
	}
	node := m.nodes[name]
	if node == nil && m.definition.IsSQL() {
		return []string{m.primary}
	}
	if node == nil {
		return []string{field.Table}
	}
	var tables []string
	for _, used := range expr.Fields(node) {
		tables = append(tables, m.tablesOf(used)...)
	}

	return tables
}
