package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

// notes are orders with their items: the first one has the same product twice.
const notes = `CREATE TABLE notes (id INTEGER, state TEXT, day TEXT, total INTEGER, secret TEXT);
	INSERT INTO notes VALUES (1, 'SP', '2026-01-05', 100, 'a1'), (2, 'SP', '2026-01-20', 50, 'b2'), (3, 'RJ', '2026-02-03', 30, 'c3'),
		(4, NULL, '2026-02-10', 7, 'd4'), (5, 'RJ', '2026-02-28', 13, 'e5');
	CREATE TABLE lines (id INTEGER, note INTEGER, product TEXT, qty INTEGER);
	INSERT INTO lines VALUES (1, 1, 'pen', 2), (2, 1, 'pen', 3), (3, 1, 'ink', 1), (4, 2, 'pen', 1), (5, 3, 'ink', 4), (6, 5, 'cap', 1)`

func noteModel() map[string]any {
	field := func(name, kind, table string) map[string]any {
		return map[string]any{"name": name, "type": kind, "table": table, "column": name}
	}

	return map[string]any{
		"primary": "n",
		"tables": []any{
			map[string]any{"alias": "n", "name": "notes", "key": []string{"id"}}, map[string]any{"alias": "l", "name": "lines", "key": []string{"id"}},
		},
		"joins": []any{map[string]any{
			"left": "n", "right": "l", "type": "left", "cardinality": "many", "on": []any{map[string]string{"left": "id", "right": "note"}},
		}},
		"fields": []any{
			field("id", "number", "n"), field("state", "string", "n"), field("day", "date", "n"), field("total", "number", "n"),
			field("secret", "string", "n"), field("product", "string", "l"), field("qty", "number", "l"),
		},
		"metrics": []any{
			map[string]any{"name": "revenue", "agg": "sum", "field": "total"},
			map[string]any{"name": "pieces", "agg": "sum", "field": "qty"},
			map[string]any{"name": "ticket", "expression": "revenue / pieces"},
		},
	}
}

type clicks struct {
	*told
	model models.Dataset
}

func clicking(t *testing.T) *clicks {
	t.Helper()
	w := tell(t, nil)
	w.exec(notes)
	_, stored := modeled(t, w.client, w.ana, w.source, noteModel())

	return &clicks{w, stored}
}

// card saves one with its question and its display.
func (c *clicks) card(query, display map[string]any) string {
	c.t.Helper()

	return c.make(map[string]any{
		"name": "Notes", "kind": "model", "datasetUlid": c.model.ULID, "spec": map[string]any{"query": query, "display": display},
	})
}

func by(dimension any, metrics ...string) map[string]any {
	return map[string]any{"dimensions": []any{dimension}, "metrics": metrics}
}

// link publishes the cards and gives where a visitor asks for them.
func (c *clicks) link(cards ...string) string {
	c.t.Helper()
	owner := c.client.WithToken(c.ana.Token)
	owner.PatchJSON(c.board, map[string]any{"layout": showing(cards...)}).AssertOK()
	owner.PostJSON(c.board+"/publish", nil).AssertOK()
	created := owner.PostJSON(c.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	var shared struct{ Data struct{ Token string } }
	if err := json.Unmarshal([]byte(created), &shared, json.MatchCaseInsensitiveNames(true)); err != nil {
		c.t.Fatal(err)
	}

	return public + shared.Data.Token + "/widgets/"
}

type point struct {
	Label string
	Value float64
	K     map[string]any
}

type opened struct {
	Data struct {
		Block struct {
			Type string
			Data []point
			Rows []map[string]any
			Sums map[string]float64

			Categories []string
			Series     []struct {
				Name   string
				Values []float64
				Points []float64 // of a line
			}
		}
	}
	Meta struct {
		Points *struct {
			Records []struct{ Metric, Label string }
			By      []struct{ Field, Bucket string }
			Groups  []struct{ Zoom, Filter string }
			Parts   bool
			Rest    bool
			Explore bool
			Level   *struct{ Field string }
		}
		Table *struct{ Rows *int }
	}
}

func going(steps ...map[string]any) string { return written(map[string]any{"path": steps}) }

func written(value any) string {
	text, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}

	return string(text)
}

