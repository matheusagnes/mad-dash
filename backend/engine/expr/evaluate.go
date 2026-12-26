package expr

import "math"

// Evaluate gives the number of the expression of a metric, from the numbers that its names have.
// Nil is a number that nobody knows, and is treated as a database does: what is made with it is
// not known either, and so is a division by zero.
func Evaluate(node Node, of func(name string) *float64) *float64 {
	switch node := node.(type) {
	case *Number:
		switch value := node.Value.(type) {
		case int64:
			return new(float64(value))
		case float64:
			return &value
		}
	case *Field:
		return of(node.Name)
	case *Unary:
		if value := Evaluate(node.Operand, of); value != nil {
			return new(-*value)
		}
	case *Binary:
		left, right := Evaluate(node.Left, of), Evaluate(node.Right, of)
		if left == nil || right == nil {
			return nil
		}

		return operate(node.Op, *left, *right)
	case *Case:
		for _, when := range node.Whens {
			if holds := isTrue(when.Condition, of); holds != nil && *holds {
				return Evaluate(when.Result, of)
			}
		}
		if node.Else != nil {
			return Evaluate(node.Else, of)
		}
	case *Call:
		return call(node, of)
	}

	return nil
}

func operate(op string, left, right float64) *float64 {
	result := 0.0
	switch op {
	case "+":
		result = left + right
	case "-":
		result = left - right
	case "*":
		result = left * right
	case "/":
		result = left / right
	case "%":
		result = math.Mod(left, right)
	}

	return known(result)
}

func known(value float64) *float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}

	return &value
}

func call(node *Call, of func(string) *float64) *float64 {
	first := Evaluate(node.Args[0], of)
	switch node.Name {
	case "coalesce":
		for _, argument := range node.Args {
			if value := Evaluate(argument, of); value != nil {
				return value
			}
		}

		return nil
	case "nullif":
		if second := Evaluate(node.Args[1], of); first != nil && second != nil && *first == *second {
			return nil
		}

		return first
	}
	if first == nil {
		return nil
	}
	switch node.Name {
	case "abs":
		return new(math.Abs(*first))
	case "floor":
		return new(math.Floor(*first))
	case "ceil":
		return new(math.Ceil(*first))
	case "round":
		scale := 1.0
		if len(node.Args) > 1 {
			decimals := Evaluate(node.Args[1], of)
			if decimals == nil {
				return nil
			}
			scale = math.Pow(10, *decimals)
		}

		return known(math.Round(*first*scale) / scale)
	}

	return nil
}

// isTrue is nil when nobody knows, which chooses nothing.
func isTrue(node Node, of func(string) *float64) *bool {
	switch node := node.(type) {
	case *Bool:
		return &node.Value
	case *Unary:
		if value := isTrue(node.Operand, of); value != nil {
			return new(!*value)
		}
	case *IsNull:
		return new((Evaluate(node.Operand, of) == nil) != node.Negated)
	case *In:
		value := Evaluate(node.Operand, of)
		if value == nil {
			return nil
		}
		unknown := false
		for _, item := range node.Items {
			switch one := Evaluate(item, of); {
			case one == nil:
				unknown = true
			case *one == *value:
				return new(!node.Negated)
			}
		}
		if unknown {
			return nil
		}

		return new(node.Negated)
	case *Binary:
		if node.Op == "and" || node.Op == "or" {
			return both(node.Op == "or", isTrue(node.Left, of), isTrue(node.Right, of))
		}
		left, right := Evaluate(node.Left, of), Evaluate(node.Right, of)
		if left == nil || right == nil {
			return nil
		}
		switch node.Op {
		case "=":
			return new(*left == *right)
		case "<>":
			return new(*left != *right)
		case "<":
			return new(*left < *right)
		case "<=":
			return new(*left <= *right)
		case ">":
			return new(*left > *right)
		case ">=":
			return new(*left >= *right)
		}
	}

	return nil
}

// both joins two answers. One of them may be enough: decides is the one that is.
func both(decides bool, left, right *bool) *bool {
	switch {
	case left != nil && *left == decides, right != nil && *right == decides:
		return &decides
	case left == nil || right == nil:
		return nil
	}

	return new(!decides)
}
