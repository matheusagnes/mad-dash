package lakes_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"go.laravel.com/model"

	"app/engine/flow"
	"app/models"
)

// Every kind of block is a query that DuckDB answers, and its count is the count of its rows.
func TestTheEngineAnswersEveryBlock(t *testing.T) {
	d := databases(t)[0]
	d.grow(t, "lake_blocks", 5_000)
	p := settle(t, d, nil)
	p.make("lake_blocks", nil)
	home, err := model.Query[models.DataSource]().WhereEq("organization_id", p.ana.Organization.ID).WhereEq("engine", models.LakeEngine).First(p.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	number := func(text string) []flow.Value { return []flow.Value{{Type: "number", Text: text}} }
	word := func(text string) []flow.Value { return []flow.Value{{Type: "text", Text: text}} }
	blocks := &flow.Flow{Result: "by_month", Blocks: []flow.Block{
		{ID: "lake_blocks", Kind: flow.Table, From: []string{}},
		{ID: "some", Kind: flow.Filter, From: []string{"lake_blocks"}, Conditions: []flow.Condition{
			{Column: "id", Op: ">", Values: number("10")}, {Column: "state", Op: "is_not_null"}, {Column: "state", Op: "!=", Values: word("it's")}, {Expression: "total IS NOT NULL OR id > 0"},
		}},
		{ID: "either", Kind: flow.Filter, From: []string{"some"}, Any: true, Conditions: []flow.Condition{
			{Column: "state", Op: "contains", Values: word("a")}, {Column: "id", Op: "between", Values: append(number("20"), number("4000")...)}, {Column: "id", Op: "in", Values: append(number("4500"), number("4501")...)},
		}},
		{ID: "worked out", Kind: flow.Calculate, From: []string{"either"}, Calculations: []flow.Calculation{{As: "double it", Expression: "total * 2"}}},
		{ID: "chosen", Kind: flow.Columns, From: []string{"worked out"}, Columns: []flow.Column{{Name: "id", As: "id"}, {Name: "state", As: "state"}, {Name: "double it", As: "double"}, {Name: "updated_at", As: "moment"}}},
		{ID: "typed", Kind: flow.SQL, From: []string{"lake_blocks"}, SQL: "SELECT id AS other, customer FROM lake_blocks -- all of them"},
		{ID: "joined", Kind: flow.Join, Join: "left", From: []string{"chosen", "typed"}, On: []flow.Match{{Left: "id", Right: "other"}}, Columns: []flow.Column{{Name: "customer", As: "customer"}}},
		{ID: "by_month", Kind: flow.Group, From: []string{"joined"}, By: []flow.By{{Column: "state", As: "state"}, {Column: "moment", Unit: "month", As: "month"}}, Summaries: []flow.Summary{
			{Function: "count", As: "n"}, {Function: "sum", Column: "double", As: "money"}, {Function: "count_distinct", Column: "customer", As: "customers"}, {Function: "max", Column: "id", As: "last"},
		}},
	}}
	for _, block := range blocks.Blocks {
		body := map[string]any{"dataSourceUlid": home.ULID, "flow": blocks, "block": block.ID}
		rows := p.as().PostJSON(drawn+"/preview", body)
		counts := p.as().PostJSON(drawn+"/counts", body)
		if rows.Status != http.StatusOK || counts.Status != http.StatusOK {
			t.Errorf("%s: %s %s", block.ID, rows.Body, counts.Body)

			continue
		}
		if got := data[counted](t, counts); got.Out == 0 || block.ID == "joined" && (*got.Repeated != 0 || got.Out != got.In[0].Rows) {
			t.Errorf("%s counts %+v", block.ID, got)
		}
	}
	sql, err := flow.Write(blocks)
	if err != nil {
		t.Fatal(err)
	}
	if one := p.generate("blocks", sql, nil); ended(one) != "published" {
		t.Errorf("%s %v", ended(one), one.LastRun.Said)
	}
}

// What a block says of its rows is what somebody finds who counts them in another way.
func TestTheEngineCountsWhatAJoinRepeats(t *testing.T) {
	d := databases(t)[0]
	d.grow(t, "lake_pairs", 5_000)
	p := settle(t, d, nil)
	p.make("lake_pairs", nil)
	home, err := model.Query[models.DataSource]().WhereEq("organization_id", p.ana.Organization.ID).WhereEq("engine", models.LakeEngine).First(p.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	const some = "(SELECT * FROM lake_pairs WHERE id <= 300)"
	for name, one := range map[string]struct {
		right, kind string
		on          []flow.Match
	}{
		// A third of the rows has no state, and nothing is equal to that.
		"many":         {"SELECT * FROM lake_pairs", "left", []flow.Match{{Left: "state", Right: "state"}}},
		"inner":        {"SELECT * FROM lake_pairs", "inner", []flow.Match{{Left: "state", Right: "state"}}},
		"one":          {"SELECT * FROM lake_pairs", "left", []flow.Match{{Left: "id", Right: "id"}}},
		"two columns":  {"SELECT * FROM lake_pairs UNION ALL SELECT * FROM lake_pairs WHERE id <= 7", "left", []flow.Match{{Left: "id", Right: "id"}, {Left: "customer", Right: "customer"}}},
		"not found":    {"SELECT * FROM lake_pairs WHERE id > 4000 UNION ALL SELECT * FROM lake_pairs WHERE id > 4000", "left", []flow.Match{{Left: "id", Right: "id"}}},
		"nothing left": {"SELECT * FROM lake_pairs WHERE id < 0", "inner", []flow.Match{{Left: "id", Right: "id"}}},
	} {
		blocks := &flow.Flow{Result: "joined", Blocks: []flow.Block{
			{ID: "lake_pairs", Kind: flow.Table, From: []string{}},
			{ID: "some", Kind: flow.Filter, From: []string{"lake_pairs"}, Conditions: []flow.Condition{{Column: "id", Op: "<=", Values: []flow.Value{{Type: "number", Text: "300"}}}}},
			{ID: "other", Kind: flow.SQL, From: []string{"lake_pairs"}, SQL: one.right},
			{ID: "joined", Kind: flow.Join, Join: one.kind, From: []string{"some", "other"}, On: one.on},
		}}
		got := data[counted](t, p.as().PostJSON(drawn+"/counts", map[string]any{"dataSourceUlid": home.ULID, "flow": blocks, "block": "joined"}).AssertOK())

		var on, keys []string
		for _, match := range one.on {
			on, keys = append(on, "a."+match.Left+" = b."+match.Right), append(keys, match.Right)
		}
		same, by := strings.Join(on, " AND "), strings.Join(keys, ", ")
		right := "(" + one.right + ")"
		pairs := "SELECT count(*) FROM " + some + " a JOIN " + right + " b ON " + same
		alone := "SELECT count(*) FROM " + some + " a WHERE NOT EXISTS (SELECT 1 FROM " + right + " b WHERE " + same + ")"
		number := func(sql string) int64 {
			n, err := strconv.ParseInt(p.query(sql), 10, 64)
			if err != nil {
				t.Fatal(err)
			}

			return n
		}
		out := number(pairs)
		if one.kind == "left" {
			out += number(alone)
		}
		repeated := number("SELECT count(*) FROM (SELECT DISTINCT " + by + " FROM " + some + ") a JOIN (SELECT " + by + " FROM " + right + " GROUP BY " + by + " HAVING count(*) > 1) b USING (" + by + ")")
		if len(got.In) != 2 || got.In[0].Rows != 300 || got.In[1].Rows != number("SELECT count(*) FROM "+right) || got.Out != out || got.Repeated == nil || *got.Repeated != repeated {
			t.Errorf("%s: got %+v, and there are %d with %d keys repeated", name, got, out, repeated)
		}
		if (name == "many" || name == "inner") && repeated != 2 || name == "two columns" && repeated != 7 || (name == "one" || name == "not found" || name == "nothing left") && repeated != 0 {
			t.Errorf("%s has %d keys repeated: this proves something else", name, repeated)
		}
	}
}
