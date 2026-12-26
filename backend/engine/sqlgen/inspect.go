package sqlgen

import (
	"errors"
	"fmt"
	"strings"

	"app/engine/result"
)

// These are only written for the lake, which is DuckDB.
var errOnlyLake = errors.New("sqlgen: only a table of the lake is inspected")

// How much an inspection tells of a column.
const (
	CommonValues = 8
	SpreadParts  = 12
)

// Inspected is a column to look at. Closely is for its most common values, and for how the numbers
// and the dates are spread, besides the counts.
type Inspected struct {
	Name    string
	Type    result.Type
	Closely bool
}

// Ordered tells whether the lowest and the highest value say something.
func (c Inspected) Ordered() bool {
	return c.Type == result.Number || c.Type == result.Date || c.Type == result.Datetime
}

// The rows of Inspect have the place of a column, one of these, two numbers and two texts.
const (
	InspectRows   = "rows"   // how many were read, in place -1
	InspectColumn = "column" // with a value, distinct, lowest, highest
	InspectCommon = "common" // with the value, nothing, the value
	InspectSpread = "spread" // in the part, which part, lowest and highest number of all
)

// Inspect looks at columns of a table with one query. A table with more rows than the sample is read
// by some of them, taken from all over it. The sample is zero for every row.
func Inspect(rows *RowScope, table, engine string, columns []Inspected, sample int64) (*Query, error) {
	d, visible, err := inspected(rows, table, engine)
	if err != nil {
		return nil, err
	}
	for _, column := range columns {
		if err := d.show(&visible, rows, table, column.Name); err != nil {
			return nil, err
		}
	}
	if len(visible.columns) == 0 {
		visible.columns = []fragment{raw("1 as md_none")}
	}
	from := d.selection(visible)
	if sample > 0 {
		from.sql += fmt.Sprintf(" using sample reservoir(%d rows) repeatable (1)", sample)
	}
	from = format("with md_rows as materialized ({0})\n", from)

	parts := []string{fmt.Sprintf("select -1 as md_c, '%s' as md_what, count(*) as md_n, cast(null as bigint) as md_m, cast(null as varchar) as md_a, cast(null as varchar) as md_b from md_rows", InspectRows)}
	for i, column := range columns {
		name := d.quote(column.Name)
		ends := "null, null"
		if column.Ordered() {
			ends = fmt.Sprintf("cast(min(%s) as varchar), cast(max(%[1]s) as varchar)", name)
		}
		parts = append(parts, fmt.Sprintf("select %d, '%s', count(%s), count(distinct %[3]s), %s from md_rows", i, InspectColumn, name, ends))
		if !column.Closely {
			continue
		}
		if column.Type != result.Bytes && column.Type != result.JSON {
			parts = append(parts, fmt.Sprintf(`select %d, '%s', n, null, a, null from (select substr(cast(%s as varchar), 1, 200) as a, count(*) as n
from md_rows where %[3]s is not null group by %[3]s order by count(*) desc, %[3]s limit %d) as md_top`, i, InspectCommon, name, CommonValues))
		}
		if column.Ordered() {
			number := "cast(" + name + " as double)"
			if column.Type != result.Number {
				number = "epoch(" + name + ")"
			}
			// Infinity and NaN have no place among the others, and are not zero less themselves.
			parts = append(parts, fmt.Sprintf(`select %d, '%s', count(*), cast(floor((v - lo) * %d / (hi - lo)) as bigint), cast(lo as varchar), cast(hi as varchar)
from (select %s as v from md_rows) as md_all, (select min(v) as lo, max(v) as hi from (select %[4]s as v from md_rows) as md_each where v - v = 0) as md_ends
where v - v = 0 and hi > lo group by 4, lo, hi`, i, InspectSpread, SpreadParts, number))
		}
	}

	return &Query{SQL: from.sql + strings.Join(parts, "\nunion all "), Args: from.args, Limit: 1 + len(columns)*(1+CommonValues+SpreadParts+1), Rows: rows}, nil
}

