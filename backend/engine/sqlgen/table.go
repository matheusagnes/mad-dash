package sqlgen

import (
	"fmt"
	"strings"

	"app/engine/model"
)

// sampleAlias names the rows a profile is made of.
const sampleAlias = "md_scope_sample"

// Preview reads the first rows of a table that a person may see. The table is written as
// name or schema.name. Columns are the ones it has, which only matter to who has some
// hidden: the others get whatever is there.
func Preview(rows *RowScope, table, engine string, columns []string, limit int) (*Query, error) {
	d, visible, err := visibleRows(rows, table, engine)
	if err != nil {
		return nil, err
	}
	schema, name := split(table)
	if rows.hidesAny(schema, name) {
		for _, column := range columns {
			if model.IsIdentifier(column) && !rows.Hides(schema, name, column) {
				visible.columns = append(visible.columns, raw(d.quote(column)))
			}
		}
		if visible.columns == nil {
			return nil, errHidden()
		}
	}
	limit = max(1, limit)
	visible.limit = limit + 1

	return d.query(visible, rows, limit), nil
}

// AllOf is the SELECT that somebody would type to see a table. It leaves nobody's rows out.
func AllOf(table, engine string) (string, error) {
	d, every, err := visibleRows(EveryRow, table, engine)
	if err != nil {
		return "", err
	}

	return d.selection(every).sql, nil
}

// ProfileColumn is a column to count, and to find the limits of when it has an order.
type ProfileColumn struct {
	Name string
	Type model.FieldType
}

// Profile counts the values of columns over a sample of the rows a person may see. The
// result has one row: md_rows, then md_nn_0 (not null), md_dc_0 (distinct), md_mn_0 and
// md_mx_0 (lowest and highest) of the first column, and so on.
func Profile(rows *RowScope, table, engine string, columns []ProfileColumn, sample int) (*Query, error) {
	d, visible, err := visibleRows(rows, table, engine)
	if err != nil {
		return nil, err
	}
	// Sampled after the restriction: a sample of the whole table would show, by what is
	// missing, that there are other rows.
	visible.limit = max(1, sample)

	profile := selection{
		columns: []fragment{raw("count(*) as " + d.quote("md_rows"))},
		from:    format("({0}) as {1}", d.selection(visible), raw(d.quote(sampleAlias))),
		limit:   2,
	}
	for i, column := range columns {
		if !model.IsIdentifier(column.Name) {
			return nil, fmt.Errorf("sqlgen: cannot profile the column %q", column.Name)
		}
		if schema, name := split(table); rows.Hides(schema, name, column.Name) {
			return nil, errHidden()
		}
		add := func(function, prefix string) {
			profile.columns = append(profile.columns, raw(fmt.Sprintf("%s%s) as %s",
				function, d.quote(column.Name), d.quote(fmt.Sprintf("%s%d", prefix, i)))))
		}
		add("count(", "md_nn_")
		add("count(distinct ", "md_dc_")
		switch column.Type {
		case model.Number, model.Date, model.Datetime:
			add("min(", "md_mn_")
			add("max(", "md_mx_")
		}
	}

	return d.query(profile, rows, 1), nil
}

// Labels reads the text that stands for each key of a table, as md_fk_key and
// md_fk_label, leaving out the keys a person may not see.
func Labels(rows *RowScope, table, engine, keyColumn, labelColumn string, keys []any) (*Query, error) {
	d, visible, err := visibleRows(rows, table, engine)
	if err != nil {
		return nil, err
	}
	if !model.IsIdentifier(keyColumn) || !model.IsIdentifier(labelColumn) {
		return nil, fmt.Errorf("sqlgen: cannot read labels from %q and %q", keyColumn, labelColumn)
	}
	if schema, name := split(table); rows.Hides(schema, name, keyColumn) || rows.Hides(schema, name, labelColumn) {
		return nil, errHidden()
	}
	limit := max(1, len(keys))
	visible.columns = []fragment{
		raw(d.quote(keyColumn) + " as " + d.quote("md_fk_key")),
		raw(d.quote(labelColumn) + " as " + d.quote("md_fk_label")),
	}
	visible.where = append(visible.where, d.in(keyColumn, keys))
	visible.limit = limit + 1

	return d.query(visible, rows, limit), nil
}

func visibleRows(rows *RowScope, table, engine string) (*dialect, selection, error) {
	d, err := dialectOf(engine)
	if err != nil {
		return nil, selection{}, err
	}
	if rows == nil {
		return nil, selection{}, errNoScope
	}
	schema, name := split(table)
	visible, err := rows.selection(d, schema, name)

	return d, visible, err
}

// split reads name or schema.name.
func split(table string) (schema, name string) {
	schema, name, qualified := strings.Cut(table, ".")
	if !qualified {
		return "", table
	}

	return schema, name
}

func (d *dialect) query(s selection, rows *RowScope, limit int) *Query {
	sql := d.selection(s)

	return &Query{SQL: sql.sql, Args: sql.args, Limit: limit, Rows: rows}
}
