package expr

// Function describes one to whoever writes an expression.
type Function struct {
	Name  string `json:"name"`
	Group string `json:"group"` // text number date empty summary
	// Arguments are what goes in the parentheses, in order. One with ? may be left out, and
	// there may be more like one with ….
	Arguments []string `json:"arguments"`
	// Units are the words that the first argument, or the last of a cast, may be.
	Units []string `json:"units,omitempty"`
	// Gives is a type of a field, or empty for the one of what it is made of.
	Gives string `json:"gives,omitempty"`

	fewest, most int  // how many arguments. Without them the parser reads it in a way of its own
	metrics      bool // may be in the expression of a metric
}

// Functions are all of the language, by group. Only the expression of a metric has total, and
// only the one of a question has the summaries.
var Functions = []Function{
	{Name: "case", Group: "empty", Arguments: []string{"when", "then", "else?"}, metrics: true},
	{Name: "coalesce", Group: "empty", Arguments: []string{"value", "other…"}, fewest: 2, most: 32, metrics: true},
	{Name: "nullif", Group: "empty", Arguments: []string{"value", "empty"}, fewest: 2, most: 2, metrics: true},
	{Name: "cast", Group: "empty", Arguments: []string{"value", "type"}, Units: castTypes},

	{Name: "concat", Group: "text", Arguments: []string{"text", "other…"}, Gives: "string", fewest: 2, most: 32},
	{Name: "lower", Group: "text", Arguments: []string{"text"}, Gives: "string", fewest: 1, most: 1},
	{Name: "upper", Group: "text", Arguments: []string{"text"}, Gives: "string", fewest: 1, most: 1},
	{Name: "trim", Group: "text", Arguments: []string{"text"}, Gives: "string", fewest: 1, most: 1},
	{Name: "length", Group: "text", Arguments: []string{"text"}, Gives: "number", fewest: 1, most: 1},
	{Name: "substr", Group: "text", Arguments: []string{"text", "start", "length?"}, Gives: "string", fewest: 2, most: 3},
	{Name: "left", Group: "text", Arguments: []string{"text", "length"}, Gives: "string", fewest: 2, most: 2},
	{Name: "right", Group: "text", Arguments: []string{"text", "length"}, Gives: "string", fewest: 2, most: 2},
	{Name: "text_before", Group: "text", Arguments: []string{"text", "part"}, Gives: "string", fewest: 2, most: 2},
	{Name: "text_after", Group: "text", Arguments: []string{"text", "part"}, Gives: "string", fewest: 2, most: 2},
	{Name: "replace", Group: "text", Arguments: []string{"text", "part", "by"}, Gives: "string", fewest: 3, most: 3},
	{Name: "contains", Group: "text", Arguments: []string{"text", "part"}, Gives: "boolean", fewest: 2, most: 2},
	{Name: "starts_with", Group: "text", Arguments: []string{"text", "part"}, Gives: "boolean", fewest: 2, most: 2},
	{Name: "ends_with", Group: "text", Arguments: []string{"text", "part"}, Gives: "boolean", fewest: 2, most: 2},

	{Name: "today", Group: "date", Arguments: []string{}, Gives: "date"},
	{Name: "extract", Group: "date", Arguments: []string{"unit", "date"}, Units: extractUnits, Gives: "number"},
	{Name: "date_trunc", Group: "date", Arguments: []string{"unit", "date"}, Units: wholeUnits, Gives: "date"},
	{Name: "date_add", Group: "date", Arguments: []string{"unit", "count", "date"}, Units: wholeUnits, Gives: "date"},
	{Name: "date_diff", Group: "date", Arguments: []string{"unit", "end", "start"}, Units: diffUnits, Gives: "number"},

	{Name: "round", Group: "number", Arguments: []string{"number", "decimals?"}, Gives: "number", fewest: 1, most: 2, metrics: true},
	{Name: "floor", Group: "number", Arguments: []string{"number"}, Gives: "number", fewest: 1, most: 1, metrics: true},
	{Name: "ceil", Group: "number", Arguments: []string{"number"}, Gives: "number", fewest: 1, most: 1, metrics: true},
	{Name: "abs", Group: "number", Arguments: []string{"number"}, Gives: "number", fewest: 1, most: 1, metrics: true},
	{Name: "sign", Group: "number", Arguments: []string{"number"}, Gives: "number", fewest: 1, most: 1},
	{Name: "sqrt", Group: "number", Arguments: []string{"number"}, Gives: "number", fewest: 1, most: 1},
	{Name: "power", Group: "number", Arguments: []string{"number", "exponent"}, Gives: "number", fewest: 2, most: 2},
	{Name: "exp", Group: "number", Arguments: []string{"number"}, Gives: "number", fewest: 1, most: 1},
	{Name: "ln", Group: "number", Arguments: []string{"number"}, Gives: "number", fewest: 1, most: 1},
	{Name: "log10", Group: "number", Arguments: []string{"number"}, Gives: "number", fewest: 1, most: 1},
	{Name: "greatest", Group: "number", Arguments: []string{"value", "other…"}, fewest: 2, most: 8},
	{Name: "least", Group: "number", Arguments: []string{"value", "other…"}, fewest: 2, most: 8},

	{Name: "sum", Group: "summary", Arguments: []string{"number"}, Gives: "number"},
	{Name: "avg", Group: "summary", Arguments: []string{"number"}, Gives: "number"},
	{Name: "count", Group: "summary", Arguments: []string{"value?"}, Gives: "number"},
	{Name: "count_distinct", Group: "summary", Arguments: []string{"value"}, Gives: "number"},
	{Name: "min", Group: "summary", Arguments: []string{"value"}},
	{Name: "max", Group: "summary", Arguments: []string{"value"}},
	{Name: "median", Group: "summary", Arguments: []string{"number"}, Gives: "number"},
	{Name: "stddev", Group: "summary", Arguments: []string{"number"}, Gives: "number"},
	{Name: "variance", Group: "summary", Arguments: []string{"number"}, Gives: "number"},
	{Name: "total", Group: "summary", Arguments: []string{"number"}, Gives: "number"},
}

