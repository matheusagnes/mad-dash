package sqlgen

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/period"
	"app/engine/sqltext"
	"app/engine/timezone"
)

const (
	derivedAlias    = "__md_fan"
	totalAlias      = "__md_total"
	rowNumberPrefix = "__md_rn_"
)

// Options are what the server decides about a query. None comes from the request.
type Options struct {
	// MaxRows limits the rows. The query asks for one more, to tell that there were more.
	MaxRows int
	// Rows is what the person may read. It is never nil: EveryRow says all of it.
	Rows *RowScope
	// Timezone, when not empty, is where the days of a datetime begin, in groups and in
	// filters. Now is the moment that periods count from, and gives the offset to a
	// MySQL without zone tables.
	Timezone string
	Now      time.Time
	// Week is the day that weeks begin on, in groups, in filters and in formulas.
	Week period.Week
	// Params are the values of the :names in the SQL of a model, checked by ResolveParams.
	Params map[string]any
	// Whole: somebody reads the SQL, so it has no other limit than the one of the question.
	Whole bool
	// Listing, when not nil, reads the answer as a table with more rows than a page.
	Listing *Listing
}

// Query is ready to run: Args are the values of the ? marks, in order.
type Query struct {
	SQL     string
	Args    []any
	Columns []Column
	Limit   int // without the extra row
	// Inflated: a join repeats rows that a metric counts, and the model does not say how
	// to tell them apart. Deduplicated are the tables where it did.
	Inflated     bool
	Deduplicated []string
	// Overlaps: a row is in more than one group for some metric, as an order is in the
	// groups of each of its products, so the groups do not add up to the total.
	Overlaps bool
	// Joined are the tables it reads besides the primary one.
	Joined []Joined
	// Rows is the scope the query was written with.
	Rows *RowScope
}

// Joined is a table in a query. An inner join drops the rows that find nothing in it, and
// one with many rows can repeat the others.
type Joined struct {
	Alias       string
	Inner, Many bool
}

// Column describes one column of the result, in order.
type Column struct {
	Key    string          `json:"key"` // d0, d1... then m0, m1...
	Ref    string          `json:"ref"`
	Label  string          `json:"label"`
	Type   model.FieldType `json:"type"`
	Bucket string          `json:"bucket,omitzero"`
	Format *model.Format   `json:"format,omitzero"`
}

// Build writes the query that answers a question for one database.
func Build(m *Model, question Question, engine string, options Options) (*Query, error) {
	w, err := newWriter(m, engine, options)
	if err != nil {
		return nil, err
	}
	query, rows, order, err := w.answer(question)
	if err != nil {
		return nil, err
	}
	if options.Listing != nil {
		return query, w.list(query, rows, order, question.Limit)
	}
	rows.order = w.sorted(order)
	query.Limit = max(1, options.MaxRows)
	if question.Limit > 0 {
		query.Limit = min(query.Limit, question.Limit)
	}
	rows.limit = query.Limit + 1
	if options.Whole {
		rows.limit = question.Limit
	}
	sql := w.selection(rows)
	query.SQL, query.Args = sql.sql, sql.args

	return query, nil
}

