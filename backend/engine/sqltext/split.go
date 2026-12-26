package sqltext

import (
	"strings"
	"unicode/utf8"

	"app/engine/failure"
)

type Kind int

// The kinds of a Piece, and the ones of a Token.
const (
	Code Kind = iota + 1
	Quoted
	Comment

	Word
	Number
	Symbol
)

// Piece is a stretch of SQL. The pieces of a text, put together, are the text.
type Piece struct {
	Kind Kind
	Text string
}

// Split reads the text as the engine usually does.
func Split(sql, engine string) ([]Piece, error) { return Dialects(engine)[0].Split(sql) }

// Split fails where no server could go on, and where servers disagree on what is code.
func (d Dialect) Split(sql string) ([]Piece, error) {
	if !utf8.ValidString(sql) || strings.ContainsRune(sql, 0) {
		return nil, refuse("invalid_text", "The SQL has characters a database cannot read.")
	}

	var pieces []Piece
	code := 0             // where the code not yet in pieces starts
	escapeString := false // an E'...' came before, with nothing but comments in between
	for i := 0; i < len(sql); {
		end, kind, err := i, Code, error(nil)
		rest := sql[i:]
		switch c := sql[i]; {
		case strings.HasPrefix(rest, "/*"):
			kind = Comment
			if end, err = blockComment(sql, i); err == nil && d.lakehouse && strings.HasPrefix(rest, "/*+") && strings.ContainsAny(sql[i:end], d.quotes) {
				err = refuse("ambiguous_comment", "A hint cannot have quotes.")
			}
		case d.opensLineComment(rest):
			kind = Comment
			if end, err = lineComment(sql, i); err == nil && d.lakehouse && strings.HasSuffix(strings.TrimSuffix(sql[i:end], "\r"), `\`) {
				err = refuse("ambiguous_comment", "A comment cannot end in a backslash.")
			}
		case strings.IndexByte(d.quotes, c) >= 0:
			kind = Quoted
			escapeString = escapeString && c == '\''
			end, err = d.quoted(sql, i, escapeString || strings.IndexByte(d.backslash, c) >= 0)
		case c == '[' && d.brackets:
			kind = Quoted
			end, err = d.bracketed(sql, i)
		case c == '$' && d.dollars != plainDollar:
			if end, err = d.dollarString(sql, i); end > i {
				kind = Quoted
			} else {
				end++
			}
		case strings.IndexByte("$@#:", c) >= 0 && d.variables:
			end, err = variable(sql, i)
		case isWordByte(c):
			end, err = d.word(sql, i)
		default:
			end++
		}
		if err != nil {
			return nil, err
		}

		if kind == Code {
			if d.delimited && strings.HasPrefix(sql[end:], "'") {
				switch strings.ToLower(strings.TrimLeft(sql[i:end], "0123456789")) {
				case "q", "nq":
					return nil, refuse("ambiguous_literal", "Strings written as q'...' are not allowed. Write a quote twice instead.")
				}
			}
			if d.lakehouse && strings.EqualFold(strings.TrimLeft(sql[i:end], "0123456789"), "r") && (strings.HasPrefix(sql[end:], "'") || strings.HasPrefix(sql[end:], `"`)) {
				return nil, refuse("ambiguous_literal", "Strings written as r'...' are not allowed. Write a backslash twice instead.")
			}
			// Before version 15, 1e'...' is the number 1 and an escape string.
			opensEscape := d.escapeStrings && strings.EqualFold(strings.TrimLeft(sql[i:end], "0123456789"), "e") && strings.HasPrefix(sql[end:], "'")
			escapeString = opensEscape || escapeString && isBlank(sql[i])
		} else {
			if code < i {
				pieces = append(pieces, Piece{Code, sql[code:i]})
			}
			pieces = append(pieces, Piece{kind, sql[i:end]})
			code = end
		}
		i = end
	}
	if code < len(sql) {
		pieces = append(pieces, Piece{Code, sql[code:]})
	}

	return pieces, nil
}

func (d Dialect) opensLineComment(rest string) bool {
	return strings.HasPrefix(rest, "--") && d.dashes(rest[2:]) ||
		d.hash && rest[0] == '#' ||
		d.slashes && strings.HasPrefix(rest, "//")
}

// lineComment ends before the line break.
func lineComment(sql string, start int) (int, error) {
	end := len(sql)
	if i := strings.IndexByte(sql[start:], '\n'); i >= 0 {
		end = start + i
	}
	if strings.ContainsAny(strings.TrimSuffix(sql[start:end], "\r"), "\r\v\f\u0085\u2028\u2029") {
		return 0, refuse("ambiguous_comment", "A comment has a line break that not every database recognizes.")
	}

	return end, nil
}