// Pairing is two tables and the columns that a join compares, by their places.
type Pairing struct {
	Left, Right               string
	LeftColumns, RightColumns []string
	// Whole tells which of the columns are whole numbers, of whichever size on each side.
	Whole []bool
	// OneIn reads the rows of one in so many of the values that are compared, the same ones on both
	// sides, so what is found of them is what is found of all.
	OneIn int64
}

// The columns of the answer of Matches, for the left table and then for the right one: its rows, the
// ones without a value to compare, the ones that were read, the ones that found another, the ones that
// found more than one, and how many one of them found at most. The last column is how many pairs
// there are.
const MatchColumns = 6

// Matches counts the rows of two tables that find another one in a join.
func Matches(rows *RowScope, engine string, match Pairing) (*Query, error) {
	n := len(match.LeftColumns)
	if n == 0 || n != len(match.RightColumns) || n != len(match.Whole) {
		return nil, errors.New("sqlgen: a join compares as many columns on each side")
	}
	left, err := match.side(rows, engine, match.Left, match.LeftColumns)
	if err != nil {
		return nil, err
	}
	right, err := match.side(rows, engine, match.Right, match.RightColumns)
	if err != nil {
		return nil, err
	}
	equal := make([]string, n)
	for i := range equal {
		equal[i] = fmt.Sprintf("l.k%d = r.k%[1]d", i)
	}
	counts := func(one, other string) string {
		return fmt.Sprintf(`cast(coalesce(sum(%s.n), 0) as bigint), cast(coalesce(sum(case when %s.n is not null then %[1]s.n end), 0) as bigint),
cast(coalesce(sum(case when %[2]s.n > 1 then %[1]s.n end), 0) as bigint), cast(coalesce(max(case when %[1]s.n is not null then %[2]s.n end), 0) as bigint)`, one, other)
	}
	sql := format(`with md_left as ({0}), md_right as ({1}),
md_l as (select {2}, count(*) as n from md_left where {3} group by {2}), md_r as (select {2}, count(*) as n from md_right where {3} group by {2})
select (select count(*) from md_left), (select count(*) from md_left where {4}), {5},
(select count(*) from md_right), (select count(*) from md_right where {4}), {6}, cast(coalesce(sum(l.n * r.n), 0) as bigint)
from md_l as l full join md_r as r on {7}`,
		left, right, raw(match.each("%s", ", ")), raw(match.read()), raw(match.each("%s is null", " or ")),
		raw(counts("l", "r")), raw(counts("r", "l")), raw(strings.Join(equal, " and ")))

	return &Query{SQL: sql.sql, Args: sql.args, Limit: 1, Rows: rows}, nil
}

func (m *Pairing) side(rows *RowScope, engine, table string, columns []string) (fragment, error) {
	d, visible, err := inspected(rows, table, engine)
	if err != nil {
		return fragment{}, err
	}
	for i, column := range columns {
		if err := d.show(&visible, rows, table, column); err != nil {
			return fragment{}, err
		}
		visible.columns[i].sql += fmt.Sprintf(" as k%d", i)
	}

	return d.selection(visible), nil
}

func (m *Pairing) each(template, separator string) string {
	all := make([]string, len(m.Whole))
	for i := range all {
		all[i] = fmt.Sprintf(template, fmt.Sprintf("k%d", i))
	}

	return strings.Join(all, separator)
}

func (m *Pairing) read() string {
	read := m.each("%s is not null", " and ")
	if m.OneIn < 2 {
		return read
	}
	keys := strings.Split(m.each("%s", ","), ",")
	for i := range keys {
		if m.Whole[i] {
			// The same number has another hash in another type.
			keys[i] = "cast(" + keys[i] + " as bigint)"
		}
	}

	return fmt.Sprintf("%s and hash(%s) %% %d = 0", read, strings.Join(keys, ", "), m.OneIn)
}

func inspected(rows *RowScope, table, engine string) (*dialect, selection, error) {
	if engine != Lake {
		return nil, selection{}, errOnlyLake
	}

	return visibleRows(rows, table, engine)
}

// show adds a column to what is read, if it may be.
func (d *dialect) show(s *selection, rows *RowScope, table, column string) error {
	if schema, name := split(table); rows.Hides(schema, name, column) {
		return ErrHidden
	}
	s.columns = append(s.columns, raw(d.quote(column)))

	return nil
}