// answer is the SELECT of a question, with neither its order nor its limit.
func (w *writer) answer(question Question) (*Query, selection, []sorting, error) {
	refused := func(err error) (*Query, selection, []sorting, error) { return nil, selection{}, nil, err }
	m := w.model
	if len(question.Calculations) > 0 {
		return refused(errors.New("sqlgen: calculations are not for a query"))
	}
	if question.HasSteps() || question.IsWritten() {
		return refused(errors.New("sqlgen: the steps of the question are still to be taken"))
	}
	if question.Records != nil {
		return w.records(question)
	}
	if len(question.Dimensions) == 0 && len(question.Metrics) == 0 {
		return refused(failure.New(failure.Invalid, "Query must have at least one dimension or metric.", nil))
	}

	query := &Query{Rows: w.options.Rows}
	var used operand // for its tables

	var dims []fragment
	for i, dimension := range question.Dimensions {
		dim, column, err := w.dimension(dimension)
		if err != nil {
			return refused(err)
		}
		column.Key = fmt.Sprintf("d%d", i)
		query.Columns = append(query.Columns, column)
		dims = append(dims, dim.fragment)
		used.reads(dim.tables...)
	}
	by := slices.Clone(used.tables)

	groups := newLevel()
	w.all = groups
	if len(dims) > 0 {
		w.all = newLevel()
	}
	var numbers []fragment
	for _, name := range question.Metrics {
		if question.Every {
			number, err := w.field(name)
			if err != nil {
				return refused(err)
			}
			numbers = append(numbers, number.fragment)
			used.reads(number.tables...)

			continue
		}
		if m.metrics[name] == nil {
			return refused(m.UnknownMetric(name))
		}
		if err := w.gather(name, groups, &used); err != nil {
			return refused(err)
		}
	}

	var wheres []fragment
	var havings []model.Filter
	for _, filter := range m.Conditions(question.Filters) {
		if m.metrics[filter.Field] != nil {
			if question.Every {
				return refused(refuse(filter.Field, "'%s' is a metric, and nothing is put together in this step.", filter.Field))
			}
			if err := w.gather(filter.Field, groups, &used); err != nil {
				return refused(err)
			}
			havings = append(havings, filter)

			continue
		}
		where, err := w.where(filter)
		if err != nil {
			return refused(err)
		}
		wheres = append(wheres, where.fragment)
		used.reads(where.tables...)
	}
	if len(question.Any) > 0 {
		var either []fragment
		for _, filters := range question.Any {
			all, err := w.conditions(filters, &used)
			if err != nil {
				return refused(err)
			}
			either = append(either, format("({0})", joinAll(all, " and ")))
		}
		wheres = append(wheres, format("({0})", joinAll(either, " or ")))
	}

	p := m.plan(used.tables)
	if question.Every {
		rows, err := w.read(p, query)
		if err != nil {
			return refused(err)
		}
		rows.where = wheres
		for i, dim := range dims {
			rows.columns = append(rows.columns, w.as(dim, w.mark+"d", i))
		}
		for i, name := range question.Metrics {
			rows.columns = append(rows.columns, w.as(numbers[i], w.mark+"m", i))
			query.Columns = append(query.Columns, m.number(name, fmt.Sprintf("m%d", i)))
		}
		order, err := w.orders(question)
		if rows.others != nil {
			whole := selection{from: w.aliased(format("({0})", w.rows(rows)), derivedAlias)}
			for _, column := range query.Columns {
				whole.columns = append(whole.columns, raw(w.quote(w.mark+column.Key)))
			}
			rows = whole
		}

		return query, rows, order, err
	}
	rows, columns, err := w.grouped(p, query, wheres, dims, by, groups)
	if err != nil {
		return refused(err)
	}
	if w.all != groups && len(w.all.measures) > 0 {
		total, err := w.total(p, query, wheres)
		if err != nil {
			return refused(err)
		}
		rows.joins = append(rows.joins, total)
	}

	for i, column := range columns {
		rows.columns = append(rows.columns, w.as(column, w.mark+"d", i))
		rows.group = append(rows.group, column)
	}
	for i, name := range question.Metrics {
		figure, err := w.figure(name, groups)
		if err != nil {
			return refused(err)
		}
		rows.columns = append(rows.columns, w.as(figure, w.mark+"m", i))

		metric := m.metrics[name]
		column := Column{
			Key: fmt.Sprintf("m%d", i), Ref: name, Label: metric.Label, Type: model.Number, Format: metric.Format(m.fields[metric.Field]),
		}
		if measure := groups.byName[name]; measure != nil && measure.overlaps {
			if column.Format == nil {
				column.Format = &model.Format{Kind: "number"}
			}
			column.Format.NoSum = true
		}
		query.Columns = append(query.Columns, column)
	}
	for _, filter := range havings {
		figure, err := w.figure(filter.Field, groups)
		if err != nil {
			return refused(err)
		}
		condition, err := w.having(figure, filter)
		if err != nil {
			return refused(err)
		}
		rows.having = append(rows.having, condition)
	}
	order, err := w.orders(question)

	return query, rows, order, err
}

func (w *writer) orders(question Question) ([]sorting, error) {
	var order []sorting
	for _, chosen := range question.OrderBy {
		by, err := w.order(chosen, question)
		if err != nil {
			return nil, err
		}
		order = append(order, by)
	}
	if len(order) == 0 {
		for i, dimension := range question.Dimensions {
			// Nobody reads Friday before Monday, or 20 to 30 before 10 to 20.
			if !dimension.IsValue() {
				order = append(order, sorting{column: fmt.Sprintf("%sd%d", w.mark, i)})
			}
		}
	}

	return order, nil
}

