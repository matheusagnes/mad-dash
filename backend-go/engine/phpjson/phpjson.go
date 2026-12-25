// Package phpjson reads and writes JSON the way PHP does. Content hashes stored in
// the database are the sha1 of what PHP wrote, so one different character makes an
// unchanged definition look changed.
package phpjson

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Map is a PHP array that is not a list. It remembers the order of its keys.
type Map struct {
	keys   []string
	values map[string]any
}

func (m *Map) Len() int { return len(m.keys) }

func (m *Map) Get(key string) (any, bool) {
	value, ok := m.values[key]

	return value, ok
}

// Set replaces a value in place, or adds it at the end.
func (m *Map) Set(key string, value any) {
	if _, ok := m.values[key]; !ok {
		m.keys = append(m.keys, key)
		if m.values == nil {
			m.values = map[string]any{}
		}
	}
	m.values[key] = value
}

// All ranges over the entries in order.
func (m *Map) All() func(yield func(string, any) bool) {
	return func(yield func(string, any) bool) {
		for _, key := range m.keys {
			if !yield(key, m.values[key]) {
				return
			}
		}
	}
}

// isList tells whether PHP writes the map as [...]: its keys count up from zero.
// MarshalJSONTo keeps the order of the keys.
func (m *Map) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for key, value := range m.All() {
		if err := encoder.WriteToken(jsontext.String(key)); err != nil {
			return err
		}
		if err := json.MarshalEncode(encoder, value); err != nil {
			return err
		}
	}

	return encoder.WriteToken(jsontext.EndObject)
}

func (m *Map) isList() bool {
	for i, key := range m.keys {
		if key != strconv.Itoa(i) {
			return false
		}
	}

	return true
}

// Decode returns nil, bool, int64, float64, string, []any or *Map. PHP has one array
// type, so {} becomes an empty list, and so does an object whose keys are 0, 1, 2...
func Decode(data []byte) (any, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowDuplicateNames(true))
	value, err := decode(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("phpjson: more than one value")
	}

	return value, nil
}

func decode(decoder *jsontext.Decoder) (any, error) {
	token, err := decoder.ReadToken()
	if err != nil {
		return nil, err
	}

	switch token.Kind() {
	case 'n':
		return nil, nil
	case 't', 'f':
		return token.Bool(), nil
	case '"':
		return token.String(), nil
	case '0':
		return number(token.String())
	case '[':
		list := []any{}
		for decoder.PeekKind() != ']' {
			value, err := decode(decoder)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		_, err := decoder.ReadToken()

		return list, err
	}

	object := &Map{}
	for decoder.PeekKind() != '}' {
		key, err := decoder.ReadToken()
		if err != nil {
			return nil, err
		}
		name := key.String()
		value, err := decode(decoder)
		if err != nil {
			return nil, err
		}
		object.Set(name, value)
	}
	if _, err := decoder.ReadToken(); err != nil {
		return nil, err
	}

	return object.simplify(), nil
}

// Entries ranges over a map or a list with its keys as PHP numbers them. Any other
// value has none.
func Entries(value any) func(yield func(string, any) bool) {
	switch value := value.(type) {
	case *Map:
		return value.All()
	case []any:
		return func(yield func(string, any) bool) {
			for i, item := range value {
				if !yield(strconv.Itoa(i), item) {
					return
				}
			}
		}
	}

	return func(func(string, any) bool) {}
}

// Simplify turns every map inside value whose keys count up from zero into a list.
func Simplify(value any) any {
	m, ok := value.(*Map)
	if !ok {
		return value
	}
	for key, item := range m.All() {
		m.Set(key, Simplify(item))
	}

	return m.simplify()
}

func (m *Map) simplify() any {
	if !m.isList() {
		return m
	}
	list := make([]any, 0, len(m.keys))
	for _, value := range m.All() {
		list = append(list, value)
	}

	return list
}

// number is an integer when it is written as one and fits, like in PHP.
func number(text string) (any, error) {
	if !strings.ContainsAny(text, ".eE") {
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, nil
		}
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return nil, err
	}

	return f, nil
}

// Hash is the sha1 of the canonical form, as stored in the *_hash columns.
func Hash(value any) (string, error) {
	canonical, err := Canonical(value)
	if err != nil {
		return "", err
	}
	sum := sha1.Sum(canonical)

	return hex.EncodeToString(sum[:]), nil
}

