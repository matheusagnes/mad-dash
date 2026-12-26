package flow

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// month is a flow with a block of each kind.
func month() *Flow {
	return &Flow{Result: "by_state", Blocks: []Block{
		{ID: "orders", Kind: Table, From: []string{}},
		{ID: "customers", Kind: Table, From: []string{}},
		{ID: "paid", Kind: Filter, From: []string{"orders"}, Conditions: []Condition{
			{Column: "status", Op: "in", Values: []Value{{"text", "paid"}, {"text", "it's sent"}}},
			{Column: "total", Op: ">=", Values: []Value{{"number", "10.50"}}},
			{Column: "note", Op: "contains", Values: []Value{{"text", "gift)"}}},
			{Column: "gone", Op: "is_null"},
			{Expression: "total > 1 OR discount(')') = 2"},
		}},
		{ID: "with net", Kind: Calculate, From: []string{"paid"}, Calculations: []Calculation{{As: "net", Expression: "total - coalesce(fee, 0)"}}},
		{ID: "joined", Kind: Join, Join: "left", From: []string{"with net", "customers"},
			On: []Match{{"customer_id", "id"}}, Columns: []Column{{"state", "state"}, {"name", "customer"}}},
		{ID: "typed", Kind: SQL, From: []string{"joined"}, SQL: "select *, 1 as one -- why )\nfrom joined"},
		{ID: "chosen", Kind: Columns, From: []string{"typed"}, Columns: []Column{{"state", "state"}, {"net", "value"}, {"created_at", "created_at"}, {"customer_id", "customer_id"}}},
		{ID: "by_state", Kind: Group, From: []string{"chosen"},
			By:        []By{{Column: "state", As: "state"}, {Column: "created_at", Unit: "month", As: "month"}},
			Summaries: []Summary{{Function: "count", As: "orders"}, {"sum", "value", "value"}, {"count_distinct", "customer_id", "customers"}}},
	}}
}

func TestBlocksAreTheQueryThatTheyWrite(t *testing.T) {
	sql, err := Write(month())
	if err != nil {
		t.Fatal(err)
	}
	want := `WITH "paid" AS (
SELECT * FROM "orders" WHERE ("status" IN ('paid', 'it''s sent')) AND ("total" >= 10.50) AND (contains(lower("note"), lower('gift)'))) AND ("gone" IS NULL) AND (total > 1 OR discount(')') = 2)
),
"with net" AS (
SELECT *, (total - coalesce(fee, 0)) AS "net" FROM "paid"
),
"joined" AS (
SELECT l.*, r."state", r."name" AS "customer" FROM "with net" AS l LEFT JOIN "customers" AS r ON l."customer_id" = r."id"
),
"typed" AS (
select *, 1 as one -- why )
from joined
),
"chosen" AS (
SELECT "state", "net" AS "value", "created_at", "customer_id" FROM "typed"
),
"by_state" AS (
SELECT "state" AS "state", date_trunc('month', "created_at") AS "month", count(*) AS "orders", sum("value") AS "value", count(DISTINCT "customer_id") AS "customers" FROM "chosen" GROUP BY 1, 2
)
SELECT * FROM "by_state"`
	if sql != want {
		t.Fatalf("wrote\n%s", sql)
	}
	if read := Read(sql); !reflect.DeepEqual(read, month()) {
		t.Fatalf("read\n%+v\nwant\n%+v", read, month())
	}
}

func TestATableAloneIsAFlow(t *testing.T) {
	f := Read(`SELECT * FROM "orders"`)
	if len(f.Blocks) != 1 || f.Blocks[0].Kind != Table || f.Result != "orders" {
		t.Fatalf("read %+v", f)
	}
}

