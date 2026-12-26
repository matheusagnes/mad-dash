package expr

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	maxNodes = 200
	maxDepth = 12
)

// How tightly an operator holds its operands.
const (
	precedenceOr         = 10
	precedenceAnd        = 20
	precedenceNot        = 25
	precedenceComparison = 30
	precedenceSum        = 40
	precedenceProduct    = 50
	precedenceNegative   = 60
)

var precedences = map[string]int{
	"or": precedenceOr, "and": precedenceAnd,
	"=": precedenceComparison, "<>": precedenceComparison, "<": precedenceComparison,
	"<=": precedenceComparison, ">": precedenceComparison, ">=": precedenceComparison,
	"is": precedenceComparison, "in": precedenceComparison, "like": precedenceComparison, "not": precedenceComparison,
	"+": precedenceSum, "-": precedenceSum,
	"*": precedenceProduct, "/": precedenceProduct, "%": precedenceProduct,
}

// Refused with a pointer to metrics, where aggregation belongs.
var aggregates = []string{
	"sum", "avg", "count", "min", "max", "count_distinct", "countdistinct",
	"median", "total", "group_concat", "string_agg", "array_agg", "stddev", "variance",
}

var (
	castTypes    = []string{"number", "text", "date"}
	extractUnits = []string{"year", "quarter", "month", "day", "hour", "minute", "second", "week", "weekday"}
	wholeUnits   = []string{"day", "week", "month", "quarter", "year"}
	diffUnits    = []string{"day", "month", "year"}
)

type parser struct {
	tokens []token // the last one is always the end
	nodes  int
	depth  int
	kind   Kind
}

// Parse reads an expression. Every error is a failure.Error with the place it is at.
func Parse(source string) (Node, error) { return parse(source, OfField) }

func parse(source string, kind Kind) (Node, error) {
	tokens, err := tokenize(source)
	if err != nil {
		return nil, err
	}

	p := &parser{tokens: tokens, kind: kind}
	node, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	if p.next().kind != end {
		return nil, p.unexpected()
	}

	return node, nil
}

func (p *parser) next() token { return p.tokens[0] }

func (p *parser) take() token {
	t := p.tokens[0]
	if t.kind != end {
		p.tokens = p.tokens[1:]
	}

	return t
}

func (p *parser) skip(kind kind, value string) bool {
	if !p.next().is(kind, value) {
		return false
	}
	p.take()

	return true
}

func (p *parser) expect(kind kind, value string) error {
	if p.skip(kind, value) {
		return nil
	}
	found := "end of expression"
	if p.next().kind != end {
		found = "'" + p.next().value + "'"
	}

	return fail(p.next(), "expected", fmt.Sprintf("Expected '%s', found %s.", value, found), "expected", value)
}

func (p *parser) unexpected() error {
	if p.next().kind == end {
		return fail(p.next(), "end", "Unexpected end of expression.")
	}

	return fail(p.next(), "token", fmt.Sprintf("Unexpected token '%s'.", p.next().value))
}

// add counts a finished node, so that a short text cannot become a huge query.
func (p *parser) add(node Node) (Node, error) {
	if p.nodes++; p.nodes > maxNodes {
		return nil, fail(p.next(), "too_complex", fmt.Sprintf("Expression is too complex (max %d nodes).", maxNodes))
	}

	return node, nil
}

// expression reads operands and the operators between them that hold tighter than
// precedence. Every level of nesting passes here, so the depth has a limit.
func (p *parser) expression(precedence int) (Node, error) {
	if p.depth++; p.depth > maxDepth {
		return nil, fail(p.next(), "too_complex", fmt.Sprintf("Expression is too deeply nested (max depth %d).", maxDepth))
	}
	defer func() { p.depth-- }()

	left, err := p.operand()
	for err == nil {
		current := p.precedence()
		if current <= precedence {
			return left, nil
		}
		left, err = p.operation(left, current)
		if err == nil && current == precedenceComparison && p.precedence() == precedenceComparison {
			err = fail(p.next(), "chained", "Comparisons cannot be chained; use parentheses.")
		}
	}

	return nil, err
}

func (p *parser) precedence() int {
	if t := p.next(); t.kind == operator || t.kind == keyword {
		return precedences[t.value]
	}

	return 0
}

