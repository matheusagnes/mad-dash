package pivot

import (
	"slices"

	"app/engine/failure"
	"app/engine/ordered"
	"app/engine/sqlgen"
)

// Order puts the fields of a pivot in other places. Each one is the number of a field in
// Dimensions, so it can name nothing that the author did not put there.
type Order struct{ Rows, Columns []int }

// ParseOrder reads {rows: [0, 2], cols: [1]}, and nil as no order.
func ParseOrder(written any) (*Order, error) {
	if written == nil {
		return nil, nil
	}
	object, _ := written.(*ordered.Map)
	if object == nil {
		return nil, noOrder()
	}
	order := &Order{}
	for key, places := range map[string]*[]int{"rows": &order.Rows, "cols": &order.Columns} {
		value, sent := object.Get(key)
		items, isList := value.([]any)
		if sent && !isList || len(items) > maxRows+maxColumns {
			return nil, noOrder()
		}
		for _, item := range items {
			place, isPlace := item.(int64)
			if !isPlace || place < 0 || place >= maxRows+maxColumns {
				return nil, noOrder()
			}
			*places = append(*places, int(place))
		}
	}

	return order, nil
}

// In is the same table with its fields in that order. Every field stays in it, once.
func (s *Spec) In(order Order) (Spec, error) {
	fields := s.Dimensions()
	places := slices.Concat(order.Rows, order.Columns)
	slices.Sort(places)
	for i, place := range places {
		if place != i {
			return Spec{}, noOrder()
		}
	}
	if len(places) != len(fields) || len(order.Rows) == 0 || len(order.Rows) > maxRows || len(order.Columns) > maxColumns {
		return Spec{}, noOrder()
	}
	table := *s
	table.Rows, table.Columns = nil, nil
	for _, place := range order.Rows {
		table.Rows = append(table.Rows, fields[place])
	}
	for _, place := range order.Columns {
		table.Columns = append(table.Columns, fields[place])
	}
	table.Totals = s.totalsOf(table.Rows)

	return table, nil
}

// totalsOf keeps out the totals that the author did not want. A field that went to the other
// side takes its own with it. When only some of them did, a total is of fields that the author
// never put together, so there is one only when the author shows both kinds.
func (s *Spec) totalsOf(rows []sqlgen.Dimension) Totals {
	totals := s.Totals
	isRow := func(field sqlgen.Dimension) bool {
		return slices.ContainsFunc(s.Rows, func(row sqlgen.Dimension) bool { return row.Field == field.Field })
	}
	moved := slices.ContainsFunc(rows, func(row sqlgen.Dimension) bool { return !isRow(row) })
	switch {
	case !moved && len(rows) == len(s.Rows):
	case len(rows) == len(s.Columns) && !slices.ContainsFunc(rows, isRow):
		totals.Rows, totals.Columns = totals.Columns, totals.Rows
	case !Shows(totals.Rows) || !Shows(totals.Columns):
		no := false
		totals.Rows, totals.Columns = &no, &no
	}

	return totals
}

func noOrder() error {
	return failure.New(failure.InvalidParams, "The order of a pivot has each of its fields once, in rows or in cols.", failure.Details("reason", "pivot"))
}
