package sqlgen

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/model"
)

var aggregates = map[model.Aggregation]string{
	model.Sum: "sum({0})", model.Avg: "avg({0})", model.Min: "min({0})", model.Max: "max({0})",
	model.Count: "count({0})", model.CountDistinct: "count(distinct {0})",
	model.StdDev: "stddev_samp({0})", model.Variance: "var_samp({0})",
}

// between is a percentile {4} of rows in order: the two around the place it falls on, each
// for as much as it is near.
const between = "sum(case when abs({1} - (1 + {4} * ({2} - 1))) < 1 then {0} * (1 - abs({1} - (1 + {4} * ({2} - 1)))) end)"

// measure is a metric of the query, selected or only filtered on.
type measure struct {
	metric   *model.Metric
	function string // that puts the rows together
	// value is what each row adds, and the tables it is read from. A count of all rows has
	// no value and, like a constant, belongs to the rows of the primary table.
	value operand
	// condition leaves rows out of this metric only. It may be empty.
	condition operand
	// window is the column that numbers the copies of a row, when there are any.
	window string
	// overlaps: a row is in more than one group, so the groups do not add up to the total.
	overlaps bool
	// spread puts the rows together where the database has no function for it. {0} is the
	// value of a row, {1} its place in their order, {2} how many there are and {3} their average.
	spread string
}

// level is where the rows are put together: in the groups of a query, or all of them.
type level struct {
	measures []*measure
	byName   map[string]*measure
	visited  map[string]bool
	written  map[string]fragment
	// aggregated writes a measure in the SELECT of the answer.
	aggregated func(*measure) fragment
}

func newLevel() *level {
	return &level{byName: map[string]*measure{}, visited: map[string]bool{}, written: map[string]fragment{}}
}

// gather finds the measures that a metric is made of, and the tables they need.
func (w *writer) gather(name string, at *level, used *operand) error {
	if at.visited[name] {
		return nil
	}
	at.visited[name] = true
	if node := w.model.formulas[name]; node != nil {
		groups, totals := expr.Metrics(node)
		for _, part := range groups {
			if err := w.gather(part, at, used); err != nil {
				return err
			}
		}
		for _, part := range totals {
			if err := w.gather(part, w.all, used); err != nil {
				return err
			}
		}

		return nil
	}

	measure, err := w.measure(w.model.metrics[name])
	if err != nil {
		return err
	}
	at.byName[name], at.measures = measure, append(at.measures, measure)
	used.reads(measure.value.tables...)
	used.reads(measure.condition.tables...)

	return nil
}

func (w *writer) figures(at *level) names {
	return names{cmp.Or(w.ratio, w.divide), w.float, func(name string) (fragment, error) { return w.figure(name, at) }}
}

// figure writes the value of a metric.
func (w *writer) figure(name string, at *level) (fragment, error) {
	if measure := at.byName[name]; measure != nil {
		return at.aggregated(measure), nil
	}
	if done, ok := at.written[name]; ok {
		return done, nil
	}
	out, err := w.expression(w.model.formulas[name], w.figures(at))
	if errors.Is(err, errTooLarge) {
		err = failure.New(failure.InvalidExpression,
			fmt.Sprintf("Metric '%s' is too large once the metrics it uses are written out.", name), failure.Details("metric", name))
	}
	at.written[name] = out

	return out, err
}

func (w *writer) measure(metric *model.Metric) (*measure, error) {
	m := &measure{metric: metric, function: w.function(metric.Agg), spread: w.spreads[metric.Agg]}
	if metric.Agg == model.Median || metric.Agg == model.Percentile {
		part := strconv.FormatFloat(cmp.Or(metric.Percentile, 50)/100, 'f', -1, 64)
		if m.function = strings.ReplaceAll(w.quantile, "{1}", part); w.quantile == "" {
			m.spread = strings.ReplaceAll(between, "{4}", part)
		}
	}
	var conditions []fragment
	for _, filter := range metric.Filter {
		condition, err := w.where(filter)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, condition.fragment)
		m.condition.reads(condition.tables...)
	}
	m.condition.fragment = joinAll(conditions, " and ")

	if metric.Field != model.AllRows {
		var err error
		if m.value, err = w.field(metric.Field); err != nil {
			return nil, err
		}
	}
	if len(m.value.tables) == 0 {
		m.value.reads(w.model.primary)
	}
	// What only the other side of a join has is no row of the model.
	if metric.Field == model.AllRows && w.model.missing() != "" {
		w.numbers[w.model.primary] = true
		m.value.fragment = format("case when {0} is not null then 1 end", raw(w.quote(w.model.primary, rowMark)))
	}

	return m, nil
}

// row is what a row adds, null when the condition leaves it out.
func (m *measure) row() fragment {
	value := m.value.fragment
	if value.sql == "" {
		value = raw("1")
	}
	if m.condition.sql == "" {
		return value
	}

	return format("case when {0} then {1} end", m.condition.fragment, value)
}

func (m *measure) aggregate(argument fragment) fragment {
	return format(m.function, argument)
}

// direct is the metric over the joined rows as they are.
func (m *measure) direct() fragment {
	if m.value.sql == "" && m.condition.sql == "" {
		return m.aggregate(everyRow(m.function))
	}

	return m.aggregate(m.row())
}

// everyRow is what a function takes to count all the rows. Where counting is a sum, there is no asterisk.
func everyRow(function string) fragment {
	if strings.HasPrefix(function, "count") {
		return raw("*")
	}

	return raw("1")
}

