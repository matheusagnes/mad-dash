package meaning_test

import (
	"testing"

	"app/engine/meaning"
	"app/engine/model"
)

func TestTypes(t *testing.T) {
	for _, c := range []struct {
		native, name string
		want         model.FieldType
	}{
		{"INTEGER", "id", model.Number}, {"int(10) unsigned", "x", model.Number}, {"double precision", "x", model.Number},
		{"NUMBER(38,0)", "x", model.Number}, {"NUMERIC(10,2)", "x", model.Number}, {"Nullable(Decimal(10, 2))", "x", model.Number}, {"LowCardinality(Nullable(String))", "x", model.String},
		{"timestamp without time zone", "x", model.Datetime}, {"DateTime64(3)", "x", model.Datetime}, {"Nullable(Date)", "x", model.Date},
		{"boolean", "x", model.Boolean}, {"varchar(20)", "order_date", model.String},
		{"TEXT", "order_date", model.Date}, {"", "data", model.Date}, {"TEXT", "created_at", model.Datetime}, {"TEXT", "name", model.String}, {"", "", model.String},
		// Not numbers, though their names have an INT, and not dates.
		{"interval", "x", model.String}, {"point", "x", model.String}, {"int4range", "x", model.String}, {"daterange", "x", model.String},
		{"integer[]", "x", model.String}, {"Array(Int64)", "x", model.String}, {"enum('DATE','INT')", "x", model.String},
	} {
		if got := meaning.Type(c.native, c.name); got != c.want {
			t.Errorf("%s %s is %s, want %s", c.native, c.name, got, c.want)
		}
	}
}

func TestGuesses(t *testing.T) {
	for _, c := range []struct {
		column   meaning.Column
		seen     *meaning.Range
		semantic string
		agg      model.Aggregation
	}{
		{meaning.Column{Name: "total", Native: "REAL"}, nil, "currency", model.Sum},
		{meaning.Column{Name: "qty", Native: "INT"}, nil, "quantity", model.Sum},
		{meaning.Column{Name: "entrada", Native: "smallmoney"}, nil, "currency", model.Sum},
		{meaning.Column{Name: "monthly_fee", Native: "INT"}, nil, "currency", model.Sum},
		{meaning.Column{Name: "coffees", Native: "INT"}, nil, "quantity", model.Sum},
		{meaning.Column{Name: "margin", Native: "FLOAT"}, nil, "quantity", model.Sum},
		{meaning.Column{Name: "margin", Native: "FLOAT"}, &meaning.Range{Min: 0, Max: 0.4}, "percent", model.Sum},
		{meaning.Column{Name: "click_rate", Native: "FLOAT"}, &meaning.Range{Min: 0, Max: 40}, "quantity", model.Avg},
		{meaning.Column{Name: "customer_id", Native: "INT"}, nil, "", model.Sum},
		{meaning.Column{Name: "customer", Native: "INT", Key: true}, nil, "", model.Sum},
		{meaning.Column{Name: "status", Native: "TEXT"}, nil, "", model.Sum},
	} {
		if got := c.column.Semantic(c.seen); got != c.semantic {
			t.Errorf("%s is %q, want %q", c.column.Name, got, c.semantic)
		}
		if got := c.column.Aggregation(); got != c.agg {
			t.Errorf("%s: %s, want %s", c.column.Name, got, c.agg)
		}
	}
	for column, prose := range map[meaning.Column]bool{
		{Name: "description", Native: "TEXT"}: true, {Name: "place", Native: "point"}: true,
		{Name: "extra", Native: "Nullable(JSON)"}: true, {Name: "status", Native: "varchar(20)"}: false,
	} {
		if column.IsProse() != prose {
			t.Errorf("%s %s: prose is %v", column.Name, column.Native, !prose)
		}
	}
}