func blockComment(sql string, start int) (int, error) {
	inside := sql[start+2:]
	if strings.HasPrefix(inside, "!") || strings.HasPrefix(strings.ToUpper(inside[:min(2, len(inside))]), "M!") {
		return 0, refuse("versioned_comment", "MySQL versioned comments (/*! … */) are not allowed.")
	}
	length := strings.Index(inside, "*/")
	if length < 0 {
		return 0, refuse("unterminated_comment", "Unterminated block comment.")
	}
	// The star that ends the comment can open another one: "/*/".
	if strings.Contains(inside[:length+2], "/*") {
		return 0, refuse("ambiguous_comment", "A comment inside another comment is not allowed.")
	}

	return start + 2 + length + 2, nil
}

func (d Dialect) quoted(sql string, start int, backslash bool) (int, error) {
	quote := sql[start : start+1]
	doubled := strings.Contains(d.doubled, quote)
	if three := strings.Repeat(quote, 3); d.tripled && quote != "`" && strings.HasPrefix(sql[start:], three) {
		quote = three
	}
	for i := start + len(quote); i < len(sql); {
		switch {
		case backslash && sql[i] == '\\':
			i += 2
		case !strings.HasPrefix(sql[i:], quote):
			i++
		case doubled && strings.HasPrefix(sql[i+1:], quote):
			i += 2
		default:
			return i + len(quote), nil
		}
	}

	return 0, refuse("unterminated_literal", "Unterminated string literal or quoted identifier.")
}

func (d Dialect) bracketed(sql string, start int) (int, error) {
	for i := start + 1; i < len(sql); i++ {
		if sql[i] != ']' {
			continue
		}
		if !d.bracketsDouble || !strings.HasPrefix(sql[i+1:], "]") {
			return i + 1, nil
		}
		i++
	}

	return 0, refuse("unterminated_literal", "Unterminated bracketed identifier.")
}

// dollarString returns start when the dollar opens no string.
func (d Dialect) dollarString(sql string, start int) (int, error) {
	length := strings.IndexByte(sql[start+1:], '$')
	if length < 0 {
		return start, nil
	}
	tag := sql[start : start+1+length+1]
	name := tag[1 : len(tag)-1]
	isTag := name == "" || !isDigit(name[0]) && strings.IndexFunc(name, func(r rune) bool { return r < utf8.RuneSelf && !isWordByte(byte(r)) }) < 0

	switch d.dollars {
	case anyDollarMaybe:
		return 0, refuse("ambiguous_literal", "Dollar-quoted strings are not allowed. Use single quotes.")
	case taggedDollarMaybe:
		if isTag {
			return 0, refuse("ambiguous_literal", "Dollar-quoted strings are not allowed. Use single quotes.")
		}

		return start, nil
	case doubleDollar:
		isTag = name == ""
	}
	if !isTag {
		return start, nil
	}
	end := strings.Index(sql[start+len(tag):], tag)
	if end < 0 {
		return 0, refuse("unterminated_literal", "Unterminated dollar-quoted string.")
	}

	return start + len(tag) + end + len(tag), nil
}

func variable(sql string, start int) (int, error) {
	end := start + 1
	for end < len(sql) {
		if isWordByte(sql[end]) || sql[end] == '$' {
			end++
		} else if strings.HasPrefix(sql[end:], "::") {
			end += 2
		} else {
			break
		}
	}
	if end == start+1 || !strings.HasPrefix(sql[end:], "(") {
		return end, nil
	}
	for _, c := range []byte(sql[end+1:]) {
		if c == ')' || isBlank(c) {
			break
		}
		if !isWordByte(c) && c != ',' {
			return 0, refuse("ambiguous_literal", "A parameter cannot be followed by text in parentheses.")
		}
	}

	return end, nil
}

// word ends after a name or a number, so that what follows is not taken for part of it.
func (d Dialect) word(sql string, start int) (int, error) {
	// A dollar goes on with a name, but not with a number.
	dollar := d.dollars != anyDollarMaybe && !(d.dollars == taggedDollar && isDigit(sql[start]))
	end := start + 1
	for end < len(sql) && (isWordByte(sql[end]) || dollar && sql[end] == '$') {
		end++
	}
	if d.typographic && strings.ContainsAny(sql[start:end], "‘’“”") {
		return 0, refuse("ambiguous_literal", "Typographic quotes are not allowed. Use straight quotes.")
	}

	return end, nil
}

// isWordByte holds for every byte of a letter outside ASCII.
func isWordByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || isDigit(c) || c == '_' || c >= utf8.RuneSelf
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }
func isBlank(c byte) bool { return c == ' ' || '\t' <= c && c <= '\r' }

func refuse(reason, message string) error {
	return failure.New(failure.SQLForbidden, message, failure.Details("reason", reason))
}
