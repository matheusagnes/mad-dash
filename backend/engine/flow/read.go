package flow

import (
	"fmt"
	"slices"
	"strings"

	"app/engine/lineage"
	"app/engine/sqltext"
)

// Read shows a query as blocks. One that Write would not give back letter by letter is a single block of SQL.
func Read(sql string) *Flow {
	if f := read(sql); f != nil {
		if written, err := Write(f); err == nil && written == sql {
			return f
		}
	}
	whole := &Flow{Blocks: []Block{{Kind: SQL, SQL: sql}}}
	whole.connect()
	id := "query"
	for n := 2; whole.Find(id) != nil; n++ {
		id = fmt.Sprintf("query_%d", n)
	}
	block := &whole.Blocks[slices.IndexFunc(whole.Blocks, func(b Block) bool { return b.Kind == SQL })]
	block.ID, whole.Result = id, id

	return whole
}

func read(sql string) *Flow {
	closing, err := parentheses(sql)
	if err != nil {
		return nil
	}
	f, r := &Flow{}, &reader{text: sql, closing: closing}
	if r.next("WITH ") {
		for {
			id, ok := r.name()
			if !ok || !r.next(" AS ") {
				return nil
			}
			inside, ok := r.group()
			if !ok || len(inside) < 3 || inside[0] != '\n' || inside[len(inside)-1] != '\n' {
				return nil
			}
			block := blockOf(inside[1 : len(inside)-1])
			block.ID = id
			f.Blocks = append(f.Blocks, block)
			if !r.next(",\n") {
				break
			}
		}
		if !r.next("\n") {
			return nil
		}
	}
	var ok bool
	if !r.next("SELECT * FROM ") {
		return nil
	}
	if f.Result, ok = r.name(); !ok || !r.done() {
		return nil
	}
	f.connect()

	return f
}

// connect says what the blocks of SQL read, and puts in the flow the tables that nobody made.
func (f *Flow) connect() {
	var tables []Block
	add := func(name string) string {
		if block := f.Find(name); block != nil {
			return block.ID
		}
		if at := slices.IndexFunc(tables, func(b Block) bool { return same(b.ID, name) }); at >= 0 {
			return tables[at].ID
		}
		tables = append(tables, Block{ID: name, Kind: Table, From: []string{}})

		return name
	}
	for _, block := range f.Blocks {
		if block.Kind != SQL {
			for _, from := range block.From {
				add(from)
			}
		}
	}
	if f.Result != "" {
		add(f.Result)
	}
	for i := range f.Blocks {
		if block := &f.Blocks[i]; block.Kind == SQL {
			block.From = []string{}
			for _, name := range lineage.Tables(block.SQL, engine) {
				if !strings.Contains(name, ".") {
					block.From = append(block.From, add(name))
				}
			}
		}
	}
	f.Blocks = append(tables, f.Blocks...)
}

// blockOf is the block that writes this SELECT, or one of SQL.
func blockOf(body string) Block {
	if closing, err := parentheses(body); err == nil {
		for _, form := range []func(*reader) (Block, bool){filterOf, calculateOf, joinOf, columnsOf, groupOf} {
			block, ok := form(&reader{text: body, closing: closing})
			if !ok {
				continue
			}
			if written, err := block.body(); err == nil && written == body {
				return block
			}
		}
	}

	return Block{Kind: SQL, SQL: body}
}

func filterOf(r *reader) (Block, bool) {
	from, ok := "", r.next("SELECT * FROM ")
	if ok {
		from, ok = r.name()
	}
	if !ok || !r.next(" WHERE ") {
		return Block{}, false
	}
	block := Block{Kind: Filter, From: []string{from}}
	for {
		text, ok := r.group()
		if !ok {
			return Block{}, false
		}
		block.Conditions = append(block.Conditions, conditionOf(text))
		if r.next(" OR ") {
			block.Any = true
		} else if !r.next(" AND ") {
			return block, r.done()
		}
	}
}