func into(client *laraveltest.Client, address, reading string) *webtest.Response {
	return client.Get(address + "/render?points=1&reading=" + url.QueryEscape(reading))
}

func readOpened(t *testing.T, response *webtest.Response) (got opened) {
	t.Helper()
	if err := json.Unmarshal([]byte(response.AssertOK().Body), &got, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return got
}

// at is where a point is, as the page sends it back.
func (p point) at() map[string]any {
	at := map[string]any{}
	for name, value := range p.K {
		if strings.HasPrefix(name, "@") {
			at[name] = value
		}
	}

	return at
}

func TestTheRecordsOfAPointAddUpToIt(t *testing.T) {
	c := clicking(t)
	owner := c.client.WithToken(c.ana.Token)
	for name, dimension := range map[string]any{
		"a product that is twice in an order": "product",
		"a state, and none":                   "state",
		"a month":                             map[string]any{"field": "day", "bucket": "month"},
		"a day of the week":                   map[string]any{"field": "day", "bucket": "day-of-week"},
		"a range":                             map[string]any{"field": "total", "bucket": "range", "step": 25},
	} {
		t.Run(name, func(t *testing.T) {
			c.t = t
			card := widgets + "/" + c.card(by(dimension, "revenue"), map[string]any{"type": "bar"})
			chart := readOpened(t, into(owner, card, `{}`))
			if chart.Meta.Points == nil || len(chart.Meta.Points.Records) != 1 || len(chart.Data.Block.Data) < 2 {
				t.Fatalf("got %+v", chart)
			}
			for _, point := range chart.Data.Block.Data {
				if point.K["#"] != "revenue" {
					t.Errorf("%s is of %v", point.Label, point.K["#"])
				}
				step := map[string]any{"at": point.at(), "records": "revenue"}
				records := readOpened(t, into(owner, card, going(step)))
				sum := 0.0
				for _, row := range records.Data.Block.Rows {
					sum += row["total"].(float64)
				}
				if records.Data.Block.Type != "table" || sum != point.Value {
					t.Errorf("the records of %s add up to %v, and not %v: %v", point.Label, sum, point.Value, records.Data.Block.Rows)
				}
				// In pages, the total is of all of them.
				page := readOpened(t, into(owner, card, written(map[string]any{"size": 1, "path": []any{step}})))
				if len(records.Data.Block.Rows) > 1 && page.Data.Block.Sums["total"] != point.Value {
					t.Errorf("the total of %s is %v, and not %v", point.Label, page.Data.Block.Sums, point.Value)
				}
			}
		})
	}
	c.t = t

	// Rows are of people more often than sums are, so it is written who saw them.
	contains(t, owner.Get(trail+"?action=viewed").AssertOK().Body, `"records":true`)

	// A number made of others has no rows, so nobody is offered them.
	card := widgets + "/" + c.card(by("state", "ticket", "pieces"), map[string]any{"type": "table"})
	if got := readOpened(t, into(owner, card, `{}`)).Meta.Points.Records; len(got) != 1 || got[0].Metric != "pieces" {
		t.Errorf("there are records of %v", got)
	}
	refused(t, into(owner, card, going(map[string]any{"at": map[string]any{"@0": "SP"}, "records": "ticket"})), http.StatusUnprocessableEntity, "params.invalid")
}

func TestAClickGoesDeeper(t *testing.T) {
	c := clicking(t)
	owner := c.client.WithToken(c.ana.Token)
	month := map[string]any{"field": "day", "bucket": "month"}
	card := widgets + "/" + c.card(by(month, "revenue"), map[string]any{"type": "bar"})
	january, february := map[string]any{"@0": "2026-01-01"}, map[string]any{"@0": "2026-02-01"}
	values := func(got opened) string {
		var list []string
		for _, point := range got.Data.Block.Data {
			list = append(list, fmt.Sprint(point.Label, "=", point.Value))
		}

		return strings.Join(list, " ")
	}

	if got := readOpened(t, into(owner, card, going(map[string]any{"at": february, "by": "state"}))); values(got) != "RJ=43 =7" {
		t.Errorf("february by state is %q", values(got))
	}
	days := map[string]any{"at": january, "by": map[string]any{"field": "day", "bucket": "day"}}
	got := readOpened(t, into(owner, card, going(days)))
	if values(got) != "2026-01-05=100 2026-01-20=50" || got.Data.Block.Type != "bar" {
		t.Errorf("january by day is %q", values(got))
	}
	then := map[string]any{"at": map[string]any{"@0": "2026-01-05"}, "by": "product"}
	got = readOpened(t, into(owner, card, going(days, then)))
	if values(got) != "ink=100 pen=100" && values(got) != "pen=100 ink=100" {
		t.Errorf("one day by product is %q", values(got))
	}
	for _, by := range got.Meta.Points.By {
		if by.Field == "day" || by.Field == "product" {
			t.Errorf("%s has only one value there, or is already the group", by.Field)
		}
	}

	rest := readOpened(t, into(owner, card, going(map[string]any{"at": january, "rest": "state"}))).Data.Block
	if len(rest.Series) != 2 || rest.Categories[0] != "SP" || rest.Series[0].Values[0] != 1 || math.Abs(sumOf(rest.Series[1].Values)-1) > 1e-9 {
		t.Errorf("january and the rest are %+v", rest)
	}

	levels := widgets + "/" + c.card(by("state", "revenue"), map[string]any{"type": "bar", "drill": map[string]any{
		"enabled": true, "mode": "levels", "levels": []any{month, "product"},
	}})
	got = readOpened(t, into(owner, levels, `{}`))
	if got.Meta.Points.Level == nil || got.Meta.Points.Level.Field != "day" {
		t.Fatalf("the next level is %+v", got.Meta.Points)
	}
	first := map[string]any{"at": map[string]any{"@0": nil}, "by": month}
	got = readOpened(t, into(owner, levels, going(first)))
	if values(got) != "" && got.Data.Block.Type == "bar" || got.Meta.Points.Level == nil || got.Meta.Points.Level.Field != "product" {
		t.Errorf("the second level is %+v", got)
	}

	for name, path := range map[string]string{
		"no such field":     going(map[string]any{"at": january, "by": "nothing"}),
		"no such group":     going(map[string]any{"at": map[string]any{"@1": "SP"}, "by": "state"}),
		"not a day":         going(map[string]any{"at": map[string]any{"@0": "last-30-days"}, "by": "state"}),
		"two things":        going(map[string]any{"at": january, "by": "state", "records": "revenue"}),
		"after the records": going(map[string]any{"at": january, "records": "revenue"}, map[string]any{"by": "state"}),
		"a value of two":    going(map[string]any{"at": map[string]any{"@0": []string{"2026-01-01"}}, "by": "state"}),
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, into(owner, card, path), http.StatusUnprocessableEntity, "params.invalid")
		})
	}
	typed := c.make(map[string]any{
		"name": "Typed", "kind": "sql", "dataSourceUlid": c.source.ULID,
		"spec": map[string]any{"sql": "SELECT state, total FROM notes", "display": map[string]any{"type": "table"}},
	})
	refused(t, into(owner, widgets+"/"+typed, going(map[string]any{"at": january, "by": "state"})), http.StatusUnprocessableEntity, "params.invalid")
}

