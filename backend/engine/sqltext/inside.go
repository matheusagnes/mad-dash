package sqltext

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"app/engine/failure"
)

// Paged is Limited for the rows after the first ones. The statement keeps its own order.
func Paged(sql, engine string, from, limit int) (string, error) {
	if from <= 0 {
		return Limited(sql, engine, limit)
	}

	return part(sql, engine, from, max(1, limit)+1)
}

// PageRow is the last column of the pages of Oracle after the first one, which numbers the
// rows. The transport takes it away.
const PageRow = "__MD_ROW"

// rowsNote is how a query asks for some of its rows in SAP ASE, which has no words to skip the first
// ones, and takes no order inside another query. The transport does it.
const rowsNote = "/*md:rows %d %d*/\n"

// AskRows adds the note, which is about the rows that an earlier one left.
func AskRows(sql string, from, rows int) string {
	sql, skip, most := RowsAsked(sql)
	if most >= 0 {
		rows = max(0, min(rows, most-from))
	}

	return fmt.Sprintf(rowsNote, skip+from, rows) + sql
}

// RowsAsked takes the note away from a query: how many rows it wants after the first ones, or -1
// for all of them. A person may write a note too, which asks for fewer rows and never for more.
func RowsAsked(sql string) (bare string, from, rows int) {
	const most = 1 << 30
	if n, _ := fmt.Sscanf(sql, rowsNote, &from, &rows); n < 2 || from < 0 || rows < 0 || from > most || rows > most {
		return sql, 0, -1
	}
	_, bare, _ = strings.Cut(sql, "\n")

	return bare, from, rows
}

// First keeps so many rows of a statement, for another one to read.
func First(sql, engine string, rows int) (string, error) { return part(sql, engine, 0, rows) }

func part(sql, engine string, from, rows int) (string, error) {
	c, err := clausesOf(sql, engine)
	if err != nil {
		return "", err
	}
	if engine == "sybase" {
		return AskRows(c.sql, from, rows), nil
	}
	if engine == "sqlsrv" {
		page := fmt.Sprintf("OFFSET %d ROWS FETCH NEXT %d ROWS ONLY", from, rows)
		if c.order >= 0 && !c.limited && c.end == len(c.sql) {
			return c.sql + "\n" + page, nil
		}
		with, body := c.inside()

		return fmt.Sprintf("%sSELECT * FROM (%s\n) AS __md ORDER BY (SELECT NULL) %s", with, body, page), nil
	}
	switch {
	case engine == "oracle" && from == 0:
		return fmt.Sprintf("SELECT * FROM (%s\n) WHERE ROWNUM <= %d", c.sql, rows), nil
	case engine == "oracle":
		// OFFSET only came with version 12.
		return fmt.Sprintf(`SELECT * FROM (SELECT "__MD".*, ROWNUM AS "%s" FROM (%s
) "__MD" WHERE ROWNUM <= %d) WHERE "%[1]s" > %[4]d`, PageRow, c.sql, from+rows, from), nil
	case engine == "firebird" && c.limited:
		return fmt.Sprintf("SELECT FIRST %d SKIP %d * FROM (%s\n) AS \"__MD\"", rows, from, c.sql), nil
	case engine == "firebird":
		// A column without a name cannot go inside another statement.
		return strings.TrimSpace(fmt.Sprintf("%s\nROWS %d TO %d\n%s", c.sql[:c.end], from+1, from+rows, c.sql[c.end:])), nil
	}
	if c.own != nil {
		// Around it, MySQL would refuse two columns with the same name.
		own := c.own

		return c.sql[:own.start] + page(engine, min(rows, max(0, own.rows-from)), own.skip+from) + c.sql[own.end:], nil
	}
	if c.limited || engine == "clickhouse" && c.joined {
		return "SELECT * FROM (" + c.sql + "\n) AS __md " + page(engine, rows, from), nil
	}

	return strings.TrimSpace(c.sql[:c.end] + "\n" + page(engine, rows, from) + "\n" + c.sql[c.end:]), nil
}

