package sqlgen

import (
	"errors"

	"app/engine/model"
)

// Why a model cannot be written as one table.
var (
	ErrFlatParams  = errors.New("sqlgen: the model has parameters, and a table has no place for them")
	ErrFlatRepeats = errors.New("sqlgen: a join of the model repeats rows, and one table would count them twice")
	// A question that reads no field of the other table does not lose its rows, and with one table it would.
	ErrFlatChooses = errors.New("sqlgen: a join of the model takes rows away")
	ErrFlatEmpty   = errors.New("sqlgen: the model has no column")
)

// Flat writes every row of a model with one column for each field that is read from the database,
// as it is there and with the name of the field. The calculated ones are left out: whoever reads the
// answer calculates them again.
func Flat(m *Model, engine string) (string, error) {
	if len(m.definition.Params) > 0 {
		return "", ErrFlatParams
	}
	w, err := newWriter(m, engine, Options{Rows: EveryRow})
	if err != nil {
		return "", err
	}
	var columns []fragment
	var tables []string
	for _, field := range m.definition.Fields {
		if field.Expression != "" {
			continue
		}
		read, err := w.field(field.Name)
		if err != nil {
			return "", err
		}
		columns = append(columns, format("{0} as {1}", read.fragment, raw(w.quote(field.Name))))
		tables = append(tables, read.tables...)
	}
	if len(columns) == 0 {
		return "", ErrFlatEmpty
	}
	p := m.plan(tables)
	if len(p.many) > 0 {
		return "", ErrFlatRepeats
	}
	for _, table := range p.joined {
		if m.parents[table].join.Type != model.LeftJoin {
			return "", ErrFlatChooses
		}
	}
	rows, err := w.read(p, &Query{})
	if err != nil {
		return "", err
	}
	rows.columns = columns

	return w.selection(rows).sql, nil
}

// Reading gives a definition that reads the answer of Flat from a table, and is the same in all else.
func Reading(definition model.Definition, table string) model.Definition {
	const alias = "t"
	definition.Base, definition.SQL, definition.Joins = "", "", nil
	definition.Primary, definition.Tables = alias, []model.Table{{Alias: alias, Name: table}}
	fields := make([]model.Field, len(definition.Fields))
	for i, field := range definition.Fields {
		if field.Expression == "" {
			field.Table, field.Column = alias, field.Name
		}
		fields[i] = field
	}
	definition.Fields = fields

	return definition
}
