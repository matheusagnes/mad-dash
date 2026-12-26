package sqlgen

import (
	"fmt"
	"strconv"
	"strings"

	"app/engine/sqltext"
)

// selection is a SELECT in parts. Only what is set is written.
type selection struct {
	columns []fragment // or none for every column
	from    fragment
	joins   []fragment
	where   []fragment // all must hold
	group   []fragment
	having  []fragment
	order   []fragment
	limit   int
	skip    int     // rows before the first one
	others  *others // rows that one of the joins misses, for rows to add
}

func (d *dialect) selection(s selection) fragment {
	if d.name == Oracle && s.limit > 0 {
		from, rows := s.skip, s.limit
		s.skip, s.limit = 0, 0
		page := d.selection(s)
		if from == 0 {
			page.sql = fmt.Sprintf("select * from (%s) where rownum <= %d", page.sql, rows)
		} else { // offset only came with version 12
			page.sql = fmt.Sprintf(`select * from (select "__MD".*, rownum as "%s" from (%s) "__MD" where rownum <= %d) where "%[1]s" > %[4]d`,
				sqltext.PageRow, page.sql, from+rows, from)
		}

		return page
	}
	parts := []fragment{raw("select")}
	limit := raw(strconv.Itoa(s.limit))
	if s.limit > 0 && d.name == Firebird {
		parts = append(parts, format("first {0} skip {1}", limit, raw(strconv.Itoa(s.skip))))
	}
	if s.limit > 0 && s.skip == 0 && d.name == SQLServer {
		parts = append(parts, format("top {0}", limit))
	}
	if s.columns == nil {
		parts = append(parts, raw("*"))
	} else {
		parts = append(parts, joinAll(s.columns, ", "))
	}
	parts = append(parts, format("from {0}", s.from))
	parts = append(parts, s.joins...)
	for _, clause := range []struct {
		template, separator string
		items               []fragment
	}{
		{"where {0}", " and ", s.where},
		{"group by {0}", ", ", s.group},
		{"having {0}", " and ", s.having},
		{"order by {0}", ", ", s.order},
	} {
		if len(clause.items) > 0 {
			parts = append(parts, format(clause.template, joinAll(clause.items, clause.separator)))
		}
	}
	skip := raw(strconv.Itoa(s.skip))
	switch {
	case d.name == Firebird: // at the start
	case s.limit > 0 && d.name == Trino:
		if s.skip > 0 {
			parts = append(parts, format("offset {0}", skip))
		}
		parts = append(parts, format("limit {0}", limit))
	case s.limit > 0 && d.name != SQLServer:
		parts = append(parts, format("limit {0}", limit))
		if s.skip > 0 {
			parts = append(parts, format("offset {0}", skip))
		}
	case s.skip > 0 && d.name == SQLServer:
		if len(s.order) == 0 {
			parts = append(parts, raw("order by (select null)"))
		}
		parts = append(parts, format("offset {0} rows fetch next {1} rows only", skip, limit))
	}

	return joinAll(parts, " ")
}

// path writes a table, with its schema when it has one.
func (d *dialect) path(schema, name string) string {
	if schema == "" {
		return d.quote(name)
	}

	return d.quote(schema, name)
}

// in writes a condition no row meets when there are no values.
func (d *dialect) in(column string, values []any) fragment {
	if len(values) == 0 {
		return raw("0 = 1")
	}

	return format("{0} in ({1})", raw(d.quote(column)), fragment{strings.Repeat("?, ", len(values)-1) + "?", values})
}
