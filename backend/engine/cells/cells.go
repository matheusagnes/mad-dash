// Package cells is a small spreadsheet that somebody writes in a dashboard: numbers, texts, and
// formulas over the other cells of the same sheet.
package cells

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"app/engine/block"
	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/widget"
)

const (
	MaxColumns = 20
	MaxRows    = 200
	// MaxSheets is how many a dashboard has.
	MaxSheets  = 10
	maxText    = 500
	maxLabel   = 120
	maxDecimal = 6
)

// Sheet is what somebody wrote. A cell is nil, a float64 or a string, and a string that starts
// with = is a formula.
type Sheet struct {
	Columns []Column `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

type Column struct {
	Label  string        `json:"label"`
	Format *model.Format `json:"format,omitzero"`
}

var currency = regexp.MustCompile(`\A[A-Z]{3}\z`)

// Parse reads the decoded JSON of a sheet. It refuses what it would lose.
func Parse(value any, field string) (*Sheet, error) {
	refuse := func(message string, details ...any) error {
		return failure.New(failure.Invalid, message, failure.Details(append([]any{"field", field}, details...)...))
	}
	object, _ := value.(*ordered.Map)
	if object == nil {
		return nil, refuse("A sheet is an object ({columns, rows}).")
	}
	columns, isList := at[[]any](object, "columns")
	if !isList || len(columns) == 0 || len(columns) > MaxColumns {
		return nil, refuse(fmt.Sprintf("A sheet has from 1 to %d columns.", MaxColumns))
	}
	rows, isList := at[[]any](object, "rows")
	if !isList || len(rows) > MaxRows {
		return nil, refuse(fmt.Sprintf("A sheet has up to %d rows.", MaxRows))
	}

	sheet := &Sheet{Columns: make([]Column, len(columns)), Rows: make([][]any, len(rows))}
	for i, value := range columns {
		column, isColumn := value.(*ordered.Map)
		if list, isList := value.([]any); isList && len(list) == 0 {
			column, isColumn = &ordered.Map{}, true // an empty object is read as a list
		}
		if !isColumn {
			return nil, refuse("A column of a sheet is an object ({label, format}).")
		}
		label, _ := at[string](column, "label")
		if sheet.Columns[i].Label = strings.TrimSpace(label); len([]rune(label)) > maxLabel {
			return nil, refuse(fmt.Sprintf("The name of a column has up to %d characters.", maxLabel), "column", Name(i))
		}
		format, _ := at[*ordered.Map](column, "format")
		if format == nil {
			continue
		}
		written, isKnown := formatOf(format)
		if !isKnown {
			return nil, refuse("The format of a column is number, currency or percent.", "column", Name(i))
		}
		sheet.Columns[i].Format = written
	}
	for i, value := range rows {
		row, _ := value.([]any)
		if len(row) > len(columns) {
			return nil, refuse("A row has more cells than there are columns.", "row", i+1)
		}
		sheet.Rows[i] = make([]any, len(columns))
		for j, value := range row {
			switch value := value.(type) {
			case nil:
			case int64:
				sheet.Rows[i][j] = float64(value)
			case float64:
				sheet.Rows[i][j] = value
			case string:
				if len([]rune(value)) > maxText {
					return nil, refuse(fmt.Sprintf("A cell has up to %d characters.", maxText), "cell", Name(j)+strconv.Itoa(i+1))
				}
				if value != "" {
					sheet.Rows[i][j] = value
				}
			default:
				return nil, refuse("A cell is a number or a text.", "cell", Name(j)+strconv.Itoa(i+1))
			}
		}
	}

	return sheet, nil
}

func formatOf(object *ordered.Map) (*model.Format, bool) {
	kind, _ := at[string](object, "kind")
	format := &model.Format{Kind: kind}
	if !slices.Contains([]string{"number", "currency", "percent"}, kind) {
		return nil, false
	}
	if decimals, sent := at[int64](object, "decimals"); sent {
		format.Decimals = new(int(min(max(decimals, 0), maxDecimal)))
	}
	if code, _ := at[string](object, "currency"); kind == "currency" && currency.MatchString(code) {
		format.Currency = code
	}

	return format, true
}

func at[T any](object *ordered.Map, key string) (T, bool) {
	value, _ := object.Get(key)
	typed, is := value.(T)

	return typed, is
}

// Name is the letters of a column: A, B, … Z.
func Name(column int) string { return string(rune('A' + column)) }

// Table is the sheet with its results, for whoever only looks at it.
func (s *Sheet) Table() *block.Table {
	table := &block.Table{Header: block.Header{Type: widget.Table}, Columns: make([]widget.Column, len(s.Columns))}
	keys := make([]string, len(s.Columns))
	for i, column := range s.Columns {
		keys[i] = Name(i)
		table.Columns[i] = widget.Column{Key: keys[i], Label: column.Label, Format: column.Format}
	}
	results := s.Results()
	for i := range table.Columns {
		// A column of numbers goes to the right, whatever is written over or under them.
		if slices.ContainsFunc(results, func(row []any) bool { _, isNumber := row[i].(float64); return isNumber }) {
			table.Columns[i].Align = widget.Right
		}
	}
	table.Rows = block.RowsOf(keys, results)

	return table
}

// Results are the cells with the formulas calculated: nil, a float64 or a string. A formula that
// cannot be calculated gives a word that starts with #, as every spreadsheet does.
func (s *Sheet) Results() [][]any {
	c := &calculator{sheet: s, left: maxReads, done: make([][]any, len(s.Rows)), state: make([][]state, len(s.Rows))}
	for i, row := range s.Rows {
		c.done[i], c.state[i] = make([]any, len(row)), make([]state, len(row))
	}
	for i, row := range s.Rows {
		for j := range row {
			c.cell(i, j)
		}
	}
	for _, row := range c.done {
		for j, value := range row {
			if why, failed := value.(problem); failed {
				row[j] = string(why)
			}
		}
	}

	return c.done
}

// A problem spreads to every cell that needs the one that has it.
type problem string

const (
	wrong    problem = "#ERROR!" // it is not written as a formula
	noName   problem = "#NAME?"
	noCell   problem = "#REF!"
	noValue  problem = "#VALUE!"
	noNumber problem = "#NUM!"
	byZero   problem = "#DIV/0!"
	circular problem = "#CYCLE!"
	tooMuch  problem = "#LIMIT!"
)

type state uint8

const (
	waiting state = iota
	calculating
	calculated
)

// maxReads is how many cells all the formulas of a sheet read together.
const maxReads = 200_000

type calculator struct {
	sheet *Sheet
	done  [][]any
	state [][]state
	left  int
}

func (c *calculator) cell(row, column int) any {
	switch c.state[row][column] {
	case calculating:
		return circular
	case calculated:
		return c.done[row][column]
	}
	value := c.sheet.Rows[row][column]
	if formula, isText := value.(string); isText && strings.HasPrefix(formula, "=") {
		c.state[row][column] = calculating
		value = settled(parse(formula[1:])(c))
	}
	c.done[row][column], c.state[row][column] = value, calculated

	return value
}

// settled is what a cell shows of what its formula gives.
func settled(value any) any {
	switch value := value.(type) {
	case nil:
		return 0.0 // as =A1 gives when A1 is empty
	case bool:
		if value {
			return 1.0
		}

		return 0.0
	case area:
		return noValue
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return noNumber
		}
	}

	return value
}

func (c *calculator) read(row, column int) any {
	if row < 0 || row >= len(c.done) || column < 0 || column >= len(c.done[row]) {
		return noCell
	}
	if c.left--; c.left < 0 {
		return tooMuch
	}

	return c.cell(row, column)
}

// area gives the first problem instead, when there is one.
func (c *calculator) area(row, column, toRow, toColumn int) any {
	var values area
	for i := row; i <= toRow; i++ {
		for j := column; j <= toColumn; j++ {
			value := c.read(i, j)
			if _, failed := value.(problem); failed {
				return value
			}
			values = append(values, value)
		}
	}

	return values
}
