package flow

import (
	"fmt"
	"slices"
	"strings"

	"app/engine/lineage"
	"app/engine/sqltext"
)

const (
	maxBlocks = 50
	maxParts  = 100 // of one block: columns, conditions
	maxName   = 63
	maxSQL    = 100_000
)

// Write gives the query of some blocks: each one is a part of its WITH, after the ones that it reads. A
// block of SQL that is alone is the query as somebody wrote it.
func Write(f *Flow) (string, error) {
	ordered, err := f.ordered()
	if err != nil {
		return "", err
	}
	result := f.Find(f.Result)
	if len(ordered) == 1 && result.Kind == SQL {
		return result.SQL, nil
	}
	with, err := parts(ordered)

	return with + "SELECT * FROM " + quoted(result.ID), err
}

// parts is the WITH of some blocks.
func parts(ordered []*Block) (string, error) {
	if len(ordered) == 0 {
		return "", nil
	}
	parts := make([]string, len(ordered))
	for i, block := range ordered {
		body, err := block.body()
		if err != nil {
			return "", err
		}
		parts[i] = quoted(block.ID) + " AS (\n" + body + "\n)"
	}
	with := "WITH " + strings.Join(parts, ",\n") + "\n"
	if len(with) > maxSQL {
		return "", &Problem{"", "long", "The query of these blocks is too long."}
	}

	return with, nil
}

// Until is the part of a flow that one of its blocks is made of.
func (f *Flow) Until(id string) (*Flow, error) {
	block := f.Find(id)
	if block == nil {
		return nil, &Problem{id, "missing", fmt.Sprintf("There is no block %q.", id)}
	}
	needed := map[string]bool{}
	var need func(b *Block)
	need = func(b *Block) {
		if needed[strings.ToLower(b.ID)] {
			return
		}
		needed[strings.ToLower(b.ID)] = true
		for _, from := range b.reads() {
			if other := f.Find(from); other != nil {
				need(other)
			}
		}
	}
	need(block)

	return &Flow{Result: block.ID, Blocks: slices.DeleteFunc(slices.Clone(f.Blocks), func(b Block) bool { return !needed[strings.ToLower(b.ID)] })}, nil
}

// Loose are the blocks that nothing in the result comes from.
func (f *Flow) Loose() []string {
	used, err := f.Until(f.Result)
	if err != nil {
		return nil
	}
	var loose []string
	for _, block := range f.Blocks {
		if used.Find(block.ID) == nil {
			loose = append(loose, block.ID)
		}
	}

	return loose
}

// ordered are the blocks that are not tables, each after the ones that it reads and otherwise as they
// came.
func (f *Flow) ordered() ([]*Block, error) {
	if len(f.Blocks) > maxBlocks {
		return nil, &Problem{"", "many", fmt.Sprintf("There are more than %d blocks.", maxBlocks)}
	}
	seen := map[string]bool{}
	for i := range f.Blocks {
		block := &f.Blocks[i]
		if !isName(block.ID) {
			return nil, &Problem{block.ID, "name", fmt.Sprintf("A block needs a name with at most %d characters.", maxName)}
		}
		if seen[strings.ToLower(block.ID)] {
			return nil, &Problem{block.ID, "repeated", fmt.Sprintf("Two blocks have the name %q.", block.ID)}
		}
		seen[strings.ToLower(block.ID)] = true
	}
	if f.Find(f.Result) == nil {
		return nil, &Problem{f.Result, "result", "Choose the block that the table is made of."}
	}

	var ordered []*Block
	state := map[*Block]int{} // 1 while what it reads is being placed, 2 when it is in its place
	var place func(block *Block) error
	place = func(block *Block) error {
		switch {
		case state[block] == 2 || block.Kind == Table:
			return nil
		case state[block] == 1:
			return &Problem{block.ID, "cycle", fmt.Sprintf("The block %q would read itself.", block.ID)}
		}
		state[block] = 1
		for _, from := range block.reads() {
			other := f.Find(from)
			if other == nil && block.Kind == SQL {
				continue // a table that nobody put in the drawing
			}
			if other == nil || block.Kind != SQL && other.ID != from {
				return &Problem{block.ID, "missing", fmt.Sprintf("The block %q reads %q, which is not there.", block.ID, from)}
			}
			if err := place(other); err != nil {
				return err
			}
		}
		state[block] = 2
		ordered = append(ordered, block)

		return nil
	}
	for i := range f.Blocks {
		if err := place(&f.Blocks[i]); err != nil {
			return nil, err
		}
	}

	return ordered, nil
}