func (p *parser) operand() (Node, error) {
	t := p.next()
	switch {
	case t.kind == number:
		p.take()
		value, err := parseNumber(t)
		if err != nil {
			return nil, err
		}

		return p.add(&Number{t.Pos, value})
	case t.kind == text:
		p.take()

		return p.add(&Text{t.Pos, t.value})
	case t.is(keyword, "true"), t.is(keyword, "false"):
		p.take()

		return p.add(&Bool{t.Pos, t.value == "true"})
	case t.is(keyword, "null"):
		p.take()

		return p.add(&Null{t.Pos})
	case t.is(keyword, "not"):
		return p.unary(precedenceNot)
	case t.is(operator, "-"):
		return p.unary(precedenceNegative)
	case t.is(keyword, "case"):
		return p.caseWhen()
	case t.is(punctuation, "("):
		p.take()
		inner, err := p.expression(0)
		if err != nil {
			return nil, err
		}

		return inner, p.expect(punctuation, ")")
	case t.kind == name:
		p.take()
		if p.skip(punctuation, "(") {
			return p.call(t)
		}

		return p.add(&Field{t.Pos, t.value})
	}

	return nil, p.unexpected()
}

// parseNumber gives an integer too large for 64 bits as a decimal.
func parseNumber(t token) (any, error) {
	if n, err := strconv.ParseInt(t.value, 10, 64); err == nil {
		return n, nil
	}
	f, err := strconv.ParseFloat(t.value, 64)
	if err != nil {
		return nil, fail(t, "number", "Number is too large.")
	}

	return f, nil
}

func (p *parser) unary(precedence int) (Node, error) {
	op := p.take()
	operand, err := p.expression(precedence)
	if err != nil {
		return nil, err
	}

	return p.add(&Unary{op.Pos, op.value, operand})
}

func (p *parser) operation(left Node, precedence int) (Node, error) {
	op := p.take()
	negated := false

	switch op.value {
	case "is":
		negated = p.skip(keyword, "not")
		if err := p.expect(keyword, "null"); err != nil {
			return nil, err
		}

		return p.add(&IsNull{op.Pos, left, negated})
	case "not":
		negated = true
		if !p.next().is(keyword, "in") && !p.next().is(keyword, "like") {
			return nil, fail(p.next(), "expected", "Expected 'in' or 'like' after 'not'.", "expected", "in")
		}
		op.value = p.take().value
	}

	switch op.value {
	case "in":
		if err := p.expect(punctuation, "("); err != nil {
			return nil, err
		}
		items, err := p.list()
		if err != nil {
			return nil, err
		}

		return p.add(&In{op.Pos, left, items, negated})
	case "like":
		pattern, err := p.expression(precedence)
		if err != nil {
			return nil, err
		}

		return p.add(&Like{op.Pos, left, pattern, negated})
	}

	right, err := p.expression(precedence)
	if err != nil {
		return nil, err
	}

	return p.add(&Binary{op.Pos, op.value, left, right})
}

// list reads one or more expressions up to the closing parenthesis.
func (p *parser) list() ([]Node, error) {
	var items []Node
	for {
		item, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		if !p.skip(punctuation, ",") {
			return items, p.expect(punctuation, ")")
		}
	}
}

func (p *parser) caseWhen() (Node, error) {
	node := &Case{Pos: p.take().Pos}
	for p.skip(keyword, "when") {
		condition, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect(keyword, "then"); err != nil {
			return nil, err
		}
		result, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		node.Whens = append(node.Whens, When{condition, result})
	}
	if node.Whens == nil {
		return nil, fail(p.next(), "expected", "Expected 'when' after 'case' (only searched case is supported).", "expected", "when")
	}
	if p.skip(keyword, "else") {
		var err error
		if node.Else, err = p.expression(0); err != nil {
			return nil, err
		}
	}
	if err := p.expect(keyword, "end"); err != nil {
		return nil, err
	}

	return p.add(node)
}

