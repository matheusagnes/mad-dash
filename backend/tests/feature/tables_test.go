package feature_test

import (
	"cmp"
	csvfile "encoding/csv"
	"encoding/json/v2"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/rowaccess"
	"app/tests"
)

// tickets has 2500 of them. The value of each one is there once, from 1 to 2502, and one in
// five is from SP.
const tickets = `CREATE TABLE tickets (id INTEGER, state TEXT, total INTEGER);
	WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id + 1 FROM n WHERE id < 2500)
	INSERT INTO tickets SELECT id, CASE WHEN id % 5 = 0 THEN 'SP' ELSE 'RJ' END, id * 7919 % 2503 FROM n`

func ticketModel() map[string]any {
	return map[string]any{
		"primary": "t", "tables": []any{map[string]any{"alias": "t", "name": "tickets"}},
		"fields": []any{
			map[string]any{"name": "id", "type": "number", "table": "t", "column": "id"},
			map[string]any{"name": "state", "type": "string", "table": "t", "column": "state"},
			map[string]any{"name": "total", "type": "number", "table": "t", "column": "total"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "total"}},
	}
}

// ticketTables are the same table, of a SELECT, of a model, and of the answer of a model.
func ticketTables(source, dataset string) map[string]map[string]any {
	return map[string]map[string]any{
		"sql": {"name": "Typed", "kind": "sql", "dataSourceUlid": source, "spec": map[string]any{
			"sql":     "SELECT id, state, total AS revenue FROM tickets ORDER BY id",
			"display": map[string]any{"type": "table", "style": map[string]any{"totals": []string{"revenue"}}},
		}},
		"model": {"name": "Modeled", "kind": "model", "datasetUlid": dataset, "spec": map[string]any{
			"query": map[string]any{
				"dimensions": []any{map[string]any{"field": "id"}, map[string]any{"field": "state"}}, "metrics": []string{"revenue"},
				"orderBy": []any{map[string]any{"ref": "id", "dir": "asc"}},
			},
			"display": map[string]any{"type": "table", "style": map[string]any{"totals": []string{"revenue"}}},
		}},
		"steps": {"name": "In steps", "kind": "model", "datasetUlid": dataset, "spec": map[string]any{
			"query": map[string]any{
				"dimensions": []string{"id", "state"}, "metrics": []string{"revenue"},
				"steps": []any{map[string]any{"orderBy": []any{map[string]any{"ref": "id", "dir": "asc"}}}},
			},
			"display": map[string]any{"type": "table", "style": map[string]any{"totals": []string{"revenue"}}},
		}},
	}
}

type tableRead struct {
	Data struct {
		Block struct {
			Rows []struct {
				ID      int
				State   string
				Revenue float64
			}
			Sums map[string]float64
		}
	}
	Meta struct {
		RowCount  int
		Truncated bool
		Table     *struct {
			Page, Size int
			More       bool
			Rows       *int
			Columns    []struct{ Key, Type string }
		}
	}
}