func sumOf(numbers []float64) (sum float64) {
	for _, n := range numbers {
		sum += n
	}

	return sum
}

// A visitor writes the clicks by hand, and gets only what the author left open. What is not
// there is refused in the same words as what is closed.
func TestAVisitorOpensOnlyWhatTheAuthorLeft(t *testing.T) {
	c := clicking(t)
	sp := map[string]any{"@0": "SP"}
	closed := c.card(by("state", "revenue"), map[string]any{"type": "bar"})
	open := c.card(by("state", "revenue"), map[string]any{"type": "bar", "points": map[string]any{
		"by": []any{"product"}, "records": []string{"id", "total", "qty"}, "outside": []string{"by", "records"},
	}})
	inside := c.card(by("state", "revenue"), map[string]any{"type": "bar", "points": map[string]any{"by": []any{"product"}, "records": []string{"id"}}})
	top := by("state", "revenue")
	top["limit"], top["orderBy"] = 1, []any{map[string]string{"ref": "revenue", "dir": "desc"}}
	few := c.card(top, map[string]any{"type": "bar", "points": map[string]any{"by": []any{"product"}, "outside": []string{"by"}}})
	hidden := c.make(map[string]any{"name": "Hidden", "kind": "model", "datasetUlid": c.model.ULID, "spec": map[string]any{
		"query":   map[string]any{"dimensions": []any{"state", "secret"}, "metrics": []string{"revenue", "pieces"}},
		"map":     map[string]any{"columns": []any{map[string]any{"key": "state", "label": "State"}, map[string]any{"key": "revenue", "label": "Revenue"}}},
		"display": map[string]any{"type": "table", "points": map[string]any{"records": []string{"id"}, "outside": []string{"records"}}},
	}})
	link := c.link(closed, open, inside, few, hidden)
	board := strings.TrimPrefix(c.board, dashboards+"/")
	token, _ := issued(t, c.client, c.ana, board, map[string]any{"ttl": 3600})

	for name, channel := range map[string]struct {
		client *laraveltest.Client
		url    string
	}{"public": {c.client, link}, "embed": {c.client.WithToken(token), embed + "/widgets/"}} {
		t.Run(name, func(t *testing.T) {
			ask := func(card, reading string) *webtest.Response { return into(channel.client, channel.url+card, reading) }

			got := readOpened(t, ask(open, `{}`)).Meta.Points
			if got == nil || len(got.By) != 1 || got.By[0].Field != "product" || len(got.Records) != 1 || got.Rest || got.Explore || got.Groups[0].Zoom+got.Groups[0].Filter != "" {
				t.Errorf("the visitor is offered %+v", got)
			}
			if got := readOpened(t, ask(open, going(map[string]any{"at": sp, "by": "product"}))).Data.Block.Data; len(got) != 2 {
				t.Errorf("SP by product is %v", got)
			}
			// The quantity is of each line, and an order has many: it is not one of its fields.
			records := readOpened(t, ask(open, going(map[string]any{"at": sp, "records": "revenue"}))).Data.Block.Rows
			if len(records) != 2 || len(records[0]) != 2 || records[0]["id"] == nil || records[0]["total"] == nil {
				t.Errorf("the records are %v", records)
			}
			if got := readOpened(t, ask(few, going(map[string]any{"at": sp, "by": "product"}))).Data.Block.Data; len(got) != 2 {
				t.Errorf("the first one by product is %v", got)
			}
			if body := ask(hidden, `{}`).AssertOK().Body; strings.Contains(body, "secret") || strings.Contains(body, `"a1"`) || strings.Contains(body, "pieces") {
				t.Errorf("the visitor is told of what the table does not show: %s", body)
			}

			want := ask(open, going(map[string]any{"at": sp, "by": "nothing"})).Body
			for what, response := range map[string]*webtest.Response{
				"another field":            ask(open, going(map[string]any{"at": sp, "by": "secret"})),
				"the same by the month":    ask(open, going(map[string]any{"at": sp, "by": map[string]string{"field": "day", "bucket": "month"}})),
				"the rest":                 ask(open, going(map[string]any{"at": sp, "rest": "product"})),
				"only the point":           ask(open, going(map[string]any{"at": sp})),
				"after a click, too":       ask(open, going(map[string]any{"at": sp, "by": "product"}, map[string]any{"at": map[string]any{"@0": "pen"}, "by": "secret"})),
				"nothing is open":          ask(closed, going(map[string]any{"at": sp, "by": "product"})),
				"no records are open":      ask(closed, going(map[string]any{"at": sp, "records": "revenue"})),
				"it is for members":        ask(inside, going(map[string]any{"at": sp, "by": "product"})),
				"records are for members":  ask(inside, going(map[string]any{"at": sp, "records": "revenue"})),
				"a group that is left out": ask(few, going(map[string]any{"at": map[string]any{"@0": "RJ"}, "by": "product"})),
				"all of the groups":        ask(few, going(map[string]any{"at": map[string]any{}, "by": "product"})),
				"a value of a hidden one":  ask(hidden, going(map[string]any{"at": map[string]any{"@1": "a1"}, "records": "revenue"})),
				"a hidden metric":          ask(hidden, going(map[string]any{"at": map[string]any{}, "records": "pieces"})),
				"a hidden metric, clicked": ask(hidden, going(map[string]any{"at": map[string]any{"#": "pieces"}, "records": "revenue"})),
				"the summary of a record":  channel.client.Get(channel.url + closed + "/summary?column=total&reading=" + url.QueryEscape(going(map[string]any{"at": sp, "records": "revenue"}))),
			} {
				refused(t, response, http.StatusUnprocessableEntity, "params.invalid")
				if response.Body != want {
					t.Errorf("%s: %s is not %s", what, response.Body, want)
				}
			}
			// A column of the model that the records do not show is not one of the table.
			asked := written(map[string]any{"path": []any{map[string]any{"at": sp, "records": "revenue"}}, "sort": map[string]string{"column": "secret", "dir": "asc"}})
			refused(t, ask(open, asked), http.StatusUnprocessableEntity, "dataset.unknown_field")
		})
	}
}