// call reads the arguments of a function, after its opening parenthesis.
func (p *parser) call(at token) (Node, error) {
	function := strings.ToLower(at.value)
	switch function {
	case "cast":
		return p.cast(at)
	case "extract":
		unit, err := p.unit("Extract", extractUnits)
		if err != nil {
			return nil, err
		}
		operand, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect(punctuation, ")"); err != nil {
			return nil, err
		}

		return p.add(&Extract{at.Pos, unit, operand})
	case "date_diff":
		unit, err := p.unit("date_diff", diffUnits)
		if err != nil {
			return nil, err
		}
		later, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect(punctuation, ","); err != nil {
			return nil, err
		}
		earlier, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect(punctuation, ")"); err != nil {
			return nil, err
		}

		return p.add(&DateDiff{at.Pos, unit, later, earlier})
	case "date_trunc":
		unit, err := p.unit("date_trunc", wholeUnits)
		if err != nil {
			return nil, err
		}
		operand, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect(punctuation, ")"); err != nil {
			return nil, err
		}

		return p.add(&DateTrunc{at.Pos, unit, operand})
	case "date_add":
		unit, err := p.unit("date_add", wholeUnits)
		if err != nil {
			return nil, err
		}
		count, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect(punctuation, ","); err != nil {
			return nil, err
		}
		operand, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect(punctuation, ")"); err != nil {
			return nil, err
		}

		return p.add(&DateAdd{at.Pos, unit, count, operand})
	case "total":
		if p.kind == OfField {
			break
		}
		operand, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if err := p.expect(punctuation, ")"); err != nil {
			return nil, err
		}

		return p.add(&Total{at.Pos, operand})
	}

	if slices.Contains(aggregates, function) {
		if p.kind == OfSummary && slices.ContainsFunc(Functions, func(f Function) bool { return f.Name == function }) {
			return p.aggregate(at, function)
		}

		return nil, fail(at, "aggregate", fmt.Sprintf(
			"Aggregate function '%s' is not allowed in expressions; define a metric with this aggregation instead.", function))
	}
	known, ok := functions[function]
	if !ok {
		return nil, fail(at, "function", fmt.Sprintf("Unknown function '%s'.", at.value))
	}
	var args []Node
	if !p.skip(punctuation, ")") {
		var err error
		if args, err = p.list(); err != nil {
			return nil, err
		}
	}
	if fewest, most := known.fewest, known.most; len(args) < fewest || len(args) > most {
		expected := fmt.Sprintf("exactly %d", fewest)
		if fewest != most {
			expected = fmt.Sprintf("between %d and %d", fewest, most)
		}

		return nil, fail(at, "arguments", fmt.Sprintf("Function '%s' expects %s argument(s), got %d.", function, expected, len(args)),
			"fewest", fewest, "most", most, "given", len(args))
	}

	return p.add(&Call{at.Pos, function, args})
}

// aggregate reads what a summary is of: an expression over the fields, or all the rows.
func (p *parser) aggregate(at token, function string) (Node, error) {
	if function == "count" && (p.skip(operator, "*") || p.next().is(punctuation, ")")) {
		if err := p.expect(punctuation, ")"); err != nil {
			return nil, err
		}

		return p.add(&Aggregate{Pos: at.Pos, Function: function})
	}
	p.kind = OfField
	operand, err := p.expression(0)
	p.kind = OfSummary
	if err != nil {
		return nil, err
	}
	if err := p.expect(punctuation, ")"); err != nil {
		return nil, err
	}

	return p.add(&Aggregate{Pos: at.Pos, Function: function, Operand: operand})
}

func (p *parser) cast(at token) (Node, error) {
	operand, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	if err := p.expect(keyword, "as"); err != nil {
		return nil, err
	}
	target, err := p.oneOf("Cast type", castTypes)
	if err != nil {
		return nil, err
	}
	if err := p.expect(punctuation, ")"); err != nil {
		return nil, err
	}

	return p.add(&Cast{at.Pos, operand, target})
}

// unit reads the first argument of a date function and the comma after it.
func (p *parser) unit(function string, units []string) (string, error) {
	unit, err := p.oneOf(function+" unit", units)
	if err != nil {
		return "", err
	}

	return unit, p.expect(punctuation, ",")
}

func (p *parser) oneOf(what string, allowed []string) (string, error) {
	t := p.next()
	value := strings.ToLower(t.value)
	if t.kind != name || !slices.Contains(allowed, value) {
		return "", fail(t, "word", fmt.Sprintf("%s must be one of: %s.", what, strings.Join(allowed, ", ")), "allowed", strings.Join(allowed, ", "))
	}
	p.take()

	return value, nil
}