// reads are the blocks that it says that it reads, or the tables of its text.
func (b *Block) reads() []string {
	if b.Kind == SQL {
		return lineage.Tables(b.SQL, engine)
	}

	return b.From
}

// body is the SELECT of a block. Read knows each of these forms.
func (b *Block) body() (string, error) {
	refuse := func(reason, message string, args ...any) (string, error) {
		return "", &Problem{b.ID, reason, fmt.Sprintf(message, args...)}
	}
	if b.Kind == SQL {
		text := statement(b.SQL)
		if !isWhole(text, false) {
			return refuse("sql", "The SQL of %q is not one whole query.", b.ID)
		}

		return text, nil
	}
	from := 1
	if b.Kind == Join {
		from = 2
	}
	if len(b.From) != from {
		return refuse("from", "Choose what the block %q reads.", b.ID)
	}
	if max(len(b.Conditions), len(b.Columns), len(b.Calculations), len(b.On), len(b.By), len(b.Summaries)) > maxParts {
		return refuse("many", "The block %q has more than %d parts.", b.ID, maxParts)
	}

	var parts []string
	switch b.Kind {
	case Filter:
		for _, condition := range b.Conditions {
			text, ok := condition.text()
			if !ok {
				return refuse("condition", "A condition of %q is not finished.", b.ID)
			}
			parts = append(parts, "("+text+")")
		}
		if len(parts) == 0 {
			return refuse("condition", "The block %q has no condition.", b.ID)
		}

		return "SELECT * FROM " + quoted(b.From[0]) + " WHERE " + strings.Join(parts, b.between()), nil
	case Columns:
		parts, ok := named(b.Columns, "")
		if !ok || len(parts) == 0 {
			return refuse("columns", "Choose the columns of %q, each with a name of its own.", b.ID)
		}

		return "SELECT " + strings.Join(parts, ", ") + " FROM " + quoted(b.From[0]), nil
	case Calculate:
		for _, one := range b.Calculations {
			text := strings.TrimSpace(one.Expression)
			if !isName(one.As) || !isWhole(text, true) {
				return refuse("calculation", "A calculation of %q is not finished.", b.ID)
			}
			parts = append(parts, "("+text+") AS "+quoted(one.As))
		}
		if len(parts) == 0 {
			return refuse("calculation", "The block %q calculates nothing.", b.ID)
		}

		return "SELECT *, " + strings.Join(parts, ", ") + " FROM " + quoted(b.From[0]), nil
	case Join:
		brings, ok := named(b.Columns, "r.")
		if !ok {
			return refuse("columns", "Choose the columns of %q, each with a name of its own.", b.ID)
		}
		for _, match := range b.On {
			if !isName(match.Left) || !isName(match.Right) {
				return refuse("on", "Choose the columns that %q joins by.", b.ID)
			}
			parts = append(parts, "l."+quoted(match.Left)+" = r."+quoted(match.Right))
		}
		if len(parts) == 0 || joins[b.Join] == "" {
			return refuse("on", "Choose the columns that %q joins by.", b.ID)
		}

		return "SELECT " + strings.Join(append([]string{"l.*"}, brings...), ", ") + " FROM " + quoted(b.From[0]) + " AS l " +
			joins[b.Join] + " " + quoted(b.From[1]) + " AS r ON " + strings.Join(parts, " AND "), nil
	case Group:
		var places []string
		for i, by := range b.By {
			if !isName(by.Column) || !isName(by.As) || by.Unit != "" && !slices.Contains(units, by.Unit) {
				return refuse("by", "Choose what %q groups by.", b.ID)
			}
			column := quoted(by.Column)
			if by.Unit != "" {
				column = "date_trunc('" + by.Unit + "', " + column + ")"
			}
			parts = append(parts, column+" AS "+quoted(by.As))
			places = append(places, fmt.Sprint(i+1))
		}
		for _, summary := range b.Summaries {
			text, ok := summary.text()
			if !ok {
				return refuse("summary", "A summary of %q is not finished.", b.ID)
			}
			parts = append(parts, text)
		}
		if len(parts) == 0 {
			return refuse("by", "Choose what %q groups by.", b.ID)
		}
		grouped := ""
		if len(places) > 0 {
			grouped = " GROUP BY " + strings.Join(places, ", ")
		}

		return "SELECT " + strings.Join(parts, ", ") + " FROM " + quoted(b.From[0]) + grouped, nil
	}

	return refuse("kind", "There is no kind of block %q.", b.Kind)
}

