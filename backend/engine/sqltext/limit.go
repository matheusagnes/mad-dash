package sqltext

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"app/engine/failure"
)

// TrimSemicolon takes the semicolon that ends the statement away, with the comments
// after it, so that the statement can go inside another one.
func TrimSemicolon(sql, engine string) (string, error) {
	pieces, err := Split(sql, engine)
	if err != nil {
		return "", err
	}
	end := len(sql)
	for i := len(pieces) - 1; i >= 0; i-- {
		piece := pieces[i]
		end -= len(piece.Text)
		code := strings.TrimSpace(piece.Text)
		if piece.Kind == Comment || piece.Kind == Code && code == "" {
			continue
		}
		if piece.Kind == Code && strings.HasSuffix(code, ";") {
			sql = sql[:end+strings.LastIndexByte(piece.Text, ';')]
		}
		break
	}

	return strings.TrimRight(sql, " \t\r\n"), nil
}

// Limited makes the statement return at most one row more than limit: that row tells
// that there was more. The limit goes in the statement itself where it can. Around it,
// MariaDB forgets the order, and MySQL refuses two columns with the same name.
func Limited(sql, engine string, limit int) (string, error) {
	sql, err := TrimSemicolon(strings.TrimSpace(sql), engine)
	if err != nil {
		return "", err
	}
	rows := max(1, limit) + 1
	if engine == "sqlsrv" {
		// Neither WITH nor ORDER BY can go inside another statement there.
		return fmt.Sprintf("SET ROWCOUNT %d;\n%s", rows, sql), nil
	}
	if engine == "oracle" || engine == "firebird" || engine == "sybase" {
		return part(sql, engine, 0, rows)
	}
	tokens, err := Dialects(engine)[0].Tokens(sql)
	if err != nil {
		return "", err
	}

	tokens = outermost(tokens)
	end := len(sql)
	for i := range tokens {
		if followsLimit(tokens[i:]) {
			end, tokens = tokens[i].Offset, tokens[:i]
			break
		}
	}
	switch own := indexLimit(tokens); {
	case engine == "clickhouse" && slices.ContainsFunc(tokens, isSetOperation):
		// A limit at the end would be of the last SELECT only.
	case own >= 0:
		if number, ok := limitNumber(tokens[own+1:]); ok {
			return lower(sql, number, rows), nil
		}
	case !hasOtherLimit(tokens, engine):
		// The first line break ends a comment on the last line.
		return strings.TrimSpace(fmt.Sprintf("%s\nLIMIT %d\n%s", sql[:end], rows, sql[end:])), nil
	}

	return fmt.Sprintf("SELECT * FROM (%s\n) AS __md LIMIT %d", sql, rows), nil
}

// WithNamed puts named SELECTs, written as "name as (…)", before the ones that the statement
// has.
func WithNamed(sql, engine, named string) (string, error) {
	if engine == "sybase" {
		return "", failure.New(failure.Invalid, "This database has no WITH, which reading a model by its name needs.",
			failure.Details("reason", "with_not_supported"))
	}
	tokens, err := Dialects(engine)[0].Tokens(sql)
	if err != nil {
		return "", err
	}
	if !startsWith(tokens, "with") {
		return "WITH " + named + "\n" + sql, nil
	}
	last := tokens[0]
	if len(tokens) > 2 && tokens[1].Is("recursive") && !tokens[2].Is("as") && !tokens[2].Is("(") { // or it is a name
		last = tokens[1]
	}
	at := last.Offset + len(last.Text)

	return sql[:at] + " " + named + "," + sql[at:], nil
}

// outermost leaves out what is in parentheses.
func outermost(tokens []Token) []Token {
	var outer []Token
	depth := 0
	for _, t := range tokens {
		if t.Is(")") {
			depth--
		}
		if depth == 0 {
			outer = append(outer, t)
		}
		if t.Is("(") {
			depth++
		}
	}

	return outer
}

// followsLimit recognizes the clauses that come after LIMIT.
func followsLimit(tokens []Token) bool {
	for _, clause := range []string{
		"for update", "for share", "for key share", "for no key", "lock in share mode", "procedure analyse", "with lock",
	} {
		if startsWith(tokens, strings.Fields(clause)...) {
			return true
		}
	}

	return startsWith(tokens, "settings") && len(tokens) > 2 && tokens[1].Kind == Word && tokens[2].Is("=")
}

func startsWith(tokens []Token, words ...string) bool {
	if len(tokens) < len(words) {
		return false
	}
	for i, word := range words {
		if !tokens[i].Is(word) {
			return false
		}
	}

	return true
}

// indexLimit does not take a column for the clause: MySQL needs no quotes in t.limit.
func indexLimit(tokens []Token) int {
	for i, t := range tokens {
		if t.Is("limit") && (i == 0 || !tokens[i-1].Is(".")) {
			return i
		}
	}

	return -1
}

// limitNumber finds the number of rows in what follows LIMIT, when it is one of the usual
// ways to write it: 5, 5 OFFSET 2 and 2, 5.
func limitNumber(tokens []Token) (rows Token, ok bool) {
	switch {
	case len(tokens) == 1, len(tokens) == 3 && tokens[1].Is("offset"):
		rows = tokens[0]
	case len(tokens) == 3 && tokens[1].Is(","):
		rows = tokens[2]
	}

	return rows, rows.Text != "" && strings.Trim(rows.Text, "0123456789") == ""
}

func lower(sql string, number Token, rows int) string {
	if own, err := strconv.Atoi(number.Text); err == nil && own <= rows {
		return sql
	}

	return sql[:number.Offset] + strconv.Itoa(rows) + sql[number.Offset+len(number.Text):]
}

// hasOtherLimit recognizes what limits the rows in other words and cannot be followed by
// LIMIT.
func hasOtherLimit(tokens []Token, engine string) bool {
	for i, t := range tokens[:max(0, len(tokens)-1)] {
		next := tokens[i+1]
		value := next.Kind == Number || next.Kind == Symbol && strings.Contains("?:${(", next.Text)
		switch {
		case engine == "firebird" && (t.Is("rows") || (t.Is("first") || t.Is("skip")) && value && i > 0 && tokens[i-1].Is("select")),
			t.Is("fetch") && (next.Is("first") || next.Is("next")),
			t.Is("offset") && value && engine != "pgsql" && engine != "redshift",
			t.Is("top") && value && i > 0 && (tokens[i-1].Is("select") || tokens[i-1].Is("distinct")):
			return true
		}
	}

	return false
}

func isSetOperation(t Token) bool { return t.Is("union") || t.Is("intersect") || t.Is("except") }
