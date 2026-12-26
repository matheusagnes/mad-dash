package expr

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"app/engine/failure"
)

const maxLength = 2000

type kind int

const (
	end kind = iota
	number
	text
	name
	keyword
	operator
	punctuation // ( ) ,
)

type token struct {
	Pos
	kind  kind
	value string
}

func (t token) is(kind kind, value string) bool { return t.kind == kind && t.value == value }

var keywords = map[string]bool{
	"and": true, "or": true, "not": true, "in": true, "like": true, "is": true, "null": true, "true": true,
	"false": true, "case": true, "when": true, "then": true, "else": true, "end": true, "as": true,
}

// Longest first, so that <= is not read as < and =.
var operators = []string{"<=", ">=", "<>", "!=", "=", "<", ">", "+", "-", "*", "/", "%"}

func tokenize(source string) ([]token, error) {
	if length := utf8.RuneCountInString(source); length > maxLength {
		return nil, fail(token{Pos: Pos{1, 1}}, "too_long", fmt.Sprintf("Expression is too long (%d chars, max %d).", length, maxLength))
	}

	var tokens []token
	pos := Pos{1, 1}
	for rest := source; rest != ""; {
		size := 0
		t := token{Pos: pos}

		switch c := rest[0]; {
		case c == '\n':
			pos = Pos{pos.Line + 1, 1}
			rest = rest[1:]

			continue
		case c == ' ' || c == '\t' || c == '\r':
			pos.Col++
			rest = rest[1:]

			continue
		case c == '\'':
			t.kind = text
			if t.value, size = quoted(rest); size == 0 {
				t.value = "'"

				return nil, fail(t, "open_text", "Unterminated string literal.")
			}
		case isDigit(c):
			t.kind = number
			size = span(rest, isDigit)
			if strings.HasPrefix(rest[size:], ".") {
				decimals := span(rest[size+1:], isDigit)
				size += 1 + decimals
				if decimals == 0 {
					t.value = rest[:size]

					return nil, fail(t, "number", "Malformed number.")
				}
			}
			t.value = rest[:size]
		case isLetter(c):
			t.kind = name
			size = span(rest, func(c byte) bool { return isLetter(c) || isDigit(c) })
			t.value = rest[:size]
			if lower := strings.ToLower(t.value); keywords[lower] {
				t.kind, t.value = keyword, lower
			}
		case c == '(' || c == ')' || c == ',':
			t.kind, t.value, size = punctuation, rest[:1], 1
		default:
			for _, op := range operators {
				if strings.HasPrefix(rest, op) {
					t.kind, t.value, size = operator, op, len(op)

					break
				}
			}
			if size == 0 {
				r, _ := utf8.DecodeRuneInString(rest)
				t.value = string(r)

				return nil, fail(t, "character", fmt.Sprintf("Unexpected character '%c'.", r))
			}
			if t.value == "!=" {
				t.value = "<>"
			}
		}

		tokens = append(tokens, t)
		pos.Col += utf8.RuneCountInString(rest[:size])
		rest = rest[size:]
	}

	return append(tokens, token{Pos: pos, kind: end}), nil
}

// quoted reads a text up to its closing quote; two quotes in a row stand for one. The
// size is 0 when it does not end on its line.
func quoted(source string) (value string, size int) {
	var out strings.Builder
	for i := 1; i < len(source) && source[i] != '\n'; i++ {
		if source[i] == '\'' {
			if !strings.HasPrefix(source[i+1:], "'") {
				return out.String(), i + 1
			}
			i++
		}
		out.WriteByte(source[i])
	}

	return "", 0
}

func span(s string, in func(byte) bool) int {
	for i := range len(s) {
		if !in(s[i]) {
			return i
		}
	}

	return len(s)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isLetter(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// fail refuses with the place, and with a reason to say it in other languages. More has what
// the reason is about.
func fail(at token, reason, message string, more ...any) error {
	var written any
	if at.value != "" {
		written = at.value
	}

	return failure.New(failure.InvalidExpression, message,
		failure.Details(append([]any{"line", at.Line, "col", at.Col, "token", written, "reason", reason}, more...)...))
}

// Refuse is about a part of an expression that was read.
func Refuse(node Node, reason, message string, more ...any) error {
	at := token{Pos: node.At()}
	if field, ok := node.(*Field); ok {
		at.value = field.Name
	}

	return fail(at, reason, message, more...)
}
