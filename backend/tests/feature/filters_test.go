package feature_test

import (
	"encoding/json"
	"net/http"
	"net/url"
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

const cities = `CREATE TABLE sold (state TEXT, city TEXT, total REAL);
	INSERT INTO sold VALUES ('SP', 'Campinas', 1), ('SP', 'Santos', 2), ('SP', 'Santos', 3), ('RJ', 'Niterói', 4), ('RJ', 'Rio', 5)`

func soldModel() map[string]any {
	field := func(name, kind string) map[string]any {
		return map[string]any{"name": name, "type": kind, "table": "s", "column": name}
	}

	return map[string]any{
		"primary": "s", "tables": []any{map[string]any{"alias": "s", "name": "sold"}},
		"fields":  []any{field("state", "string"), field("city", "string"), field("total", "number")},
		"metrics": []any{map[string]any{"name": "visits", "agg": "count", "field": "*"}},
	}
}

// chained is a published dashboard whose cities depend on the state.
type chained struct {
	t      *testing.T
	client *laraveltest.Client
	ana    tests.Person
	source models.DataSource
	model  models.Dataset
	board  string
	card   string
}

func chain(t *testing.T, change func(*models.DataSource)) *chained {
	t.Helper()
	c := &chained{t: t, client: tests.New(t, nil)}
	c.ana = tests.Join(t, c.client, "ana@example.com", models.Owner, nil)
	c.source = connect(t, c.client, c.ana, change)
	(&told{t: t, client: c.client, source: c.source}).exec(cities)
	_, c.model = modeled(t, c.client, c.ana, c.source, soldModel())
	owner := c.client.WithToken(c.ana.Token)
	c.card = ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Sales", "kind": "model", "datasetUlid": c.model.ULID, "spec": grouped("bar", map[string]any{"field": "city"}),
	}).AssertStatus(http.StatusCreated).Body)
	address := arranged(t, c.client, c.ana, "Cities")
	c.board = strings.TrimPrefix(address, dashboards+"/")
	c.save(c.filters())
	owner.PostJSON(address+"/publish", nil).AssertOK()

	return c
}

func (c *chained) filters() []any {
	from := func(field string, by map[string]string) map[string]any {
		return map[string]any{"dataset": c.model.ULID, "field": field, "limit": 3, "by": by}
	}

	return []any{
		map[string]any{"key": "uf", "label": "State", "type": "select", "optionsSource": from("state", nil)},
		map[string]any{"key": "city", "label": "City", "type": "select", "optionsSource": from("city", map[string]string{"uf": "state"})},
	}
}

func (c *chained) save(filters []any) {
	c.t.Helper()
	layout := showing(c.card)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{
		"uf": map[string]string{"target": "field", "field": "state"}, "city": map[string]string{"target": "field", "field": "city"},
	}
	c.client.WithToken(c.ana.Token).PatchJSON(dashboards+"/"+c.board, map[string]any{"layout": layout, "filters": filters}).AssertOK()
}

func (c *chained) of(filter string, sent ...string) string {
	return dashboards + "/" + c.board + choices(filter, sent...)
}

func choices(filter string, sent ...string) string {
	query := url.Values{}
	for i := 0; i < len(sent); i += 2 {
		query.Set(sent[i], sent[i+1])
	}

	return "/filters/" + filter + "/options?" + query.Encode()
}

