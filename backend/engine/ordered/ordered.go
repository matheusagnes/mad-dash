// Package ordered reads JSON and remembers the order of the keys, which is the one that
// people wrote. It has one type for lists and objects: {} is read as an empty list. The hash
// of what it read, when it is stored, tells whether something changed.
package ordered

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Map is an object. It remembers the order of its keys.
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

// isList tells whether the keys count up from zero, as they do when there is none.
func (m *Map) isList() bool {
	for i, key := range m.keys {
		if key != strconv.Itoa(i) {
			return false
		}
	}

	return true
}

// Decode returns nil, bool, int64, float64, string, []any or *Map. An object without keys
// becomes an empty list, and one whose keys are 0, 1, 2... becomes a list.
func Decode(data []byte) (any, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowDuplicateNames(true))
	value, err := decode(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("ordered: more than one value")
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

// Entries ranges over a map or a list with its keys, which count up from zero
// in a list. Any other value has none.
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

// number is an integer when it is written as one and fits.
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

// Canonical writes value as RFC 8785 says, with the keys of every object sorted, so that the
// order they were sent in does not matter. The order of a list does. Whole numbers keep all
// of their digits, which the RFC would round.
func Canonical(value any) ([]byte, error) {
	written, err := json.Marshal(value, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return nil, err
	}
	canonical := jsontext.Value(written)

	return canonical, canonical.Canonicalize(jsontext.CanonicalizeRawInts(false))
}

// FormatFloat writes the shortest text that reads back as f, as JSON does: 10 for 10.0.
func FormatFloat(f float64) string { return jsontext.Float(f).String() }
