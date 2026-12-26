package sqlgen

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"app/engine/expr"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/period"
)

// writer writes the parts of one query.
type writer struct {
	options Options
	*dialect
	model    *Model
	resolved map[string]operand
	// mark begins the names of the columns, when another question reads them.
	mark string
	// all is where the metrics inside a total(...) are put together.
	all *level
	// numbers are the tables whose rows have to be numbered, and used the columns that the query
	// reads of each join.
	numbers map[string]bool
	used    map[string]map[string]bool
	// outer are the tables that leave no row out, whatever the model says.
	outer []string
}

// operand is a value and the tables it is read from.
type operand struct {
	fragment
	tables []string
}

func (o *operand) reads(tables ...string) {
	for _, table := range tables {
		if !slices.Contains(o.tables, table) {
			o.tables = append(o.tables, table)
		}
	}
}

// field writes a field of the model. A definition was checked, so the calculated ones
// lead to columns.
func (w *writer) field(name string) (operand, error) {
	if done, ok := w.resolved[name]; ok {
		return done, nil
	}
	field := w.model.fields[name]
	if field == nil {
		return operand{}, w.unknownField("Unknown field '%s'.", name, w.model.fieldNames())
	}

	var out operand
	if node := w.model.nodes[name]; node == nil {
		table := field.Table
		if table == "" {
			table = baseAlias
		} else if w.model.isAnswer(table) {
			if w.used[table] == nil {
				w.used[table] = map[string]bool{}
			}
			w.used[table][field.Column] = true
		} else if from := w.model.tables[table]; w.options.Rows.hidesOf(from.Schema, from.Name, field.Column) {
			return operand{}, ErrHidden
		}
		read, err := w.reading(field, raw(w.quote(table, field.Column)))
		if err != nil {
			return operand{}, err
		}
		out = operand{read, []string{table}}
	} else {
		var err error
		out, err = w.over(node)
		if errors.Is(err, errTooLarge) {
			err = failure.New(failure.InvalidExpression,
				fmt.Sprintf("Field '%s' is too large once the fields it refers to are written out.", name),
				failure.Details("field", name))
		}
		if err != nil {
			return operand{}, err
		}
	}
	w.resolved[name] = out

	return out, nil
}

// over writes an expression over fields.
func (w *writer) over(node expr.Node) (operand, error) {
	var out operand
	var err error
	out.fragment, err = w.valueOf(node, names{w.divide, w.casts["number"], func(reference string) (fragment, error) {
		inner, err := w.field(reference)
		out.reads(inner.tables...)

		return inner.fragment, err
	}})

	return out, err
}

func (w *writer) unknownField(message, name string, candidates []string) error {
	if slices.Contains(w.model.veiled, name) {
		return ErrHidden
	}

	return failure.New(failure.UnknownField, fmt.Sprintf(message, name),
		failure.Details("field", name, "suggestion", model.Suggest(name, candidates)))
}

// names is what the names in an expression stand for, how two of them are divided, and the
// type that the results of a case share where they have to.
type names struct {
	divide string
	branch string
	value  func(string) (fragment, error)
}