func calculateOf(r *reader) (Block, bool) {
	block := Block{Kind: Calculate}
	if !r.next("SELECT *") {
		return block, false
	}
	for r.next(", ") {
		text, ok := r.group()
		if !ok || !r.next(" AS ") {
			return block, false
		}
		as, ok := r.name()
		if !ok {
			return block, false
		}
		block.Calculations = append(block.Calculations, Calculation{as, text})
	}

	return block, r.from(&block) && r.done()
}

func joinOf(r *reader) (Block, bool) {
	block := Block{Kind: Join, Join: "left"}
	if !r.next("SELECT l.*") {
		return block, false
	}
	for r.next(", r.") {
		column, ok := r.column()
		if !ok {
			return block, false
		}
		block.Columns = append(block.Columns, column)
	}
	if !r.from(&block) || !r.next(" AS l ") {
		return block, false
	}
	if !r.next("LEFT JOIN ") {
		if block.Join = "inner"; !r.next("INNER JOIN ") {
			return block, false
		}
	}
	right, ok := r.name()
	if !ok || !r.next(" AS r ON ") {
		return block, false
	}
	block.From = append(block.From, right)
	for {
		var match Match
		if !r.next("l.") {
			return block, false
		}
		if match.Left, ok = r.name(); !ok || !r.next(" = r.") {
			return block, false
		}
		if match.Right, ok = r.name(); !ok {
			return block, false
		}
		block.On = append(block.On, match)
		if !r.next(" AND ") {
			return block, r.done()
		}
	}
}

func columnsOf(r *reader) (Block, bool) {
	block := Block{Kind: Columns}
	if !r.next("SELECT ") {
		return block, false
	}
	for {
		column, ok := r.column()
		if !ok {
			return block, false
		}
		block.Columns = append(block.Columns, column)
		if !r.next(", ") {
			return block, r.from(&block) && r.done()
		}
	}
}

func groupOf(r *reader) (Block, bool) {
	block := Block{Kind: Group}
	if !r.next("SELECT ") {
		return block, false
	}
	for {
		if !r.grouped(&block) {
			return block, false
		}
		if !r.next(", ") {
			break
		}
	}
	if !r.from(&block) {
		return block, false
	}
	if r.next(" GROUP BY ") {
		r.at = len(r.text) // the places are compared when it is written again
	}

	return block, r.done()
}

// grouped reads one column of the answer of a group.
func (r *reader) grouped(block *Block) bool {
	if name, ok := r.name(); ok {
		as, ok := r.as()
		block.By = append(block.By, By{Column: name, As: as})

		return ok
	}
	if r.next("date_trunc('") {
		unit, rest, ok := strings.Cut(r.text[r.at:], "', ")
		if !ok {
			return false
		}
		r.at = len(r.text) - len(rest)
		column, ok := r.name()
		if !ok || !r.next(")") {
			return false
		}
		as, ok := r.as()
		block.By = append(block.By, By{Column: column, Unit: unit, As: as})

		return ok
	}
	if r.next("count(*)") {
		as, ok := r.as()
		block.Summaries = append(block.Summaries, Summary{Function: "count", As: as})

		return ok
	}
	for _, function := range summaries {
		if function == "count" {
			continue // only of the rows, and that was read
		}
		opens := function + "("
		if function == "count_distinct" {
			opens = "count(DISTINCT "
		}
		if !r.next(opens) {
			continue
		}
		column, ok := r.name()
		if !ok || !r.next(")") {
			return false
		}
		as, ok := r.as()
		block.Summaries = append(block.Summaries, Summary{function, column, as})

		return ok
	}

	return false
}

// conditionOf is a comparison that a form can show, or the text as it is.
func conditionOf(text string) Condition {
	if condition, ok := comparisonOf(text); ok {
		if written, ok := condition.text(); ok && written == text {
			return condition
		}
	}

	return Condition{Expression: text}
}

