package sqlgen

import (
	"errors"
	"strings"
)

// maxFragment limits one expression in bytes. Templates repeat their operands and fields
// refer to other fields, so without it a short model could ask for gigabytes of SQL.
const maxFragment = 64 << 10

var errTooLarge = errors.New("sqlgen: the expression is too large")

// fragment is a piece of SQL with the values of its ? marks, in the order of the text.
// Pieces are only joined by the functions below, which keep both in step.
type fragment struct {
	sql  string
	args []any
}

func raw(sql string) fragment { return fragment{sql: sql} }

func value(v any) fragment { return fragment{"?", []any{v}} }

// format fills {0}, {1}... of a template of ours with fragments, each any number of
// times. What is inside a fragment is never read as part of the template.
func format(template string, parts ...fragment) fragment {
	var sql strings.Builder
	var args []any
	for {
		text, rest, found := strings.Cut(template, "{")
		sql.WriteString(text)
		if !found {
			return fragment{sql.String(), args}
		}
		part := parts[rest[0]-'0']
		sql.WriteString(part.sql)
		args = append(args, part.args...)
		template = rest[len("0}"):]
	}
}

func joinAll(parts []fragment, separator string) fragment {
	texts := make([]string, len(parts))
	var args []any
	for i, part := range parts {
		texts[i] = part.sql
		args = append(args, part.args...)
	}

	return fragment{strings.Join(texts, separator), args}
}