// plan is the part of the join tree that a query needs.
type plan struct {
	joined []string // tables after the primary one
	many   []string // those of them that can repeat the rows before
}

func (m *Model) plan(tables []string) plan {
	needed := map[string]bool{}
	var need func(table string)
	need = func(table string) {
		if table == m.primary || needed[table] {
			return
		}
		needed[table] = true
		for _, parent := range m.parentsOf(table) {
			need(parent)
		}
	}
	for _, table := range tables {
		need(table)
	}
	// A join that chooses rows does it even when nobody asks for its fields.
	for _, table := range m.order {
		if m.isAnswer(table) && m.parents[table].join.Type != model.LeftJoin {
			need(table)
		}
	}

	var p plan
	for _, table := range m.order {
		if !needed[table] {
			continue
		}
		p.joined = append(p.joined, table)
		if m.parents[table].many {
			p.many = append(p.many, table)
		}
	}

	return p
}

// copies are the tables that repeat what a metric reads. An order joined to its items
// appears once for each, so a sum of orders.total would count it as many times. The same
// does not happen to items.quantity * orders.rate, which has one value for each item.
func (m *Model) copies(p plan, read []string) []string {
	var copies []string
	for _, table := range p.many {
		if !slices.ContainsFunc(read, func(other string) bool { return m.leadsTo(table, other) }) {
			copies = append(copies, table)
		}
	}
	// A customer that a join brings is there once for each of their orders.
	if len(read) > 0 && !slices.ContainsFunc(read, func(table string) bool { return !m.isAnswer(table) }) {
		copies = append(copies, m.primary)
	}

	return copies
}

// windows number the copies of the rows that metrics read, for each metric to count only
// the first. dims are the groups of the query, read from the tables by: an order belongs
// once to each of them.
type windows struct {
	columns      []fragment
	deduplicated []string
	// inflated: a metric counts copies, because the model does not say what identifies a
	// row and nobody declared the join that repeats it.
	inflated bool
}

func (w *writer) windows(p plan, dims []fragment, by []string, measures []*measure) (windows, error) {
	var out windows
	names := map[string]string{}
	if w.windowsByAlias {
		dims = slices.Clone(dims)
		for i, dim := range dims {
			if len(dim.args) > 0 {
				dims[i] = raw(w.quote(fmt.Sprintf("d%d", i)))
			}
		}
	}
	for i, measure := range measures {
		switch measure.metric.Agg {
		case model.Min, model.Max, model.CountDistinct:
			continue // the same whatever the number of copies
		}
		copies := w.model.copies(p, measure.value.tables)
		if copies == nil {
			continue
		}

		tables := slices.Sorted(slices.Values(measure.value.tables))
		partition := slices.Clone(dims)
		keyed := true
		for _, table := range tables {
			key := w.key(table, copies)
			if key == nil {
				if err := w.missingKey(table, copies); err != nil {
					return windows{}, err
				}
				keyed = false
			}
			partition = append(partition, key...)
		}
		if !keyed {
			out.inflated = true

			continue
		}
		measure.overlaps = slices.ContainsFunc(copies, func(copy string) bool {
			return slices.ContainsFunc(by, func(table string) bool {
				return !slices.Contains(measure.value.tables, table) && w.model.leadsTo(copy, table)
			})
		})

		// When the condition differs among the copies, as "orders with item X" does, the
		// copies it accepts are numbered apart, or the first could be one it leaves out.
		if both := slices.Concat(measure.value.tables, measure.condition.tables); len(w.model.copies(p, both)) < len(copies) {
			accepted := format("case when {0} then 1 else 0 end", measure.condition.fragment)
			if w.windowsByAlias {
				accepted = raw(w.quote(fmt.Sprintf("e%d", i)) + " is not null")
			}
			if w.name == Druid {
				// It does not sort again for a window by the first columns of the one before, and gets it wrong.
				partition = append([]fragment{accepted}, partition...)
			} else {
				partition = append(partition, accepted)
			}
		}

		window := format("row_number() over (partition by {0}{1})", joinAll(partition, ", "), raw(w.windowOrder))
		identity := fmt.Sprintf("%s %q", window.sql, window.args)
		if names[identity] == "" {
			names[identity] = fmt.Sprintf("%s%d", rowNumberPrefix, len(names))
			out.columns = append(out.columns, format("{0} as {1}", window, raw(w.quote(names[identity]))))
		}
		measure.window = names[identity]
		for _, table := range tables {
			if name := w.model.called(table); !slices.Contains(out.deduplicated, name) {
				out.deduplicated = append(out.deduplicated, name)
			}
		}
	}

	return out, nil
}

// missingKey refuses a wrong number when the model does say that the rows are repeated.
func (w *writer) missingKey(table string, copies []string) error {
	declared := slices.DeleteFunc(slices.Clone(copies), func(copy string) bool { return !w.model.parents[copy].declared })
	if len(declared) == 0 {
		return nil
	}
	by := make([]any, len(declared))
	for i, name := range declared {
		by[i] = name
	}

	return failure.New(failure.FanoutKeyMissing, fmt.Sprintf(
		"Table alias '%[1]s' needs a key to be aggregated safely: the join to '%[2]s' repeats its rows. "+
			"Declare tables[].key on '%[1]s' (the column, or columns, that uniquely identify one of its rows).",
		table, strings.Join(declared, "', '")),
		failure.Details("alias", table, "table", w.model.tables[table].Name, "fannedBy", by))
}