// Canonical writes value with the keys of every object sorted, so that the order they
// were sent in does not matter. The order of a list does.
func Canonical(value any) ([]byte, error) {
	return appendCanonical(nil, value)
}

func appendCanonical(out []byte, value any) ([]byte, error) {
	var err error
	switch value := value.(type) {
	case nil:
		return append(out, "null"...), nil
	case bool:
		return strconv.AppendBool(out, value), nil
	case int:
		return strconv.AppendInt(out, int64(value), 10), nil
	case int64:
		return strconv.AppendInt(out, value, 10), nil
	case float64:
		if math.IsInf(value, 0) || math.IsNaN(value) {
			return nil, errors.New("phpjson: Inf and NaN cannot be written")
		}

		return append(out, FormatFloat(value)...), nil
	case string:
		return appendString(out, value), nil
	case []any:
		out = append(out, '[')
		for i, item := range value {
			if i > 0 {
				out = append(out, ',')
			}
			if out, err = appendCanonical(out, item); err != nil {
				return nil, err
			}
		}

		return append(out, ']'), nil
	case *Map:
		sorted := &Map{keys: slices.Clone(value.keys), values: value.values}
		slices.SortStableFunc(sorted.keys, compareKeys)
		if sorted.isList() {
			return appendCanonical(out, sorted.simplify())
		}
		out = append(out, '{')
		for i, key := range sorted.keys {
			if i > 0 {
				out = append(out, ',')
			}
			out = append(appendString(out, key), ':')
			if out, err = appendCanonical(out, value.values[key]); err != nil {
				return nil, err
			}
		}

		return append(out, '}'), nil
	}

	return nil, fmt.Errorf("phpjson: cannot write a %T", value)
}

// appendString escapes what json_encode does with JSON_UNESCAPED_SLASHES and
// JSON_UNESCAPED_UNICODE.
func appendString(out []byte, s string) []byte {
	out = append(out, '"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			out = append(out, '\\', byte(r))
		case r == '\b':
			out = append(out, `\b`...)
		case r == '\f':
			out = append(out, `\f`...)
		case r == '\n':
			out = append(out, `\n`...)
		case r == '\r':
			out = append(out, `\r`...)
		case r == '\t':
			out = append(out, `\t`...)
		case r < ' ' || r == '\u2028' || r == '\u2029':
			out = fmt.Appendf(out, `\u%04x`, r)
		default:
			out = append(out, string(r)...)
		}
	}

	return append(out, '"')
}

// FormatFloat writes the shortest text that reads back as f, in PHP's layout: 10 for
// 10.0, 1.0e+25 where Go writes 1e+25.
func FormatFloat(f float64) string {
	text := strconv.FormatFloat(f, 'e', -1, 64)
	mantissa, exponent, _ := strings.Cut(text, "e")
	power, _ := strconv.Atoi(exponent)
	if power > -5 && power < 17 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	if !strings.Contains(mantissa, ".") {
		mantissa += ".0"
	}

	return fmt.Sprintf("%se%+d", mantissa, power)
}

// compareKeys is the order of ksort: numbers by value, anything else by bytes.
// With "9", "10" and "10+" that order is circular, so the result depends on how the
// sort proceeds and may differ from PHP's. The effect is one unchanged definition
// shown as changed.
func compareKeys(a, b string) int {
	x, xNumeric := numeric(a)
	y, yNumeric := numeric(b)
	if !xNumeric || !yNumeric {
		return strings.Compare(a, b)
	}

	m, mErr := strconv.ParseInt(strings.TrimSpace(a), 10, 64)
	n, nErr := strconv.ParseInt(strings.TrimSpace(b), 10, 64)
	switch {
	case mErr == nil && nErr == nil && m < n, (mErr != nil || nErr != nil) && x < y:
		return -1
	case mErr == nil && nErr == nil && m > n, (mErr != nil || nErr != nil) && x > y:
		return 1
	case math.IsInf(x, 0):
		return strings.Compare(a, b)
	}

	return 0
}

// numeric tells whether PHP reads s as a number: decimal, with optional blanks around.
func numeric(s string) (float64, bool) {
	s = strings.Trim(s, " \t\n\r\v\f")
	if s == "" || strings.Trim(s, "0123456789+-.eE") != "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)

	return f, err == nil || errors.Is(err, strconv.ErrRange)
}
