// Package flow shows a query of the lake as blocks that read each other, and writes the blocks as that
// query again. Nothing here is stored: the query is, and a query that would not be written again
// letter by letter is one block.
package flow

import (
	"regexp"
	"slices"
	"strings"
)

type Kind string

const (
	Table     Kind = "table" // its id is the name of the table
	Filter    Kind = "filter"
	Columns   Kind = "columns"
	Calculate Kind = "calculate"
	Join      Kind = "join"
	Group     Kind = "group"
	SQL       Kind = "sql"
)

// Flow has every block that the result is made of.
type Flow struct {
	Blocks []Block `json:"blocks"`
	Result string  `json:"result"` // the id of a block
}

// Block is a table, or something done to the rows of others. Only what is of its kind is filled in.
type Block struct {
	// ID is what the others read it by, and its name in the query.
	ID   string `json:"id"`
	Kind Kind   `json:"kind"`
	// From are the blocks that it reads. A join reads two: every row of the first stays in a left one.
	// The ones of a SQL block come from its text.
	From []string `json:"from"`

	Any        bool        `json:"any,omitzero"` // one condition is enough
	Conditions []Condition `json:"conditions,omitzero"`

	Columns []Column `json:"columns,omitzero"` // the chosen ones, or the ones that a join brings from the second block

	Calculations []Calculation `json:"calculations,omitzero"`

	Join string  `json:"join,omitzero"` // left, inner
	On   []Match `json:"on,omitzero"`

	By        []By      `json:"by,omitzero"`
	Summaries []Summary `json:"summaries,omitzero"`

	SQL string `json:"sql,omitzero"`
}

// Condition compares a column with values, or is what somebody wrote.
type Condition struct {
	Column     string  `json:"column,omitzero"`
	Op         string  `json:"op,omitzero"` // as in the filters of a question
	Values     []Value `json:"values,omitzero"`
	Expression string  `json:"expression,omitzero"`
}

// Value keeps a number with the digits that it was written with.
type Value struct {
	Type string `json:"type"` // text, number, boolean
	Text string `json:"text"`
}

type Column struct {
	Name string `json:"name"`
	As   string `json:"as"`
}

type Calculation struct {
	As         string `json:"as"`
	Expression string `json:"expression"`
}

type Match struct {
	Left  string `json:"left"`
	Right string `json:"right"`
}

// By puts together the rows with the same value, or with a date in the same unit.
type By struct {
	Column string `json:"column"`
	Unit   string `json:"unit,omitzero"`
	As     string `json:"as"`
}

type Summary struct {
	Function string `json:"function"`
	Column   string `json:"column,omitzero"` // count is of the rows, and has none
	As       string `json:"as"`
}

var (
	comparisons = map[string]string{"=": "=", "!=": "<>", ">": ">", ">=": ">=", "<": "<", "<=": "<="}
	searches    = map[string]string{"contains": "contains", "starts_with": "starts_with", "ends_with": "ends_with"}
	units       = []string{"day", "week", "month", "quarter", "year"}
	summaries   = []string{"count", "count_distinct", "sum", "avg", "min", "max", "median"}
	joins       = map[string]string{"left": "LEFT JOIN", "inner": "INNER JOIN"}
	number      = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
)

// engine is the one that all of this is written for.
const engine = "lake"

// Problem is why some blocks are not a query.
type Problem struct {
	Block   string
	Reason  string
	Message string
}

func (p *Problem) Error() string { return "flow: " + p.Message }

// Find gives a block by its id, whatever the case of its letters, or nil.
func (f *Flow) Find(id string) *Block {
	at := slices.IndexFunc(f.Blocks, func(b Block) bool { return same(b.ID, id) })
	if at < 0 {
		return nil
	}

	return &f.Blocks[at]
}

// Names of the lake are the same in any case.
func same(a, b string) bool { return strings.EqualFold(a, b) }
