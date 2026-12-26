package sqlgen_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"app/engine/failure"
	"app/engine/model"
	"app/engine/ordered"
	"app/engine/sqlgen"
)

// listings read answers a page at a time. In the answer of the model, the revenue of the
// clients is 1: 93.75, 2: 27.5, 3: 50, and there are orders of five states.
func listings(t *testing.T, prefix string) []question {
	m := shop(t, prefix)
	sum := func(column int) []sqlgen.Total { return []sqlgen.Total{{Column: column, Aggregation: model.Sum}} }
	where := func(column int, op string, value any) []sqlgen.Condition {
		return []sqlgen.Condition{{Column: column, Filter: model.Filter{Field: "x", Op: op, Value: value}}}
	}

	var questions []question
	for _, c := range []struct {
		text, want string
		listing    sqlgen.Listing
	}{
		{`{"dimensions":["id"],"metrics":["revenue"],"orderBy":[{"ref":"revenue","dir":"desc"}]}`, "\n6 | 50\n5 | 20", sqlgen.Listing{Skip: 1, Size: 1}},
		{`{"dimensions":["id"],"metrics":["revenue"]}`, "\n7 | null\n4 | -7.25\n3 | 1", sqlgen.Listing{Sort: []sqlgen.Sort{{Column: 1}}, Size: 2}},
		{`{"dimensions":["id"],"metrics":["revenue"]}`, "\n1 | 100\n6 | 50", sqlgen.Listing{Sort: []sqlgen.Sort{{Column: 1, Descending: true}}, Size: 1}},
		// What is equal goes in the order of the rest, and no row is lost between two pages.
		{`{"dimensions":["id"],"metrics":["orders"]}`, "\n4 | 1\n5 | 1\n6 | 1", sqlgen.Listing{Sort: []sqlgen.Sort{{Column: 1}}, Skip: 3, Size: 2}},
		// The first two are the table, and the order does not bring others.
		{`{"dimensions":["id"],"metrics":["revenue"],"orderBy":[{"ref":"revenue","dir":"desc"}],"limit":2}`, "\n6 | 50\n1 | 100",
			sqlgen.Listing{Sort: []sqlgen.Sort{{Column: 1}}}},
		{`{"dimensions":["id"],"metrics":["revenue"]}`, "\n6 | 50\n1 | 100", sqlgen.Listing{Where: where(1, ">", int64(20)), Sort: []sqlgen.Sort{{Column: 1}}}},
		{`{"dimensions":["status"],"metrics":["orders"]}`, "\nopen | 1", sqlgen.Listing{Where: where(0, "contains", "PE")}},
		{`{"dimensions":["id",{"field":"day","bucket":"month"}]}`, "\n1 | 2025-01-01\n2 | 2025-02-01",
			sqlgen.Listing{Where: where(1, "between", []any{"2025-01-01", "last-1-month"})}},
		{`{"dimensions":["id"],"metrics":["revenue"]}`, "\n5 | 178.5", sqlgen.Listing{Where: where(1, ">", int64(0)), Totals: sum(1)}},
		{`{"dimensions":["id"],"metrics":["revenue"]}`, "\n0 | null", sqlgen.Listing{Where: where(1, ">", int64(1000)), Totals: sum(1)}},
	} {
		decoded, err := ordered.Decode([]byte(c.text))
		if err != nil {
			t.Fatal(err)
		}
		asked, err := sqlgen.ParseQuestion(decoded)
		if err != nil {
			t.Fatal(err)
		}
		q := question{name: "listing " + c.text, want: c.want, ordered: true, build: func(engine string) (*sqlgen.Query, error) {
			return sqlgen.Build(m, asked, engine, sqlgen.Options{
				MaxRows: 1000, Rows: sqlgen.EveryRow, Listing: &c.listing, Now: time.Date(2025, 3, 5, 0, 0, 0, 0, time.UTC),
			})
		}}
		if strings.HasPrefix(c.want, "\n0") {
			q.skip = map[string]string{sqlgen.ClickHouse: "the sum of no rows is zero there"}
		}
		questions = append(questions, q)
	}

	columns := []sqlgen.Listed{{Name: "id", Type: model.Number}, {Name: "status", Type: model.String}, {Name: "Total Pago", Type: model.Number}}
	statement := func(engine string) string {
		quoted := map[string]string{sqlgen.MySQL: "`Total Pago`", sqlgen.SQLServer: "[Total Pago]"}[engine]
		if quoted == "" {
			quoted = `"Total Pago"`
		}

		return "WITH z AS (SELECT id, status, total FROM " + prefix + "orders WHERE id > ?) SELECT id, status, total AS " + quoted + " FROM z ORDER BY id DESC; -- the end"
	}
	for _, c := range []struct {
		want    string
		listing sqlgen.Listing
	}{
		{"\n5 | null | 20\n4 | 501 | -7.25", sqlgen.Listing{Skip: 2, Size: 1}},
		{"\n7 |  x  | null\n4 | 501 | -7.25\n3 | open | 1", sqlgen.Listing{Sort: []sqlgen.Sort{{Column: 2}}, Size: 2}},
		{"\n5 | null | 20\n6 | [a-z] | 50", sqlgen.Listing{Where: where(2, ">=", int64(20)), Sort: []sqlgen.Sort{{Column: 0}}}},
		{"\n2", sqlgen.Listing{Where: where(2, ">=", int64(20)), Totals: []sqlgen.Total{}}},
	} {
		questions = append(questions, question{name: "listing of a statement " + c.want, want: c.want, ordered: true, build: func(engine string) (*sqlgen.Query, error) {
			sql, args, err := sqlgen.List(statement(engine), []any{int64(1)}, columns, engine, sqlgen.Options{MaxRows: 1000, Listing: &c.listing})
			shown := []sqlgen.Column{{Type: model.Number}, {Type: model.String}, {Type: model.Number}}
			if c.listing.Totals != nil {
				shown = shown[:1]
			}

			return &sqlgen.Query{SQL: sql, Args: args, Columns: shown}, err
		}})
	}

	return questions
}

