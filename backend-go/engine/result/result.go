// Package result prepares the rows of a query for the studio: typed cells, within limits.
package result

import (
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Binary is a cell that is not text. Its marker cannot be taken for another cell, since
// all the others are scalars.
type Binary []byte

func (b Binary) MarshalJSONTo(encoder *jsontext.Encoder) error {
	marker := struct {
		Binary bool   `json:"__binary"`
		Base64 []byte `json:"base64"`
	}{true, b}

	return json.MarshalEncode(encoder, marker)
}

// Normalize gives every column a type and changes its cells to match. The rows are what a
// transport reads: nil, bool, int64, float64 and string, and kinds holds the type of each
// column as the database writes it.
func Normalize(engine string, kinds []string, rows [][]any) []Type {
	types := make([]Type, len(kinds))
	for i, kind := range kinds {
		types[i] = TypeOf(engine, kind)
		switch {
		case engine == "mysql" && kind == "BIT":
			types[i] = readBits(rows, i)
		case types[i] == "":
			types[i] = infer(rows, i)
		}
		for _, row := range rows {
			row[i] = cell(row[i], types[i], engine)
		}
	}

	return types
}

// infer looks at the values. A text stays one even if it is made of digits: the database
// had a number type to choose.
func infer(rows [][]any, column int) Type {
	var found Type
	for _, row := range rows {
		t := String
		switch row[column].(type) {
		case nil:
			continue
		case bool:
			t = Boolean
		case int64, float64:
			t = Number
		}
		if found != "" && found != t {
			return String
		}
		found = t
	}
	if found == "" {
		return String
	}

	return found
}

func cell(value any, t Type, engine string) any {
	switch value := value.(type) {
	case int64:
		switch {
		case t == Boolean && (value == 0 || value == 1):
			return value == 1
		case value > maxInteger || value < -maxInteger:
			return strconv.FormatInt(value, 10)
		}
	case string:
		return text(value, t, engine)
	}

	return value
}

// JavaScript reads every number as a float64. A larger integer would come out as another.
const maxInteger = 1<<53 - 1

func text(value string, t Type, engine string) any {
	switch {
	case t == Bytes && engine == "pgsql":
		if digits, ok := strings.CutPrefix(value, `\x`); ok {
			if bytes, err := hex.DecodeString(digits); err == nil {
				return Binary(bytes)
			}
		}

		return Binary(value)
	case t == Bytes || !utf8.ValidString(value):
		return Binary(value)
	case t == Boolean:
		switch strings.ToLower(value) {
		case "t", "true", "1":
			return true
		case "f", "false", "0":
			return false
		}
	case t == Number:
		return number(value)
	}

	return value
}

// readBits turns the bytes of a MySQL BIT into numbers. The column holds booleans when no
// cell needs more than one bit.
func readBits(rows [][]any, column int) Type {
	t := Boolean
	for _, row := range rows {
		bytes, ok := row[column].(string)
		if !ok {
			continue
		}
		var n uint64
		for _, b := range []byte(bytes) {
			n = n<<8 | uint64(b)
		}
		if n > 1 {
			t = Number
		}
		if n > maxInteger {
			row[column] = strconv.FormatUint(n, 10)
		} else {
			row[column] = int64(n)
		}
	}

	return t
}

var decimalPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// maxDigits always survive in a float64.
const maxDigits = 15

// number leaves as text what is not one or would lose digits: 007, 1,5 and large
// decimals.
func number(value string) any {
	if !decimalPattern.MatchString(value) {
		return value
	}
	mantissa, _, _ := strings.Cut(strings.ToLower(value), "e")
	if len(strings.TrimPrefix(mantissa, "-"))-strings.Count(mantissa, ".") > maxDigits {
		return value
	}
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		return n
	}
	f, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return value // larger than any float64
	}

	return f
}
