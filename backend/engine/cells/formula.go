package cells

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// node is a part of a formula. It gives nil, a float64, a string, a bool, an area or a problem.
type node func(*calculator) any

// area is the values of a range such as A1:B9.
type area []any

// maxDepth is for the parentheses of a formula.
const maxDepth = 50

var (
	token     = regexp.MustCompile(`\A(?:[\p{L}_$][\p{L}0-9_.$]*|[0-9]+(?:\.[0-9]+)?|\.[0-9]+|"(?:[^"]|"")*"|<=|>=|<>|[-+*/^%&()=<>:,;])`)
	reference = regexp.MustCompile(`\A\$?([A-Za-z]{1,2})\$?([0-9]{1,4})\z`)
)

type parser struct {
	source string
	token  string // empty at the end
	why    problem
	depth  int
}

// parse reads what comes after the =. The node of one that is wrong only gives the problem.
func parse(source string) node {
	p := &parser{source: source}
	p.next()
	read := p.comparison()
	if p.token != "" {
		p.fail(wrong)
	}
	if p.why != "" {
		return func(*calculator) any { return p.why }
	}

	return read
}

func (p *parser) next() {
	p.source = strings.TrimLeft(p.source, " \t\n\r\u00a0")
	p.token = token.FindString(p.source)
	if p.token == "" && p.source != "" {
		p.fail(wrong)
	}
	p.source = p.source[len(p.token):]
}

// fail keeps the first problem, and ends the reading.
func (p *parser) fail(why problem) node {
	if p.why == "" {
		p.why = why
	}
	p.token, p.source = "", ""

	return nil
}

func (p *parser) take(token string) bool {
	if p.token != token {
		return false
	}
	p.next()

	return true
}

// chain reads parts of the same strength, from the left.
func (p *parser) chain(part func() node, apply func(operator string, left, right any) any, operators ...string) node {
	left := part()
	for {
		operator := ""
		for _, one := range operators {
			if p.token == one {
				operator = one
			}
		}
		if operator == "" {
			return left
		}
		p.next()
		before, right := left, part()
		left = func(c *calculator) any {
			a := before(c)
			if _, failed := a.(problem); failed {
				return a
			}
			b := right(c)
			if _, failed := b.(problem); failed {
				return b
			}

			return apply(operator, a, b)
		}
	}
}

func (p *parser) comparison() node {
	if p.depth++; p.depth > maxDepth {
		return p.fail(wrong)
	}
	defer func() { p.depth-- }()

	return p.chain(p.text, compare, "=", "<>", "<", "<=", ">", ">=")
}

func (p *parser) text() node    { return p.chain(p.sum, join, "&") }
func (p *parser) sum() node     { return p.chain(p.product, calculate, "+", "-") }
func (p *parser) product() node { return p.chain(p.power, calculate, "*", "/") }
func (p *parser) power() node   { return p.chain(p.signed, calculate, "^") }

// signed holds tighter than a power, as in every spreadsheet: =-2^2 is 4.
func (p *parser) signed() node {
	sign, isSigned := 1.0, false
	for p.token == "-" || p.token == "+" {
		if p.token == "-" {
			sign = -sign
		}
		isSigned = true
		p.next()
	}
	value := p.value()
	for p.take("%") {
		sign, isSigned = sign/100, true
	}
	if !isSigned {
		return value
	}

	return func(c *calculator) any { return calculate("*", value(c), sign) }
}

func (p *parser) value() node {
	token := p.token
	switch {
	case token == "":
		return p.fail(wrong)
	case token == "(":
		p.next()
		value := p.comparison()
		if !p.take(")") {
			return p.fail(wrong)
		}

		return value
	case token[0] == '"':
		p.next()
		text := strings.ReplaceAll(token[1:len(token)-1], `""`, `"`)

		return func(*calculator) any { return text }
	case token[0] == '.' || token[0] >= '0' && token[0] <= '9':
		p.next()
		number, err := strconv.ParseFloat(token, 64)
		if err != nil {
			return p.fail(noNumber)
		}

		return func(*calculator) any { return number }
	}
	p.next()
	if row, column, is := place(token); is {
		if !p.take(":") {
			return func(c *calculator) any { return c.read(row, column) }
		}
		toRow, toColumn, is := place(p.token)
		if !is {
			return p.fail(wrong)
		}
		p.next()

		return func(c *calculator) any {
			return c.area(min(row, toRow), min(column, toColumn), max(row, toRow), max(column, toColumn))
		}
	}
	if !p.take("(") {
		return p.fail(noName)
	}

	return p.call(strings.ToUpper(token))
}

// place reads A1 and $A$1, from zero.
func place(token string) (row, column int, is bool) {
	parts := reference.FindStringSubmatch(token)
	if parts == nil {
		return 0, 0, false
	}
	for _, letter := range strings.ToUpper(parts[1]) {
		column = column*26 + int(letter-'A') + 1
	}
	row, _ = strconv.Atoi(parts[2])

	return row - 1, column - 1, true
}

// number of what a formula has in the place of one. An empty cell is zero.
func number(value any) (float64, problem) {
	switch value := value.(type) {
	case nil:
		return 0, ""
	case float64:
		return value, ""
	case bool:
		if value {
			return 1, ""
		}

		return 0, ""
	case problem:
		return 0, value
	}

	return 0, noValue
}

func calculate(operator string, left, right any) any {
	a, why := number(left)
	if why != "" {
		return why
	}
	b, why := number(right)
	if why != "" {
		return why
	}
	switch operator {
	case "+":
		return a + b
	case "-":
		return a - b
	case "*":
		return a * b
	case "^":
		return math.Pow(a, b)
	}
	if b == 0 {
		return byZero
	}

	return a / b
}

func join(_ string, left, right any) any {
	text := ""
	for _, value := range []any{left, right} {
		switch value := value.(type) {
		case nil:
		case string:
			text += value
		case float64:
			text += strconv.FormatFloat(value, 'f', -1, 64)
		default:
			return noValue
		}
	}
	// A cell that repeats another one grows twice as much in each.
	if len(text) > 4*maxText {
		return tooMuch
	}

	return text
}

func compare(operator string, left, right any) any {
	order := 0
	a, isText := left.(string)
	b, areTexts := right.(string)
	switch {
	case isText && areTexts:
		order = strings.Compare(strings.ToLower(a), strings.ToLower(b))
	case isText && right == nil:
		order = len(a)
	case areTexts && left == nil:
		order = -len(b)
	case isText != areTexts:
		return operator == "<>" // a number and a text are never the same
	default:
		x, why := number(left)
		if why != "" {
			return why
		}
		y, why := number(right)
		if why != "" {
			return why
		}
		if x < y {
			order = -1
		} else if x > y {
			order = 1
		}
	}
	switch operator {
	case "=":
		return order == 0
	case "<>":
		return order != 0
	case "<":
		return order < 0
	case "<=":
		return order <= 0
	case ">":
		return order > 0
	}

	return order >= 0
}
