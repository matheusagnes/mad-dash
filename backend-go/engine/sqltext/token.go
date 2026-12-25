package sqltext

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Token is a word, a number, a symbol, or something quoted.
type Token struct {
	Kind Kind
	Text string
	// Lower is how a word compares, and what the quotes hold.
	Lower string
	// Offset is where it starts in the text.
	Offset int
}

// Is tells whether the token is this word or symbol, in lower case and not quoted.
func (t Token) Is(text string) bool {
	return (t.Kind == Word || t.Kind == Symbol) && t.Lower == text
}

// Tokens leaves blanks and comments out.
func (d Dialect) Tokens(sql string) ([]Token, error) {
	pieces, err := d.Split(sql)
	if err != nil {
		return nil, err
	}
	var tokens []Token
	offset := 0
	for _, piece := range pieces {
		switch piece.Kind {
		case Quoted:
			tokens = append(tokens, Token{Quoted, piece.Text, strings.ToLower(strings.Trim(piece.Text, "\"`'[]")), offset})
		case Code:
			tokens = appendCode(tokens, piece.Text, offset)
		}
		offset += len(piece.Text)
	}

	return tokens, nil
}

// Some servers need no space after a number: SELECT 1into t.
var numberPattern = regexp.MustCompile(`^(0[xX][0-9a-fA-F]*|[0-9]+(\.[0-9]*)?([eE][+-]?[0-9]+)?|\.[0-9]+([eE][+-]?[0-9]+)?)`)

func appendCode(tokens []Token, code string, offset int) []Token {
	for code != "" {
		kind := Symbol
		end := len(numberPattern.FindString(code))
		if end > 0 {
			kind = Number
		} else if end = strings.IndexFunc(code, func(r rune) bool { return !isWord(fold(r)) }); end != 0 {
			kind = Word
			if end < 0 {
				end = len(code)
			}
		} else {
			_, end = utf8.DecodeRuneInString(code)
		}

		if text := code[:end]; strings.TrimSpace(text) != "" {
			tokens = append(tokens, Token{kind, text, strings.Map(fold, text), offset})
		}
		code = code[end:]
		offset += end
	}

	return tokens
}

// fold also takes to ASCII the letters that some languages do: ſ is an s, ı an i.
func fold(r rune) rune { return unicode.ToLower(unicode.ToUpper(r)) }

// Letters outside ASCII separate words, so that a keyword next to one is still seen.
func isWord(r rune) bool {
	return 'a' <= r && r <= 'z' || '0' <= r && r <= '9' || r == '_'
}
