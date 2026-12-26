// Package params binds values to SQL. A value never becomes part of the text: the only
// things written into it are markers made here.
package params

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/sqltext"
)

// Bind turns every :name into ? and returns the values in order. A name without a value
// gets nil, which is how an optional filter works: (:x IS NULL OR a = :x). A list gets as many
// ? as it has values, and a Condition is written in place of its name.
func Bind(sql, engine string, values map[string]any) (string, []any, error) {
	bindings := []any{}
	bound, err := rewrite(sql, engine, func(name string) string {
		switch value := values[name].(type) {
		case Condition:
			bindings = append(bindings, value.Args...)

			return value.SQL
		case []any:
			bindings = append(bindings, value...)

			return strings.TrimSuffix(strings.Repeat("?, ", len(value)), ", ")
		default:
			bindings = append(bindings, value)

			return "?"
		}
	}, nil)

	return bound, bindings, err
}

// Rename writes something else in place of each :name.
func Rename(sql, engine string, name func(string) string) (string, error) {
	return rewrite(sql, engine, name, nil)
}

// Spell writes something in place of each ?, by its order from zero.
func Spell(sql, engine string, value func(int) string) (string, error) {
	at := -1

	return rewrite(sql, engine, nil, func() string {
		at++

		return value(at)
	})
}

// Condition is SQL that the application wrote for a parameter, with ? for its values.
type Condition struct {
	SQL  string
	Args []any
}

// Placeholders lists the distinct names in the order they first appear.
func Placeholders(sql, engine string) ([]string, error) {
	names := []string{}
	_, err := rewrite(sql, engine, func(name string) string {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}

		return "?"
	}, nil)

	return names, err
}

// Unmatched details the names that are used and not declared, which would silently be
// null, and those declared and not used, which would be filters that do nothing. It is
// nil when there are none.
func Unmatched(used, declared []string) *ordered.Map {
	undeclared, missing := without(used, declared), without(declared, used)
	if len(undeclared)+len(missing) == 0 {
		return nil
	}

	return failure.Details("undeclared", undeclared, "missing", missing)
}

func without(names, others []string) []any {
	left := []any{}
	for _, name := range names {
		if !slices.Contains(others, name) {
			left = append(left, name)
		}
	}

	return left
}

// Native turns ? into the marker the driver of the engine expects. PostgreSQL has
// operators with a question mark; they are written ?? here, as in ??| and ??&.
func Native(sql, engine string, arguments int) (string, error) {
	marker := func(int) string { return "?" }
	switch engine {
	case "pgsql", "redshift", "motherduck":
		marker = func(n int) string { return "$" + strconv.Itoa(n) }
	case "sqlsrv":
		marker = func(n int) string { return "@p" + strconv.Itoa(n) }
	case "oracle":
		marker = func(n int) string { return ":" + strconv.Itoa(n) }
	case "databricks", "spark":
		marker = func(n int) string { return ":md_p" + strconv.Itoa(n) }
	case "clickhouse":
		return "", errors.New("params: the markers of ClickHouse have a type")
	}

	count := 0
	native, err := rewrite(sql, engine, nil, func() string {
		count++

		return marker(count)
	})
	if err != nil {
		return "", err
	}
	if count != arguments {
		return "", fmt.Errorf("params: the SQL has %d markers for %d values", count, arguments)
	}

	return native, nil
}

// Written puts the values, already as the database writes them, in the place of the markers of a query.
func Written(sql, engine string, values []string) (string, error) {
	count := 0
	written, err := rewrite(sql, engine, nil, func() string {
		count++
		if count > len(values) {
			return "?"
		}

		return values[count-1]
	})
	if err != nil {
		return "", err
	}
	if count != len(values) {
		return "", fmt.Errorf("params: the SQL has %d markers for %d values", count, len(values))
	}

	return written, nil
}

// firebirdText is how many letters fit in a VARCHAR, where each may take four bytes.
const firebirdText = 8191

// Firebird gives each ? the type of its value. Otherwise it takes the one of what is next to
// it: a number with decimals is rounded next to an integer, a text longer than a column is an
// error, and there is nothing to tell in "case when ... then ? end".
func Firebird(sql string, args []any) (string, error) {
	for _, arg := range args {
		if value, ok := arg.(string); ok && utf8.RuneCountInString(value) > firebirdText {
			return "", failure.New(failure.InvalidParams, fmt.Sprintf("Firebird takes texts of up to %d letters in a question.", firebirdText), nil)
		}
	}
	count := 0
	native, err := rewrite(sql, "firebird", nil, func() string {
		count++
		if count > len(args) {
			return "?"
		}
		switch value := args[count-1].(type) {
		case string:
			return fmt.Sprintf("cast(? as varchar(%d))", max(1, utf8.RuneCountInString(value)))
		case bool:
			return "cast(? as boolean)"
		case int, int64:
			return "cast(? as bigint)"
		case float64:
			return "cast(? as double precision)"
		}

		return "cast(? as varchar(1))"
	})
	if err == nil && count != len(args) {
		err = fmt.Errorf("params: the SQL has %d markers for %d values", count, len(args))
	}

	return native, err
}