// What the last step answers with is not of the model, and may even have the name of something
// that is.
func TestAQuestionInStepsOpensNothing(t *testing.T) {
	c := clicking(t)
	owner := c.client.WithToken(c.ana.Token)
	for name, query := range map[string]map[string]any{
		"steps": {"dimensions": []any{"state"}, "metrics": []string{"revenue"}, "steps": []any{map[string]any{"filters": []any{
			map[string]any{"field": "revenue", "op": ">", "value": 1},
		}}}},
		"a number of its own": {"dimensions": []any{"state"}, "metrics": []string{"top"}, "measures": []any{map[string]any{"name": "top", "agg": "max", "field": "total"}}},
		"a column of its own": {"dimensions": []any{"where"}, "metrics": []string{"revenue"}, "columns": []any{
			map[string]any{"name": "where", "type": "string", "expression": "upper(state)"},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			card := widgets + "/" + c.card(query, map[string]any{"type": "bar"})
			drawn := readOpened(t, into(owner, card, `{}`))
			if len(drawn.Data.Block.Data) == 0 || drawn.Meta.Points != nil {
				t.Errorf("got %+v", drawn)
			}
			for _, step := range []map[string]any{{"at": map[string]any{"@0": "SP"}, "records": "revenue"}, {"at": map[string]any{"@0": "SP"}, "by": "product"}, {"at": map[string]any{}}} {
				refused(t, into(owner, card, going(step)), http.StatusUnprocessableEntity, "params.invalid")
			}
			refused(t, owner.Get(card+"/question"), http.StatusUnprocessableEntity, "params.invalid")
		})
	}
}

