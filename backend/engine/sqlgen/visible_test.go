package sqlgen

import (
	"slices"
	"strings"
	"testing"

	"app/engine/failure"
	"app/engine/model"
)

// without hides the total of the orders, which the shop also reads in other ways.
func without(t *testing.T) *RowScope {
	t.Helper()
	scope, err := NewRowScope([]TableRows{
		{Name: "orders", All: true, Columns: []string{"id", "customer_id", "rate", "status", "paid", "day", "sold_at"}},
		{Name: "customers", All: true}, {Name: "items", All: true}, {Name: "payments", All: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	return scope
}

func withTotal(t *testing.T) *Model {
	return Shop(t, func(d *model.Definition) {
		d.Fields = append(d.Fields, model.Field{Name: "again", Label: "again", Type: model.String, Expression: "concat(size, 'x')"})
		d.Metrics = append(d.Metrics,
			model.Metric{Name: "large", Label: "large", Agg: model.Count, Field: model.AllRows, Filter: []model.Filter{{Field: "total", Op: ">", Value: int64(5)}}},
			model.Metric{Name: "ratio", Label: "ratio", Expression: "revenue / orders"})
	})
}

func TestAHiddenColumnTakesAllThatIsMadeOfIt(t *testing.T) {
	m, scope := withTotal(t), without(t)
	hidden := m.Hidden(scope)
	for _, name := range []string{"total", "size", "again", "revenue", "highest", "large", "ratio"} {
		if !slices.Contains(hidden, name) {
			t.Errorf("%s is still seen", name)
		}
	}
	if slices.Contains(hidden, "orders") || slices.Contains(hidden, "country") {
		t.Errorf("hides too much: %v", hidden)
	}
	if hidden := m.Hidden(EveryRow); hidden != nil {
		t.Errorf("hides %v from who sees everything", hidden)
	}

	for _, question := range []Question{
		{Dimensions: []Dimension{{Field: "total"}}},
		{Dimensions: []Dimension{{Field: "again"}}},
		{Metrics: []string{"revenue"}},
		{Metrics: []string{"large"}},
		{Metrics: []string{"orders", "ratio"}},
		{Metrics: []string{"orders"}, Filters: []model.Filter{{Field: "total", Op: ">", Value: int64(5)}}},
		{Metrics: []string{"orders"}, Filters: []model.Filter{{Field: "revenue", Op: ">", Value: int64(5)}}},
	} {
		_, err := Build(m, question, MySQL, Options{Rows: scope, MaxRows: 10})
		refused, ok := err.(*failure.Error)
		if !ok || refused.Code != failure.Forbidden {
			t.Fatalf("%+v: %v", question, err)
		}
		for _, name := range hidden {
			if strings.Contains(refused.Message, "'"+name+"'") {
				t.Errorf("the error tells about %s: %s", name, refused.Message)
			}
		}
	}
	if _, err := Rows(m, MySQL, Options{Rows: scope, MaxRows: 10}); err == nil {
		t.Error("the rows behind the model came with the hidden column")
	}
}

func TestAQuestionThatSomebodyElseSaved(t *testing.T) {
	m, err := withTotal(t).Under(without(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, question := range []Question{
		{Dimensions: []Dimension{{Field: "total"}}},
		{Metrics: []string{"revenue"}},
		{Metrics: []string{"orders"}, Filters: []model.Filter{{Field: "size", Op: "=", Value: "big"}}},
		{Metrics: []string{"orders"}, OrderBy: []Order{{Ref: "revenue"}}},
	} {
		_, err := Build(m, question, MySQL, Options{Rows: without(t), MaxRows: 10})
		refused, ok := err.(*failure.Error)
		if !ok || refused.Code != failure.Forbidden || strings.Contains(refused.Message, "revenue") {
			t.Errorf("%+v: %v", question, err)
		}
	}
	_, err = Build(m, Question{Metrics: []string{"revenu"}}, MySQL, Options{Rows: without(t), MaxRows: 10})
	if refused, ok := err.(*failure.Error); !ok || refused.Code != failure.UnknownField {
		t.Errorf("a name that never was: %v", err)
	} else if suggestion, _ := refused.Details.Get("suggestion"); suggestion == "revenue" {
		t.Error("suggests what is hidden")
	}
}

func TestAModelWithoutWhatIsHidden(t *testing.T) {
	m, err := withTotal(t).For(without(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Build(m, Question{Metrics: []string{"orders"}}, MySQL, Options{Rows: without(t), MaxRows: 10}); err != nil {
		t.Errorf("what is not hidden: %v", err)
	}
	// The same as for a name that never was, with no better one to suggest.
	for _, name := range []string{"total", "nothing"} {
		_, err := Build(m, Question{Dimensions: []Dimension{{Field: name}}}, MySQL, Options{Rows: without(t), MaxRows: 10})
		refused, ok := err.(*failure.Error)
		if !ok || refused.Code != failure.UnknownField {
			t.Fatalf("%s: %v", name, err)
		}
		if suggestion, _ := refused.Details.Get("suggestion"); suggestion == "total" {
			t.Errorf("suggests what is hidden")
		}
	}
}

func TestATableIsReadWithoutItsHiddenColumns(t *testing.T) {
	scope := without(t)
	query, err := Preview(scope, "orders", MySQL, 5)
	if err != nil {
		t.Fatal(err)
	}
	if want := "select `id`, `customer_id`, `rate`, `status`, `paid`, `day`, `sold_at` from `orders` limit 6"; query.SQL != want {
		t.Errorf("got %s", query.SQL)
	}
	if _, err := Profile(scope, "orders", MySQL, []ProfileColumn{{"id", model.Number}, {"total", model.Number}}, 5); err == nil {
		t.Error("the hidden column was profiled")
	}
	for _, pair := range [][2]string{{"total", "id"}, {"id", "total"}} {
		if _, err := Labels(scope, "orders", MySQL, pair[0], pair[1], []any{int64(1)}); err == nil {
			t.Errorf("labels of %v were read", pair)
		}
	}
}

func TestScopesThatHideOtherColumnsAreDifferent(t *testing.T) {
	all, err := NewRowScope([]TableRows{{Name: "orders", All: true}})
	if err != nil {
		t.Fatal(err)
	}
	some, err := NewRowScope([]TableRows{{Name: "orders", All: true, Columns: []string{"id"}}})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := all.Key()
	b, _ := some.Key()
	if a == b {
		t.Error("they have the same key")
	}
}

func TestAFunctionOverTheRowIsNoColumn(t *testing.T) {
	// PostgreSQL reads "o"."row_to_json" as row_to_json(o), with every column in it.
	m := Shop(t, func(d *model.Definition) {
		d.Fields = append(d.Fields, model.Field{Name: "all", Label: "all", Type: model.String, Table: "o", Column: "row_to_json"})
	})
	if _, err := Build(m, Question{Dimensions: []Dimension{{Field: "all"}}}, PostgreSQL, Options{Rows: without(t), MaxRows: 10}); err == nil {
		t.Error("it was read")
	}
}

func TestWhatADefinitionConceals(t *testing.T) {
	plain := func(change func(*model.Definition)) *Model {
		return Shop(t, func(d *model.Definition) {
			d.Fields = slices.DeleteFunc(d.Fields, func(f model.Field) bool { return f.Name == "total" || f.Name == "size" })
			d.Metrics = slices.DeleteFunc(d.Metrics, func(m model.Metric) bool { return m.Field == "total" })
			change(d)
		})
	}
	if plain(func(*model.Definition) {}).Conceals(without(t)) {
		t.Error("nothing in it is hidden")
	}
	// Whoever could write these would learn the values one by one.
	for name, m := range map[string]*Model{
		"a field": Shop(t),
		"a join":  plain(func(d *model.Definition) { d.Joins[1].On[0].Left = "total" }),
		"a key":   plain(func(d *model.Definition) { d.Tables[0].Key = []string{"total"} }),
		"a table": plain(func(d *model.Definition) { d.Tables[3].Name = "salaries" }),
	} {
		if !m.Conceals(without(t)) {
			t.Errorf("%s: not noticed", name)
		}
		if m.Conceals(EveryRow) {
			t.Errorf("%s: concealed from who sees everything", name)
		}
	}
}
