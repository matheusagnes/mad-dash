package expr

import (
	"strconv"
	"strings"
)

// A longer line is broken where the language has words to begin another.
const lineWidth = 72

// Format writes an expression again, with the spaces, the lines and the parentheses that it
// needs. What cannot be read stays as it is.
func Format(source string, kind Kind) string {
	node, err := parse(source, kind)
	if err != nil {
		return source
	}
	written := Write(node)
	// Parentheses that say what was already so can go over the limit of the nesting.
	if _, err := parse(written, kind); err != nil {
		return source
	}

	return written
}

// Write is the text of an expression.
func Write(node Node) string { return written(node, 0, 0) }

// written puts parentheses around what holds its operands less than around does.
func written(node Node, around, indent int) string {
	text, holds := layout(node, indent)
	if holds > 0 && holds <= around {
		return "(" + text + ")"
	}

	return text
}

// text has how tightly the expression holds its operands, or zero for one that nothing can
// take apart.
func layout(node Node, indent int) (string, int) {
	inside := func(node Node) string { return written(node, 0, indent) }
	negated := func(negated bool, word string) string {
		if negated {
			return " not " + word
		}

		return " " + word
	}
	switch node := node.(type) {
	case *Number:
		switch value := node.Value.(type) {
		case int64:
			return strconv.FormatInt(value, 10), 0
		case float64:
			digits := strconv.FormatFloat(value, 'f', -1, 64)
			if !strings.Contains(digits, ".") {
				digits += ".0"
			}

			return digits, 0
		}
	case *Text:
		return "'" + strings.ReplaceAll(node.Value, "'", "''") + "'", 0
	case *Bool:
		return strconv.FormatBool(node.Value), 0
	case *Null:
		return "null", 0
	case *Field:
		return node.Name, 0
	case *Unary:
		if node.Op == "not" {
			return "not " + written(node.Operand, precedenceNot-1, indent), precedenceNot
		}
		operand := written(node.Operand, precedenceNegative-1, indent)
		if strings.HasPrefix(operand, "-") {
			operand = " " + operand
		}

		return "-" + operand, precedenceNegative
	case *Binary:
		return binary(node, indent)
	case *IsNull:
		word := " is null"
		if node.Negated {
			word = " is not null"
		}

		return written(node.Operand, precedenceComparison, indent) + word, precedenceComparison
	case *In:
		return written(node.Operand, precedenceComparison, indent) + negated(node.Negated, "in") +
			" (" + list(node.Items, indent) + ")", precedenceComparison
	case *Like:
		return written(node.Operand, precedenceComparison, indent) + negated(node.Negated, "like") +
			" " + written(node.Pattern, precedenceComparison, indent), precedenceComparison
	case *Case:
		return cases(node, indent), 0
	case *Cast:
		return "cast(" + inside(node.Operand) + " as " + node.Type + ")", 0
	case *Extract:
		return "extract(" + node.Unit + ", " + inside(node.Operand) + ")", 0
	case *DateDiff:
		return "date_diff(" + node.Unit + ", " + inside(node.End) + ", " + inside(node.Start) + ")", 0
	case *DateTrunc:
		return "date_trunc(" + node.Unit + ", " + inside(node.Operand) + ")", 0
	case *DateAdd:
		return "date_add(" + node.Unit + ", " + inside(node.Count) + ", " + inside(node.Operand) + ")", 0
	case *Total:
		return "total(" + inside(node.Operand) + ")", 0
	case *Aggregate:
		switch {
		case node.As != "":
			return node.As, 0
		case node.Operand == nil:
			return node.Function + "(*)", 0
		}

		return node.Function + "(" + inside(node.Operand) + ")", 0
	case *Call:
		return node.Name + "(" + list(node.Args, indent) + ")", 0
	}
	panic("expr: a node without a text")
}

func list(nodes []Node, indent int) string {
	items := make([]string, len(nodes))
	for i, node := range nodes {
		items[i] = written(node, 0, indent)
	}

	return strings.Join(items, ", ")
}

func binary(node *Binary, indent int) (string, int) {
	holds := precedences[node.Op]
	left := holds - 1 // what comes first is read first
	if holds == precedenceComparison {
		left = holds
	}
	first, second := written(node.Left, left, indent), written(node.Right, holds, indent)
	between := " "
	if (node.Op == "and" || node.Op == "or") && tooLong(first+" "+node.Op+" "+second, indent) {
		between = newLine(indent)
	}

	return first + between + node.Op + " " + second, holds
}

func cases(node *Case, indent int) string {
	write := func(between, end string, indent int) string {
		out := "case"
		for _, when := range node.Whens {
			out += between + "when " + written(when.Condition, 0, indent) + " then " + written(when.Result, 0, indent)
		}
		if node.Else != nil {
			out += between + "else " + written(node.Else, 0, indent)
		}

		return out + end + "end"
	}
	if line := write(" ", " ", indent); !tooLong(line, indent) {
		return line
	}

	return write(newLine(indent+2), newLine(indent), indent+2)
}

func tooLong(text string, indent int) bool {
	return strings.Contains(text, "\n") || indent+len(text) > lineWidth
}

func newLine(indent int) string { return "\n" + strings.Repeat(" ", indent) }