func TestTheOptionsOfAFilterDependOnTheOthers(t *testing.T) {
	c := chain(t, nil)
	eva := tests.Join(t, c.client, "eva@example.com", models.Viewer, &c.ana.Organization)
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	viewer := c.client.WithToken(eva.Token)
	for asked, want := range map[string]string{
		c.of("uf"): `{"values":["RJ","SP"]},"meta":{"truncated":false}`,
		// No more than the author chose.
		c.of("city"):                                              `{"values":["Campinas","Niterói","Rio"]},"meta":{"truncated":true}`,
		c.of("city", "filters", `{"uf":"SP"}`):                    `{"values":["Campinas","Santos"]},"meta":{"truncated":false}`,
		c.of("city", "filters", `{"uf":""}`):                      `"truncated":true`,
		c.of("uf", "filters", `{"city":"Santos"}`):                `{"values":["RJ","SP"]}`,
		c.of("city", "search", "ant"):                             `{"values":["Santos"]}`,
		c.of("city", "only", `["Santos","Rio"]`):                  `{"values":["Rio","Santos"]}`,
		c.of("city", "filters", `{"uf":"SP"}`, "only", `["Rio"]`): `{"values":[]}`,
	} {
		contains(t, viewer.Get(asked).AssertOK().Body, want)
	}

	refused(t, viewer.Get(c.of("other")), http.StatusNotFound, "resource.not_found")
	refused(t, viewer.Get(c.of("city", "only", `{"a":1}`)), http.StatusUnprocessableEntity, "params.invalid")
	refused(t, viewer.Get(c.of("city", "filters", `[1]`)), http.StatusUnprocessableEntity, "params.invalid")
	refused(t, c.client.WithToken(bia.Token).Get(c.of("city")), http.StatusNotFound, "resource.not_found")
	refused(t, c.client.Get(c.of("city")), http.StatusUnauthorized, "auth.unauthenticated")

	// Readers have the options of what is published.
	c.save([]any{map[string]any{"key": "uf", "label": "State", "type": "select", "options": []string{"SP"}}})
	contains(t, viewer.Get(c.of("city")).AssertOK().Body, "Campinas")
	refused(t, c.client.WithToken(c.ana.Token).Get(c.of("city", "mode", "draft")), http.StatusNotFound, "resource.not_found")
}

func TestTheOptionsOfAFilterAreOfTheRowsOfWhoAsks(t *testing.T) {
	c := chain(t, func(s *models.DataSource) { s.RowSecurityEnabled = true })
	eva := tests.Join(t, c.client, "eva@example.com", models.Viewer, &c.ana.Organization)
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	fingerprint, err := rowaccess.Fingerprint(&c.source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(c.client.Context(), &c.source, db.Values{"row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	policy{t, c.client.WithToken(c.ana.Token), "/api/v1/datasources/" + c.source.ULID + "/row-policy"}.save([]map[string]any{{
		"name": "sold", "mode": "filter", "column": "state", "grants": []map[string]any{to("user", eva.User.ULID, "SP")},
	}})

	contains(t, c.client.WithToken(eva.Token).Get(c.of("uf")).AssertOK().Body, `{"values":["SP"]}`)
	contains(t, c.client.WithToken(eva.Token).Get(c.of("city", "filters", `{"uf":"RJ"}`)).AssertOK().Body, `{"values":[]}`)
	contains(t, c.client.WithToken(leo.Token).Get(c.of("city")).AssertOK().Body, `{"values":[]}`)
}

