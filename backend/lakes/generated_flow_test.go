package lakes_test

import (
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"app/engine/flow"
)

const drawn = made + "/flow"

// big has the orders over a total, by customer.
func big() *flow.Flow {
	return &flow.Flow{Result: "by_customer", Blocks: []flow.Block{
		{ID: "orders", Kind: flow.Table, From: []string{}},
		{ID: "big", Kind: flow.Filter, From: []string{"orders"}, Conditions: []flow.Condition{{Column: "total", Op: ">", Values: []flow.Value{{Type: "number", Text: "15"}}}}},
		{ID: "by_customer", Kind: flow.Group, From: []string{"big"},
			By: []flow.By{{Column: "customer", As: "customer"}}, Summaries: []flow.Summary{{Function: "sum", Column: "total", As: "bought"}}},
	}}
}

type inSQL struct {
	SQL   string   `json:"sql"`
	Loose []string `json:"loose"`
}

func TestATableIsMadeOfBlocks(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	ana := s.as(s.ana)
	query := data[inSQL](t, ana.PostJSON(drawn+"/sql", map[string]any{"flow": big()}).AssertOK())
	if len(query.Loose) != 0 {
		t.Errorf("loose are %v", query.Loose)
	}
	sales := s.generated(s.generate(map[string]any{"sql": query.SQL}))
	if ended(sales) != "published" || sales.SQL == nil || *sales.SQL != query.SQL || !slices.Equal(sales.Reads, []string{"orders"}) {
		t.Fatalf("%s: %+v", ended(sales), sales)
	}
	s.holds("sales", "customer", "Bia")
	s.holds("sales", "bought", "20")

	// What is kept is the query, and the blocks come back from it.
	if again := data[flow.Flow](t, ana.PostJSON(drawn, map[string]any{"sql": *sales.SQL}).AssertOK()); !reflect.DeepEqual(&again, big()) {
		t.Errorf("the blocks are %+v", again)
	}
	// What somebody typed is there too, whole.
	typed := "select customer from orders -- mine"
	if again := data[flow.Flow](t, ana.PostJSON(drawn, map[string]any{"sql": typed}).AssertOK()); again.Find(again.Result).SQL != typed {
		t.Errorf("the blocks are %+v", again)
	}
}

func TestBlocksThatAreNotATableAreRefused(t *testing.T) {
	s := open(t, nil)
	ana := s.as(s.ana)
	unfinished := big()
	unfinished.Find("big").Conditions = nil
	refusedWith(t, ana.PostJSON(drawn+"/sql", map[string]any{"flow": unfinished}), http.StatusUnprocessableEntity, "transform.invalid", `"reason":"condition"`, `"block":"big"`)
	refusedWith(t, ana.PostJSON(drawn+"/sql", map[string]any{"flow": map[string]any{"blocks": "none"}}), http.StatusUnprocessableEntity, "transform.invalid", `"reason":"shape"`)
	ana.PostJSON(drawn+"/sql", map[string]any{}).AssertStatus(http.StatusUnprocessableEntity)

	alone := big()
	alone.Result = "big"
	if query := data[inSQL](t, ana.PostJSON(drawn+"/sql", map[string]any{"flow": alone}).AssertOK()); !slices.Equal(query.Loose, []string{"by_customer"}) {
		t.Errorf("loose are %v", query.Loose)
	}
}

// Nothing of an organization is read there, but the blocks are only for who makes tables.
func TestBlocksAreForWhoMakesTables(t *testing.T) {
	s := open(t, nil)
	eva := s.as(s.eva)
	for _, address := range []string{drawn, drawn + "/sql"} {
		body := map[string]any{"sql": "select 1", "flow": big()}
		if response := eva.PostJSON(address, body); response.Status != http.StatusForbidden || strings.Contains(response.Body, "blocks") {
			t.Errorf("%s: an editor without the permission got %d %s", address, response.Status, response.Body)
		}
	}
	s.lend(s.eva)
	eva.PostJSON(drawn, map[string]any{"sql": "select 1"}).AssertOK()
	eva.PostJSON(drawn+"/sql", map[string]any{"flow": big()}).AssertOK()
}

