// Package writing makes the few statements that change the database of a customer: one row of a
// table by its primary key, and a procedure by its name. Nobody's SQL gets in: every name is an
// identifier that somebody chose from a list, and every value is a parameter.
package writing

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/transport"
)

// Statement has the placeholders of its database.
type Statement struct {
	SQL  string
	Args []any
}

// Table is one that may be written.
type Table struct {
	Engine, Schema, Name string
	Key                  []string // the columns of its primary key
}

var errName = errors.New("writing: a name is not an identifier")

type builder struct {
	engine string
	sql    strings.Builder
	args   []any
	err    error
}

func (b *builder) write(parts ...string) {
	for _, part := range parts {
		b.sql.WriteString(part)
	}
}

func (b *builder) name(name string) string {
	if !model.IsIdentifier(name) {
		b.err = errName
	}
	switch b.engine {
	case transport.MySQL:
		return "`" + name + "`"
	case transport.SQLServer:
		return "[" + name + "]"
	}

	return `"` + name + `"`
}

func (b *builder) path(schema, name string) string {
	if schema == "" {
		return b.name(name)
	}

	return b.schema(schema) + "." + b.name(name)
}

// schema is not chosen by anybody: the database said it. It may have any letter, as DOMAIN\user.
func (b *builder) schema(name string) string {
	switch b.engine {
	case transport.MySQL:
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	case transport.SQLServer:
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	}

	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (b *builder) names(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = b.name(name)
	}

	return strings.Join(quoted, ", ")
}

func (b *builder) value(value any) string {
	b.args = append(b.args, value)
	switch b.engine {
	case transport.Postgres:
		return "$" + strconv.Itoa(len(b.args))
	case transport.SQLServer:
		return "@p" + strconv.Itoa(len(b.args))
	}

	return "?"
}

func (b *builder) values(values []any) string {
	marks := make([]string, len(values))
	for i, value := range values {
		marks[i] = b.value(value)
	}

	return strings.Join(marks, ", ")
}

func (b *builder) done() (Statement, error) { return Statement{b.sql.String(), b.args}, b.err }

func (t Table) builder() *builder { return &builder{engine: t.Engine} }

// row chooses one by its key, and only among the ones that somebody may see.
func (b *builder) row(t Table, key []any, only []sqlgen.Only) {
	if len(t.Key) == 0 || len(key) != len(t.Key) {
		b.err = fmt.Errorf("writing: %d values for a key of %d columns", len(key), len(t.Key))

		return
	}
	for i, column := range t.Key {
		before := " AND "
		if i == 0 {
			before = " WHERE "
		}
		b.write(before, b.name(column), " = ", b.value(key[i]))
	}
	for _, limit := range only {
		if len(limit.Values) == 0 {
			b.write(" AND 0 = 1")

			continue
		}
		b.write(" AND ", b.name(limit.Column), " IN (", b.values(limit.Values), ")")
	}
}

// Read gives the row as it is now. When it is for changing it, nobody else changes it until the
// transaction ends.
func (t Table) Read(columns []string, key []any, only []sqlgen.Only, forChanging bool) (Statement, error) {
	b := t.builder()
	b.write("SELECT ", b.names(columns), " FROM ", b.path(t.Schema, t.Name))
	if forChanging && t.Engine == transport.SQLServer {
		b.write(" WITH (UPDLOCK, ROWLOCK, HOLDLOCK)")
	}
	b.row(t, key, only)
	if forChanging && t.Engine != transport.SQLServer {
		b.write(" FOR UPDATE")
	}

	return b.done()
}

// All gives every column of the row, to know how many the table has. What a login may not read is
// an error, and not one less.
func (t Table) All(key []any) (Statement, error) {
	b := t.builder()
	b.write("SELECT * FROM ", b.path(t.Schema, t.Name))
	b.row(t, key, nil)

	return b.done()
}

func (t Table) Update(columns []string, values, key []any, only []sqlgen.Only) (Statement, error) {
	b := t.builder()
	b.write("UPDATE ", b.path(t.Schema, t.Name), " SET ")
	for i, column := range columns {
		if i > 0 {
			b.write(", ")
		}
		b.write(b.name(column), " = ", b.value(values[i]))
	}
	b.row(t, key, only)

	return b.done()
}