// grouped starts the SELECT that puts the rows of a plan together by some groups. It gives
// the columns with the groups, and the level how to write its measures.
func (w *writer) grouped(p plan, query *Query, wheres, dims []fragment, by []string, at *level) (selection, []fragment, error) {
	windows, err := w.windows(p, dims, by, at.measures)
	if err != nil {
		return selection{}, nil, err
	}
	query.Inflated = query.Inflated || windows.inflated
	for _, measure := range at.measures {
		query.Overlaps = query.Overlaps || measure.overlaps
	}
	for _, table := range windows.deduplicated {
		if !slices.Contains(query.Deduplicated, table) {
			query.Deduplicated = append(query.Deduplicated, table)
		}
	}
	rows, err := w.read(p, query)
	if err != nil {
		return selection{}, nil, err
	}
	rows.where = wheres

	// A database only accepts "group by a || ?" for a selected "a || ?" when it knows both
	// values to be the same, and it does not. Grouping by a column of a subquery works.
	spread := slices.ContainsFunc(at.measures, func(measure *measure) bool { return measure.spread != "" })
	if len(windows.columns) == 0 && !spread && rows.others == nil && !slices.ContainsFunc(dims, func(dim fragment) bool { return len(dim.args) > 0 }) {
		at.aggregated = (*measure).direct

		return rows, dims, nil
	}
	rows, at.aggregated = w.derive(rows, dims, at.measures, windows.columns)
	columns := make([]fragment, len(dims))
	for i := range dims {
		columns[i] = raw(w.quote(derivedAlias, fmt.Sprintf("d%d", i)))
	}
	if spread {
		rows, at.aggregated = w.spread(rows, columns, at.measures)
	}

	return rows, columns, nil
}

// total joins every group to one row with the metrics of all of them, read from the same
// rows. A window over the groups would only add up, and an average or a count of different
// values is not a sum.
func (w *writer) total(p plan, query *Query, wheres []fragment) (fragment, error) {
	rows, _, err := w.grouped(p, query, wheres, nil, nil, w.all)
	if err != nil {
		return fragment{}, err
	}
	at := map[*measure]int{}
	for i, measure := range w.all.measures {
		rows.columns = append(rows.columns, w.as(w.all.aggregated(measure), "t", i))
		at[measure] = i
	}
	w.all.aggregated = func(measure *measure) fragment {
		return raw("max(" + w.quote(totalAlias, fmt.Sprintf("t%d", at[measure])) + ")")
	}

	join := "cross join {0}"
	if w.name == Sybase { // it has none
		join = "inner join {0} on 1 = 1"
	}

	return format(join, w.aliased(format("({0})", w.selection(rows)), totalAlias)), nil
}

// Rows writes the query for the rows behind a model, with one column for each field. A
// datetime comes as the day it falls on in the zone.
func Rows(m *Model, engine string, options Options) (*Query, error) {
	w, err := newWriter(m, engine, options)
	if err != nil {
		return nil, err
	}

	query := &Query{Rows: options.Rows, Limit: max(1, options.MaxRows)}
	var columns []fragment
	var used operand
	for i, field := range m.definition.Fields {
		dimension := Dimension{Field: field.Name}
		if field.Type == model.Datetime {
			dimension.Bucket = "day"
		}
		out, column, err := w.dimension(dimension)
		if err != nil {
			return nil, err
		}
		column.Key = fmt.Sprintf("d%d", i)
		query.Columns = append(query.Columns, column)
		columns = append(columns, w.as(out.fragment, "d", i))
		used.reads(out.tables...)
	}
	rows, err := w.read(m.plan(used.tables), query)
	if err != nil {
		return nil, err
	}
	rows.columns, rows.limit = columns, query.Limit+1
	sql := w.selection(rows)
	query.SQL, query.Args = sql.sql, sql.args

	return query, nil
}

func newWriter(m *Model, engine string, options Options) (*writer, error) {
	d, err := dialectOf(engine)
	if err != nil {
		return nil, err
	}
	if options.Rows == nil {
		return nil, errNoScope
	}
	if options.Timezone != "" && !timezone.Valid(options.Timezone) {
		return nil, fmt.Errorf("sqlgen: unknown time zone %q", options.Timezone)
	}
	if m.definition.IsSQL() && m.step == nil && !options.Rows.every {
		return nil, forbidden("A table row scope requires a table-based model.", "row_scope_sql_base")
	}

	return &writer{options: options, dialect: d, model: m, resolved: map[string]operand{}, numbers: map[string]bool{}, used: map[string]map[string]bool{}}, nil
}