func (w *writer) expression(node expr.Node, names names) (fragment, error) {
	// The first error is kept, so that the cases below can write their operands in place.
	var failed error
	write := func(node expr.Node) fragment {
		if failed != nil {
			return fragment{}
		}
		var out fragment
		out, failed = w.expression(node, names)

		return out
	}
	// condition is what an "and" or a case asks. value is anything else.
	condition := func(node expr.Node) fragment {
		if w.truth != nil && !isCondition(node) {
			return format("({0} = {1})", write(node), w.truth[0])
		}

		return write(node)
	}
	value := func(node expr.Node) fragment {
		if failed != nil {
			return fragment{}
		}
		var out fragment
		out, failed = w.valueOf(node, names)

		return out
	}
	list := func(nodes []expr.Node) []fragment {
		parts := make([]fragment, len(nodes))
		for i, node := range nodes {
			parts[i] = value(node)
		}

		return parts
	}

	// beside writes a value that is compared with another one.
	beside := func(node, other expr.Node) fragment {
		out := value(node)
		if _, ok := node.(*expr.Text); ok && w.model.isDated(other) {
			out = w.dated(out)
		}

		return out
	}

	// branch is one of the results a case or a coalesce chooses from.
	branch := func(result fragment, number bool) fragment {
		if number {
			return format(names.branch, result)
		}

		return result
	}

	// clock is a moment on the clocks of the organization, as the groups of a chart see it,
	// and anything else as it is. day is the day of either.
	clock := func(node expr.Node) fragment {
		out := write(node)
		field, _ := node.(*expr.Field)
		if failed == nil && field != nil && w.options.Timezone != "" && !w.model.isLocal(field.Name) &&
			w.model.fields[field.Name] != nil && w.model.fields[field.Name].Type == model.Datetime {
			out, failed = w.localTime(out, w.options.Timezone, w.options.Now)
		}

		return out
	}
	day := func(node expr.Node) fragment { return format(w.casts["date"], clock(node)) }

	var out fragment
	switch node := node.(type) {
	case *expr.Number:
		out = w.literal(node.Value)
	case *expr.Text:
		out = w.literal(node.Value)
	case *expr.Bool:
		out = w.literal(node.Value)
	case *expr.Null:
		out = raw("null")
	case *expr.Field:
		out, failed = names.value(node.Name)
	case *expr.Unary:
		if node.Op == "not" {
			out = format("(not {0})", condition(node.Operand))
		} else {
			out = format("(-{0})", write(node.Operand))
		}
	case *expr.Binary:
		if node.Op == "and" || node.Op == "or" {
			out = format("({0} {1} {2})", condition(node.Left), raw(node.Op), condition(node.Right))

			break
		}
		if other := besideEmpty(node); w.emptyText && other != nil {
			out = format("({0} is {1}null)", value(other), negation(node.Op == "<>"))

			break
		}
		left, right := beside(node.Left, node.Right), beside(node.Right, node.Left)
		switch {
		case node.Op == "/":
			out = format(names.divide, left, right)
		case node.Op == "%":
			out = format(w.modulo, left, right)
		default:
			out = format("({0} {1} {2})", left, raw(node.Op), right)
		}
	case *expr.IsNull:
		out = format("({0} is {1}null)", value(node.Operand), negation(node.Negated))
	case *expr.In:
		items := make([]fragment, len(node.Items))
		operand := write(node.Operand)
		for i, item := range node.Items {
			items[i] = beside(item, node.Operand)
		}
		out = format("({0} {1}in ({2}))", operand, negation(node.Negated), joinAll(items, ", "))
	case *expr.Like:
		out = format("({0} {1}{2} {3})", write(node.Operand), negation(node.Negated), raw(w.like), write(node.Pattern))
	case *expr.Case:
		number := w.strictBranches && w.model.isNumber(node)
		out = raw("(case")
		for _, when := range node.Whens {
			out = format("{0} when {1} then {2}", out, condition(when.Condition), branch(value(when.Result), number))
		}
		if node.Else != nil {
			out = format("{0} else {1}", out, branch(value(node.Else), number))
		}
		out = format("{0} end)", out)
	case *expr.Cast:
		if node.Type == "date" {
			out = day(node.Operand)
		} else if node.Type == "text" && w.dayText != "" && w.model.isDay(node.Operand) {
			out = format(w.dayText, write(node.Operand))
		} else {
			out = format(w.casts[node.Type], value(node.Operand))
		}
	case *expr.Total:
		out, failed = w.expression(node.Operand, w.figures(w.all))
	case *expr.Extract:
		out = w.extractUnit(node.Unit, clock(node.Operand))
	case *expr.DateDiff:
		out = w.diff(node.Unit, clock(node.End), clock(node.Start))
	case *expr.DateTrunc:
		out = w.begin(node.Unit, day(node.Operand))
	case *expr.DateAdd:
		out = w.add(node.Unit, write(node.Count), day(node.Operand))
	case *expr.Call:
		args := list(node.Args)
		switch {
		case node.Name == "concat":
			out = w.concatenate(args)
		case node.Name == "coalesce" && w.strictBranches && w.model.isNumber(node):
			for i := range args {
				args[i] = branch(args[i], true)
			}
			out = w.call(node.Name, args)
		case node.Name == "round" && len(args) == 2:
			// PostgreSQL only rounds a numeric to a number of decimals.
			out = format(cmp.Or(w.functions["round2"], "round({0}, {1})"), format(w.casts["number"], args[0]), args[1])
		case node.Name == "greatest" || node.Name == "least":
			out = write(farthest(node))
		case node.Name == "contains" || node.Name == "starts_with":
			found := "({0} > 0)"
			if node.Name == "starts_with" {
				found = "({0} = 1)"
			}
			out = format(found, format(w.position, w.call("lower", args[:1]), w.call("lower", args[1:])))
		case node.Name == "ends_with":
			end := w.call("right", []fragment{args[0], w.call("length", args[1:])})
			out = format("({0} = {1})", w.call("lower", []fragment{end}), w.call("lower", args[1:]))
		case node.Name == "text_before" || node.Name == "text_after":
			out = w.cut(node, args)
		case node.Name == "today":
			var today period.Day
			today, failed = w.options.Today()
			out = format(w.casts["date"], w.literal(today.Format(time.DateOnly)))
		default:
			out = w.call(node.Name, args)
		}
	default:
		failed = fmt.Errorf("sqlgen: no SQL for a %T", node)
	}

	if failed == nil && len(out.sql) > maxFragment {
		failed = errTooLarge
	}
	if failed != nil {
		// Whoever holds this operand repeats it, and its own size is not checked any more.
		return fragment{}, failed
	}

	return out, nil
}

// valueOf writes an expression that is not asked as a condition.
func (w *writer) valueOf(node expr.Node, names names) (fragment, error) {
	out, err := w.expression(node, names)
	if err != nil || w.truth == nil || !isCondition(node) {
		return out, err
	}
	if out = format("(case when {0} then {1} when not {0} then {2} end)", out, w.truth[0], w.truth[1]); len(out.sql) > maxFragment {
		return fragment{}, errTooLarge
	}

	return out, nil
}

