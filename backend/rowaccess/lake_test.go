package rowaccess

import (
	"math"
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
		{lake.Date, []any{"2026-01-02", "2026-01-02 10:00:00", "epoch"}, []any{"2026-01-02"}},
		{lake.Bigint, []any{"7", int64(8), 9.0, true}, []any{int64(7), int64(8), int64(9), int64(1)}},
		{lake.Double, []any{"NaN", "Inf", "-infinity", "0x1p-2", "1e3", "1_000", " 7", math.NaN(), math.Inf(1), "-2.5"}, []any{-2.5}},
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
	fields := db.NewJSON([]lake.Field{
		{Name: "id", Type: lake.Bigint, From: "id"}, {Name: "spot", Type: lake.Text, From: "place"}, {Name: "pay", Type: lake.Bigint, From: "pay"},
		{Name: "mail", Type: lake.Text, From: "mail", As: lake.Code},
	})
	table := &models.LakeTable{Name: "copy", Fields: &fields}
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
	if _, isAny := copied(&models.LakeTable{Name: "copy"}, sqlgen.TableRows{Name: "sales", All: true}); isAny {
		t.Error("nothing was copied yet, and it is open")
	}
}

func TestACopyIsReadByWhereItsRowsCameFrom(t *testing.T) {
	south := sqlgen.TableRows{Name: "sales", Column: "place", Values: []any{"south"}}
	some := sqlgen.TableRows{Name: "sales", All: true, Columns: []string{"id", "place"}}
	id := lake.Field{Name: "id", Type: lake.Bigint, From: "id"}
	// The choice of now takes the place from another column than the rows that are there.
	chosen := db.NewJSON([]lake.Column{{Name: "id"}, {Name: "x", From: "place"}})
	for name, one := range map[string]struct {
		field     lake.Field
		gone      bool
		wantSome  []string
		wantRules bool
	}{
		"the same":              {field: lake.Field{Name: "x", Type: lake.Text, From: "place"}, wantSome: nil, wantRules: true},
		"another column before": {field: lake.Field{Name: "x", Type: lake.Text, From: "salary"}, wantSome: []string{"id"}},
		"of two columns":        {field: lake.Field{Name: "x", Type: lake.Text}, wantSome: []string{"id"}},
		"a mask before":         {field: lake.Field{Name: "x", Type: lake.Text, From: "place", As: lake.Mask}, wantSome: nil},
		"gone since":            {field: lake.Field{Name: "x", Type: lake.Text, From: "place"}, gone: true, wantSome: []string{"id"}},
	} {
		table := &models.LakeTable{Name: "copy", Columns: chosen, Fields: new(db.NewJSON([]lake.Field{id, one.field}))}
		if one.gone {
			table.Columns = db.NewJSON([]lake.Column{{Name: "id"}, {Name: "x", From: "place", Gone: true}})
		}
		if got, isAny := copied(table, some); !isAny || !reflect.DeepEqual(got.Columns, one.wantSome) {
			t.Errorf("%s: with some columns it is %+v %v", name, got, isAny)
		}
		if got, isAny := copied(table, south); isAny != one.wantRules {
			t.Errorf("%s: with some rows it is %+v %v", name, got, isAny)
		}
	}
	// Somebody took it back to a version from before that column was copied.
	if _, isAny := copied(&models.LakeTable{Name: "copy", Columns: chosen, Fields: new(db.NewJSON([]lake.Field{id}))}, south); isAny {
		t.Error("nobody knows whose the rows of that version are, and it is open")
	}
}

func TestTablesOfTwoSchemasWithOneName(t *testing.T) {
	who, place := &Reader{User: 1}, "place"
	rule := func(schema string, values ...any) Rule {
		return Rule{Schema: &schema, Name: "sales", Mode: "filter", Column: &place, Grants: []Grant{{User: &who.User, Values: values}}}
	}
	table := &models.LakeTable{Name: "copy", SourceTable: "sales", Fields: new(db.NewJSON([]lake.Field{{Name: "place", Type: lake.Text, From: "place"}}))}
	source := &models.DataSource{ID: 1, Engine: "postgresql"}
	closed := Rule{Schema: new("secret"), Name: "sales", Mode: "chosen"}
	for name, one := range map[string]struct {
		rules []Rule
		want  []any
		isAny bool
	}{
		"one":                   {[]Rule{rule("public", "south")}, []any{"south"}, true},
		"what both open":        {[]Rule{rule("public", "south", "north"), rule("other", "north", "west")}, []any{"north"}, true},
		"one that opens it all": {[]Rule{{Schema: new("other"), Name: "sales", Mode: "all"}, rule("public", "south")}, []any{"south"}, true},
		"the first is closed":   {[]Rule{closed, rule("public", "south")}, nil, false},
		"the last is closed":    {[]Rule{rule("public", "south"), closed}, nil, false},
		"of another table":      {[]Rule{{Name: "people", Mode: "all"}}, nil, false},
	} {
		follows := &following{who: who, rules: map[int64][]Rule{1: one.rules}}
		got, isAny, err := follows.of(t.Context(), table, source)
		if err != nil || isAny != one.isAny || isAny && !reflect.DeepEqual(got.Values, one.want) {
			t.Errorf("%s: %+v %v %v", name, got, isAny, err)
		}
	}
}

// The rules that were written here before the database took over say nothing now.
func TestACopyOfWhatTheRolesOfADatabaseDecide(t *testing.T) {
	table := &models.LakeTable{Name: "copy", SourceTable: "sales", Fields: new(db.NewJSON([]lake.Field{{Name: "id", Type: lake.Bigint, From: "id"}}))}
	source := &models.DataSource{ID: 1, Engine: "pgsql", RowSecurityEnabled: true}
	follows := &following{who: &Reader{User: 1}, rules: map[int64][]Rule{1: {{Name: "sales", Mode: "all"}}}}
	if _, isAny, err := follows.of(t.Context(), table, source); err != nil || !isAny {
		t.Fatalf("a rule opens it, and it is closed: %v", err)
	}
	source.RoleAttribute = new("db_role")
	if _, isAny, err := follows.of(t.Context(), table, source); err != nil || isAny {
		t.Errorf("it is open by a rule that is not used: %v", err)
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