func comparisonOf(text string) (c Condition, ok bool) {
	r := &reader{text: text}
	for op, function := range searches {
		if !r.next(function + "(lower(") {
			continue
		}
		if c.Op = op; !r.compared(&c) || !r.next("), lower(") || !r.value(&c) || !r.next("))") {
			return c, false
		}

		return c, r.done()
	}
	if !r.compared(&c) {
		return c, false
	}
	switch {
	case r.next(" IS NULL"):
		c.Op = "is_null"
	case r.next(" IS NOT NULL"):
		c.Op = "is_not_null"
	case r.next(" BETWEEN "):
		if c.Op = "between"; !r.value(&c) || !r.next(" AND ") || !r.value(&c) {
			return c, false
		}
	case r.next(" IN ("), r.next(" NOT IN ("):
		c.Op = "in"
		if strings.HasSuffix(text[:r.at], " NOT IN (") {
			c.Op = "not_in"
		}
		for more := true; more; more = r.next(", ") {
			if !r.value(&c) {
				return c, false
			}
		}
		if !r.next(")") {
			return c, false
		}
	default:
		for op, sign := range comparisons {
			if r.next(" " + sign + " ") {
				c.Op = op

				return c, r.value(&c) && r.done()
			}
		}

		return c, false
	}

	return c, r.done()
}

// reader goes through a text that is expected to be as Write leaves it.
type reader struct {
	text    string
	at      int
	closing map[int]int // where each open parenthesis closes
}

func (r *reader) done() bool { return r.at == len(r.text) }

func (r *reader) next(text string) bool {
	if !strings.HasPrefix(r.text[r.at:], text) {
		return false
	}
	r.at += len(text)

	return true
}

// within reads something between quotes, where the quote itself is written twice.
func (r *reader) within(quote byte) (string, bool) {
	if r.done() || r.text[r.at] != quote {
		return "", false
	}
	for i := r.at + 1; i < len(r.text); i++ {
		if r.text[i] != quote {
			continue
		}
		if i+1 < len(r.text) && r.text[i+1] == quote {
			i++

			continue
		}
		mark := string(quote)
		inside := strings.ReplaceAll(r.text[r.at+1:i], mark+mark, mark)
		r.at = i + 1

		return inside, true
	}

	return "", false
}

func (r *reader) name() (string, bool) { return r.within('"') }

func (r *reader) as() (string, bool) {
	if !r.next(" AS ") {
		return "", false
	}

	return r.name()
}

func (r *reader) column() (Column, bool) {
	name, ok := r.name()
	if !ok || !strings.HasPrefix(r.text[r.at:], ` AS "`) {
		return Column{name, name}, ok
	}
	as, ok := r.as()

	return Column{name, as}, ok
}

func (r *reader) compared(c *Condition) (ok bool) {
	c.Column, ok = r.name()

	return ok
}

func (r *reader) from(block *Block) bool {
	if !r.next(" FROM ") {
		return false
	}
	name, ok := r.name()
	block.From = []string{name}

	return ok
}

// group reads what is between a parenthesis and the one that closes it.
func (r *reader) group() (string, bool) {
	end, ok := r.closing[r.at]
	if !ok {
		return "", false
	}
	inside := r.text[r.at+1 : end]
	r.at = end + 1

	return inside, true
}

func (r *reader) value(c *Condition) bool {
	if text, ok := r.within('\''); ok {
		c.Values = append(c.Values, Value{"text", text})

		return true
	}
	end := strings.IndexAny(r.text[r.at:], " ,)")
	if end < 0 {
		end = len(r.text) - r.at
	}
	value := Value{"number", r.text[r.at : r.at+end]}
	if value.Text == "true" || value.Text == "false" {
		value.Type = "boolean"
	}
	r.at += end
	c.Values = append(c.Values, value)

	return value.Text != ""
}

// parentheses tells where each one that is open in the code closes.
func parentheses(sql string) (map[int]int, error) {
	pieces, err := sqltext.Split(sql, engine)
	if err != nil {
		return nil, err
	}
	closing := map[int]int{}
	var open []int
	at := 0
	for _, piece := range pieces {
		if piece.Kind == sqltext.Code {
			for i := range len(piece.Text) {
				switch piece.Text[i] {
				case '(':
					open = append(open, at+i)
				case ')':
					if len(open) > 0 {
						closing[open[len(open)-1]] = at + i
						open = open[:len(open)-1]
					}
				}
			}
		}
		at += len(piece.Text)
	}

	return closing, nil
}
