package rowaccess

import (
	"reflect"
	"testing"

	"go.laravel.com/db"

	"app/engine/lake"
	"app/engine/sqlgen"
	"app/models"
)

func TestTheValuesOfARuleAsTheLakeHasThem(t *testing.T) {
	for _, one := range []struct {
		kind   string
		values []any
		want   []any
	}{
		{lake.Text, []any{"south", int64(7)}, []any{"south", "7"}},
		{lake.Date, []any{"2026-01-02"}, []any{"2026-01-02"}},
		{lake.Bigint, []any{"7", int64(8), 9.0, true}, []any{int64(7), int64(8), int64(9), int64(1)}},
		{lake.Boolean, []any{int64(1), "false", true, "south"}, []any{true, false, true}},
		{"DECIMAL(12,2)", []any{"10.25", 10.5}, []any{10.25, 10.5}},
		{"DECIMAL(38,10)", []any{"1234567890123456.75", "south"}, []any{}}, // it would be another number
	} {
		if got := stored(one.values, one.kind); !reflect.DeepEqual(got, one.want) {
			t.Errorf("%v as %s is %#v, and not %#v", one.values, one.kind, got, one.want)
		}
	}
}

func TestWhatIsReadOfACopy(t *testing.T) {
	south := []any{"south"}
	columns := []lake.Column{{Name: "id"}, {Name: "spot", From: "place"}, {Name: "pay"}, {Name: "paper", Treatment: lake.LeaveOut}, {Name: "mail", Treatment: lake.Code}}
	fields := db.NewJSON([]lake.Field{{Name: "id", Type: lake.Bigint}, {Name: "spot", Type: lake.Text}, {Name: "pay", Type: lake.Bigint}, {Name: "mail", Type: lake.Text}})
	table := &models.LakeTable{Name: "copy", Columns: db.NewJSON(columns), Fields: &fields}
	for name, one := range map[string]struct {
		rows, want sqlgen.TableRows
		closed     bool
	}{
		"every row": {rows: sqlgen.TableRows{Name: "sales", All: true}, want: sqlgen.TableRows{Name: "copy", All: true}},
		"some rows, by the name of the lake": {
			rows: sqlgen.TableRows{Name: "sales", Column: "place", Values: south},
			want: sqlgen.TableRows{Name: "copy", Column: "spot", Values: south},
		},
		"some columns": {
			rows: sqlgen.TableRows{Name: "sales", All: true, Columns: []string{"id", "place", "paper"}},
			want: sqlgen.TableRows{Name: "copy", All: true, Columns: []string{"id", "spot"}},
		},
		"only what was left out":      {rows: sqlgen.TableRows{Name: "sales", All: true, Columns: []string{"paper"}}, closed: true},
		"by a column that is a code":  {rows: sqlgen.TableRows{Name: "sales", Column: "mail", Values: south}, closed: true},
		"by a column that is not in":  {rows: sqlgen.TableRows{Name: "sales", Column: "paper", Values: south}, closed: true},
		"by a column that is unknown": {rows: sqlgen.TableRows{Name: "sales", Column: "spot", Values: south}, closed: true},
	} {
		got, isAny := copied(table, one.rows)
		if isAny == one.closed || isAny && !reflect.DeepEqual(got, one.want) {
			t.Errorf("%s: %+v %v", name, got, isAny)
		}
	}
	// Somebody took it back to a version from before that column was copied.
	before := *table
	before.Fields = new(db.NewJSON([]lake.Field{{Name: "id", Type: lake.Bigint}}))
	if _, isAny := copied(&before, sqlgen.TableRows{Name: "sales", Column: "place", Values: south}); isAny {
		t.Error("nobody knows whose the rows of that version are, and it is open")
	}
	if _, isAny := copied(&models.LakeTable{Name: "copy", Columns: db.NewJSON(columns)}, sqlgen.TableRows{Name: "sales", All: true}); isAny {
		t.Error("nothing was copied yet, and it is open")
	}
}

func TestTwoRulesAboutOneTable(t *testing.T) {
	some := func(column string, columns []string, values ...any) sqlgen.TableRows {
		return sqlgen.TableRows{Name: "sales", Column: column, Columns: columns, Values: values}
	}
	all := func(columns ...string) sqlgen.TableRows {
		return sqlgen.TableRows{Name: "sales", All: true, Columns: columns}
	}
	for name, one := range map[string]struct {
		a, b, want sqlgen.TableRows
		closed     bool
	}{
		"one says it all":        {a: all(), b: some("place", nil, "south"), want: some("place", nil, "south")},
		"the values of both":     {a: some("place", nil, "south", "north"), b: some("place", nil, "west", "north"), want: some("place", nil, "north")},
		"the columns of both":    {a: all("id", "place"), b: all("place", "pay"), want: all("place")},
		"no column in both":      {a: all("id"), b: all("pay"), closed: true},
		"two columns decide":     {a: some("place", nil, "south"), b: some("person", nil, "Ana"), closed: true},
		"rows of one, not other": {a: some("place", []string{"id"}, "south"), b: all("id", "pay"), want: some("place", []string{"id"}, "south")},
	} {
		for _, pair := range [][2]sqlgen.TableRows{{one.a, one.b}, {one.b, one.a}} {
			got, isAny := both(pair[0], pair[1])
			if isAny == one.closed || isAny && !reflect.DeepEqual(got, one.want) {
				t.Errorf("%s: %+v %v", name, got, isAny)
			}
		}
	}
}