func (t Table) Delete(key []any, only []sqlgen.Only) (Statement, error) {
	b := t.builder()
	b.write("DELETE FROM ", b.path(t.Schema, t.Name))
	b.row(t, key, only)

	return b.done()
}

// Made is how the key of a new row is known.
type Made int

const (
	// Given: it was among the values.
	Given Made = iota
	// Answered: the statement answers with it.
	Answered
	// Counted: another question gives the number that the database counted.
	Counted
)

// LastNumber is the question of Counted.
const LastNumber = "SELECT LAST_INSERT_ID()"

// Insert adds a row. Numbered says that the column of the key that is missing is a number.
func (t Table) Insert(columns []string, values []any, numbered bool) (Statement, Made, error) {
	b, made := t.builder(), Given
	if slices.ContainsFunc(t.Key, func(key string) bool { return !slices.Contains(columns, key) }) {
		made = Answered
	}
	output := ""
	if made == Answered {
		switch {
		case t.Engine == transport.MySQL:
			made = Counted
		case t.Engine == transport.SQLServer && numbered: // OUTPUT is refused in a table with triggers
			b.write("SET NOCOUNT ON; ")
		case t.Engine == transport.SQLServer:
			for _, key := range t.Key {
				output += ", INSERTED." + b.name(key)
			}
			output = " OUTPUT " + output[2:]
		}
	}
	b.write("INSERT INTO ", b.path(t.Schema, t.Name), " (", b.names(columns), ")", output, " VALUES (", b.values(values), ")")
	switch {
	case made == Answered && t.Engine == transport.Postgres:
		b.write(" RETURNING ", b.names(t.Key))
	case made == Answered && output == "":
		b.write("; SELECT CAST(SCOPE_IDENTITY() AS bigint)")
	}
	statement, err := b.done()

	return statement, made, err
}

// Again puts a row back as it was, with the numbers that the database had given to it.
func (t Table) Again(columns []string, values []any) (Statement, error) {
	b := t.builder()
	path := b.path(t.Schema, t.Name)
	identity := func(state string) string {
		return "IF OBJECTPROPERTY(OBJECT_ID(N'" + strings.ReplaceAll(path, "'", "''") + "'), 'TableHasIdentity') = 1 SET IDENTITY_INSERT " + path + " " + state
	}
	if t.Engine == transport.SQLServer {
		b.write(identity("ON"), "; ")
	}
	b.write("INSERT INTO ", path, " (", b.names(columns), ")")
	if t.Engine == transport.Postgres {
		b.write(" OVERRIDING SYSTEM VALUE")
	}
	b.write(" VALUES (", b.values(values), ")")
	if t.Engine == transport.SQLServer {
		b.write("; ", identity("OFF"))
	}

	return b.done()
}

// Call runs a procedure. The path is name or schema.name. Names are the ones of its parameters,
// which MySQL takes only by their order.
func Call(engine, path string, names []string, values []any) (Statement, error) {
	b := &builder{engine: engine}
	schema, name, isQualified := strings.Cut(path, ".")
	if !isQualified {
		schema, name = "", path
	} else if !model.IsIdentifier(schema) {
		return Statement{}, errName
	}
	closes := ")"
	if engine == transport.SQLServer {
		b.write("EXEC ", b.path(schema, name))
		closes = ""
	} else {
		b.write("CALL ", b.path(schema, name), "(")
	}
	for i, parameter := range names {
		switch {
		case i > 0:
			b.write(", ")
		case engine == transport.SQLServer:
			b.write(" ")
		}
		quoted := b.name(parameter)
		switch engine {
		case transport.Postgres:
			b.write(quoted, " => ")
		case transport.SQLServer:
			b.write("@", parameter, " = ")
		}
		b.write(b.value(values[i]))
	}
	b.write(closes)

	return b.done()
}

// Path tells whether a procedure may have this name.
func Path(path string) bool {
	schema, name, isQualified := strings.Cut(path, ".")

	return model.IsIdentifier(schema) && (!isQualified || model.IsIdentifier(name))
}
