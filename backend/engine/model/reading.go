package model

import (
	"regexp"
	"slices"
	"strings"
)

// Reading is how the value of a column is written, when its type in the database does not say.
type Reading string

const (
	Seconds      Reading = "epoch"         // since 1970, in UTC
	Milliseconds Reading = "epoch_ms"      // the same
	ISO          Reading = "iso"           // 2026-12-31, and 2026-12-31 23:59:59 or with a T and a Z
	DayFirst     Reading = "dmy"           // 31/12/2026, with any separator, and the time after it
	MonthFirst   Reading = "mdy"           // 12/31/2026
	Compact      Reading = "ymd"           // 20261231
	DecimalPoint Reading = "decimal_point" // 1234.56
	DecimalComma Reading = "decimal_comma" // 1.234,56
)

// ReadAs is a type and how a value of it is written in a column. A text that is only a text has no
// reading.
type ReadAs struct {
	Type FieldType `json:"type"`
	Read Reading   `json:"read"`
}

// readings are the ones that give each type.
var readings = map[FieldType][]Reading{
	Number:   {DecimalPoint, DecimalComma},
	Date:     {ISO, DayFirst, MonthFirst, Compact, Seconds, Milliseconds},
	Datetime: {ISO, DayFirst, MonthFirst, Compact, Seconds, Milliseconds},
}

// Readings are the ways to read a value of a type, the usual one first.
func Readings(kind FieldType) []Reading { return slices.Clone(readings[kind]) }

// The keys go between quotes in SQL, so nothing that ends a text is in them.
var jsonKey = regexp.MustCompile(`^[\p{L}\p{N}_$@: -]{1,64}$`)

const deepest = 6

// Keys are the ones that lead to a value inside of a document, as in "address.city", or nil when
// that is not what the path is.
func Keys(path string) []string {
	keys := strings.Split(path, ".")
	if len(keys) > deepest || slices.ContainsFunc(keys, func(key string) bool { return !jsonKey.MatchString(key) }) {
		return nil
	}

	return keys
}

// IsColumn tells whether the values of the field are the ones of a column, as they are.
func (f *Field) IsColumn() bool { return f.Column != "" && f.Read == "" && f.Path == "" }
