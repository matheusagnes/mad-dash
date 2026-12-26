package rowaccess

import (
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/api"
	"app/engine/ordered"
)

type kind int

const (
	unsupported kind = iota
	integer
	number
	text
	boolean
	uuid
	date
)

const maxBytes = 4096 // of a text to compare with a column

var (
	wrapper  = regexp.MustCompile(`^(?:NULLABLE|LOWCARDINALITY)\((.*)\)$`)
	integers = regexp.MustCompile(`^(?:U?INT(?:8|16|32|64|128|256)?|INTEGER|TINYINT|SMALLINT|MEDIUMINT|BIGINT|SERIAL|BIGSERIAL|SMALLSERIAL)(?:\(\d+\))?(?: UNSIGNED)?$`)
	whole    = regexp.MustCompile(`^(?:NUMBER|NUMERIC|DECIMAL)\((\d+),\s*0\)$`)
	numbers  = regexp.MustCompile(`^(?:DECIMAL|DEC|NUMERIC|NUMBER|FLOAT(?:32|64)?|DOUBLE(?: PRECISION)?|REAL|MONEY|SMALLMONEY|FIXED)(?:\([\d, ]+\))?(?: UNSIGNED)?$`)
	texts    = regexp.MustCompile(`^(?:CHAR|NCHAR|VARCHAR|NVARCHAR|VARCHAR2|CHARACTER(?: VARYING)?|TEXT|TINYTEXT|MEDIUMTEXT|LONGTEXT|STRING|FIXEDSTRING|ENUM|SET)(?:\(.*\))?$`)
	sized    = regexp.MustCompile(`^U?INT(8|16|32|64|128|256)$`)

	integerText = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)$`)
	numberText  = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$`)
	uuidText    = regexp.MustCompile(`(?i)^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$`)
)

func kindOf(native string) (kind, string) {
	name := strings.ToUpper(strings.TrimSpace(native))
	for {
		inside := wrapper.FindStringSubmatch(name)
		if inside == nil {
			break
		}
		name = inside[1]
	}
	switch {
	case integers.MatchString(name), whole.MatchString(name):
		return integer, name
	case numbers.MatchString(name):
		return number, name
	case texts.MatchString(name):
		return text, name
	case name == "BOOL", name == "BOOLEAN", name == "BIT":
		return boolean, name
	case name == "UUID", name == "UNIQUEIDENTIFIER":
		return uuid, name
	case name == "DATE", name == "DATE32":
		return date, name
	}

	return unsupported, name
}

// InputKind is how the studio asks for a value of a column: text, boolean or unsupported.
func InputKind(native string) string {
	switch kind, _ := kindOf(native); kind {
	case unsupported:
		return "unsupported"
	case boolean:
		return "boolean"
	}

	return "text"
}

// Values checks the values that open rows by a column, and puts them in order. They have
// to be written as the column keeps them: a value that the database would convert could
// open other rows than the ones that were reviewed.
func Values(values []any, native, engine, field string) ([]any, error) {
	of, name := kindOf(native)
	if of == unsupported {
		return nil, incompatible(field, "column_type_unsupported")
	}
	for i, value := range values {
		if !fits(value, of, name, engine) {
			return nil, incompatible(field+"."+strconv.Itoa(i), "value_type_mismatch")
		}
	}
	sorted := Union(values)
	slices.SortFunc(sorted, func(a, b any) int { return strings.Compare(identity(a), identity(b)) })

	return sorted, nil
}

// Union puts lists together. "1", 1 and true are different values.
func Union(lists ...[]any) []any {
	seen := map[string]bool{}
	union := []any{}
	for _, list := range lists {
		for _, value := range list {
			if id := identity(value); !seen[id] {
				seen[id] = true
				union = append(union, value)
			}
		}
	}

	return union
}

func identity(value any) string {
	canonical, err := ordered.Canonical([]any{value})
	if err != nil {
		return fmt.Sprintf("%T %v", value, value)
	}

	return fmt.Sprintf("%T %s", value, canonical)
}

func fits(value any, of kind, name, engine string) bool {
	written, isText := value.(string)
	if isText && len(written) > maxBytes {
		return false
	}
	switch of {
	case integer:
		if n, ok := value.(int64); ok {
			written, isText = strconv.FormatInt(n, 10), true
		}

		return isText && integerText.MatchString(written) && inRange(written, name, engine)
	case number:
		switch value := value.(type) {
		case int64:
			written = strconv.FormatInt(value, 10)
		case float64:
			written = strconv.FormatFloat(value, 'f', -1, 64)
		case string:
			if !numberText.MatchString(written) {
				return false
			}
		default:
			return false
		}

		return !strings.Contains(name, "UNSIGNED") || !strings.HasPrefix(written, "-")
	case boolean:
		_, ok := value.(bool)

		return ok
	case uuid:
		return isText && uuidText.MatchString(written)
	case date:
		_, err := time.Parse(time.DateOnly, written)

		return isText && err == nil
	}

	return isText
}

// inRange tells whether a column of whole numbers can have the value. One that cannot is a
// mistake, and in some databases it is cut to another value.
func inRange(written, name, engine string) bool {
	value, ok := new(big.Int).SetString(written, 10)
	if !ok {
		return false
	}
	if precision := whole.FindStringSubmatch(name); precision != nil {
		digits, _ := strconv.Atoi(precision[1])

		return len(new(big.Int).Abs(value).String()) <= digits
	}

	unsigned := strings.HasPrefix(name, "UINT") || strings.Contains(name, "UNSIGNED") || engine == "sqlsrv" && name == "TINYINT"
	bits := 32
	size := sized.FindStringSubmatch(name)
	switch {
	case engine == "sqlite", engine == "mongodb", strings.HasPrefix(name, "BIGINT"), name == "BIGSERIAL":
		bits = 64
	case size != nil:
		bits, _ = strconv.Atoi(size[1])
	case strings.HasPrefix(name, "TINYINT"):
		bits = 8
	case strings.HasPrefix(name, "SMALLINT"), name == "SMALLSERIAL":
		bits = 16
	case strings.HasPrefix(name, "MEDIUMINT"):
		bits = 24
	}
	if unsigned {
		return value.Sign() >= 0 && value.BitLen() <= bits
	}
	if value.Sign() < 0 {
		value.Not(value) // the lowest one has no positive
	}

	return value.BitLen() < bits
}

func incompatible(field, reason string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
		"Choose values compatible with the selected physical column.",
		struct {
			Field  string `json:"field"`
			Reason string `json:"reason"`
		}{field, "row_policy_" + reason})
}
