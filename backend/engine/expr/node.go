// Package expr reads the expressions people write in calculated fields, such as
// "round(total / nullif(items, 0), 2)".
//
// The language is the security boundary: it has no SELECT, no semicolon, no comment and
// no quoted identifier, so nothing beyond a value over fields of the model can be said.
package expr

// Pos is where something was written, counted from 1.
type Pos struct{ Line, Col int }

func (p Pos) At() Pos { return p }

// Node is one of the pointer types below.
type Node interface{ At() Pos }

type (
	// Number holds an int64, or a float64 when written with a decimal point.
	Number struct {
		Pos
		Value any
	}
	Text struct {
		Pos
		Value string
	}
	Bool struct {
		Pos
		Value bool
	}
	Null struct{ Pos }

	// Field names a field of the model, never a column.
	Field struct {
		Pos
		Name string
	}
	Unary struct {
		Pos
		Op      string // - not
		Operand Node
	}
	Binary struct {
		Pos
		Op          string // + - * / % = <> < <= > >= and or
		Left, Right Node
	}
	IsNull struct {
		Pos
		Operand Node
		Negated bool
	}
	In struct {
		Pos
		Operand Node
		Items   []Node // never empty
		Negated bool
	}
	Like struct {
		Pos
		Operand, Pattern Node
		Negated          bool
	}
	Case struct {
		Pos
		Whens []When // never empty
		Else  Node   // or nil
	}
	Cast struct {
		Pos
		Operand Node
		Type    string // number text date
	}
	Extract struct {
		Pos
		Unit    string // year quarter month day hour minute second week weekday
		Operand Node
	}
	// DateDiff is End - Start in whole units of the calendar.
	DateDiff struct {
		Pos
		Unit       string // day month year
		End, Start Node
	}
	// DateTrunc is the first day of the week, month, quarter or year a day is in.
	DateTrunc struct {
		Pos
		Unit    string // day week month quarter year
		Operand Node
	}
	// DateAdd is the day that comes Count units after another, or before it.
	DateAdd struct {
		Pos
		Unit           string // as in DateTrunc
		Count, Operand Node
	}
	// Total is a value over all the rows of the question, whatever its groups are. Only the
	// expression of a metric may have one.
	Total struct {
		Pos
		Operand Node
	}
	// Aggregate puts rows together, inside the expression of a metric of a question.
	Aggregate struct {
		Pos
		Function string // the name of an aggregation, as it is written: sum, count_distinct
		Operand  Node   // over the fields, or nil for all the rows
		As       string // the metric to write in its place, after somebody made one
	}
	// Call is one of the functions the language allows, in lower case.
	Call struct {
		Pos
		Name string
		Args []Node
	}
)

type When struct{ Condition, Result Node }

// Fields lists the names an expression reads, each once, in the order they appear.
func Fields(node Node) []string {
	var names []string
	seen := map[string]bool{}
	var walk func(Node)
	walk = func(node Node) {
		if field, ok := node.(*Field); ok && !seen[field.Name] {
			seen[field.Name] = true
			names = append(names, field.Name)
		}
		for _, child := range Children(node) {
			walk(child)
		}
	}
	walk(node)

	return names
}

// Children are the operands of an expression, in order.
func Children(node Node) []Node {
	switch node := node.(type) {
	case *Unary:
		return []Node{node.Operand}
	case *Binary:
		return []Node{node.Left, node.Right}
	case *IsNull:
		return []Node{node.Operand}
	case *In:
		return append([]Node{node.Operand}, node.Items...)
	case *Like:
		return []Node{node.Operand, node.Pattern}
	case *Case:
		var nodes []Node
		for _, when := range node.Whens {
			nodes = append(nodes, when.Condition, when.Result)
		}
		if node.Else != nil {
			nodes = append(nodes, node.Else)
		}

		return nodes
	case *Cast:
		return []Node{node.Operand}
	case *Total:
		return []Node{node.Operand}
	case *Aggregate:
		if node.Operand == nil {
			return nil
		}

		return []Node{node.Operand}
	case *Extract:
		return []Node{node.Operand}
	case *DateDiff:
		return []Node{node.End, node.Start}
	case *DateTrunc:
		return []Node{node.Operand}
	case *DateAdd:
		return []Node{node.Count, node.Operand}
	case *Call:
		return node.Args
	}

	return nil
}