func readTable(t *testing.T, response *webtest.Response) (got tableRead) {
	t.Helper()
	if err := json.Unmarshal([]byte(response.AssertOK().Body), &got, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return got
}

func TestATableIsReadByPagesOverAllItsRows(t *testing.T) {
	w := tell(t, nil)
	w.exec(tickets)
	_, stored := modeled(t, w.client, w.ana, w.source, ticketModel())
	tables := ticketTables(w.source.ULID, stored.ULID)
	cards := map[string]string{"sql": w.make(tables["sql"]), "model": w.make(tables["model"]), "steps": w.make(tables["steps"])}
	owner := w.client.WithToken(w.ana.Token)
	owner.PatchJSON(w.board, map[string]any{"layout": showing(cards["sql"], cards["model"], cards["steps"])}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(w.board, dashboards+"/")
	var shared struct {
		Data struct{ Token string }
	}
	link := owner.PostJSON(w.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(link), &shared, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	token, _ := issued(t, w.client, w.ana, board, map[string]any{"ttl": 3600})
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)

	for kind, card := range cards {
		channels := map[string]struct {
			client *laraveltest.Client
			url    string
		}{
			"studio": {owner, widgets + "/" + card + "/%s?dash=" + board + "&"},
			"public": {w.client, public + shared.Data.Token + "/widgets/" + card + "/%s?"},
			"embed":  {w.client.WithToken(token), embed + "/widgets/" + card + "/%s?"},
		}
		for name, channel := range channels {
			t.Run(kind+"/"+name, func(t *testing.T) {
				get := func(action, reading, more string) *webtest.Response {
					return channel.client.Get(fmt.Sprintf(channel.url, action) + "reading=" + url.QueryEscape(reading) + more)
				}
				first := readTable(t, get("render", `{}`, ""))
				if rows := first.Data.Block.Rows; len(rows) != 100 || rows[0].ID != 1 {
					t.Errorf("the first page has %d rows: %v", len(rows), rows[:1])
				}
				// The totals are of the 2500 rows, and need them to be counted.
				if m := first.Meta.Table; m == nil || !m.More || m.Rows == nil || *m.Rows != 2500 || len(m.Columns) != 3 || m.Columns[1].Type != "string" {
					t.Errorf("the first page says %+v", m)
				}
				const sum = 3127477 // of 1 to 2502 without the two that no id has
				if got := first.Data.Block.Sums["revenue"]; got != sum {
					t.Errorf("the total is %v", got)
				}

				last := readTable(t, get("render", `{"page":84,"size":30,"sort":{"column":"revenue","dir":"desc"}}`, ""))
				if rows := last.Data.Block.Rows; len(rows) != 10 || rows[9].Revenue != 1 || last.Meta.Table.More || *last.Meta.Table.Rows != 2500 {
					t.Errorf("the last page has %v, and says %+v", rows, last.Meta.Table)
				}
				top := readTable(t, get("render", `{"size":1,"sort":{"column":"revenue","dir":"desc"},"where":[{"column":"state","op":"=","value":"SP"}]}`, ""))
				if rows := top.Data.Block.Rows; len(rows) != 1 || rows[0].State != "SP" || *top.Meta.Table.Rows != 500 {
					t.Errorf("the top of SP is %v, of %v", rows, top.Meta.Table)
				}

				summary := get("summary", `{"where":[{"column":"state","op":"=","value":"SP"}]}`, "&column=revenue").AssertOK().Body
				contains(t, summary, `"rows":500,"filled":500,"distinct":500`)
				contains(t, get("summary", `{}`, "&column=state").AssertOK().Body, `"rows":2500,"filled":2500,"distinct":2,"min":null`)
				refused(t, get("render", `{"sort":{"column":"secret","dir":"asc"}}`, ""), http.StatusUnprocessableEntity, "dataset.unknown_field")
				refused(t, get("render", `{"page":0}`, ""), http.StatusUnprocessableEntity, "params.invalid")

				whole := readTable(t, channel.client.Get(fmt.Sprintf(channel.url, "render")))
				if len(whole.Data.Block.Rows) != 1000 || !whole.Meta.Truncated || whole.Meta.Table != nil {
					t.Errorf("without a page there are %d rows and %+v", len(whole.Data.Block.Rows), whole.Meta)
				}
			})
		}
		w.client.WithToken(bia.Token).Get(widgets + "/" + card + "/summary?reading={}&column=revenue").AssertStatus(http.StatusNotFound)
	}
	refused(t, owner.Get(widgets+"/"+w.widget+"/summary?reading={}&column=revenue"), http.StatusUnprocessableEntity, "params.invalid")
}

// The colors by size are about the whole table, and not about the rows of a page.
func TestANumberHasTheSameColorOnEveryPage(t *testing.T) {
	w := tell(t, nil)
	w.exec(tickets)
	_, stored := modeled(t, w.client, w.ana, w.source, ticketModel())
	owner := w.client.WithToken(w.ana.Token)
	for kind, body := range ticketTables(w.source.ULID, stored.ULID) {
		body["spec"].(map[string]any)["display"] = map[string]any{"type": "table", "style": map[string]any{"conditions": []any{
			map[string]any{"col": "revenue", "kind": "scale"}, map[string]any{"col": "revenue", "kind": "bar"},
		}}}
		card := widgets + "/" + w.make(body) + "/render?reading="
		// The second ticket is worth 820, of 1 to 2502.
		const look = `{"strength":0.327,"bar":[0,0.3277]}`
		for _, reading := range []string{`{"size":2}`, `{"size":1,"page":2}`, `{"size":1,"where":[{"column":"id","op":"<=","value":2500}],"page":2}`} {
			contains(t, owner.Get(card+url.QueryEscape(reading)).AssertOK().Body, look)
		}
		if t.Failed() {
			t.Fatal(kind)
		}
	}
}

// An answer may have columns that the author does not show. Whoever reads the table, or writes
// the request by hand, is told that they are not there.
func TestAColumnThatIsNotShownIsNotRead(t *testing.T) {
	w := tell(t, map[string]string{"MD_SQLITE_ROOT": filepath.Dir(t.TempDir())})
	w.exec(tickets)
	_, stored := modeled(t, w.client, w.ana, w.source, ticketModel())
	owner := w.client.WithToken(w.ana.Token)
	cards := map[string]string{}
	hidden := map[string]string{"sql": "revenue", "model": "revenue", "steps": "revenue", "calculated": "place"}
	tables := ticketTables(w.source.ULID, stored.ULID)
	tables["calculated"] = ticketTables(w.source.ULID, stored.ULID)["model"]
	tables["calculated"]["spec"].(map[string]any)["query"].(map[string]any)["calculations"] = []any{
		map[string]any{"name": "place", "metric": "revenue", "kind": "rank"},
	}
	for kind, body := range tables {
		spec := body["spec"].(map[string]any)
		spec["map"] = map[string]any{"columns": []any{
			map[string]any{"key": "id", "label": "Id"}, map[string]any{"key": "state", "label": "State"},
		}}
		cards[kind] = w.make(body)
	}
	owner.PatchJSON(w.board, map[string]any{"layout": showing(cards["sql"], cards["model"], cards["steps"], cards["calculated"])}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(w.board, dashboards+"/")
	var shared struct {
		Data struct{ Token string }
	}
	link := owner.PostJSON(w.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(link), &shared, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	token, _ := issued(t, w.client, w.ana, board, map[string]any{"ttl": 3600})
	claude := connected(t, w.client, w.ana)

	for kind, card := range cards {
		hidden := hidden[kind]
		byHidden := `{"where":[{"column":"` + hidden + `","op":">","value":2400}]}`
		for name, channel := range map[string]struct {
			client *laraveltest.Client
			url    string
		}{
			"studio": {owner, widgets + "/" + card},
			"public": {w.client, public + shared.Data.Token + "/widgets/" + card},
			"embed":  {w.client.WithToken(token), embed + "/widgets/" + card},
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				get := func(action, reading, more string) *webtest.Response {
					return channel.client.Get(channel.url + "/" + action + "?reading=" + url.QueryEscape(reading) + more)
				}
				if page := get("render", `{}`, "").AssertOK().Body; name != "studio" && strings.Contains(page, hidden) {
					t.Error("a visitor gets the name of the column")
				}
				get("render", `{"sort":{"column":"state","dir":"asc"},"where":[{"column":"id","op":"<","value":9}]}`, "").AssertOK()
				get("summary", `{}`, "&column=id").AssertOK()

				missing := strings.ReplaceAll(get("render", `{"sort":{"column":"nothing","dir":"asc"}}`, "").Body, "nothing", hidden)
				for what, response := range map[string]*webtest.Response{
					"sort":             get("render", `{"sort":{"column":"`+hidden+`","dir":"desc"}}`, ""),
					"where":            get("render", byHidden, ""),
					"summary":          get("summary", `{}`, "&column="+hidden),
					"where in summary": get("summary", byHidden, "&column=id"),
				} {
					refused(t, response, http.StatusUnprocessableEntity, "dataset.unknown_field")
					if response.Body != missing {
						t.Errorf("%s: %s is not what a column that is not there gets: %s", what, response.Body, missing)
					}
				}
			})
		}
		var reading map[string]any
		if err := json.Unmarshal([]byte(byHidden), &reading); err != nil {
			t.Fatal(err)
		}
		claude.fails("dataset.unknown_field", "render_widget", map[string]any{"widgetUlid": card, "reading": reading})

		made := (&clerk{told: w, card: card}).ask(w.ana, map[string]any{"format": "csv", "reading": reading})
		if made.Status == models.ExportReady || made.Error == nil || *made.Error != "dataset.unknown_field" {
			t.Errorf("%s: a file of what is hidden is %+v", kind, made)
		}
		made = (&clerk{told: w, card: card}).ask(w.ana, map[string]any{"format": "csv"})
		if file := owner.Get(files + "/" + made.ULID + "/file").AssertOK().Body; strings.Contains(file, hidden) {
			t.Errorf("%s: the file has the column", kind)
		}
	}
}

func TestATableOnlyCountsTheRowsOfWhoReads(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Viewer, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	fingerprint, err := rowaccess.Fingerprint(&source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(client.Context(), &source, db.Values{"row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	(&told{t: t, client: client, source: source}).exec(tickets)
	_, stored := modeled(t, client, ana, source, ticketModel())
	owner := client.WithToken(ana.Token)
	card := ulidOf(t, owner.PostJSON(widgets, ticketTables("", stored.ULID)["model"]).AssertStatus(http.StatusCreated).Body)
	policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}.save([]map[string]any{{
		"name": "tickets", "mode": "filter", "column": "state", "grants": []map[string]any{to("user", eva.User.ULID, "SP")},
	}})

	reading := "?reading=" + url.QueryEscape(`{"size":10,"sort":{"column":"revenue","dir":"desc"}}`)
	for person, want := range map[*tests.Person]int{&ana: 2500, &eva: 500, &leo: 0} {
		as := client.WithToken(person.Token)
		got := readTable(t, as.Get(widgets+"/"+card+"/render"+reading))
		if got.Meta.Table.Rows == nil || *got.Meta.Table.Rows != want {
			t.Errorf("%s: %+v", person.User.Email, got.Meta.Table)
		}
		for _, row := range got.Data.Block.Rows {
			if want == 500 && row.State != "SP" {
				t.Errorf("%s reads %v", person.User.Email, row)
			}
		}
		contains(t, as.Get(widgets+"/"+card+"/summary"+reading+"&column=id").AssertOK().Body, fmt.Sprintf(`"rows":%d,"filled":%d`, want, want))
	}
}

func TestTheTotalOfAnAverageIsOfEveryPage(t *testing.T) {
	w := tell(t, nil)
	w.exec(tickets)
	definition := ticketModel()
	definition["metrics"] = append(definition["metrics"].([]any), map[string]any{"name": "ticket", "agg": "avg", "field": "total"})
	_, stored := modeled(t, w.client, w.ana, w.source, definition)
	body := ticketTables("", stored.ULID)["model"]
	spec := body["spec"].(map[string]any)
	spec["query"].(map[string]any)["metrics"] = []string{"revenue", "ticket"}
	spec["display"].(map[string]any)["style"] = map[string]any{"totals": []string{"revenue", "ticket"}}
	card := w.make(body)
	owner := w.client.WithToken(w.ana.Token)

	total := func(reading string) string {
		body := owner.Get(widgets + "/" + card + "/render?reading=" + url.QueryEscape(reading)).AssertOK().Body
		var got struct {
			Data struct {
				Block struct{ Sums, TotalRow map[string]float64 }
			}
		}
		if err := json.Unmarshal([]byte(body), &got, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%v %.2f", got.Data.Block.Sums, got.Data.Block.TotalRow["ticket"])
	}
	for reading, want := range map[string]string{
		`{}`:         "map[revenue:3.127477e+06] 1250.99",
		`{"page":3}`: "map[revenue:3.127477e+06] 1250.99",
		`{"where":[{"column":"id","op":"=","value":5}]}`:                                                    "map[] 2050.00", // its rows add up to it
		`{"where":[{"column":"revenue","op":">","value":2400}],"size":10}`:                                  "map[revenue:250053] 0.00",
		`{"where":[{"column":"state","op":"=","value":"SP"}],"size":600,"page":1}`:                          "map[] 1251.01",
		`{"where":[{"column":"state","op":"=","value":"SP"},{"column":"id","op":"<","value":11}],"size":1}`: "map[revenue:3647] 1823.50",
	} {
		if got := total(reading); got != want {
			t.Errorf("%s: got %s, want %s", reading, got, want)
		}
	}
}

// A calculation is about every row. So each page, order, condition and file of a table shows
// the numbers that the whole table has.
func TestATableWithCalculationsIsReadByPages(t *testing.T) {
	w := tell(t, map[string]string{"MD_SQLITE_ROOT": filepath.Dir(t.TempDir())})
	w.exec(`CREATE TABLE sales (day TEXT, total INTEGER);
		WITH RECURSIVE n(id) AS (SELECT 0 UNION ALL SELECT id + 1 FROM n WHERE id < 299)
		INSERT INTO sales SELECT date('2026-01-01', '+' || id || ' days'), id * 37 % 307 + 1 FROM n`)
	_, stored := modeled(t, w.client, w.ana, w.source, map[string]any{
		"primary": "s", "tables": []any{map[string]any{"alias": "s", "name": "sales"}},
		"fields": []any{
			map[string]any{"name": "day", "type": "date", "table": "s", "column": "day"},
			map[string]any{"name": "total", "type": "number", "table": "s", "column": "total"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "total"}},
	})
	made := func(change func(query map[string]any)) string {
		query := map[string]any{
			"dimensions": []any{map[string]any{"field": "day"}}, "metrics": []string{"revenue"},
			"orderBy": []any{map[string]any{"ref": "day", "dir": "asc"}},
			"calculations": []any{
				map[string]any{"name": "sofar", "metric": "revenue", "kind": "running_total"},
				map[string]any{"name": "change", "metric": "revenue", "kind": "change", "back": 1, "unit": "day"},
				map[string]any{"name": "place", "metric": "revenue", "kind": "rank"},
				map[string]any{"name": "part", "metric": "revenue", "kind": "share"},
			},
		}
		change(query)

		return w.make(map[string]any{"name": "Sales", "kind": "model", "datasetUlid": stored.ULID, "spec": map[string]any{
			"query": query, "display": map[string]any{"type": "table", "style": map[string]any{"totals": []string{"revenue", "sofar", "part"}}},
		}})
	}

	type sale struct {
		Day                         string
		Revenue, SoFar, Place, Part float64
		Change                      any // empty on the first day
	}
	type page struct {
		Data struct {
			Block struct {
				Rows           []sale
				Sums, TotalRow map[string]float64
			}
		}
		Meta struct {
			Table *struct {
				More bool
				Rows *int
			}
		}
	}
	first := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	whole := make([]sale, 300)
	sum := 0.0
	for i := range whole {
		whole[i] = sale{Day: first.AddDate(0, 0, i).Format(time.DateOnly), Revenue: float64(i*37%307 + 1), Change: ""}
		sum += whole[i].Revenue
		if whole[i].SoFar = sum; i > 0 {
			whole[i].Change = whole[i].Revenue - whole[i-1].Revenue
		}
	}
	for i := range whole {
		whole[i].Part, whole[i].Place = whole[i].Revenue/sum, 1
		for _, other := range whole {
			if other.Revenue > whole[i].Revenue {
				whole[i].Place++
			}
		}
	}
	by := func(compare func(a, b sale) int) []sale {
		return slices.SortedStableFunc(slices.Values(whole), compare)
	}
	byChange := by(func(a, b sale) int {
		x, isX := a.Change.(float64)
		y, isY := b.Change.(float64)
		if !isX || !isY { // nothing is the last one when the largest is the first
			return cmp.Compare(len(fmt.Sprint(b.Change)), 0) - cmp.Compare(len(fmt.Sprint(a.Change)), 0)
		}

		return cmp.Compare(y, x)
	})
	large := slices.DeleteFunc(slices.Clone(whole), func(s sale) bool { return s.SoFar <= 40000 })
	inMarch := slices.DeleteFunc(slices.Clone(whole), func(s sale) bool { return !strings.HasPrefix(s.Day, "2026-03") })

	owner := w.client.WithToken(w.ana.Token)
	read := func(card, action, reading string) (got page) {
		t.Helper()
		body := owner.Get(widgets + "/" + card + "/" + action + "reading=" + url.QueryEscape(reading)).AssertOK().Body
		if err := json.Unmarshal([]byte(body), &got, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}

		return got
	}
	same := func(what string, got, want []sale) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: %d rows and not %d", what, len(got), len(want))

			return
		}
		for i := range got {
			if math.Abs(got[i].Part-want[i].Part) > 1e-9 {
				t.Errorf("%s: row %d has %v and not %v", what, i, got[i], want[i])
			}
			got[i].Part = want[i].Part
			if got[i] != want[i] {
				t.Errorf("%s: row %d is %v and not %v", what, i, got[i], want[i])
			}
		}
	}
	card := made(func(map[string]any) {})
	for reading, want := range map[string]struct {
		rows []sale
		all  int
	}{
		`{"page":2}`: {whole[100:200], 300},
		`{"page":2,"size":40,"sort":{"column":"place","dir":"asc"}}`:                                                              {by(func(a, b sale) int { return cmp.Compare(a.Place, b.Place) })[40:80], 300},
		`{"page":6,"size":50,"sort":{"column":"change","dir":"desc"}}`:                                                            {byChange[250:], 300},
		`{"page":2,"size":10,"sort":{"column":"day","dir":"desc"}}`:                                                               {by(func(a, b sale) int { return cmp.Compare(b.Day, a.Day) })[10:20], 300},
		`{"size":5,"where":[{"column":"sofar","op":">","value":40000}]}`:                                                          {large[:5], len(large)},
		`{"page":2,"size":7,"where":[{"column":"day","op":"between","value":["2026-03-01","2026-03-31"]}]}`:                       {inMarch[7:14], 31},
		`{"where":[{"column":"day","op":">=","value":"2026-03-01"},{"column":"change","op":"is_null"}]}`:                          {nil, 0},
		`{"size":3,"where":[{"column":"day","op":"in","value":["2026-03-02","2026-03-01"]}],"sort":{"column":"day","dir":"asc"}}`: {inMarch[:2], 2},
		`{"where":[{"column":"place","op":"=","value":1}]}`:                                                                       {by(func(a, b sale) int { return cmp.Compare(a.Place, b.Place) })[:1], 1},
	} {
		got := read(card, "render?", reading)
		same(reading, got.Data.Block.Rows, want.rows)
		if m := got.Meta.Table; m == nil || m.Rows == nil || *m.Rows != want.all {
			t.Errorf("%s: %+v", reading, m)
		}
	}
	second := read(card, "render?", `{"page":2}`).Data.Block
	if second.Sums["revenue"] != sum || len(second.Sums) != 1 || second.TotalRow["part"] != 1 || second.TotalRow["sofar"] != 0 {
		t.Errorf("the totals are %v and %v", second.Sums, second.TotalRow)
	}
	// The share of the rows that are left is not all of it, and there is no way to say it.
	if total := read(card, "render?", `{"where":[{"column":"day","op":"<","value":"2026-03-01"}]}`).Data.Block.TotalRow; total["part"] != 0 {
		t.Errorf("a part of the rows has a share of %v", total)
	}
	contains(t, owner.Get(widgets+"/"+card+"/summary?reading={}&column=place").AssertOK().Body, `"rows":300,"filled":300,"distinct":300,"min":1,"max":300`)
	contains(t, owner.Get(widgets+"/"+card+"/summary?reading={}&column=change").AssertOK().Body, `"rows":300,"filled":299`)

	// The first rows of a question are the table, also when a calculation says which ones.
	top := made(func(query map[string]any) {
		query["orderBy"], query["limit"] = []any{map[string]any{"ref": "place", "dir": "asc"}}, 20
	})
	best := by(func(a, b sale) int { return cmp.Compare(a.Place, b.Place) })[:20]
	slices.SortFunc(best, func(a, b sale) int { return cmp.Compare(a.Day, b.Day) })
	got := read(top, "render?", `{"page":2,"size":8,"sort":{"column":"day","dir":"asc"}}`)
	same("the first 20", got.Data.Block.Rows, best[8:16])
	if *got.Meta.Table.Rows != 20 {
		t.Errorf("the first 20 are %d", *got.Meta.Table.Rows)
	}

	c := &clerk{told: w, card: card}
	reading := map[string]any{"page": 2, "size": 10, "sort": map[string]any{"column": "change", "dir": "desc"}}
	file := c.ask(w.ana, map[string]any{"format": "csv", "raw": true, "reading": reading})
	if file.Status != models.ExportReady || file.Rows != 300 || file.Total == nil || *file.Total != 300 || file.Truncated {
		t.Fatalf("got %+v", file)
	}
	lines, err := csvfile.NewReader(strings.NewReader(strings.TrimPrefix(owner.Get(files+"/"+file.ULID+"/file").AssertOK().Body, "\ufeff"))).ReadAll()
	if err != nil || len(lines) != 301 {
		t.Fatalf("the file has %d lines: %v", len(lines), err)
	}
	for i, line := range lines[1:] {
		if want := byChange[i]; line[0] != want.Day || line[2] != fmt.Sprint(int(want.SoFar)) || line[3] != fmt.Sprint(want.Change) || line[4] != fmt.Sprint(want.Place) {
			t.Errorf("line %d is %v and not %v", i, line, want)
		}
	}
	file = c.ask(w.ana, map[string]any{"format": "csv", "locale": "en", "reading": reading})
	contains(t, owner.Get(files+"/"+file.ULID+"/file").AssertOK().Body, `Total,"46,158",,,,100.0%`)
}

func TestATableThatCannotBeCalculatedWholeIsRefused(t *testing.T) {
	w := tell(t, map[string]string{"MD_PIVOT_CELLS": "2000"})
	w.exec(tickets)
	_, stored := modeled(t, w.client, w.ana, w.source, ticketModel())
	body := ticketTables("", stored.ULID)["model"]
	body["spec"].(map[string]any)["query"].(map[string]any)["calculations"] = []any{
		map[string]any{"name": "place", "metric": "revenue", "kind": "rank"},
	}
	card := w.make(body)
	refused(t, w.client.WithToken(w.ana.Token).Get(widgets+"/"+card+"/render?reading={}"), http.StatusUnprocessableEntity, "semantic.too_many_groups")
}