func page(engine string, rows, from int) string {
	if engine == "trino" || engine == "athena" { // which takes them in this order only
		return fmt.Sprintf("OFFSET %d LIMIT %d", from, rows)
	}

	return fmt.Sprintf("LIMIT %d OFFSET %d", rows, from)
}

// Inside prepares a statement to be read by another one: body goes in its parentheses, and
// with before its SELECT.
func Inside(sql, engine string) (with, body string, err error) {
	c, err := clausesOf(sql, engine)
	if err != nil {
		return "", "", err
	}
	if _, _, rows := RowsAsked(c.sql); rows >= 0 {
		return "", "", failure.New(failure.Invalid, "This database cannot sort or filter the first rows of a query. Take its limit away.",
			failure.Details("reason", "limit_inside"))
	}
	with, body = c.inside()

	return with, body, nil
}

// clauses are where the parts of a statement are that matter to what goes around it.
type clauses struct {
	sql, engine string
	main        int  // where its SELECT starts, after WITH
	order       int  // where its ORDER BY starts, or -1
	end         int  // where the clauses after LIMIT start
	limited     bool // it says how many rows it has
	joined      bool // it is a UNION, or the like
	own         *ownLimit
}

// ownLimit is a LIMIT that a statement ends with, in numbers, and where it is.
type ownLimit struct{ rows, skip, start, end int }

func ownLimitOf(tokens []Token) *ownLimit {
	i := indexLimit(tokens)
	if i < 0 || slices.ContainsFunc(tokens[:i], func(t Token) bool { return t.Is("offset") }) {
		return nil
	}
	after := tokens[i+1:]
	rows, ok := limitNumber(after)
	if !ok {
		return nil
	}
	skip := Token{Text: "0"}
	if len(after) == 3 {
		if skip = after[2]; after[1].Is(",") {
			skip = after[0]
		}
	}
	last := after[len(after)-1]
	own := &ownLimit{start: tokens[i].Offset, end: last.Offset + len(last.Text)}
	var err error
	if own.rows, err = strconv.Atoi(rows.Text); err != nil {
		return nil
	}
	if own.skip, err = strconv.Atoi(skip.Text); err != nil {
		return nil
	}

	return own
}

func clausesOf(sql, engine string) (*clauses, error) {
	sql, err := TrimSemicolon(strings.TrimSpace(sql), engine)
	if err != nil {
		return nil, err
	}
	tokens, err := Dialects(engine)[0].Tokens(sql)
	if err != nil {
		return nil, err
	}
	tokens = outermost(tokens)
	c := &clauses{sql: sql, engine: engine, order: -1, end: len(sql)}
	if len(tokens) > 0 && tokens[0].Is("with") {
		if i := slices.IndexFunc(tokens, func(t Token) bool { return t.Is("select") }); i > 0 {
			c.main = tokens[i].Offset
		}
	}
	for i := range tokens {
		if followsLimit(tokens[i:]) || engine == "sqlsrv" && startsWith(tokens[i:], "option", "(") {
			c.end, tokens = tokens[i].Offset, tokens[:i]

			break
		}
		// MySQL also writes FOR ORDER BY, about an index.
		if startsWith(tokens[i:], "order", "by") && (i == 0 || !tokens[i-1].Is("for")) {
			c.order = tokens[i].Offset
		}
	}
	of := "" // an OFFSET cannot be there twice
	if engine == "firebird" {
		of = engine
	}
	c.limited = indexLimit(tokens) >= 0 || hasOtherLimit(tokens, of)
	c.own = ownLimitOf(tokens)
	c.joined = slices.ContainsFunc(tokens, isSetOperation)

	return c, nil
}

func (c *clauses) inside() (with, body string) {
	switch {
	case c.engine == "sqlsrv", c.engine == "sybase":
		// WITH cannot go inside another statement there, nor ORDER BY when it has no limit.
		end := c.end
		if c.order >= 0 && !c.limited {
			end = c.order
		}

		return c.sql[:c.main], c.sql[c.main:end]
	case c.engine == "mysql" && c.order >= 0 && !c.limited:
		// MariaDB only keeps the order of a statement that has a limit.
		return "", c.sql[:c.end] + "\nLIMIT 18446744073709551615\n" + c.sql[c.end:]
	}

	return "", c.sql
}
