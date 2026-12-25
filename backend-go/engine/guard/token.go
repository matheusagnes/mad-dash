package guard

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"app/engine/sqltext"
)

type kind int

const (
	none kind = iota
	word
	number
	quoted
	symbol
)

type token struct {
	kind kind
	text string
	// lower is how the word compares, and what the quotes hold.
	lower string
}

func (t token) is(text string) bool {
	return (t.kind == word || t.kind == symbol) && t.lower == text
}

func tokenize(pieces []sqltext.Piece) []token {
	var tokens []token
	for _, piece := range pieces {
		switch piece.Kind {
		case sqltext.Quoted:
			tokens = append(tokens, token{quoted, piece.Text, strings.ToLower(strings.Trim(piece.Text, "\"`'[]"))})
		case sqltext.Code:
			tokens = appendCode(tokens, piece.Text)
		}
	}

	return tokens
}

// Some servers need no space after a number: SELECT 1into t.
var numberPattern = regexp.MustCompile(`^(0[xX][0-9a-fA-F]*|[0-9]+(\.[0-9]*)?([eE][+-]?[0-9]+)?|\.[0-9]+([eE][+-]?[0-9]+)?)`)

func appendCode(tokens []token, code string) []token {
	for code != "" {
		if end := len(numberPattern.FindString(code)); end > 0 {
			tokens = append(tokens, token{number, code[:end], code[:end]})
			code = code[end:]
			continue
		}

		end := strings.IndexFunc(code, func(r rune) bool { return !isWord(fold(r)) })
		if end < 0 {
			end = len(code)
		}
		if end > 0 {
			tokens = append(tokens, token{word, code[:end], strings.Map(fold, code[:end])})
			code = code[end:]
			continue
		}

		r, size := utf8.DecodeRuneInString(code)
		if !unicode.IsSpace(r) {
			tokens = append(tokens, token{symbol, code[:size], code[:size]})
		}
		code = code[size:]
	}

	return tokens
}

// fold also takes to ASCII the letters that some languages do: ſ is an s, ı an i.
func fold(r rune) rune { return unicode.ToLower(unicode.ToUpper(r)) }

// Letters outside ASCII separate words, so that a keyword next to one is still seen.
func isWord(r rune) bool {
	return 'a' <= r && r <= 'z' || '0' <= r && r <= '9' || r == '_'
}
