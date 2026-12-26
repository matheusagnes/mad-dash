package sqlgen

import (
	"slices"
	"testing"

	"app/engine/model"
)

func TestTheRowsBehindAModel(t *testing.T) {
	m := Shop(t, func(d *model.Definition) {
		d.Fields = slices.DeleteFunc(d.Fields, func(f model.Field) bool {
			return !slices.Contains([]string{"status", "sold_at", "day", "country", "size"}, f.Name)
		})
		d.Fields = append(d.Fields, model.Field{Name: "total", Label: "total", Type: model.Number, Table: "o", Column: "total"})
		d.Metrics = nil
	})
	query, err := Rows(m, MySQL, Options{MaxRows: 10, Rows: EveryRow, Timezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	// Only the moment is turned into a day, and only the tables of the fields are read.
	const want = "select `o`.`status` as `d0`, `o`.`day` as `d1`, " +
		"date(coalesce(convert_tz(`o`.`sold_at`, 'UTC', 'UTC'), convert_tz(`o`.`sold_at`, '+00:00', '+00:00'))) as `d2`, " +
		"`c`.`country` as `d3`, (case when (`o`.`total` > ?) then ? else ? end) as `d4`, `o`.`total` as `d5` " +
		"from `orders` as `o` inner join `customers` as `c` on `o`.`customer_id` = `c`.`id` limit 11"
	if query.SQL != want || len(query.Args) != 3 {
		t.Errorf("got  %s %v\nwant %s", query.SQL, query.Args, want)
	}
	if joined := []Joined{{"c", true, false}}; !slices.Equal(query.Joined, joined) {
		t.Errorf("got %v, want %v", query.Joined, joined)
	}

	if _, err := Rows(m, MySQL, Options{MaxRows: 10}); err != errNoScope {
		t.Errorf("without a scope: got %v", err)
	}
	scope, err := NewRowScope([]TableRows{{Name: "orders", All: true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Rows(m, MySQL, Options{MaxRows: 10, Rows: scope}); err == nil {
		t.Error("a table outside of the scope was read")
	}
}

// TestWhichValuesAFieldHasForAReader: a goal of one part is only shown to who reads all of it.
func TestWhichValuesAFieldHasForAReader(t *testing.T) {
	m := Shop(t, func(d *model.Definition) {
		d.Fields = append(d.Fields, model.Field{Name: "called", Label: "called", Type: model.String, Table: "c", Column: "name"})
	})
	south := TableRows{Name: "customers", Column: "country", Values: []any{"BR", "AR"}}
	open := func(names ...string) (rows []TableRows) {
		for _, name := range names {
			rows = append(rows, TableRows{Name: name, All: true})
		}

		return rows
	}
	for name, test := range map[string]struct {
		field string
		rows  []TableRows
		want  []any
		known bool
	}{
		"the column of the rule":          {"country", append(open("orders", "items", "payments"), south), []any{"AR", "BR"}, true},
		"another column of that table":    {"called", append(open("orders", "items", "payments"), south), nil, false},
		"a column of another table":       {"status", append(open("orders", "items", "payments"), south), nil, false},
		"an expression":                   {"size", append(open("orders", "items", "payments"), south), nil, false},
		"no such field":                   {"nothing", append(open("orders", "items", "payments"), south), nil, false},
		"another table that is not whole": {"country", append(open("items", "payments"), south, TableRows{Name: "orders", Column: "status", Values: []any{"paid"}}), nil, false},
		"a table that they do not read":   {"country", append(open("orders", "items"), south), nil, false},
		"every row of every table":        {"country", open("orders", "items", "payments", "customers"), nil, false},
	} {
		scope, err := NewRowScope(test.rows)
		if err != nil {
			t.Fatal(err)
		}
		values, isKnown := scope.Confined(m, test.field)
		if isKnown != test.known || !slices.Equal(values, test.want) {
			t.Errorf("%s: got %v %v, want %v %v", name, values, isKnown, test.want, test.known)
		}
	}
	if values, isKnown := EveryRow.Confined(m, "country"); isKnown || values != nil {
		t.Errorf("who reads everything: %v", values)
	}
}