func TestAClickStaysInsideTheFilters(t *testing.T) {
	c := clicking(t)
	owner := c.client.WithToken(c.ana.Token)
	card := c.card(by("product", "revenue"), map[string]any{"type": "bar", "points": map[string]any{
		"by": []any{"state"}, "records": []string{"id", "state"}, "outside": []string{"by", "records", "filter"},
	}})
	layout := showing(card)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{
		"uf": map[string]string{"target": "field", "field": "state"}, "thing": map[string]string{"target": "field", "field": "product"},
	}
	filter := func(key string) map[string]any { return map[string]any{"key": key, "label": key, "type": "text"} }
	owner.PatchJSON(c.board, map[string]any{"layout": layout, "filters": []any{filter("uf"), filter("thing")}}).AssertOK()
	owner.PostJSON(c.board+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(c.board, dashboards+"/")
	token, _ := issued(t, c.client, c.ana, board, map[string]any{"params": map[string]string{"uf": "RJ"}, "allow": []string{"thing"}})
	visitor := c.client.WithToken(token)

	if got := readOpened(t, into(visitor, embed+"/widgets/"+card, `{}`)).Meta.Points; got.Groups[0].Filter != "thing" {
		t.Errorf("a product goes into %+v", got.Groups)
	}
	step := map[string]any{"at": map[string]any{"@0": "ink"}, "records": "revenue"}
	sent := "&filters=" + url.QueryEscape(`{"uf":"SP"}`)
	body := visitor.Get(embed + "/widgets/" + card + "/render?reading=" + url.QueryEscape(going(step)) + sent).AssertOK().Body
	if strings.Contains(body, "SP") || !strings.Contains(body, "RJ") {
		t.Errorf("a locked filter lets out %s", body)
	}
	states := readOpened(t, into(visitor, embed+"/widgets/"+card, going(map[string]any{"at": map[string]any{"@0": "pen"}, "by": "state"})))
	if len(states.Data.Block.Data) != 0 {
		t.Errorf("the pens of other states are %v", states.Data.Block.Data)
	}

	// The explorer begins with what the person was reading.
	question := owner.Get(widgets + "/" + card + "/question?dash=" + board + "&filters=" + url.QueryEscape(`{"uf":"SP"}`) +
		"&reading=" + url.QueryEscape(going(map[string]any{"at": map[string]any{"@0": "ink"}}))).AssertOK().Body
	contains(t, question, `"datasetUlid":"`+c.model.ULID+`"`)
	contains(t, question, `{"field":"product","op":"=","value":"ink"}`)
	contains(t, question, `{"field":"state","op":"=","value":"SP"}`)
}

func TestWhoMayOpenACardInTheExplorer(t *testing.T) {
	c := clicking(t)
	card := c.card(by("state", "revenue"), map[string]any{"type": "bar"})
	owner := c.client.WithToken(c.ana.Token)
	board := arranged(t, c.client, c.ana, "Notes", card)
	owner.PostJSON(board+"/publish", nil).AssertOK()
	asked := "?dash=" + strings.TrimPrefix(board, dashboards+"/")
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	viewer := c.client.WithToken(leo.Token)

	viewer.Get(widgets + "/" + card + "/question" + asked).AssertOK()
	c.client.WithToken(bia.Token).Get(widgets + "/" + card + "/question" + asked).AssertStatus(http.StatusNotFound)

	// Without the model there is only the card, and what its author left in it.
	folder := ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "Models"}).AssertStatus(http.StatusCreated).Body)
	owner.PutJSON("/api/v1/collections/"+folder+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.PatchJSON("/api/v1/datasets/"+c.model.ULID, map[string]any{"collectionUlid": folder}).AssertOK()
	refused(t, viewer.Get(widgets+"/"+card+"/question"+asked), http.StatusUnprocessableEntity, "params.invalid")
	page := viewer.Get(widgets + "/" + card + "/render" + asked + "&points=1").AssertOK().Body
	lacks(t, page, "secret")
	lacks(t, page, `"by"`)
	step := url.QueryEscape(going(map[string]any{"at": map[string]any{"@0": "SP"}, "by": "product"}))
	refused(t, viewer.Get(widgets+"/"+card+"/render"+asked+"&reading="+step), http.StatusUnprocessableEntity, "params.invalid")
}

