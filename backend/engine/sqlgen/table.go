package sqlgen

import (
	"fmt"
	"slices"
	"strings"

	"app/engine/model"
)

// sampleAlias names the rows a profile is made of.
const sampleAlias = "md_scope_sample"

// Preview reads the first rows of a table that a person may see. The table is written as
// name or schema.name.
func Preview(rows *RowScope, table, engine string, limit int) (*Query, error) {
	d, visible, err := visibleRows(rows, table, engine)
	if err != nil {
		return nil, err
	}
	schema, name := split(table)
	if !rows.every {
		for _, column := range rows.tables[[2]string{schema, name}].Columns {
			visible.columns = append(visible.columns, raw(d.quote(column)))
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
		from:    d.aliased(format("({0})", d.selection(visible)), sampleAlias),
		limit:   2,
	}
	for i, column := range columns {
		if !model.IsIdentifier(column.Name) {
			return nil, fmt.Errorf("sqlgen: cannot profile the column %q", column.Name)
		}
		if schema, name := split(table); rows.Hides(schema, name, column.Name) {
			return nil, ErrHidden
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
		return nil, ErrHidden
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

// Only is a column and the values that its rows have to have.
type Only struct {
	Column string
	Values []any
}

// TablePage is a part of a table, for who may change its rows.
type TablePage struct {
	Columns []string
	Only    []Only
	Text    string   // that one of Among has
	Among   []string // columns of text
	// Order is a column of Columns, or empty for the key alone, which makes the order of every
	// page the same.
	Order       string
	Descending  bool
	Key         []string
	Skip, Limit int
}

// PageOf reads some rows of a table that a person may see.
func PageOf(rows *RowScope, table, engine string, page TablePage) (*Query, error) {
	d, visible, err := visibleRows(rows, table, engine)
	if err != nil {
		return nil, err
	}
	schema, name := split(table)
	use := func(column string) (fragment, error) {
		if !model.IsIdentifier(column) {
			return fragment{}, fmt.Errorf("sqlgen: cannot read the column %q", column)
		}
		if rows.Hides(schema, name, column) {
			return fragment{}, ErrHidden
		}

		return raw(d.quote(column)), nil
	}
	for _, column := range page.Columns {
		read, err := use(column)
		if err != nil {
			return nil, err
		}
		visible.columns = append(visible.columns, read)
	}
	for _, only := range page.Only {
		if _, err := use(only.Column); err != nil {
			return nil, err
		}
		visible.where = append(visible.where, d.in(only.Column, only.Values))
	}
	if page.Text != "" {
		found := []fragment{}
		for _, column := range page.Among {
			read, err := use(column)
			if err != nil {
				return nil, err
			}
			pattern := "%" + d.wildcards.Replace(page.Text) + "%"
			found = append(found, format("{0} {1} {2}{3}", read, raw(d.ignoreCase), value(pattern), raw(d.likeEscape)))
		}
		if len(found) == 0 {
			found = append(found, raw("0 = 1"))
		}
		visible.where = append(visible.where, format("({0})", joinAll(found, " or ")))
	}
	order := page.Key
	if page.Order != "" {
		order = append([]string{page.Order}, slices.DeleteFunc(slices.Clone(page.Key), func(key string) bool { return key == page.Order })...)
	}
	for i, column := range order {
		by, err := use(column)
		if err != nil {
			return nil, err
		}
		if i == 0 && page.Descending {
			by.sql += " desc"
		}
		visible.order = append(visible.order, by)
	}
	limit := max(1, page.Limit)
	visible.skip, visible.limit = max(0, page.Skip), limit+1

	return d.query(visible, rows, limit), nil
}

// Only is what the rows of a table have in common for a person who may not see all of them. The
// second is false for a table that they see nothing of.
func (s *RowScope) Only(table string) (only []Only, isVisible bool) {
	schema, name := split(table)
	if !s.Visible(schema, name) {
		return nil, false
	}
	if rows := s.tables[[2]string{schema, name}]; !s.every && !rows.All {
		only = []Only{{rows.Column, rows.Values}}
	}

	return only, true
}
