package sqlgen

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
)

const (
	maxJoins     = 5
	maxMatches   = 5
	maxJoinName  = 30
	maxJoinLabel = 100

	// JoinedBy goes between the name of a join and the ones of its fields.
	JoinedBy = "__"

	rowMark     = "__md_row"
	countedRows = "__md_rows"
	joinAlias   = "__md_j"
)

// Source is something that a question can read besides its model: another model, the answer to
// a question that somebody saved, or a table of the same connection. Only one is set.
type Source struct {
	Model  string `json:"model,omitzero"`  // its ULID
	Widget string `json:"widget,omitzero"` // its ULID
	Table  string `json:"table,omitzero"`
}

// Join puts the rows of a source next to the ones that a question reads. Its fields get the
// name of the join before theirs, as in customers__city.
type Join struct {
	Name   string         `json:"name"`
	Label  string         `json:"label,omitzero"`
	Type   model.JoinType `json:"type"`
	Source Source         `json:"source"`
	On     []Match        `json:"on"` // all must hold
}

// Match compares an expression over the fields that the question has with one over the fields
// of the source.
type Match struct {
	Left  string `json:"left"`
	Op    string `json:"op"`
	Right string `json:"right"`
}

// answer is what a join reads: some fields of a model, one column for each.
type answer struct {
	model *Model
	name  string // of the join, for people
	mark  string // begins the names of its columns
	on    []match
	// also are the tables that the conditions read, besides the parent.
	also []string
}

type match struct {
	left  expr.Node // over the fields of the model that has the join
	right expr.Node // over the ones of the source
	op    string
}

// Among is the model with the sources that its questions name, each as whoever asks knows it.
func (m *Model) Among(sources map[Source]*Model) *Model {
	among := *m
	among.sources = sources

	return &among
}

// Filled is the model with the values of the parameters of its SELECT. They are its own, and
// not the ones of the question that joins it.
func (m *Model) Filled(params map[string]any) *Model {
	filled := *m
	filled.params = params

	return &filled
}

// Answer is a model over the answer to a question, for another question to read. Its filters
// are completed as in Last.
func Answer(m *Model, question Question, engine string, fill Fill) (*Model, error) {
	m, question, err := Last(m, question, engine, fill)
	if err != nil {
		return nil, err
	}
	if fill != nil {
		question.Filters = fill(m, question.Filters)
	}

	return m.after(question, engine)
}

func (m *Model) source(source Source) (*Model, error) {
	if found := m.sources[source]; found != nil {
		return found, nil
	}

	return nil, failure.New(failure.Invalid, "What this question reads is not there any more.", failure.Details("reason", "source_missing"))
}

// Sources are what the question reads besides its model, each once.
func (q *Question) Sources() []Source {
	var sources []Source
	add := func(source Source) {
		if !slices.Contains(sources, source) {
			sources = append(sources, source)
		}
	}
	if q.Source != nil {
		add(*q.Source)
	}
	for _, join := range q.Joins {
		add(join.Source)
	}
	for i := range q.Steps {
		for _, source := range q.Steps[i].Sources() {
			add(source)
		}
	}

	return sources
}

// joining is the model with the fields of the sources too.
func (m *Model) joining(joins []Join) (*Model, error) {
	for _, join := range joins {
		from, err := m.source(join.Source)
		if err != nil {
			return nil, joinError(join, err)
		}
		if m, err = m.joined(join, from); err != nil {
			return nil, joinError(join, err)
		}
	}

	return m, nil
}

func joinError(join Join, err error) error {
	refused, ok := err.(*failure.Error)
	if !ok || err == ErrHidden {
		return err
	}
	same := *refused
	same.Message = fmt.Sprintf("Join '%s': %s", join.Name, refused.Message)
	same.Details = &ordered.Map{}
	if refused.Details != nil {
		for key, value := range refused.Details.All() {
			same.Details.Set(key, value)
		}
	}
	same.Details.Set("join", join.Name)

	return &same
}

