package feature_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tests"
)

// TestTheOthersOfACard is about the widgets that are not cards: one is drawn in the chart of
// another, and one is a number over a picture. Each keeps its own permission.
func TestTheOthersOfACard(t *testing.T) {
	c := chain(t, nil)
	owner := c.client.WithToken(c.ana.Token)
	leo := tests.Join(t, c.client, "leo@example.com", models.Viewer, &c.ana.Organization)
	bia := tests.Join(t, c.client, "bia@example.com", models.Owner, nil)
	private := connect(t, c.client, c.ana, func(source *models.DataSource) { source.Name = "Costs" })
	(&told{t: t, client: c.client, source: private}).exec(cities)
	_, costs := modeled(t, c.client, c.ana, private, soldModel())
	made := func(name, dataset string) string {
		t.Helper()

		return ulidOf(t, owner.PostJSON(widgets, map[string]any{
			"name": name, "kind": "model", "datasetUlid": dataset, "spec": grouped("bar", map[string]any{"field": "city"}),
		}).AssertStatus(http.StatusCreated).Body)
	}
	other, spot, elsewhere := made("Cost", costs.ULID), made("Total", c.model.ULID), made("Of another dashboard", c.model.ULID)
	picture := stored(t, owner.Upload(current+"/pictures", nil, asFile("a.png", photo(t, 1))))
	byState := map[string]any{"uf": map[string]string{"target": "field", "field": "state"}}
	layout := showing(c.card)
	card := layout["items"].([]any)[0].(map[string]any)
	card["bindings"], card["with"] = byState, []any{map[string]any{"widget": other, "bindings": byState}}
	layout["items"] = []any{card, map[string]any{
		"kind": "text", "id": "p1", "variant": "image", "picture": picture, "x": 0, "y": 4, "w": 6, "h": 4,
		"spots": []any{map[string]any{"widget": spot, "x": 10, "y": 20, "bindings": byState}},
	}}
	layout["scenarios"] = []any{map[string]any{"id": "s1", "name": "Only São Paulo", "values": map[string]string{"uf": "SP"}}}
	address := dashboards + "/" + c.board
	contains(t, owner.PatchJSON(address, map[string]any{"layout": layout}).AssertOK().Body, `"spots":[{"widget":"`+spot+`"`)
	owner.PostJSON(address+"/publish", nil).AssertOK()

	link := linked(t, owner.PostJSON(address+"/public-link", nil)).Token
	single := linked(t, owner.PostJSON(address+"/public-link", map[string]any{"widget": c.card})).Token
	token, _ := issued(t, c.client, c.ana, c.board, map[string]any{"params": map[string]string{"uf": "SP"}})
	const sent = "/render?filters="
	rio := url.QueryEscape(`{"uf":"RJ"}`)
	for name, there := range map[string]struct {
		client   *laraveltest.Client
		page, at string
		gone     int
	}{
		"a link":  {c.client.WithToken(""), public + link, public + link + "/widgets/", http.StatusNotFound},
		"a token": {c.client.WithToken(token), embed + "/dashboards/" + c.board, embed + "/widgets/", http.StatusForbidden},
	} {
		page := there.client.Get(there.page).AssertOK().Body
		if isTold := strings.Contains(page, "Only São Paulo"); isTold != (name == "a link") {
			t.Errorf("%s: it tells of a scenario: %v", name, isTold)
		}
		for _, ulid := range []string{c.card, other, spot} {
			contains(t, page, ulid)
			body := there.client.Get(there.at + ulid + sent + rio).AssertOK().Body
			if isLocked := strings.Contains(body, "Santos"); isLocked != (name == "a token") || strings.Contains(body, "Niterói") == isLocked {
				t.Errorf("%s: the filter does not hold %s: %s", name, ulid, body)
			}
		}
		there.client.Get(there.at + elsewhere + "/render").AssertStatus(there.gone)
	}
	c.client.WithToken("").Get(public + single + "/widgets/" + other + "/render").AssertOK()
	c.client.WithToken("").Get(public + single + "/widgets/" + spot + "/render").AssertNotFound()
	c.client.WithToken(bia.Token).Get(rendered(other, address)).AssertNotFound()

	// Who may not read one of them still has the others.
	reader := c.client.WithToken(leo.Token)
	owner.PutJSON("/api/v1/datasources/"+private.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	reader.Get(rendered(c.card, address)).AssertOK()
	reader.Get(rendered(spot, address)).AssertOK()
	refused(t, reader.Get(rendered(other, address)), http.StatusForbidden, "auth.forbidden")
	refused(t, reader.PatchJSON(address, map[string]any{"layout": layout}), http.StatusForbidden, "auth.forbidden")
}

func TestADashboardOnlyShowsThePagesOfAllowedSites(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_ALLOWED_SITES": "weather.example"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	address := arranged(t, client, ana, "Outside")
	with := func(page string) map[string]any {
		return map[string]any{"layout": map[string]any{"tabs": []any{}, "items": []any{
			map[string]any{"kind": "text", "id": "p1", "variant": "page", "title": "Weather", "url": page, "x": 0, "y": 0, "w": 6, "h": 4},
		}}}
	}
	other := owner.PatchJSON(address, with("https://evil.example/"))
	refused(t, other, http.StatusUnprocessableEntity, "validation.failed")
	contains(t, other.Body, `"reason":"site"`)
	owner.PatchJSON(address, with("https://weather.example/now")).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()
	link := linked(t, owner.PostJSON(address+"/public-link", nil)).Token
	contains(t, client.Get(public+link).AssertOK().Body, `"url":"https://weather.example/now"`)
}

// TestWhatIsTogetherGoesTogether is about packages and files, which know the widgets by other names.
func TestWhatIsTogetherGoesTogether(t *testing.T) {
	s := agency(t)
	owner := s.client.WithToken(s.agency.Token)
	other := ulidOf(t, owner.PostJSON(widgets, map[string]any{"name": "Other", "kind": "model", "datasetUlid": s.model, "spec": bars("line")}).AssertStatus(http.StatusCreated).Body)
	layout := showing(s.chart)
	layout["items"].([]any)[0].(map[string]any)["with"] = []any{map[string]any{"widget": other}}
	layout["width"], layout["filterBar"], layout["manualFilters"] = "fixed", "side", true
	layout["scenarios"] = []any{map[string]any{"id": "s1", "name": "Only the north", "values": map[string]string{"region": "north"}}}
	owner.PatchJSON(s.main, map[string]any{"layout": layout}).AssertOK()

	made := s.install(s.export())
	theirs := s.client.WithToken(s.customer.Token)
	board := theirs.Get(dashboards + "/" + made.Data.Dashboards[0].ULID).AssertOK().Body
	for _, want := range []string{`"with":[{"widget":"`, `"filterBar":"side"`, `"scenarios":[{"id":"s1"`} {
		contains(t, board, want)
	}
	lacks(t, board, other)

	files := asFiles(t, s.client, s.agency)
	contains(t, files["dashboards/sales.yaml"], "- widget: other")
	if plan := planFiles(t, s.client, s.agency, map[string]any{"files": files}); !plan.CanApply || plan.Counts["unchanged"] != len(plan.Entries) {
		t.Errorf("got %+v", plan)
	}
	files["dashboards/sales.yaml"] = strings.Replace(files["dashboards/sales.yaml"], "- widget: other", "- widget: nowhere", 1)
	if plan := planFiles(t, s.client, s.agency, map[string]any{"files": files}); plan.CanApply {
		t.Error("a card with another that is nowhere is applied")
	}
}
