package expr

import (
	"fmt"
	"strings"
)

// ParseMetric reads the expression of a metric made of others, such as "revenue / orders".
// Its names are metrics, which are numbers, and so is its result.
func ParseMetric(source string) (Node, error) {
	node, err := parse(source, true)
	if err != nil {
		return nil, err
	}

	return node, checkNumber(node)
}

func checkNumber(node Node) error {
	switch node := node.(type) {
	case *Number, *Null, *Field:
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
		switch node.Name {
		case "abs", "ceil", "coalesce", "floor", "nullif", "round":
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
	return fail(token{Pos: node.At()}, fmt.Sprintf("A metric is calculated with the numbers of other metrics: expected %s here.", wanted))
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