func (m *Model) joined(join Join, from *Model) (*Model, error) {
	at := 0
	for _, edge := range m.parents {
		if edge.answer != nil {
			if edge.answer.name == join.Name {
				return nil, failure.New(failure.Invalid, "there is another one with this name.", failure.Details("reason", "join_name"))
			}
			at++
		}
	}
	alias := fmt.Sprintf("%s%d", joinAlias, at)
	read := &answer{model: from, name: join.Name, mark: fmt.Sprintf("j%d_%d_", from.height()+1, at)}

	next := *m
	next.traits = m.traits.clone()
	var fields []model.Field
	for i, field := range from.definition.Fields {
		name := join.Name + JoinedBy + field.Name
		if m.fields[name] != nil || m.metrics[name] != nil {
			return nil, refuse(name, "The name '%s' is already taken.", name)
		}
		fields = append(fields, model.Field{
			Name: name, Label: fmt.Sprintf("%s (%s)", field.Label, cmp.Or(join.Label, join.Name)), Type: field.Type,
			SemanticType: field.SemanticType, FormatOptions: field.FormatOptions,
			Table: alias, Column: fmt.Sprintf("%sd%d", read.mark, i),
		})
		next.traits.loose[name] = from.traits.loose[field.Name]
		next.traits.local[name] = from.traits.local[field.Name]
		next.traits.repeated[name] = from.repeats(field.Name)
		if format := from.traits.formats[field.Name]; format != nil {
			next.traits.formats[name] = format
		}
		if field.Type == model.Number {
			next.traits.numbers = append(next.traits.numbers, name)
		}
	}
	// A name of the question can be the one of something hidden, which would not say so.
	next.veiled = slices.DeleteFunc(slices.Clone(m.veiled), func(name string) bool {
		return slices.ContainsFunc(fields, func(f model.Field) bool { return f.Name == name })
	})
	for _, name := range from.veiled {
		next.veiled = append(next.veiled, join.Name+JoinedBy+name)
	}

	equal := false
	var tables []string
	for i, pair := range join.On {
		left, err := m.side(pair.Left, i, "left")
		if err != nil {
			return nil, err
		}
		right, err := from.side(pair.Right, i, "right")
		if err != nil {
			return nil, err
		}
		if a, b := m.kindOf(left), from.kindOf(right); a != "" && b != "" && (a == model.Number) != (b == model.Number) {
			return nil, failure.New(failure.Invalid, fmt.Sprintf("'%s' and '%s' have different types, and are never the same.", pair.Left, pair.Right),
				failure.Details("reason", "join_types", "on", i))
		}
		equal = equal || pair.Op == "="
		read.on = append(read.on, match{left, right, pair.Op})
		for _, table := range m.tablesOf(left) {
			if !slices.Contains(tables, table) {
				tables = append(tables, table)
			}
		}
	}
	keepsRight := join.Type == model.RightJoin || join.Type == model.FullJoin
	if keepsRight && !equal {
		return nil, failure.New(failure.Invalid, "it keeps the rows of the source that match nothing, so one of its conditions has to be an equality.",
			failure.Details("reason", "join_equality"))
	}
	if keepsRight && m.missing() != "" {
		return nil, failure.New(failure.Invalid, "only one join of a step can keep the rows of its source that match nothing.",
			failure.Details("reason", "join_twice"))
	}
	if len(tables) == 0 {
		tables = []string{m.primary}
	}
	read.also = tables[1:]
	next.parents = maps.Clone(m.parents)
	next.parents[alias] = edge{
		parent: tables[0], join: &model.Join{Left: tables[0], Right: alias, Type: join.Type}, many: true, answer: read,
	}
	next.order = append(slices.Clone(m.order), alias)

	return next.with(fields, nil)
}

// side reads one side of a condition, over the fields of the model.
func (m *Model) side(source string, i int, name string) (expr.Node, error) {
	node, err := expr.Parse(source)
	if refused, ok := err.(*failure.Error); ok {
		refused.Message = fmt.Sprintf("on[%d].%s: %s", i, name, refused.Message)

		return nil, refused
	}
	if err != nil {
		return nil, err
	}
	for _, field := range expr.Fields(node) {
		if m.fields[field] != nil {
			continue
		}
		if slices.Contains(m.veiled, field) {
			return nil, ErrHidden
		}

		return nil, failure.New(failure.UnknownField, fmt.Sprintf("on[%d].%s has the unknown field '%s'.", i, name, field),
			failure.Details("field", field, "suggestion", model.Suggest(field, m.fieldNames())))
	}

	return node, nil
}

// kindOf is the type of an expression when it is easy to tell, or empty.
func (m *Model) kindOf(node expr.Node) model.FieldType {
	switch node := node.(type) {
	case *expr.Field:
		return m.fields[node.Name].Type
	case *expr.Number:
		return model.Number
	case *expr.Text:
		return model.String
	}

	return ""
}

