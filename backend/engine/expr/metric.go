package expr

import (
	"fmt"
	"strings"
)

// ParseMetric reads the expression of a metric made of others, such as "revenue / orders".
// Its names are metrics, which are numbers, and so is its result.
func ParseMetric(source string) (Node, error) {
	return parseChecked(source, OfMetric)
}

// ParseSummary reads the expression of a metric of a question. Besides metrics, it has
// summaries of the fields, such as "sum(total) / count(*)".
func ParseSummary(source string) (Node, error) {
	return parseChecked(source, OfSummary)
}

func parseChecked(source string, kind Kind) (Node, error) {
	node, err := parse(source, kind)
	if err != nil {
		return nil, err
	}

	return node, checkNumber(node)
}

// ParseAs reads an expression of any kind.
func ParseAs(source string, kind Kind) (Node, error) {
	if kind == OfField {
		return Parse(source)
	}

	return parseChecked(source, kind)
}

// Aggregates are the summaries of an expression, in order.
func Aggregates(node Node) []*Aggregate {
	if found, ok := node.(*Aggregate); ok {
		return []*Aggregate{found}
	}
	var all []*Aggregate
	for _, child := range Children(node) {
		all = append(all, Aggregates(child)...)
	}

	return all
}

// CheckSummaries refuses a summary of what does not add up, from the types of the fields. The
// first and the last day are the whole of an expression, as no number is made of them.
func CheckSummaries(node Node, of func(name string) string) error {
	for _, summary := range Aggregates(node) {
		if summary.Operand == nil || summary.Function == "count" || summary.Function == "count_distinct" {
			continue
		}
		switch TypeOf(summary.Operand, of) {
		case "", "number":
			continue
		case "date", "datetime":
			if summary.Function == "min" || summary.Function == "max" {
				if summary == node {
					continue
				}

				return Refuse(summary, "date_alone", fmt.Sprintf("%s(…) of a date gives a date, so it has to be the whole formula.", summary.Function))
			}
		}

		return Refuse(summary.Operand, "needs_number", fmt.Sprintf("%s(…) needs numbers here.", summary.Function))
	}

	return nil
}

func checkNumber(node Node) error {
	switch node := node.(type) {
	case *Number, *Null, *Field, *Aggregate:
		return nil
	case *Unary:
		if node.Op == "-" {
			return checkNumber(node.Operand)
		}
	case *Binary:
		if strings.Contains("+-*/%", node.Op) {
			return checkEach(checkNumber, node.Left, node.Right)
		}
	case *Total:
		return checkNumber(node.Operand)
	case *Case:
		for _, when := range node.Whens {
			if err := checkCondition(when.Condition); err != nil {
				return err
			}
			if err := checkNumber(when.Result); err != nil {
				return err
			}
		}
		if node.Else != nil {
			return checkNumber(node.Else)
		}

		return nil
	case *Call:
		if functions[node.Name].metrics {
			return checkEach(checkNumber, node.Args...)
		}
	}

	return misplaced(node, "a number")
}

func checkCondition(node Node) error {
	switch node := node.(type) {
	case *Bool:
		return nil
	case *Unary:
		if node.Op == "not" {
			return checkCondition(node.Operand)
		}
	case *Binary:
		switch node.Op {
		case "and", "or":
			return checkEach(checkCondition, node.Left, node.Right)
		case "=", "<>", "<", "<=", ">", ">=":
			return checkEach(checkNumber, node.Left, node.Right)
		}
	case *IsNull:
		return checkNumber(node.Operand)
	case *In:
		return checkEach(checkNumber, Children(node)...)
	}

	return misplaced(node, "a condition")
}

func checkEach(check func(Node) error, nodes ...Node) error {
	for _, node := range nodes {
		if err := check(node); err != nil {
			return err
		}
	}

	return nil
}

func misplaced(node Node, wanted string) error {
	reason := "needs_number"
	if wanted == "a condition" {
		reason = "needs_condition"
	}

	return fail(token{Pos: node.At()}, reason, fmt.Sprintf("A metric is calculated with the numbers of other metrics: expected %s here.", wanted))
}

// Metrics lists the metrics an expression reads for each group, and the ones it reads for
// all the rows, inside a total.
func Metrics(node Node) (groups, totals []string) {
	switch node := node.(type) {
	case *Field:
		return []string{node.Name}, nil
	case *Total:
		return nil, Fields(node)
	}
	for _, child := range Children(node) {
		some, all := Metrics(child)
		groups, totals = append(groups, some...), append(totals, all...)
	}

	return groups, totals
}
