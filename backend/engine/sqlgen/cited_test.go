package sqlgen_test

import (
	"strings"
	"testing"

	"app/engine/model"
	"app/engine/sqlgen"
	"app/engine/sqltext"
)

var everyDialect = sqlgen.Engines()

// citations are SELECTs of a person that read models and chosen tables by a name.
func citations(t *testing.T, prefix string) []question {
	m := shop(t, prefix)
	var questions []question
	for _, q := range []struct {
		name, sql, want string
		values          map[string]any
	}{
		{name: "a model", sql: "SELECT count(DISTINCT s.id) FROM :shop s", want: "\n7"},
		{name: "a model under a WITH of its own", sql: "WITH few AS (SELECT * FROM :shop) SELECT count(DISTINCT id) FROM few", want: "\n7"},
		{name: "a model twice, with a value", sql: "SELECT count(DISTINCT a.id) FROM :shop a JOIN :shop b ON a.id = b.id WHERE a.id > :low", want: "\n5",
			values: map[string]any{"low": int64(2)}},
		{name: "a table", sql: "SELECT count(*) FROM :chosen c", want: "\n3", values: map[string]any{"chosen": sqlgen.Table(prefix + "customers")}},
	} {
		if q.values == nil {
			q.values = map[string]any{}
		}
		q.values["shop"] = sqlgen.Cited{Model: m}
		questions = append(questions, question{name: "cited: " + q.name, want: q.want, build: func(engine string) (*sqlgen.Query, error) {
			bound, args, err := sqlgen.Bind(q.sql, engine, q.values, sqlgen.Options{Rows: sqlgen.EveryRow})

			return &sqlgen.Query{SQL: bound, Args: args, Columns: []sqlgen.Column{{Type: model.Number}}}, err
		}})
	}

	// What a question asks is the same when somebody reads its SQL and runs it.
	for text, want := range map[string]string{
		`{"dimensions":["country"],"metrics":["revenue","orders"]}`:                                                                                     "",
		`{"dimensions":["id"],"filters":[{"field":"total","op":">","value":-7.5},{"field":"status","op":"in","value":["paid","[a-z]","' or 1=1 --"]}]}`: "\n1\n6",
		`{"dimensions":["id"],"filters":[{"field":"status","op":"contains","value":"%"}]}`:                                                              "\n2",
	} {
		asks := sqlgen.ParseText(t, text)
		questions = append(questions, question{name: "spelled: " + text, want: want, build: func(engine string) (*sqlgen.Query, error) {
			query, err := sqlgen.Build(m, asks, engine, sqlgen.Options{Rows: sqlgen.EveryRow, Whole: true})
			if err != nil {
				return nil, err
			}
			spelled, declared, err := query.Spelled(engine)
			if err != nil {
				return nil, err
			}
			values := map[string]any{}
			for _, one := range declared {
				values[one.Name] = one.Default
			}
			again, err := written(spelled, engine, declared, values, "")
			if err != nil {
				return nil, err
			}
			again.Columns = query.Columns

			return again, nil
		}})
	}

	return questions
}

func TestNamesAreWrittenBetweenQuotes(t *testing.T) {
	for _, engine := range everyDialect {
		plain, _, err := sqlgen.Bind("SELECT 1 FROM :t x", engine, map[string]any{"t": sqlgen.Table("plain")}, sqlgen.Options{Rows: sqlgen.EveryRow})
		if err != nil {
			t.Fatal(engine, err)
		}
		if !strings.Contains(plain, "plain") {
			t.Errorf("%s: %s", engine, plain)
		}
		for _, name := range []string{`a" ; DROP TABLE x; --`, "a` ; DROP TABLE x; --", `a] ; DROP TABLE x; --`, `a\" OR 1=1`, `a' OR '1'='1`} {
			bound, _, err := sqlgen.Bind("SELECT 1 FROM :t x", engine, map[string]any{"t": sqlgen.Table(name)}, sqlgen.Options{Rows: sqlgen.EveryRow})
			if err == nil {
				onlyName(t, engine, bound)
			}
			quoted, err := sqlgen.Quoted("SELECT :c FROM :t x WHERE a = :kept -- :t", engine, map[string]string{"t": name, "c": name})
			if err == nil {
				if !strings.HasSuffix(quoted, "= :kept -- :t") {
					t.Errorf("%s: %s", engine, quoted)
				}
				onlyName(t, engine, strings.TrimSuffix(quoted, " -- :t"))
			}
		}
	}
}

// onlyName fails when a word of the name is outside of the quotes.
func onlyName(t *testing.T, engine, sql string) {
	t.Helper()
	tokens, err := sqltext.Dialects(engine)[0].Tokens(sql)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range tokens {
		if token.Is("drop") || token.Is("or") {
			t.Errorf("%s: a name became SQL: %s", engine, sql)
		}
	}
}

// Whoever may not read every row gets the rows of the rule, or nothing: never all of them.
func TestACitedModelHasTheRowsOfWhoAsks(t *testing.T) {
	only, err := sqlgen.NewRowScope([]sqlgen.TableRows{
		{Name: "orders", Column: "customer_id", Values: []any{int64(1)}}, {Name: "customers", All: true}, {Name: "items", All: true}, {Name: "payments", All: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{"shop": sqlgen.Cited{Model: sqlgen.Shop(t)}}
	bound, args, err := sqlgen.Bind("SELECT * FROM :shop s", "pgsql", values, sqlgen.Options{Rows: only})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bound, `"customer_id"`) || len(args) == 0 {
		t.Errorf("the rule is not in it: %s", bound)
	}
	if _, _, err := sqlgen.Bind("SELECT * FROM :shop s", "pgsql", values, sqlgen.Options{}); err == nil {
		t.Error("a query without a row scope was written")
	}
}

func TestSpelledSQLHasNoText(t *testing.T) {
	m := sqlgen.Shop(t)
	for _, engine := range everyDialect {
		for _, value := range hostile {
			query, err := sqlgen.Build(m, sqlgen.Question{Metrics: []string{"orders"}, Filters: []model.Filter{{Field: "status", Op: "=", Value: value}}},
				engine, sqlgen.Options{Rows: sqlgen.EveryRow, Whole: true})
			if err != nil {
				t.Fatal(err)
			}
			sql, declared, err := query.Spelled(engine)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(sql, "OR") || strings.Contains(sql, "DROP") || len(declared) != 1 || declared[0].Default != any(value) {
				t.Errorf("%s: %s\n%v", engine, sql, declared)
			}
		}
	}
}
