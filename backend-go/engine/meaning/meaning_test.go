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
		{"NUMBER(38,0)", "x", model.Number}, {"Nullable(Decimal(10, 2))", "x", model.Number}, {"LowCardinality(Nullable(String))", "x", model.String},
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
