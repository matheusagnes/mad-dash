package meaning_test

import (
	"testing"

	"app/engine/meaning"
	"app/engine/model"
)

func TestTypes(t *testing.T) {
	for _, c := range []struct {
		native string
		want   model.FieldType
	}{
		{"INTEGER", model.Number}, {"int(10) unsigned", model.Number}, {"double precision", model.Number},
		{"NUMBER(38,0)", model.Number}, {"NUMERIC(10,2)", model.Number}, {"Nullable(Decimal(10, 2))", model.Number}, {"LowCardinality(Nullable(String))", model.String},
		{"timestamp without time zone", model.Datetime}, {"DateTime64(3)", model.Datetime}, {"Nullable(Date)", model.Date},
		{"boolean", model.Boolean}, {"TEXT", model.String}, {"", model.String},
		// Not numbers, though their names have an INT, and not dates.
		{"interval", model.String}, {"point", model.String}, {"int4range", model.String}, {"daterange", model.String},
		{"integer[]", model.String}, {"Array(Int64)", model.String}, {"enum('DATE','INT')", model.String},
	} {
		if got := meaning.Type(c.native); got != c.want {
			t.Errorf("%s is %s, want %s", c.native, got, c.want)
		}
	}
}

func TestTextsThatAreAllDates(t *testing.T) {
	for want, texts := range map[model.FieldType][][]any{
		model.Date:     {{"2026-01-31"}, {nil, "2026-01-31", nil, "2024-02-29"}},
		model.Datetime: {{"2026-01-31 10:00:00"}, {"2026-01-31", "2026-01-31T10:00"}, {"2026-01-31T10:00:00.250Z"}},
		"": {
			nil, {nil, nil}, {""}, {"2026-01-31", ""}, {"2026-01-31", "soon"}, {"31/01/2026"}, {"2026-02-30"}, {"2026-1-31"}, {"20260131"},
			{"2026"}, {int64(2026)}, {"2026-01-31 25:00"}, {"2026-01-31T10:00:00+03:00"}, {" 2026-01-31"}, {"2026-01-31 and more"},
		},
	} {
		for _, values := range texts {
			got := meaning.Written(values)
			switch {
			case want == "" && got != nil:
				t.Errorf("%v is %+v", values, got)
			case want != "" && (got == nil || got.Type != want || got.Read != model.ISO):
				t.Errorf("%v is %+v, want %s", values, got, want)
			}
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