// A click asks for what the author did not write, so the rules of who clicks count again.
func TestAClickDoesNotOpenWhatARuleHides(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	(&told{t: t, client: client, source: source}).exec(notes)
	_, stored := modeled(t, client, ana, source, noteModel())
	owner := client.WithToken(ana.Token)
	card := widgets + "/" + ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Notes", "kind": "model", "datasetUlid": stored.ULID,
		"spec": map[string]any{"query": by(map[string]any{"field": "day", "bucket": "month"}, "revenue"), "display": map[string]any{"type": "bar"}},
	}).AssertStatus(http.StatusCreated).Body)
	policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}.save([]map[string]any{
		{
			"name": "notes", "mode": "filter", "column": "state", "grants": []map[string]any{to("user", eva.User.ULID, "SP")},
			"hidden": []map[string]any{{"column": "secret", "everyone": true, "groups": []string{}}},
		},
		{"name": "lines", "mode": "all"},
	})
	viewer := client.WithToken(eva.Token)

	january, february := map[string]any{"@0": "2026-01-01"}, map[string]any{"@0": "2026-02-01"}
	page := into(viewer, card, `{}`).AssertOK().Body
	contains(t, page, `"product"`)
	lacks(t, page, "secret")
	records := into(viewer, card, going(map[string]any{"at": january, "records": "revenue"})).AssertOK().Body
	contains(t, records, "SP")
	for _, hidden := range []string{"secret", `"a1"`, `"b2"`} { // an ULID may have the letters
		lacks(t, records, hidden)
	}
	if got := readOpened(t, into(viewer, card, going(map[string]any{"at": february, "records": "revenue"}))).Data.Block.Rows; len(got) != 0 {
		t.Errorf("the rows of another state are %v", got)
	}
	missing := into(viewer, card, going(map[string]any{"at": january, "by": "nothing"}))
	hidden := into(viewer, card, going(map[string]any{"at": january, "by": "secret"}))
	refused(t, hidden, http.StatusUnprocessableEntity, "params.invalid")
	if hidden.Body != missing.Body {
		t.Errorf("%s is not %s", hidden.Body, missing.Body)
	}
}