// What the drawing would change is shown as one block, and is not touched.
func TestAnyOtherQueryIsOneBlock(t *testing.T) {
	for name, sql := range map[string]string{
		"typed":                    "select a, b from orders o join customers c on c.id = o.customer_id",
		"with spaces around":       "\n  SELECT * FROM \"orders\"  \n",
		"with a semicolon":         `SELECT * FROM "orders";`,
		"with a comment":           "/* mine */ SELECT * FROM \"orders\"",
		"with its own WITH":        "with a as (select 1 as n) select * from a",
		"a part that hides":        "WITH \"orders\" AS (\nSELECT * FROM \"orders\" WHERE (\"id\" = 1)\n)\nSELECT * FROM \"orders\"",
		"a name in other letters":  "WITH \"a\" AS (\nSELECT \"id\" FROM \"Orders\"\n),\n\"b\" AS (\nSELECT \"id\" FROM \"orders\"\n)\nSELECT * FROM \"b\"",
		"a part before its source": "WITH \"b\" AS (\nSELECT \"id\" FROM \"a\"\n),\n\"a\" AS (\nSELECT \"id\" FROM \"orders\"\n)\nSELECT * FROM \"b\"",
		"what cannot be read":      "select 'open",
		"nothing":                  "",
	} {
		f := Read(sql)
		result := f.Find(f.Result)
		if result == nil || result.Kind != SQL || result.SQL != sql {
			t.Errorf("%s: read %+v", name, f)
			continue
		}
		if written, err := Write(f); err != nil || written != sql {
			t.Errorf("%s: wrote %q, %v", name, written, err)
		}
	}
	f := Read("select * from orders join query on true")
	if f.Result != "query_2" || !reflect.DeepEqual(f.Find("query_2").From, []string{"orders", "query"}) {
		t.Errorf("the block takes the name of a table: %+v", f)
	}
}

// A part that somebody changed by hand is SQL, and the ones around it go on being what they were.
func TestAPartThatWasChangedIsSQL(t *testing.T) {
	sql, _ := Write(month())
	sql = strings.Replace(sql, `"total" >= 10.50`, `"total">=10.50`, 1)
	sql = strings.Replace(sql, `LEFT JOIN "customers"`, `RIGHT JOIN "customers"`, 1)
	f := Read(sql)
	if got := f.Find("paid").Conditions[1]; !reflect.DeepEqual(got, Condition{Expression: `"total">=10.50`}) {
		t.Errorf("the condition is %+v", got)
	}
	if got := f.Find("joined"); got.Kind != SQL || !reflect.DeepEqual(got.From, []string{"customers", "with net"}) {
		t.Errorf("the join is %+v", got)
	}
	if got := f.Find("by_state"); got.Kind != Group {
		t.Errorf("the group is %+v", got)
	}
	if written, err := Write(f); err != nil || written != sql {
		t.Errorf("wrote %s, %v", written, err)
	}
}

