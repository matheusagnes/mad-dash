package sqlgen

import (
	"fmt"
	"strconv"
	"strings"

	"app/engine/model"
	"app/engine/params"
)

// The name of a cited model is often the one of its table, and a SELECT with a name cannot read
// a table that has the same one.
const citedPrefix = "__md_"

// Table is the value of a parameter that chooses a table. It is only ever written between the
// quotes of the database.
type Table string

// Cited is the value of a :name that reads the rows of a model, or the answer to a question,
// as if they were a table. The fields are its columns.
type Cited struct{ Model *Model }

// write gives the named SELECT that goes before the statement.
func (c Cited) write(name, engine string, options Options) (fragment, error) {
	options.Listing, options.Params = nil, nil
	w, err := newWriter(c.Model, engine, options)
	if err != nil {
		return fragment{}, err
	}
	var used operand
	columns := make([]fragment, len(c.Model.definition.Fields))
	for i, field := range c.Model.definition.Fields {
		value, err := w.field(field.Name)
		if err != nil {
			return fragment{}, err
		}
		columns[i] = format("{0} as {1}", value.fragment, raw(w.quote(field.Name)))
		used.reads(value.tables...)
	}
	rows, err := w.read(c.Model.plan(used.tables), &Query{})
	if err != nil {
		return fragment{}, err
	}
	rows.columns = columns

	return format("{0} as ({1})", raw(w.quote(citedPrefix+name)), w.rows(rows)), nil
}

// Quoted writes in SQL, in place of each :name in names, the table or the column that it
// stands for. The other :names stay as they are.
func Quoted(sql, engine string, names map[string]string) (string, error) {
	d, err := dialectOf(engine)
	if err != nil {
		return "", err
	}

	return params.Rename(sql, engine, func(name string) string {
		if chosen, ok := names[name]; ok {
			return d.quote(chosen)
		}

		return ":" + name
	})
}

// Spelled is the SQL of the query for somebody to read, and to go on from. The numbers are in
// it, and each text is a parameter with its value: no text is ever part of the SQL.
func (q *Query) Spelled(engine string) (string, []model.Param, error) {
	declared := []model.Param{}
	sql, err := params.Spell(q.SQL, engine, func(i int) string {
		if i >= len(q.Args) {
			return "null"
		}
		switch value := q.Args[i].(type) {
		case nil:
			return "null"
		case int64, int, float64:
			return spelledNumber(value)
		case bool:
			if engine == SQLServer || engine == Oracle || engine == Sybase || engine == Druid {
				return map[bool]string{true: "1", false: "0"}[value]
			}

			return strconv.FormatBool(value)
		default:
			text := fmt.Sprint(value)
			if text == "" {
				return "''" // a parameter without a value would be null
			}
			for _, one := range declared {
				if one.Default == text {
					return ":" + one.Name
				}
			}
			name := fmt.Sprintf("value_%d", len(declared)+1)
			declared = append(declared, model.Param{Name: name, Type: model.String, Default: text})

			return ":" + name
		}
	})

	return sql, declared, err
}

func spelledNumber(value any) string {
	var digits string
	switch n := value.(type) {
	case float64:
		if digits = strconv.FormatFloat(n, 'f', -1, 64); !strings.Contains(digits, ".") {
			digits += ".0"
		}
	default:
		digits = fmt.Sprint(n)
	}
	if strings.HasPrefix(digits, "-") {
		return "(" + digits + ")" // two dashes begin a comment
	}

	return digits
}
