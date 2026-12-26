package sqlgen_test

import (
	"errors"
	"testing"

	"app/engine/model"
	"app/engine/sqlgen"
)

func TestAModelIsWrittenAsOneTable(t *testing.T) {
	orders := model.Definition{
		Primary: "o",
		Tables:  []model.Table{{Alias: "o", Name: "orders"}, {Alias: "c", Name: "customers"}},
		Joins:   []model.Join{{Left: "o", Right: "c", Type: model.LeftJoin, On: []model.Pair{{Left: "customer_id", Right: "id"}}, Cardinality: model.One}},
		Fields: []model.Field{
			{Name: "id", Type: model.Number, Table: "o", Column: "id"},
			{Name: "customer", Type: model.String, Table: "c", Column: "name"},
			{Name: "total", Type: model.Number, Table: "o", Column: "total"},
			{Name: "net", Type: model.Number, Expression: "total * 0.9"},
		},
		Metrics: []model.Metric{{Name: "revenue", Agg: model.Sum, Field: "net", Filter: []model.Filter{}}},
	}
	flat := func(change func(*model.Definition)) (string, error) {
		t.Helper()
		definition := orders
		definition.Joins = append([]model.Join{}, orders.Joins...)
		change(&definition)
		m, err := sqlgen.Accept(definition, sqlgen.SQLite)
		if err != nil {
			t.Fatal(err)
		}

		return sqlgen.Flat(m, sqlgen.SQLite)
	}
	want := `select "o"."id" as "id", "c"."name" as "customer", "o"."total" as "total" from "orders" as "o" left join "customers" as "c" on "o"."customer_id" = "c"."id"`
	if got, err := flat(func(*model.Definition) {}); err != nil || got != want {
		t.Errorf("%v\ngot  %s\nwant %s", err, got, want)
	}
	for name, one := range map[string]struct {
		change func(*model.Definition)
		want   error
	}{
		"nobody said that it repeats nothing": {func(d *model.Definition) { d.Joins[0].Cardinality = "" }, sqlgen.ErrFlatRepeats},
		"it repeats rows":                     {func(d *model.Definition) { d.Joins[0].Cardinality = model.Many }, sqlgen.ErrFlatRepeats},
		"it takes rows away":                  {func(d *model.Definition) { d.Joins[0].Type = model.InnerJoin }, sqlgen.ErrFlatChooses},
	} {
		if _, err := flat(one.change); !errors.Is(err, one.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	params := model.Definition{Base: "sql", SQL: "select id from orders where state = :state", Params: []model.Param{{Name: "state", Type: model.String, Default: "SP"}},
		Fields: []model.Field{{Name: "id", Type: model.Number, Column: "id"}}, Metrics: []model.Metric{}}
	m, err := sqlgen.Accept(params, sqlgen.SQLite)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sqlgen.Flat(m, sqlgen.SQLite); !errors.Is(err, sqlgen.ErrFlatParams) {
		t.Error(err)
	}

	// The model that reads the table is the same for whoever asks it.
	reading := sqlgen.Reading(orders, "sales")
	if _, err := sqlgen.Accept(reading, sqlgen.SQLite); err != nil {
		t.Fatal(err)
	}
	if reading.Fields[1].Table != "t" || reading.Fields[1].Column != "customer" || reading.Fields[3] != orders.Fields[3] || len(reading.Joins) != 0 || reading.Tables[0].Name != "sales" || orders.Fields[1].Table != "c" {
		t.Errorf("%+v", reading)
	}
}