// ClickHouse turns ? and :name into {name:Type} markers. The arguments are a sql.NamedArg
// for each one, with the text the server reads back as that type.
func ClickHouse(query string, positional []any, named map[string]any) (string, []any, error) {
	var args []any
	written := map[string]string{} // the marker of each name
	var failed error
	add := func(name string, value any) string {
		if marker, ok := written[name]; ok {
			return marker
		}
		kind, text, err := clickHouseValue(value)
		if err != nil {
			failed = err
		}
		args = append(args, sql.Named(name, text))
		written[name] = "{" + name + ":" + kind + "}"

		return written[name]
	}

	count := 0
	native, err := rewrite(query, "clickhouse",
		func(name string) string { return add(name, named[name]) },
		func() string {
			count++
			if count > len(positional) {
				return "?"
			}

			return add("md_p"+strconv.Itoa(count-1), positional[count-1])
		})
	switch {
	case err != nil:
		return "", nil, err
	case failed != nil:
		return "", nil, failed
	case count != len(positional):
		return "", nil, fmt.Errorf("params: the SQL has %d markers for %d values", count, len(positional))
	}

	return native, args, nil
}

// The server undoes these escapes in the value of a parameter.
var clickHouseEscapes = strings.NewReplacer(
	`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`, "\b", `\b`, "\f", `\f`, "\x00", `\0`)

func clickHouseValue(value any) (kind, text string, err error) {
	switch value := value.(type) {
	case nil:
		return "Nullable(String)", `\N`, nil
	case bool:
		// Bool is an alias of UInt8 that old servers do not know.
		if value {
			return "UInt8", "1", nil
		}

		return "UInt8", "0", nil
	case int:
		return "Int64", strconv.Itoa(value), nil
	case int64:
		return "Int64", strconv.FormatInt(value, 10), nil
	case float64:
		return "Float64", strconv.FormatFloat(value, 'g', -1, 64), nil
	case string:
		return "String", clickHouseEscapes.Replace(value), nil
	}

	return "", "", fmt.Errorf("params: cannot send a %T to ClickHouse", value)
}

var namePattern = regexp.MustCompile(`^:([A-Za-z_][A-Za-z0-9_]*)`)

// In a::int, "json":field, f(x):field and arr[1]:field the colon is not a parameter's.
const colonAfter = ":\"'`)]"

// rewrite replaces what is in the code, never in strings, quoted names or comments. A
// nil function leaves its kind of marker alone.
func rewrite(sql, engine string, name func(string) string, mark func() string) (string, error) {
	pieces, err := sqltext.Split(sql, engine)
	if err != nil {
		return "", err
	}

	var out strings.Builder
	offset := 0
	for _, piece := range pieces {
		start, end := offset, offset+len(piece.Text)
		offset = end
		if piece.Kind != sqltext.Code {
			out.WriteString(piece.Text)
			continue
		}
		for i := start; i < end; {
			previous := byte(' ')
			if i > 0 {
				previous = sql[i-1]
			}
			var length int
			var marker string
			switch {
			case sql[i] == ':' && name != nil:
				if found := nameAt(sql, i, end); found != "" {
					length, marker = 1+len(found), name(found)
					if touches(sql[i+length:]) {
						return "", failure.New(failure.SQLForbidden, "The parameter :"+found+" needs a space after it.",
							failure.Details("reason", "ambiguous_parameter"))
					}
				}
			case sql[i] == '?' && mark != nil && (engine == "pgsql" || engine == "redshift") && strings.HasPrefix(sql[i:end], "??"):
				out.WriteByte('?')
				i += 2
				continue
			case sql[i] == '?' && mark != nil:
				length, marker = 1, mark()
			}
			if length == 0 {
				out.WriteByte(sql[i])
				i++
				continue
			}

			// Next to these, the marker would become part of something else.
			if joins(previous) {
				out.WriteByte(' ')
			}
			out.WriteString(marker)
			i += length
			if i < len(sql) && joins(sql[i]) {
				out.WriteByte(' ')
			}
		}
	}

	return out.String(), nil
}

// nameAt gives the name of the parameter whose colon is at i, if there is one.
func nameAt(sql string, i, end int) string {
	if sql[i] != ':' || i > 0 && (isWord(sql[i-1]) || strings.IndexByte(colonAfter, sql[i-1]) >= 0) {
		return ""
	}
	if match := namePattern.FindStringSubmatch(sql[i:end]); match != nil {
		return match[1]
	}

	return ""
}

func joins(c byte) bool { return isWord(c) || strings.IndexByte("?$@#", c) >= 0 }

// touches tells whether the name of a parameter is also part of what follows. The guard
// read the text with the name in it, and in :a$$ or :e'x' a marker in its place would
// change how the rest is read. A cast may follow: :a::int.
func touches(rest string) bool {
	if rest == "" || strings.HasPrefix(rest, "::") {
		return false
	}

	return rest[0] >= utf8.RuneSelf || strings.IndexByte("$'\"`[:", rest[0]) >= 0
}

func isWord(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_' || c >= utf8.RuneSelf
}