func TestAListingRefusesWhatCannotBeCompared(t *testing.T) {
	columns := []sqlgen.Listed{{Name: "id", Type: model.Number}, {Name: "data"}}
	for name, listing := range map[string]sqlgen.Listing{
		"sort":   {Sort: []sqlgen.Sort{{Column: 1}}},
		"filter": {Where: []sqlgen.Condition{{Column: 1, Filter: model.Filter{Field: "data", Op: "=", Value: "x"}}}},
		"value":  {Where: []sqlgen.Condition{{Column: 0, Filter: model.Filter{Field: "id", Op: "=", Value: "x' OR 1=1"}}}},
	} {
		_, _, err := sqlgen.List("SELECT id, data FROM t", nil, columns, sqlgen.PostgreSQL, sqlgen.Options{MaxRows: 10, Listing: &listing})
		if refused, ok := errors.AsType[*failure.Error](err); !ok || refused.Status != 422 {
			t.Errorf("%s gave %v", name, err)
		}
	}
}

func TestNamesAndValuesOfAListingAreNeverSQL(t *testing.T) {
	columns := []sqlgen.Listed{{Name: `a" DESC; DROP TABLE t; --`, Type: model.String}}
	sql, args, err := sqlgen.List("SELECT 1", nil, columns, sqlgen.PostgreSQL, sqlgen.Options{MaxRows: 10, Listing: &sqlgen.Listing{
		Sort:  []sqlgen.Sort{{}},
		Where: []sqlgen.Condition{{Filter: model.Filter{Field: "a", Op: "=", Value: "x' OR '1'='1"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	const want = `select * from (SELECT 1
) as "__md_list" where ("a"" DESC; DROP TABLE t; --" = ?) order by "a"" DESC; DROP TABLE t; --" asc nulls first limit 11`
	if sql != want || len(args) != 1 || args[0] != "x' OR '1'='1" {
		t.Errorf("got %s\n%v", sql, args)
	}
}
