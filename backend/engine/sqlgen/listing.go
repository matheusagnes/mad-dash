package sqlgen

import (
	"cmp"
	"slices"

	"app/engine/model"
	"app/engine/sqltext"
)

const listAlias = "__md_list"

// Listing is how a person reads a table with more rows than a page: in which order, which
// of them, and from where. It is about the whole answer and not only what is on the
// screen, so it goes around the query. Its columns go by their place in the answer.
type Listing struct {
	Sort  []Sort      // or none for the order of the query
	Where []Condition // all must hold
	Skip  int         // rows before the first one
	Size  int         // or zero for as many as allowed
	// Totals, when not nil, gives one row about all of them instead of a page.
	Totals []Total
}

type Sort struct {
	Column     int
	Descending bool
}

// Condition is a filter on a column of the answer. The Field is only its name, for whoever
// reads an error.
type Condition struct {
	Column int
	model.Filter
}

// Total puts the values of a column together. Count is of the ones that are not null.
type Total struct {
	Column      int
	Aggregation model.Aggregation
}

// Plain tells whether the rows are the first ones, in the order of the query.
func (l *Listing) Plain() bool {
	return l == nil || len(l.Sort) == 0 && len(l.Where) == 0 && l.Skip == 0 && l.Totals == nil
}

// Listed is a column of an answer that was not written here.
type Listed struct {
	Name string
	Type model.FieldType // empty when values of its type cannot be compared
}

// Sortable tells whether rows can be in the order of a column.
func (l Listed) Sortable() bool { return l.Type != "" }

// List reads a statement that somebody typed, with ? for its values, as a table. A column
// is found by its name, which has to be the only one.
func List(sql string, args []any, columns []Listed, engine string, options Options) (string, []any, error) {
	d, err := dialectOf(engine)
	if err != nil {
		return "", nil, err
	}
	listing := options.Listing
	if len(listing.Sort) == 0 && len(listing.Where) == 0 && listing.Totals == nil {
		sql, err = sqltext.Paged(sql, engine, listing.Skip, options.Size())

		return sql, args, err
	}
	with, body, err := sqltext.Inside(sql, engine)
	if err != nil {
		return "", nil, err
	}

	// The same rows in another order are the same page, so what is equal in every column
	// that can be compared does not matter.
	var ties []sorting
	if len(listing.Sort) > 0 { // or the statement has its order
		for _, column := range columns {
			if column.Sortable() {
				ties = append(ties, sorting{column: column.Name})
			}
		}
	}
	w := &writer{options: options, dialect: d}
	out, err := w.around(fragment{body, args}, columns, nil, ties)

	return with + out.sql, out.args, err
}

// list reads the answer of a question as a table. The first rows that a question asks for
// are the whole table, whatever the order they are read in.
func (w *writer) list(query *Query, rows selection, order []sorting, first int) error {
	if rows.limit = first; first > 0 {
		rows.order = w.sorted(order)
	}
	if err := w.inside(rows); err != nil {
		return err
	}
	columns := make([]Listed, len(query.Columns))
	var ties []sorting
	for i, column := range query.Columns {
		columns[i] = Listed{column.Key, column.Type}
		if column.Key[0] == 'd' { // no two rows have the same ones
			ties = append(ties, sorting{column: column.Key})
		}
	}
	query.Limit = w.options.Size()
	inner := w.selection(rows)
	if w.ordersByNumber && len(rows.order) > 0 { // which leaves the number of each row in the answer
		names := make([]fragment, len(columns))
		for i, column := range columns {
			names[i] = raw(w.quote(column.Name))
		}
		inner = format("select {0} from {1}", joinAll(names, ", "), w.aliased(format("({0})", inner), listAlias))
	}
	out, err := w.around(inner, columns, order, ties)
	query.SQL, query.Args = out.sql, out.args

	return err
}

// Size is how many rows a page has, without the one that tells that there are more.
func (o Options) Size() int {
	if most := max(1, o.MaxRows); o.Listing.Size <= 0 || o.Listing.Size > most {
		return most
	}

	return o.Listing.Size
}

// around writes the page, or the totals, of what a statement gives.
func (w *writer) around(inner fragment, columns []Listed, order, ties []sorting) (fragment, error) {
	listing := w.options.Listing
	// The line break ends a comment on the last line.
	page := selection{from: w.aliased(format("({0}\n)", inner), listAlias)}
	// A moment is compared as it is shown, which is how the database wrote it.
	shown := *w
	shown.options.Timezone = ""
	for _, condition := range listing.Where {
		column := columns[condition.Column]
		if !column.Sortable() && condition.Op != "is_null" && condition.Op != "is_not_null" {
			return fragment{}, refuse(condition.Field, "Column '%s' cannot be filtered.", condition.Field)
		}
		filter := condition.Filter
		if column.Type == model.Date || column.Type == model.Datetime {
			var err error
			if filter, err = w.options.Dated(filter); err != nil {
				return fragment{}, err
			}
		}
		where, err := shown.compare(raw(w.quote(column.Name)), column.Type, filter)
		if err != nil {
			return fragment{}, err
		}
		page.where = append(page.where, where)
	}

	if listing.Totals != nil {
		page.columns = []fragment{format(w.function(model.Count), everyRow(w.function(model.Count)))}
		for _, total := range listing.Totals {
			page.columns = append(page.columns, w.together(total.Aggregation, raw(w.quote(columns[total.Column].Name))))
		}
		for i := range page.columns {
			page.columns[i] = w.as(page.columns[i], "t", i)
		}

		return w.selection(page), nil
	}

	if len(listing.Sort) > 0 {
		order = nil
	}
	for _, sort := range listing.Sort {
		column := columns[sort.Column]
		if !column.Sortable() {
			return fragment{}, refuse(column.Name, "Column '%s' cannot be sorted.", column.Name)
		}
		order = append(order, sorting{column.Name, sort.Descending})
	}
	order = slices.Clone(order)
	for _, tie := range ties {
		// SQL Server refuses a column that is twice in the order.
		if !slices.ContainsFunc(order, func(by sorting) bool { return by.column == tie.column }) {
			order = append(order, tie)
		}
	}
	page.order = w.sorted(order)
	page.limit, page.skip = w.options.Size()+1, listing.Skip

	return w.selection(page), nil
}

func (d *dialect) together(aggregation model.Aggregation, value fragment) fragment {
	return format(d.function(aggregation), value)
}

func (d *dialect) function(aggregation model.Aggregation) string {
	return cmp.Or(d.aggregates[aggregation], aggregates[aggregation])
}