// read starts a SELECT with the tables of a plan, and notes them in the query.
func (w *writer) read(p plan, query *Query) (selection, error) {
	var rows selection
	var err error
	query.Joined = nil
	missing := w.model.missing()
	if missing != "" {
		w.numbers[w.model.primary] = true // it tells the rows that are only on the other side
	}
	on := map[string]fragment{} // before any table, which has to have the columns that they read
	for _, table := range p.joined {
		if read := w.model.parents[table].answer; read != nil {
			if on[table], err = w.matches(table, read); err != nil {
				return rows, err
			}
		}
	}
	if rows.from, err = w.from(query); err != nil {
		return rows, err
	}
	for _, table := range p.joined {
		edge := w.model.parents[table]
		how := *edge.join
		var join fragment
		if edge.answer != nil {
			from, err := w.reads(table, edge.answer, query)
			if err != nil {
				return rows, err
			}
			from = format("{0} on {1}", w.numbered(from, table), on[table])
			kind := edge.join.Type
			if table == missing && kind == model.FullJoin && w.noFullJoin {
				rows.others = &others{
					len(rows.joins), format("right join {0}", from), raw(w.quote(w.model.primary, rowMark) + " is null"),
				}
				kind = model.LeftJoin
			}
			join = format(string(kind)+" join {0}", from)
		} else {
			if slices.Contains(w.outer, table) {
				how.Type = model.LeftJoin
			}
			join, err = w.join(&how, table, w.options.Rows)
		}
		if err != nil {
			return rows, err
		}
		rows.joins = append(rows.joins, join)
		query.Joined = append(query.Joined, Joined{table, how.Type == model.InnerJoin, edge.many})
	}

	return rows, nil
}

func (w *writer) as(column fragment, prefix string, i int) fragment {
	return format("{0} as {1}", column, raw(w.quote(fmt.Sprintf("%s%d", prefix, i))))
}

// derive moves the joined rows into a subquery with the groups, what each metric reads
// and the numbers of the copies, and gives how to aggregate over it.
func (w *writer) derive(rows selection, dims []fragment, measures []*measure, windows []fragment) (selection, func(*measure) fragment) {
	for i, dim := range dims {
		rows.columns = append(rows.columns, w.as(dim, "d", i))
	}
	places := map[*measure]int{}
	for i, measure := range measures {
		rows.columns = append(rows.columns, w.as(measure.row(), "e", i))
		places[measure] = i
	}
	rows.columns = append(rows.columns, windows...)

	outer := selection{from: w.aliased(format("({0})", w.rows(rows)), derivedAlias)}

	return outer, func(measure *measure) fragment { return measure.aggregate(w.one(measure, places[measure])) }
}

// one is what a measure reads from the rows of derive, once for the copies of a row.
func (w *writer) one(measure *measure, i int) fragment {
	value := raw(w.quote(derivedAlias, fmt.Sprintf("e%d", i)))
	if measure.window == "" {
		return value
	}

	return format("case when {0} = 1 then {1} end", raw(w.quote(derivedAlias, measure.window)), value)
}

// spread moves the rows into one more subquery, now that there is one of each, where the
// ones of a group are put in order and counted.
func (w *writer) spread(rows selection, dims []fragment, measures []*measure) (selection, func(*measure) fragment) {
	for i, dim := range dims {
		rows.columns = append(rows.columns, w.as(dim, "d", i))
	}
	partition := raw("")
	if len(dims) > 0 {
		partition = format("partition by {0} ", joinAll(dims, ", "))
	}
	places := map[*measure]int{}
	for i, measure := range measures {
		value := w.one(measure, i)
		places[measure] = i
		rows.columns = append(rows.columns, w.as(value, "e", i))
		for _, window := range []struct{ mark, prefix, template string }{
			{"{1}", "p", "row_number() over ({0}order by case when {1} is null then 1 else 0 end, {1})"},
			{"{2}", "n", "count({1}) over ({0})"},
			{"{3}", "a", "avg({1}) over ({0})"},
		} {
			if strings.Contains(measure.spread, window.mark) {
				rows.columns = append(rows.columns, w.as(format(window.template, partition, value), window.prefix, i))
			}
		}
	}
	outer := selection{from: w.aliased(format("({0})", w.selection(rows)), derivedAlias)}

	return outer, func(measure *measure) fragment {
		column := func(prefix string) fragment {
			return raw(w.quote(derivedAlias, fmt.Sprintf("%s%d", prefix, places[measure])))
		}
		if measure.spread != "" {
			return format(measure.spread, column("e"), column("p"), column("n"), column("a"))
		}

		return measure.aggregate(column("e"))
	}
}