// tablesOf are the ones that an expression reads.
func (m *Model) tablesOf(node expr.Node) []string {
	var tables []string
	for _, name := range expr.Fields(node) {
		read := []string{cmp.Or(m.fields[name].Table, m.primary)}
		if inner := m.nodes[name]; inner != nil {
			read = m.tablesOf(inner)
		}
		for _, table := range read {
			if !slices.Contains(tables, table) {
				tables = append(tables, table)
			}
		}
	}

	return tables
}

// repeats tells whether the model gives the same value of a field in more than one row, as the
// total of an order comes once for each of its items.
func (m *Model) repeats(name string) bool {
	if m.traits.repeated[name] {
		return true
	}
	read := m.tablesOf(&expr.Field{Name: name})

	return slices.ContainsFunc(m.order, func(table string) bool {
		return m.parents[table].many && !slices.ContainsFunc(read, func(other string) bool { return m.leadsTo(table, other) })
	})
}

// height is how many answers are inside one another.
func (m *Model) height() int {
	height := 0
	if m.step != nil {
		height = m.step.model.height() + 1
	}
	for _, edge := range m.parents {
		if edge.answer != nil {
			height = max(height, edge.answer.model.height()+1)
		}
	}

	return height
}

// missing is the join that can give rows where the model has nothing, or empty.
func (m *Model) missing() string {
	for _, table := range m.order {
		if join := m.parents[table]; join.answer != nil && join.join.Type != model.LeftJoin && join.join.Type != model.InnerJoin {
			return table
		}
	}

	return ""
}

// Loose tells whether a field has numbers that do not add up, as averages do not.
func (m *Model) Loose(name string) bool { return m.traits.loose[name] }

func (m *Model) isAnswer(table string) bool { return m.parents[table].answer != nil }

// parentsOf are the tables that have to be there before another one.
func (m *Model) parentsOf(table string) []string {
	edge := m.parents[table]
	if edge.answer == nil {
		return []string{edge.parent}
	}

	return append([]string{edge.parent}, edge.answer.also...)
}

// called is the name that people know a table by.
func (m *Model) called(table string) string {
	if read := m.parents[table].answer; read != nil {
		return read.name
	}

	return table
}

// numbered names a table of the query. When its rows have to be told apart, and nobody said how,
// each gets a number before anything is joined to it.
func (w *writer) numbered(from fragment, alias string) fragment {
	if !w.numbers[alias] {
		return format("{0} as {1}", from, raw(w.quote(alias)))
	}

	return format("(select {0}.*, row_number() over ({1}) as {2} from {3} as {0}) as {4}",
		raw(w.quote(countedRows)), raw(strings.TrimSpace(w.windowOrder)), raw(w.quote(rowMark)), from, raw(w.quote(alias)))
}

// key are the columns that identify a row of a table. A join of the question repeats rows that
// the model never thought would be, so there is always a way for it.
func (w *writer) key(table string, copies []string) []fragment {
	var key []fragment
	if known := w.model.tables[table]; known != nil && known.Key != nil {
		for _, column := range known.Key {
			key = append(key, raw(w.quote(table, column)))
		}

		return key
	}
	if !w.model.isAnswer(table) && !slices.ContainsFunc(copies, w.model.isAnswer) {
		return nil
	}
	w.numbers[table] = true

	return []fragment{raw(w.quote(table, rowMark))}
}

// matches writes the conditions of a join.
func (w *writer) matches(alias string, read *answer) (fragment, error) {
	var on []fragment
	equal := false
	for i, pair := range read.on {
		left, err := w.over(pair.left)
		if err != nil {
			return fragment{}, err
		}
		equal = equal || pair.op == "="
		on = append(on, format("{0} "+matchOps[pair.op]+" {1}", left.fragment, raw(w.quote(alias, fmt.Sprintf("%sr%d", read.mark, i)))))
	}
	if !equal && w.joinsEquals {
		return fragment{}, failure.New(failure.Invalid, fmt.Sprintf("Join '%s': this database needs one of its conditions to be an equality.", read.name),
			failure.Details("reason", "join_equality", "join", read.name))
	}

	return joinAll(on, " and "), nil
}

// matchOps are the comparisons of a join, as they are written.
var matchOps = map[string]string{"=": "=", "!=": "<>", "<": "<", "<=": "<=", ">": ">", ">=": ">="}