func TestWhatIsNotAFlowIsRefused(t *testing.T) {
	for name, one := range map[string]struct {
		change func(f *Flow)
		reason string
	}{
		"a block that reads itself": {func(f *Flow) { f.Find("paid").From = []string{"with net"} }, "cycle"},
		"a block that is not there": {func(f *Flow) { f.Find("paid").From = []string{"nothing"} }, "missing"},
		"two with a name":           {func(f *Flow) { f.Find("paid").ID = "Customers" }, "repeated"},
		"no result":                 {func(f *Flow) { f.Result = "" }, "result"},
		"a join of one":             {func(f *Flow) { f.Find("joined").From = []string{"with net"} }, "from"},
		"a join by nothing":         {func(f *Flow) { f.Find("joined").On = nil }, "on"},
		"two columns with a name":   {func(f *Flow) { f.Find("chosen").Columns[1].As = "STATE" }, "columns"},
		"a filter of nothing":       {func(f *Flow) { f.Find("paid").Conditions = nil }, "condition"},
		"a number that is SQL":      {func(f *Flow) { f.Find("paid").Conditions[1].Values[0].Text = "1) OR (1=1" }, "condition"},
		"an unknown comparison":     {func(f *Flow) { f.Find("paid").Conditions[1].Op = "= 1 OR" }, "condition"},
		"an unknown unit":           {func(f *Flow) { f.Find("by_state").By[1].Unit = "', now()) --" }, "by"},
		"an unknown summary":        {func(f *Flow) { f.Find("by_state").Summaries[1].Function = "sum(1), sum" }, "summary"},
		"an unknown kind":           {func(f *Flow) { f.Find("paid").Kind = "other" }, "kind"},
		"an expression that ends":   {func(f *Flow) { f.Find("with net").Calculations[0].Expression = "1) AS x, (2" }, "calculation"},
		"an expression left open":   {func(f *Flow) { f.Find("with net").Calculations[0].Expression = "(1" }, "calculation"},
		"an expression that hides":  {func(f *Flow) { f.Find("with net").Calculations[0].Expression = "1 --" }, "calculation"},
		"two statements":            {func(f *Flow) { f.Find("typed").SQL = "select 1; select 2" }, "sql"},
		"SQL that ends its part":    {func(f *Flow) { f.Find("typed").SQL = "select 1) , x as (select 2" }, "sql"},
	} {
		f := month()
		one.change(f)
		_, err := Write(f)
		if problem, ok := errors.AsType[*Problem](err); !ok || problem.Reason != one.reason {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAPartOfAFlow(t *testing.T) {
	f := month()
	f.Blocks = append(f.Blocks, Block{ID: "alone", Kind: Columns, From: []string{"customers"}, Columns: []Column{{"id", "id"}}})
	part, err := f.Until("with net")
	if err != nil || len(part.Blocks) != 3 || part.Result != "with net" {
		t.Fatalf("the part is %+v, %v", part, err)
	}
	if part, err = f.Until("typed"); err != nil || part.Find("customers") == nil {
		t.Errorf("a block of SQL is without what its text reads: %+v, %v", part, err)
	}
	if loose := f.Loose(); !reflect.DeepEqual(loose, []string{"alone"}) {
		t.Errorf("loose are %v", loose)
	}
}

func FuzzRead(f *testing.F) {
	whole, _ := Write(month())
	for _, sql := range []string{whole, `SELECT * FROM "orders"`, "select 1", "WITH \"a\" AS (\nselect ')' --)\n)\nSELECT * FROM \"a\""} {
		f.Add(sql)
	}
	f.Fuzz(func(t *testing.T, sql string) {
		read := Read(sql)
		if written, err := Write(read); err != nil || written != sql {
			t.Fatalf("%q came back as %q, %v", sql, written, err)
		}
	})
}

// Whatever is typed in a block stays in it.
func FuzzExpression(f *testing.F) {
	for _, text := range []string{"a + 1", "')'", "1) AS x, (2", "/* ( */ 1", `"a)"`, "$$)$$", "E'\\')'"} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		flow := &Flow{Result: "b", Blocks: []Block{
			{ID: "t", Kind: Table, From: []string{}},
			{ID: "b", Kind: Calculate, From: []string{"t"}, Calculations: []Calculation{{As: "x", Expression: text}}},
		}}
		sql, err := Write(flow)
		if err != nil {
			return
		}
		block := Read(sql).Find("b")
		if block == nil || block.Kind != Calculate || len(block.Calculations) != 1 || block.Calculations[0].Expression != strings.TrimSpace(text) {
			t.Fatalf("%q was read as %+v", text, block)
		}
	})
}

func TestTheRowsOfABlockAreCounted(t *testing.T) {
	f := &Flow{Result: "joined", Blocks: []Block{
		{ID: "orders", Kind: Table, From: []string{}},
		{ID: "customers", Kind: Table, From: []string{}},
		{ID: "paid", Kind: Filter, From: []string{"orders"}, Conditions: []Condition{{Expression: "paid"}}},
		{ID: "joined", Kind: Join, Join: "left", From: []string{"paid", "customers"}, On: []Match{{"customer_id", "id"}}},
		{ID: "unfinished", Kind: Filter, From: []string{"joined"}},
	}}
	counting, err := Count(f, "joined")
	if err != nil {
		t.Fatal(err)
	}
	want := `WITH "paid" AS (
SELECT * FROM "orders" WHERE (paid)
),
"joined" AS (
SELECT l.* FROM "paid" AS l LEFT JOIN "customers" AS r ON l."customer_id" = r."id"
)
SELECT (SELECT count(*) FROM "paid") AS n0, (SELECT count(*) FROM "customers") AS n1, (SELECT count(*) FROM "joined") AS n2, ` +
		`(SELECT count(*) FROM (SELECT count(*) AS n FROM "customers" AS r WHERE EXISTS (SELECT 1 FROM "paid" AS l WHERE l."customer_id" = r."id") GROUP BY r."id" HAVING count(*) > 1) AS k) AS n3`
	if counting.SQL != want || !reflect.DeepEqual(counting.In, []string{"paid", "customers"}) {
		t.Errorf("got %v\n%s", counting.In, counting.SQL)
	}
	if counting, err = Count(f, "orders"); err != nil || counting.SQL != `SELECT (SELECT count(*) FROM "orders") AS n0` || len(counting.In) != 0 {
		t.Errorf("got %+v, %v", counting, err)
	}
	// SQL that is alone is a part too, whatever it ends with.
	if counting, err = Count(Read("select * from orders; -- all"), "query"); err != nil || !strings.HasPrefix(counting.SQL, "WITH \"query\" AS (\nselect * from orders\n)\nSELECT (SELECT count(*) FROM \"orders\") AS n0") {
		t.Errorf("got %+v, %v", counting, err)
	}
}