func (w *writer) dimension(dimension Dimension) (operand, Column, error) {
	name := dimension.Field
	field := w.model.fields[name]
	switch {
	case w.model.metrics[name] != nil:
		return operand{}, Column{}, refuse(name, `'%s' is a metric; list it under "metrics", not "dimensions".`, name)
	case field == nil:
		return operand{}, Column{}, w.unknownField("Unknown field '%s'.", name, append(w.model.fieldNames(), w.model.metricNames()...))
	}

	column := Column{Ref: name, Label: field.Label, Type: field.Type}
	if dimension.Label != "" {
		column.Label = dimension.Label
	}
	out, err := w.field(name)
	if err != nil {
		return operand{}, Column{}, err
	}
	if dimension.Bucket == "" {
		column.Format = w.model.format(field)

		return out, column, nil
	}

	bucketed, described, err := w.bucket(out.fragment, field, dimension)
	if err != nil {
		return operand{}, Column{}, err
	}
	out.fragment = bucketed
	column.Type, column.Bucket, column.Format = described.Type, described.Bucket, described.Format

	return out, column, nil
}

func (w *writer) from(query *Query) (fragment, error) {
	if w.model.step != nil {
		return w.before(query)
	}
	if !w.model.definition.IsSQL() {
		return w.table(w.model.tables[w.model.primary], w.options.Rows)
	}
	// Checked on every query: a SELECT that was stored is still something somebody wrote.
	definition := w.model.definition
	if w.model.entire {
		definition.Params = w.model.declared
	}
	if err := definition.CheckSQL(w.name); err != nil {
		return fragment{}, err
	}
	sql, err := sqltext.TrimSemicolon(w.model.definition.SQL, w.name)
	if err != nil {
		return fragment{}, err
	}
	params := w.options.Params
	if w.model.params != nil {
		params = w.model.params
	}
	sql, args, err := Bind(sql, w.name, params, w.options)

	// The line break ends a comment on the last line of the SELECT.
	return w.numbered(format("({0}\n)", fragment{sql, args}), baseAlias), err
}

func (w *writer) table(table *model.Table, rows *RowScope) (fragment, error) {
	from := raw(w.path(table.Schema, table.Name))
	if !rows.every {
		visible, err := rows.selection(w.dialect, table.Schema, table.Name)
		if err != nil {
			return fragment{}, err
		}
		// Filtered before any join: a condition outside would come too late for a left one.
		from = format("({0})", w.selection(visible))
	}

	return w.numbered(from, table.Alias), nil
}

func (w *writer) join(join *model.Join, table string, rows *RowScope) (fragment, error) {
	right, err := w.table(w.model.tables[table], rows)
	if err != nil {
		return fragment{}, err
	}
	var on []fragment
	for _, pair := range join.On {
		on = append(on, raw(w.quote(join.Left, pair.Left)+" = "+w.quote(join.Right, pair.Right)))
	}
	template := "left join {0} on {1}"
	if join.Type == model.InnerJoin {
		template = "inner join {0} on {1}"
	}

	return format(template, right, joinAll(on, " and ")), nil
}

func (w *writer) order(order Order, question Question) (sorting, error) {
	for i, dimension := range question.Dimensions {
		if dimension.Field == order.Ref {
			return sorting{fmt.Sprintf("%sd%d", w.mark, i), order.Descending}, nil
		}
	}
	for i, metric := range question.Metrics {
		if metric == order.Ref {
			return sorting{fmt.Sprintf("%sm%d", w.mark, i), order.Descending}, nil
		}
	}

	ref := order.Ref
	if w.model.fields[ref] != nil || w.model.metrics[ref] != nil {
		return sorting{}, failure.New(failure.Invalid,
			fmt.Sprintf("orderBy ref '%s' must be one of the queried dimensions or metrics.", ref), failure.Details("ref", ref))
	}

	if slices.Contains(w.model.veiled, ref) {
		return sorting{}, ErrHidden
	}

	return sorting{}, failure.New(failure.UnknownField, fmt.Sprintf("Unknown orderBy ref '%s'.", ref), failure.Details(
		"ref", ref, "suggestion", model.Suggest(ref, append(w.model.fieldNames(), w.model.metricNames()...))))
}

// sorting orders by a column of the answer. Null is below every value.
type sorting struct {
	column     string
	descending bool
}

func (d *dialect) sorted(order []sorting) []fragment {
	var written []fragment
	for _, by := range order {
		direction, nulls := " asc", " nulls first"
		if by.descending {
			direction, nulls = " desc", " nulls last"
		}
		if d.placeNulls {
			direction += nulls
		}
		written = append(written, raw(d.quote(by.column)+direction))
	}

	return written
}

func forbidden(message, reason string) error {
	return &failure.Error{
		Status: http.StatusForbidden, Code: failure.Forbidden, Message: message,
		Details: failure.Details("reason", reason),
	}
}