// Kind is what an expression is for, which decides what may be in it.
type Kind string

const (
	OfField   Kind = "field"   // a value for each row, over the fields
	OfMetric  Kind = "metric"  // over the metrics of a model
	OfSummary Kind = "summary" // over the metrics, and over summaries of the fields: a metric of a question
)

// Has tells whether an expression of this kind may use a function.
func (k Kind) Has(f *Function) bool {
	switch k {
	case OfMetric:
		return f.metrics || f.Name == "total"
	case OfSummary: // the fields inside a summary take all of them
		return true
	}

	return f.Group != "summary"
}

// functions are the ones that are read as a list of arguments.
var functions = func() map[string]*Function {
	named := map[string]*Function{}
	for i := range Functions {
		if f := &Functions[i]; f.most > 0 || f.Name == "today" {
			named[f.Name] = f
		}
	}

	return named
}()

// TypeOf is the type of what an expression gives, as far as its text tells, from the types of
// the fields. It is empty when nothing tells.
func TypeOf(node Node, of func(name string) string) string {
	first := func(nodes ...Node) string {
		for _, node := range nodes {
			if kind := TypeOf(node, of); node != nil && kind != "" {
				return kind
			}
		}

		return ""
	}
	switch node := node.(type) {
	case *Number, *Extract, *DateDiff, *Total:
		return "number"
	case *Aggregate:
		if node.Function == "min" || node.Function == "max" {
			return TypeOf(node.Operand, of)
		}

		return "number"
	case *Text:
		return "string"
	case *Bool, *IsNull, *In, *Like:
		return "boolean"
	case *DateTrunc, *DateAdd:
		return "date"
	case *Field:
		return of(node.Name)
	case *Unary:
		if node.Op == "not" {
			return "boolean"
		}

		return "number"
	case *Binary:
		if precedences[node.Op] > precedenceComparison {
			return "number"
		}

		return "boolean"
	case *Cast:
		if node.Type == "text" {
			return "string"
		}

		return node.Type
	case *Case:
		var results []Node
		for _, when := range node.Whens {
			results = append(results, when.Result)
		}

		return first(append(results, node.Else)...)
	case *Call:
		if gives := functions[node.Name].Gives; gives != "" {
			return gives
		}

		return first(node.Args...)
	}

	return ""
}
