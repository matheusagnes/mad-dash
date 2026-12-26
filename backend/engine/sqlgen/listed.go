package sqlgen

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"app/engine/model"
	"app/engine/result"
)

// List reads rows that no query gives, as the ones with calculations, in the way that a
// database reads the others: a page of them, and whether there are more, or one row with
// the totals.
func (o Options) List(rows [][]any, columns []Listed) (page [][]any, more bool, err error) {
	listing := o.Listing
	for _, condition := range listing.Where {
		holds, err := o.condition(condition, columns[condition.Column])
		if err != nil {
			return nil, false, err
		}
		var kept [][]any
		for _, row := range rows {
			if holds(row[condition.Column]) {
				kept = append(kept, row)
			}
		}
		rows = kept
	}
	if listing.Totals != nil {
		total := []any{int64(len(rows))}
		for _, t := range listing.Totals {
			total = append(total, together(rows, t, columns[t.Column].Type))
		}

		return [][]any{total}, false, nil
	}

	for _, sort := range listing.Sort {
		if column := columns[sort.Column]; !column.Sortable() {
			return nil, false, refuse(column.Name, "Column '%s' cannot be sorted.", column.Name)
		}
	}
	if len(listing.Sort) > 0 {
		rows = slices.Clone(rows)
		slices.SortStableFunc(rows, func(a, b []any) int {
			for _, sort := range listing.Sort {
				by := compareCells(a[sort.Column], b[sort.Column], columns[sort.Column].Type)
				if sort.Descending {
					by = -by
				}
				if by != 0 {
					return by
				}
			}

			return 0
		})
	}
	from := min(listing.Skip, len(rows))
	to := min(from+o.Size(), len(rows))

	return rows[from:to], to < len(rows), nil
}

// condition gives how to tell whether a cell is one that somebody wants. As in a query,
// what is empty is only found by asking for it.
func (o Options) condition(condition Condition, column Listed) (func(cell any) bool, error) {
	filter, kind := condition.Filter, column.Type
	switch {
	case filter.Op == "is_null":
		return func(cell any) bool { return cell == nil }, nil
	case filter.Op == "is_not_null":
		return func(cell any) bool { return cell != nil }, nil
	case !column.Sortable():
		return nil, refuse(filter.Field, "Column '%s' cannot be filtered.", filter.Field)
	case filter.Value == nil:
		return nil, refuse(filter.Field, "Op '%s' on '%s' requires a value.", filter.Op, filter.Field)
	}
	isText := slices.Contains([]string{"contains", "starts_with", "ends_with"}, filter.Op)
	if isText && kind != model.String || kind == model.Boolean && !slices.Contains([]string{"=", "!=", "in", "not_in"}, filter.Op) {
		return nil, refuse(filter.Field, "Op '%s' cannot apply to '%s', which is a %s.", filter.Op, filter.Field, kind)
	}
	if kind == model.Date || kind == model.Datetime {
		var err error
		if filter, err = o.Dated(filter); err != nil {
			return nil, err
		}
	}
	written, err := operands(filter)
	if err != nil {
		return nil, err
	}
	values := make([]any, len(written))
	for i, value := range written {
		if values[i], err = checkValue(value, kind, filter.Field); err != nil {
			return nil, err
		}
	}

	return func(cell any) bool {
		if cell == nil {
			return false
		}
		is := func(value any) bool { return against(cell, value, kind) == 0 }
		first := against(cell, values[0], kind)
		switch filter.Op {
		case "=":
			return first == 0
		case "!=":
			return first != 0
		case ">":
			return first > 0
		case ">=":
			return first >= 0
		case "<":
			return first < 0
		case "<=":
			return first <= 0
		case "between":
			return first >= 0 && against(cell, values[1], kind) <= 0
		case "in":
			return slices.ContainsFunc(values, is)
		case "not_in":
			return !slices.ContainsFunc(values, is)
		}
		text, part := strings.ToLower(fmt.Sprint(cell)), strings.ToLower(values[0].(string))
		switch filter.Op {
		case "starts_with":
			return strings.HasPrefix(text, part)
		case "ends_with":
			return strings.HasSuffix(text, part)
		}

		return strings.Contains(text, part)
	}, nil
}

// against compares a cell with a value that somebody wrote. A day is all of its moments.
func against(cell, value any, kind model.FieldType) int {
	if kind == model.Date || kind == model.Datetime {
		text, day := fmt.Sprint(cell), value.(string)

		return strings.Compare(text[:min(len(text), len(day))], day)
	}

	return compareCells(cell, value, kind)
}

// compareCells orders two values of a column, with nothing below everything.
func compareCells(a, b any, kind model.FieldType) int {
	if a == nil || b == nil {
		return truth(a != nil) - truth(b != nil)
	}
	switch kind {
	case model.Number:
		if x, isWhole := a.(int64); isWhole {
			if y, isWhole := b.(int64); isWhole {
				return cmp.Compare(x, y)
			}
		}
		x, _ := result.Float(a)
		y, _ := result.Float(b)

		return cmp.Compare(x, y)
	case model.Boolean:
		return truth(a == true) - truth(b == true)
	}

	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

func truth(value bool) int {
	if value {
		return 1
	}

	return 0
}

// together puts the values of a column together, as the function of a database does.
func together(rows [][]any, total Total, kind model.FieldType) any {
	var cells []any
	for _, row := range rows {
		if row[total.Column] != nil {
			cells = append(cells, row[total.Column])
		}
	}
	compare := func(a, b any) int { return compareCells(a, b, kind) }
	switch total.Aggregation {
	case model.Count:
		return int64(len(cells))
	case model.CountDistinct:
		slices.SortFunc(cells, compare)

		return int64(len(slices.CompactFunc(cells, func(a, b any) bool { return compare(a, b) == 0 })))
	}
	if len(cells) == 0 {
		return nil
	}
	switch total.Aggregation {
	case model.Min:
		return slices.MinFunc(cells, compare)
	case model.Max:
		return slices.MaxFunc(cells, compare)
	case model.Sum:
		sum := 0.0
		for _, cell := range cells {
			value, _ := result.Float(cell)
			sum += value
		}

		return sum
	}
	panic("sqlgen: a table has no total of " + string(total.Aggregation))
}