func (b *Block) between() string {
	if b.Any {
		return " OR "
	}

	return " AND "
}

func named(columns []Column, before string) ([]string, bool) {
	parts := make([]string, len(columns))
	for i, column := range columns {
		if !isName(column.Name) || !isName(column.As) || slices.ContainsFunc(columns[:i], func(c Column) bool { return same(c.As, column.As) }) {
			return nil, false
		}
		parts[i] = before + quoted(column.Name)
		if column.As != column.Name {
			parts[i] += " AS " + quoted(column.As)
		}
	}

	return parts, true
}

func (c *Condition) text() (string, bool) {
	if c.Expression != "" {
		text := strings.TrimSpace(c.Expression)

		return text, isWhole(text, true)
	}
	if !isName(c.Column) {
		return "", false
	}
	column := quoted(c.Column)
	values := make([]string, len(c.Values))
	for i, value := range c.Values {
		var ok bool
		if values[i], ok = value.text(); !ok {
			return "", false
		}
	}
	switch n := len(values); {
	case c.Op == "is_null" && n == 0:
		return column + " IS NULL", true
	case c.Op == "is_not_null" && n == 0:
		return column + " IS NOT NULL", true
	case c.Op == "in" && n > 0:
		return column + " IN (" + strings.Join(values, ", ") + ")", true
	case c.Op == "not_in" && n > 0:
		return column + " NOT IN (" + strings.Join(values, ", ") + ")", true
	case c.Op == "between" && n == 2:
		return column + " BETWEEN " + values[0] + " AND " + values[1], true
	case comparisons[c.Op] != "" && n == 1:
		return column + " " + comparisons[c.Op] + " " + values[0], true
	case searches[c.Op] != "" && n == 1 && c.Values[0].Type == "text":
		return searches[c.Op] + "(lower(" + column + "), lower(" + values[0] + "))", true
	}

	return "", false
}

func (v *Value) text() (string, bool) {
	switch v.Type {
	case "text":
		return "'" + strings.ReplaceAll(v.Text, "'", "''") + "'", !strings.Contains(v.Text, "\x00")
	case "number":
		return v.Text, number.MatchString(v.Text)
	case "boolean":
		return v.Text, v.Text == "true" || v.Text == "false"
	}

	return "", false
}

func (s *Summary) text() (string, bool) {
	if !isName(s.As) || !slices.Contains(summaries, s.Function) || (s.Function == "count") != (s.Column == "") || s.Column != "" && !isName(s.Column) {
		return "", false
	}
	switch s.Function {
	case "count":
		return "count(*) AS " + quoted(s.As), true
	case "count_distinct":
		return "count(DISTINCT " + quoted(s.Column) + ") AS " + quoted(s.As), true
	}

	return s.Function + "(" + quoted(s.Column) + ") AS " + quoted(s.As), true
}

func isName(name string) bool {
	return name != "" && len([]rune(name)) <= maxName && !strings.ContainsAny(name, "\x00\r\n")
}

func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// statement is a query without what may only come at the end of the last one.
func statement(sql string) string {
	sql = strings.TrimSpace(sql)
	if trimmed, err := sqltext.TrimSemicolon(sql, engine); err == nil {
		sql = strings.TrimSpace(trimmed)
	}

	return sql
}

// isWhole tells whether a text can be put in parentheses without ending them before its end. In an
// expression, which has no line of its own, a comment could take them away.
func isWhole(text string, expression bool) bool {
	pieces, err := sqltext.Split(text, engine)
	if err != nil || text == "" || len(text) > maxSQL {
		return false
	}
	depth, code := 0, false
	for _, piece := range pieces {
		if piece.Kind == sqltext.Comment && expression {
			return false
		}
		if piece.Kind != sqltext.Code {
			code = code || piece.Kind == sqltext.Quoted

			continue
		}
		code = code || strings.TrimSpace(piece.Text) != ""
		for _, letter := range piece.Text {
			switch letter {
			case '(':
				depth++
			case ')':
				depth--
			case ';':
				return false
			}
			if depth < 0 {
				return false
			}
		}
	}

	return depth == 0 && code
}