// besideEmpty is what an expression says that is, or is not, an empty text. Nil when it says
// something else.
func besideEmpty(node *expr.Binary) expr.Node {
	empty := func(side expr.Node) bool {
		text, ok := side.(*expr.Text)

		return ok && text.Value == ""
	}
	switch {
	case node.Op != "=" && node.Op != "<>":
	case empty(node.Right):
		return node.Left
	case empty(node.Left):
		return node.Right
	}

	return nil
}

// isCondition tells whether an expression is true or false by the way it is written.
func isCondition(node expr.Node) bool {
	switch node := node.(type) {
	case *expr.IsNull, *expr.In, *expr.Like:
		return true
	case *expr.Unary:
		return node.Op == "not"
	case *expr.Binary:
		return !strings.Contains("+-*/%", node.Op)
	case *expr.Call:
		return slices.Contains([]string{"contains", "starts_with", "ends_with"}, node.Name)
	}

	return false
}

// isDay tells whether an expression gives a date without a time.
func (m *Model) isDay(node expr.Node) bool {
	switch node := node.(type) {
	case *expr.DateTrunc, *expr.DateAdd:
		return true
	case *expr.Cast:
		return node.Type == "date"
	case *expr.Field:
		return m.fields[node.Name] != nil && m.fields[node.Name].Type == model.Date
	case *expr.Call:
		return node.Name == "today"
	}

	return false
}

// isDated tells whether an expression gives a date, with or without a time.
func (m *Model) isDated(node expr.Node) bool {
	field, ok := node.(*expr.Field)

	return m.isDay(node) || ok && m.fields[field.Name] != nil && m.fields[field.Name].Type == model.Datetime
}

// cut is the text before the first place where another is, or after it. Without that place all
// of it comes before, and nothing after.
func (w *writer) cut(call *expr.Call, args []fragment) fragment {
	size := w.call("length", args[1:])
	if part, ok := call.Args[1].(*expr.Text); ok {
		// SQL Server does not count the spaces at the end.
		size = w.literal(int64(utf8.RuneCountInString(part.Value)))
	}
	at := format(w.position, args...)
	if call.Name == "text_before" {
		return format("case when {0} > 0 and {1} > 0 then {2} else {3} end", size, at,
			w.call("left", []fragment{args[0], format("({0} - 1)", at)}), args[0])
	}

	return format("case when {0} > 0 and {1} > 0 then {2} end", size, at,
		w.call("substr", []fragment{args[0], format("({0} + {1})", at, size)}))
}

// isNumber tells whether an expression gives a number, as far as its text says.
func (m *Model) isNumber(node expr.Node) bool {
	switch node := node.(type) {
	case *expr.Number, *expr.Extract, *expr.DateDiff, *expr.Total:
		return true
	case *expr.Field:
		field := m.fields[node.Name]

		return field != nil && field.Type == model.Number || m.metrics[node.Name] != nil
	case *expr.Unary:
		return node.Op == "-"
	case *expr.Binary:
		return strings.Contains("+-*/%", node.Op)
	case *expr.Cast:
		return node.Type == "number"
	case *expr.Case:
		return slices.ContainsFunc(node.Whens, func(when expr.When) bool { return m.isNumber(when.Result) }) ||
			node.Else != nil && m.isNumber(node.Else)
	case *expr.Call:
		switch node.Name {
		case "abs", "ceil", "exp", "floor", "length", "ln", "log10", "power", "round", "sign", "sqrt":
			return true
		case "coalesce", "greatest", "least", "nullif":
			return slices.ContainsFunc(node.Args, m.isNumber)
		}
	}

	return false
}

// farthest is the largest or the smallest of some values, written as a case. The functions
// for it disagree about a value that is missing, and an old SQL Server has none.
func farthest(call *expr.Call) *expr.Case {
	operator := ">="
	if call.Name == "least" {
		operator = "<="
	}
	missing := expr.When{Condition: &expr.IsNull{Operand: call.Args[0]}, Result: &expr.Null{}}
	for _, arg := range call.Args[1:] {
		missing.Condition = &expr.Binary{Op: "or", Left: missing.Condition, Right: &expr.IsNull{Operand: arg}}
	}
	out := &expr.Case{Whens: []expr.When{missing}}
	for i, arg := range call.Args {
		var beats expr.Node
		for j, other := range call.Args {
			if j == i {
				continue
			}
			var comparison expr.Node = &expr.Binary{Op: operator, Left: arg, Right: other}
			if beats != nil {
				comparison = &expr.Binary{Op: "and", Left: beats, Right: comparison}
			}
			beats = comparison
		}
		out.Whens = append(out.Whens, expr.When{Condition: beats, Result: arg})
	}

	return out
}

func negation(negated bool) fragment {
	if negated {
		return raw("not ")
	}

	return fragment{}
}