// reads writes the SELECT of a join: the columns that the query uses, and the right side of each
// condition.
func (w *writer) reads(alias string, read *answer, query *Query) (fragment, error) {
	options := w.options
	options.Listing, options.Params = nil, nil
	inner, err := newWriter(read.model, w.name, options)
	if err != nil {
		return fragment{}, err
	}
	var used operand
	var columns []fragment
	for i, field := range read.model.definition.Fields {
		if !w.used[alias][fmt.Sprintf("%sd%d", read.mark, i)] {
			continue
		}
		value, err := inner.field(field.Name)
		if err != nil {
			return fragment{}, err
		}
		columns = append(columns, w.as(value.fragment, read.mark+"d", i))
		used.reads(value.tables...)
	}
	for i, pair := range read.on {
		value, err := inner.over(pair.right)
		if err != nil {
			return fragment{}, err
		}
		columns = append(columns, w.as(value.fragment, read.mark+"r", i))
		used.reads(value.tables...)
	}
	within := &Query{}
	rows, err := inner.read(read.model.plan(used.tables), within)
	if err != nil {
		return fragment{}, err
	}
	rows.columns = columns
	query.include(within)

	return format("({0})", inner.rows(rows)), nil
}

// include takes what is to be told of a query that is inside another.
func (q *Query) include(within *Query) {
	q.Inflated = q.Inflated || within.Inflated
	for _, table := range within.Deduplicated {
		if table != baseAlias && !slices.Contains(q.Deduplicated, table) {
			q.Deduplicated = append(q.Deduplicated, table)
		}
	}
}

// rows writes a SELECT that nothing puts in order yet. Where the database has no full join, it
// is a left one and the rows that only the other side has.
func (w *writer) rows(rows selection) fragment {
	if rows.others == nil {
		return w.selection(rows)
	}
	others := rows
	others.joins = slices.Clone(rows.joins)
	others.joins[rows.others.join] = rows.others.as
	others.where = append(slices.Clone(rows.where), rows.others.where)

	return format("{0} union all {1}", w.selection(rows), w.selection(others))
}

// others change a left join into the rows that it misses.
type others struct {
	join  int // the place in joins
	as    fragment
	where fragment
}

func parseJoins(object *ordered.Map) ([]Join, error) {
	items, err := list(object, "joins", maxJoins)
	if err != nil {
		return nil, err
	}
	var joins []Join
	for i, item := range items {
		refuse := func(message string, args ...any) ([]Join, error) {
			return nil, failure.New(failure.Invalid, fmt.Sprintf("joins[%d]", i)+fmt.Sprintf(message, args...), nil)
		}
		written, _ := item.(*ordered.Map)
		if written == nil {
			return refuse(" must be an object.")
		}
		var join Join
		join.Name, _ = text(written, "name")
		if !model.IsName(join.Name) || len(join.Name) > maxJoinName || strings.Contains(join.Name, JoinedBy) {
			return refuse(".name must have letters, digits and _, not begin with a digit, and have at most %d characters.", maxJoinName)
		}
		if join.Label, _ = text(written, "label"); len([]rune(join.Label)) > maxJoinLabel {
			return refuse(".label must have at most %d characters.", maxJoinLabel)
		}
		kind, _ := text(written, "type")
		join.Type = model.JoinType(cmp.Or(kind, string(model.LeftJoin)))
		if !slices.Contains([]model.JoinType{model.LeftJoin, model.InnerJoin, model.RightJoin, model.FullJoin}, join.Type) {
			return refuse(".type must be one of: left, inner, right, full.")
		}
		source, _ := written.Get("source")
		var ok bool
		if join.Source, ok = ParseSource(source); !ok {
			return refuse(".source must be {model}, {widget} or {table}.")
		}
		on, _ := written.Get("on")
		pairs, _ := on.([]any)
		if len(pairs) == 0 || len(pairs) > maxMatches {
			return refuse(".on must have between 1 and %d conditions.", maxMatches)
		}
		for j, item := range pairs {
			var pair Match
			pair.Left, _ = text(item, "left")
			pair.Right, _ = text(item, "right")
			op, _ := text(item, "op")
			pair.Op = cmp.Or(op, "=")
			if strings.TrimSpace(pair.Left) == "" || strings.TrimSpace(pair.Right) == "" || matchOps[pair.Op] == "" {
				return refuse(".on[%d] must be {left, op?, right}, with op one of: =, !=, <, <=, >, >=.", j)
			}
			join.On = append(join.On, pair)
		}
		joins = append(joins, join)
	}

	return joins, nil
}

// ParseSource reads {model}, {widget} or {table}.
func ParseSource(value any) (Source, bool) {
	var source Source
	source.Model, _ = text(value, "model")
	source.Widget, _ = text(value, "widget")
	source.Table, _ = text(value, "table")
	given := 0
	for _, name := range []string{source.Model, source.Widget, source.Table} {
		if name != "" {
			given++
		}
	}

	return source, given == 1
}