type shown struct {
	Columns []struct {
		Name string `json:"name"`
	} `json:"columns"`
	Rows [][]any `json:"rows"`
}

type counted struct {
	In []struct {
		Block string `json:"block"`
		Rows  int64  `json:"rows"`
	} `json:"in"`
	Out      int64  `json:"out"`
	Repeated *int64 `json:"repeated"`
}

func (s *shop) block(blocks *flow.Flow, id string) map[string]any {
	return map[string]any{"dataSourceUlid": s.home().ULID, "flow": blocks, "block": id}
}

func TestEachBlockShowsItsRowsAndCountsThem(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	ana := s.as(s.ana)
	for id, want := range map[string]string{"orders": "3", "big": "1", "by_customer": "1"} {
		rows := data[shown](t, ana.PostJSON(drawn+"/preview", s.block(big(), id)).AssertOK())
		count := data[counted](t, ana.PostJSON(drawn+"/counts", s.block(big(), id)).AssertOK())
		if got := strconv.Itoa(len(rows.Rows)); got != want || strconv.FormatInt(count.Out, 10) != want || count.Repeated != nil {
			t.Errorf("%s has %s rows and counts %+v", id, got, count)
		}
	}
	count := data[counted](t, ana.PostJSON(drawn+"/counts", s.block(big(), "big")).AssertOK())
	if len(count.In) != 1 || count.In[0].Block != "orders" || count.In[0].Rows != 3 {
		t.Errorf("got %+v", count)
	}

	// A join says how many keys of the second side are there more than once.
	joined := big()
	joined.Result = "twice"
	joined.Blocks = append(joined.Blocks,
		flow.Block{ID: "both", Kind: flow.SQL, From: []string{"orders"}, SQL: `SELECT id FROM orders UNION ALL SELECT id FROM orders WHERE id = 1`},
		flow.Block{ID: "twice", Kind: flow.Join, Join: "left", From: []string{"orders", "both"}, On: []flow.Match{{Left: "id", Right: "id"}}})
	count = data[counted](t, ana.PostJSON(drawn+"/counts", s.block(joined, "twice")).AssertOK())
	if len(count.In) != 2 || count.In[0].Rows != 3 || count.In[1].Rows != 4 || count.Out != 4 || count.Repeated == nil || *count.Repeated != 1 {
		t.Errorf("got %+v", count)
	}

	refusedWith(t, ana.PostJSON(drawn+"/preview", s.block(big(), "nothing")), http.StatusUnprocessableEntity, "transform.invalid")
	typed := &flow.Flow{Result: "x", Blocks: []flow.Block{{ID: "x", Kind: flow.SQL, From: []string{}, SQL: "SELECT 1); DROP TABLE orders; --"}}}
	for _, address := range []string{"/preview", "/counts"} {
		if response := ana.PostJSON(drawn+address, s.block(typed, "x")); response.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s ran something else: %d %s", address, response.Status, response.Body)
		}
	}
}

func TestRowsOfABlockAreForWhoMakesTables(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	body := s.block(big(), "orders")
	for _, address := range []string{drawn + "/preview", drawn + "/counts"} {
		s.as(s.eva).PostJSON(address, body).AssertStatus(http.StatusForbidden)
		s.as(s.bia).PostJSON(address, body).AssertStatus(http.StatusNotFound)
	}
	s.lend(s.eva)
	for _, address := range []string{drawn + "/preview", drawn + "/counts"} {
		s.as(s.eva).PostJSON(address, body).AssertOK()
	}
	// Who does not see every table of the lake counts nothing: a number tells too.
	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	for _, address := range []string{drawn + "/preview", drawn + "/counts"} {
		if response := s.as(s.eva).PostJSON(address, body); response.Status < 400 || response.Status >= 500 || strings.Contains(response.Body, `"out"`) || strings.Contains(response.Body, `"rows"`) {
			t.Errorf("%s: got %d %s", address, response.Status, response.Body)
		}
	}
}