func TestAVisitorSeesOnlyTheOptionsThatTheCredentialLeaves(t *testing.T) {
	c := chain(t, nil)
	owner := c.client.WithToken(c.ana.Token)
	ask := func(terms map[string]any, filter string, sent ...string) (status int, body string) {
		t.Helper()
		token, _ := issued(t, c.client, c.ana, c.board, terms)
		answer := c.client.WithToken(token).Get(embed + "/dashboards/" + c.board + choices(filter, sent...))
		page := c.client.WithToken(token).Get(embed + "/dashboards/" + c.board).AssertOK().Body
		if offered := strings.Contains(page, `"choices":{"by":`+map[string]string{"uf": `[]`, "city": `["uf"]`}[filter]); offered != (answer.Status == http.StatusOK) {
			t.Errorf("%v: the page offers the options: %v, and asking for them answers %d", terms, offered, answer.Status)
		}
		if strings.Contains(page, c.model.ULID) || strings.Contains(page, "optionsSource") {
			t.Error("the page tells where the options are read")
		}

		return answer.Status, answer.Body
	}

	if _, body := ask(map[string]any{"allow": []string{"uf", "city"}}, "city", "filters", `{"uf":"RJ"}`); !strings.Contains(body, `["Niterói","Rio"]`) {
		t.Errorf("got %s", body)
	}
	// The lock holds the options too, whatever is sent.
	if _, body := ask(map[string]any{"params": map[string]string{"uf": "SP"}, "allow": []string{"city"}}, "city", "filters", `{"uf":"RJ"}`); !strings.Contains(body, `["Campinas","Santos"]`) {
		t.Errorf("got %s", body)
	}
	for name, terms := range map[string]map[string]any{
		"the filter is not allowed": {"allow": []string{"uf"}},
		"the filter is locked":      {"params": map[string]string{"city": "Santos"}, "allow": []string{"city"}},
	} {
		if status, body := ask(terms, "city"); status != http.StatusNotFound {
			t.Errorf("%s: got %d %s", name, status, body)
		}
	}
	// Nothing says which states a city has, so the names of all would be told.
	if status, body := ask(map[string]any{"params": map[string]string{"city": "Santos"}, "allow": []string{"uf"}}, "uf"); status != http.StatusNotFound {
		t.Errorf("an unrelated lock: got %d %s", status, body)
	}

	filters := c.filters()
	filters[0].(map[string]any)["default"] = "SP"
	c.save(filters)
	owner.PostJSON(dashboards+"/"+c.board+"/publish", nil).AssertOK()
	if _, body := ask(map[string]any{"allow": []string{"city"}}, "city", "filters", `{"uf":"RJ"}`); !strings.Contains(body, `["Campinas","Santos"]`) {
		t.Errorf("a default that nobody may change: got %s", body)
	}

	created := owner.PostJSON(dashboards+"/"+c.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	token := strings.Split(created, `"`)[5]
	contains(t, c.client.Get(public+token+choices("city", "filters", `{"uf":"RJ"}`)).AssertOK().Body, `["Niterói","Rio"]`)
	refused(t, c.client.Get(public+"nothing"+choices("city")), http.StatusNotFound, "resource.not_found")
}

func TestAVisitorSeesNoOptionOfRowsThatNoCardReads(t *testing.T) {
	c := chain(t, nil)
	owner := c.client.WithToken(c.ana.Token)
	var token string
	// show publishes one card for each question.
	show := func(bound string, questions ...map[string]any) {
		t.Helper()
		var items []any
		for i, question := range questions {
			spec := map[string]any{"query": map[string]any{"dimensions": []string{"city"}, "metrics": []string{"visits"}, "filters": question["filters"]}, "display": map[string]any{"type": "bar"}}
			if question["params"] != nil {
				spec["params"] = question["params"]
			}
			card := ulidOf(t, owner.PostJSON(widgets, map[string]any{"name": "Sales", "kind": "model", "datasetUlid": c.model.ULID, "spec": spec}).AssertStatus(http.StatusCreated).Body)
			bindings := map[string]any{"city": map[string]string{"target": "field", "field": "city"}}
			if bound != "" {
				bindings["uf"] = map[string]string{"target": "param", "param": bound}
			}
			items = append(items, map[string]any{"widget": card, "x": 0, "y": 4 * i, "w": 6, "h": 4, "bindings": bindings})
		}
		owner.PatchJSON(dashboards+"/"+c.board, map[string]any{"layout": map[string]any{"tabs": []any{}, "items": items}, "filters": c.filters()}).AssertOK()
		owner.PostJSON(dashboards+"/"+c.board+"/publish", nil).AssertOK()
		if token == "" {
			token = strings.Split(owner.PostJSON(dashboards+"/"+c.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body, `"`)[5]
		}
	}
	of := func(values ...any) map[string]any {
		var filters []any
		for i := 0; i < len(values); i += 2 {
			filters = append(filters, map[string]any{"field": values[i], "op": "=", "value": values[i+1]})
		}

		return map[string]any{"filters": filters}
	}
	waits := func(fallback any) map[string]any {
		return map[string]any{
			"filters": []any{map[string]any{"field": "state", "op": "=", "param": "where"}},
			"params":  []any{map[string]any{"name": "where", "type": "string", "default": fallback}},
		}
	}

	for _, test := range []struct {
		name  string
		bound string
		cards []map[string]any
		sent  []string
		want  string
	}{
		{name: "a card of one state", cards: []map[string]any{of("state", "SP")}, want: `["Campinas","Santos"]`},
		{name: "and the state that is sent", cards: []map[string]any{of("state", "SP")}, sent: []string{"filters", `{"uf":"RJ"}`}, want: `[]`},
		{name: "and what is typed", cards: []map[string]any{of("state", "SP")}, sent: []string{"search", "i"}, want: `["Campinas"]`},
		{name: "asking for one", cards: []map[string]any{of("state", "SP")}, sent: []string{"only", `["Rio","Santos"]`}, want: `["Santos"]`},
		{name: "what one card or the other reads", cards: []map[string]any{of("state", "SP", "city", "Santos"), of("city", "Rio")}, want: `["Rio","Santos"]`},
		{name: "one or the other, and what is typed", cards: []map[string]any{of("state", "SP", "city", "Santos"), of("city", "Rio")}, sent: []string{"search", "R"}, want: `["Rio"]`},
		{name: "a card of everything", cards: []map[string]any{of("state", "SP"), of()}, sent: []string{"filters", `{"uf":"RJ"}`}, want: `["Niterói","Rio"]`},
		{name: "a parameter that nobody may change", cards: []map[string]any{waits("SP")}, want: `["Campinas","Santos"]`},
		{name: "one that a filter changes", bound: "where", cards: []map[string]any{waits("SP")}, sent: []string{"filters", `{"uf":"RJ"}`}, want: `["Niterói","Rio"]`},
	} {
		show(test.bound, test.cards...)
		contains(t, c.client.Get(public+token+choices("city", test.sent...)).AssertOK().Body, `{"values":`+test.want+`}`)
		if t.Failed() {
			t.Fatal(test.name)
		}
	}

	// A filter that no card has anything to do with.
	owner.PatchJSON(dashboards+"/"+c.board, map[string]any{"layout": map[string]any{"tabs": []any{}, "items": []any{}}}).AssertOK()
	owner.PostJSON(dashboards+"/"+c.board+"/publish", nil).AssertOK()
	contains(t, c.client.Get(public+token+choices("city")).AssertOK().Body, `{"values":[]}`)

	// Whoever may read the model has all of them, to choose what the dashboard is about.
	show("", of("state", "SP"))
	contains(t, owner.Get(c.of("city", "filters", `{"uf":"RJ"}`)).AssertOK().Body, `["Niterói","Rio"]`)
	embedded, _ := issued(t, c.client, c.ana, c.board, map[string]any{"allow": []string{"uf", "city"}})
	contains(t, c.client.WithToken(embedded).Get(embed+"/dashboards/"+c.board+choices("city")).AssertOK().Body, `{"values":["Campinas","Santos"]}`)
}

func TestAReaderFindsTheFiltersTheyLeft(t *testing.T) {
	c := chain(t, nil)
	eva := tests.Join(t, c.client, "eva@example.com", models.Viewer, &c.ana.Organization)
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	reader, address := c.client.WithToken(eva.Token), dashboards+"/"+c.board
	left := func(as tests.Person, query string) any {
		return data[map[string]any](t, c.client.WithToken(as.Token).Get(address+query))["chosenFilters"]
	}

	reader.PutJSON(address+"/chosen-filters", map[string]any{"filters": map[string]any{"uf": "RJ"}}).AssertNoContent()
	reader.PutJSON(address+"/chosen-filters", map[string]any{"filters": map[string]any{"uf": "SP", "gone": "x"}}).AssertNoContent()
	if got, _ := left(eva, "").(map[string]any); len(got) != 1 || got["uf"] != "SP" {
		t.Errorf("got %v, want the last state", got)
	}
	if got := left(c.ana, ""); got != nil {
		t.Errorf("another person got %v", got)
	}
	c.client.WithToken(c.ana.Token).PutJSON(address+"/chosen-filters", map[string]any{"filters": map[string]any{"uf": "RJ"}}).AssertNoContent()
	// She reads the published one whatever she asks for.
	if got, _ := left(eva, "?mode=draft").(map[string]any); got["uf"] != "SP" {
		t.Errorf("a reader who asks for the draft got %v", got)
	}
	if got := left(c.ana, "?mode=draft"); got != nil {
		t.Errorf("who edits got %v", got)
	}
	token, _ := issued(t, c.client, c.ana, c.board, map[string]any{"allow": []string{"uf"}})
	if page := c.client.WithToken(token).Get(embed + "/dashboards/" + c.board).AssertOK().Body; strings.Contains(page, "chosenFilters") {
		t.Errorf("a visitor got the filters of a person: %s", page)
	}

	for _, wrong := range []any{map[string]any{"uf": map[string]any{"a": 1}}, map[string]any{"uf": strings.Repeat("x", 20_000)}, map[string]any{"a b": "x"}} {
		refused(t, reader.PutJSON(address+"/chosen-filters", map[string]any{"filters": wrong}), http.StatusUnprocessableEntity, "params.invalid")
	}
	stranger := c.client.WithToken(bia.Token)
	refused(t, stranger.PutJSON(address+"/chosen-filters", map[string]any{"filters": map[string]any{"uf": "SP"}}), http.StatusNotFound, "resource.not_found")
	refused(t, stranger.Delete(address+"/chosen-filters"), http.StatusNotFound, "resource.not_found")

	reader.Delete(address + "/chosen-filters").AssertNoContent()
	if got := left(eva, ""); got != nil {
		t.Errorf("got %v after going back to the ones of the author", got)
	}
	if got, _ := left(c.ana, "").(map[string]any); got["uf"] != "RJ" {
		t.Errorf("somebody else lost theirs: %v", got)
	}
}

func TestALinkSaysNothingAboutADashboardThatTheReaderCannotOpen(t *testing.T) {
	c := chain(t, nil)
	owner := c.client.WithToken(c.ana.Token)
	eva := tests.Join(t, c.client, "eva@example.com", models.Viewer, &c.ana.Organization)
	leo := tests.Join(t, c.client, "leo@example.com", models.Editor, &c.ana.Organization)
	open := strings.TrimPrefix(arranged(t, c.client, c.ana, "Open"), dashboards+"/")
	secret := strings.TrimPrefix(arranged(t, c.client, c.ana, "Secret"), dashboards+"/")
	owner.Delete(dashboards + "/" + secret).AssertNoContent()
	hidden := strings.TrimPrefix(arranged(t, c.client, c.ana, "Hidden"), dashboards+"/")
	closet, shared := filed(t, c.client, c.ana, "Closet"), filed(t, c.client, c.ana, "Shared")
	owner.PatchJSON(dashboards+"/"+hidden, map[string]any{"collectionUlid": closet}).AssertOK()
	owner.PutJSON("/api/v1/collections/"+closet+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.PatchJSON(dashboards+"/"+c.board, map[string]any{"collectionUlid": shared}).AssertOK()
	share := func(level string) {
		t.Helper()
		owner.PutJSON("/api/v1/collections/"+shared+"/access", map[string]any{
			"restricted": true, "userIds": []string{eva.User.ULID, leo.User.ULID},
			"userPermissions": map[string]string{eva.User.ULID: "view", leo.User.ULID: level},
		}).AssertOK()
	}
	share("view")
	link := func(id string, to map[string]any) map[string]any {
		item := map[string]any{"kind": "text", "variant": "link", "id": id, "text": "about " + id, "title": "Go to " + id, "x": 0, "y": 0, "w": 3, "h": 2}
		for name, value := range to {
			item[name] = value
		}

		return item
	}
	save := func(items ...any) *webtest.Response {
		return owner.PatchJSON(dashboards+"/"+c.board, map[string]any{"layout": map[string]any{"tabs": []any{}, "items": items}})
	}
	for _, wrong := range []map[string]any{
		{}, {"url": "http://example.com"}, {"url": "javascript:alert(1)"}, {"url": "https://ana:secret@example.com"}, {"url": "https://"},
		{"dashboard": "x"}, {"dashboard": open, "url": "https://example.com"}, {"url": "https://example.com", "title": " "},
	} {
		refused(t, save(link("wrong", wrong)), http.StatusUnprocessableEntity, "validation.failed")
	}
	save(link("first", map[string]any{"dashboard": open}), link("second", map[string]any{"dashboard": secret}),
		link("third", map[string]any{"url": "https://example.com/help"}), link("fourth", map[string]any{"dashboard": hidden})).AssertOK()
	contains(t, owner.Get(dashboards+"/"+c.board+"?mode=draft").AssertOK().Body, "Go to second")
	owner.PostJSON(dashboards+"/"+c.board+"/publish", nil).AssertOK()

	closed := func(as tests.Person, name, page string) {
		t.Helper()
		contains(t, page, `"title":"Go to first"`)
		contains(t, page, `"closed":true`)
		for _, told := range []string{secret, hidden, "Go to second", "about second", "Go to fourth", "about fourth"} {
			if strings.Contains(page, told) {
				t.Errorf("%q tells %s about %s: %s", name, as.User.Email, told, page)
			}
		}
	}
	// Leo edits dashboards, but this one he only sees.
	for _, reader := range []tests.Person{eva, leo} {
		for _, address := range []string{"", "?mode=draft", "/versions/2"} {
			closed(reader, address, c.client.WithToken(reader.Token).Get(dashboards+"/"+c.board+address).AssertOK().Body)
		}
		// Only an admin makes a token, and what it reads depends on the role of now.
		become := func(role models.Role) {
			if err := model.Update(c.client.Context(), &reader.Membership, db.Values{"role": role}); err != nil {
				t.Fatal(err)
			}
		}
		role := reader.Membership.Role
		become(models.Admin)
		agent := connected(t, c.client, reader)
		become(role)
		answer, err := json.Marshal(agent.must("get_dashboard", map[string]any{"dashboardUlid": c.board}))
		if err != nil {
			t.Fatal(err)
		}
		closed(reader, "get_dashboard", string(answer))
	}
	exported := c.client.WithToken(leo.Token).Get(packages + "export?dashboard=" + c.board)
	refused(t, exported, http.StatusNotFound, "resource.not_found")
	if strings.Contains(exported.Body, hidden) || strings.Contains(exported.Body, "fourth") {
		t.Errorf("the file of the dashboard tells about another: %s", exported.Body)
	}

	// Once he may edit it, he has to get what he will save.
	share("edit")
	editor := c.client.WithToken(leo.Token)
	contains(t, editor.Get(dashboards+"/"+c.board+"?mode=draft").AssertOK().Body, "Go to fourth")
	closed(leo, "the published one", editor.Get(dashboards+"/"+c.board).AssertOK().Body)

	token, _ := issued(t, c.client, c.ana, c.board, nil)
	page := c.client.WithToken(token).Get(embed + "/dashboards/" + c.board).AssertOK().Body
	contains(t, page, `"url":"https://example.com/help"`)
	if strings.Contains(page, open) || strings.Contains(page, "second") {
		t.Errorf("a visitor got a link that they cannot open: %s", page)
	}
}

func TestAPeriodChangesTheChartsThatHaveOne(t *testing.T) {
	w := tell(t, nil)
	w.exec(spending)
	_, stored := modeled(t, w.client, w.ana, w.source, visitModel())
	owner := w.client.WithToken(w.ana.Token)
	make := func(name string, body map[string]any) string {
		body["name"] = name

		return ulidOf(t, owner.PostJSON(widgets, body).AssertStatus(http.StatusCreated).Body)
	}
	byMonth := make("By month", map[string]any{"kind": "model", "datasetUlid": stored.ULID, "spec": grouped("line", map[string]any{"field": "at", "bucket": "month"})})
	byState := make("By state", map[string]any{"kind": "model", "datasetUlid": stored.ULID, "spec": grouped("bar", map[string]any{"field": "state"})})
	inSQL := make("In SQL", map[string]any{"kind": "sql", "dataSourceUlid": w.source.ULID, "spec": map[string]any{
		"sql":     "SELECT :period AS period, count(*) AS n FROM visits",
		"params":  []any{map[string]any{"name": "period", "type": "string", "default": "month"}},
		"display": map[string]any{"type": "table"},
	}})
	address := arranged(t, w.client, w.ana, "Periods", byMonth, byState, inSQL)
	filter := map[string]any{"key": "period", "label": "Period", "type": "period", "options": []string{"day", "month", "year", "hour"}}
	owner.PatchJSON(address, map[string]any{"filters": []any{filter}}).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(address, dashboards+"/")
	draw := func(widget, period string) string {
		return owner.Get(widgets + "/" + widget + "/render?dash=" + board + "&filters=" + url.QueryEscape(`{"period":"`+period+`"}`)).AssertOK().Body
	}

	contains(t, draw(byMonth, ""), `"xLabels":["2026-01-01","2026-02-01","2026-03-01","2026-12-01"]`)
	contains(t, draw(byMonth, "year"), `"xLabels":["2026-01-01"]`)
	contains(t, draw(byMonth, "day"), `"2026-03-07","2026-03-08"`)
	before, _, _ := strings.Cut(draw(byState, ""), `"meta"`)
	after, _, _ := strings.Cut(draw(byState, "year"), `"meta"`)
	if before != after {
		t.Errorf("a chart without a date changed: %s", after)
	}
	contains(t, draw(inSQL, ""), `"period":"month"`)
	contains(t, draw(inSQL, "year"), `"period":"year"`)
	for _, wrong := range []string{"hour", "week", "month') --"} {
		refused(t, owner.Get(widgets+"/"+byMonth+"/render?dash="+board+"&filters="+url.QueryEscape(`{"period":"`+wrong+`"}`)), http.StatusUnprocessableEntity, "params.invalid")
	}

	// A lock holds it, and the default is what everybody sees first.
	token, _ := issued(t, w.client, w.ana, board, map[string]any{"params": map[string]string{"period": "year"}, "allow": []string{"period"}})
	contains(t, w.client.WithToken(token).Get(embed+"/widgets/"+byMonth+"/render"+bySending("period", "day")).AssertOK().Body, `"xLabels":["2026-01-01"]`)
	filter["default"] = "year"
	owner.PatchJSON(address, map[string]any{"filters": []any{filter}}).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()
	contains(t, owner.Get(widgets+"/"+byMonth+"/render?dash="+board).AssertOK().Body, `"xLabels":["2026-01-01"]`)
}

func TestAReportLeavesOutTheCardsThatGoAwayWhenEmpty(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	w.exec("CREATE TABLE late (day TEXT, amount REAL)")
	late := ulidOf(t, owner.PostJSON(widgets, map[string]any{"name": "Late orders", "kind": "sql", "dataSourceUlid": w.source.ULID, "spec": map[string]any{
		"sql": "SELECT day, amount FROM late", "display": map[string]any{"type": "table"},
	}}).AssertStatus(http.StatusCreated).Body)
	show := func(hide bool, cards ...string) {
		t.Helper()
		layout := showing(cards...)
		for _, item := range layout["items"].([]any) {
			item.(map[string]any)["style"] = map[string]any{"hideEmpty": hide}
		}
		owner.PatchJSON(w.board, map[string]any{"layout": layout}).AssertOK()
		owner.PostJSON(w.board+"/publish", nil).AssertOK()
	}
	last := func() string {
		emails := w.sent.Emails()

		return emails[len(emails)-1].HTML
	}

	show(true, w.widget, late)
	subscription := w.subscription(nil)
	w.client.TravelTo(time.Date(2027, 1, 13, 11, 5, 0, 0, time.UTC))
	w.run()
	w.expect(1, 1)
	if body := last(); strings.Contains(body, "Late orders") || !strings.Contains(body, "Revenue") {
		t.Errorf("the empty card is in the report: %s", body)
	}

	show(true, late)
	w.client.TravelTo(time.Date(2027, 1, 14, 11, 5, 0, 0, time.UTC))
	w.run()
	w.run()
	w.expect(1, 1)
	w.shows(subscription, `"status":"skipped"`, `"reason":"empty"`)

	show(false, late)
	w.client.TravelTo(time.Date(2027, 1, 15, 11, 5, 0, 0, time.UTC))
	w.run()
	w.expect(2, 2)
	contains(t, last(), "Late orders")
}
