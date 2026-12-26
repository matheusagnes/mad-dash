package feature_test

import (
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/models"
	"app/tenant"
	"app/tests"
)

func sheetOf(id string) map[string]any {
	return map[string]any{
		"kind": "text", "id": id, "variant": "sheet", "title": "Goals", "x": 0, "y": 20, "w": 6, "h": 4,
		"sheet": map[string]any{
			"columns": []any{map[string]any{"label": "Branch"}, map[string]any{"label": "Goal", "format": map[string]any{"kind": "currency", "currency": "BRL"}}},
			"rows":    []any{[]any{"South", 10}, []any{"North", "=B1*2"}, []any{"Total", "=SUM(B1:B2)"}},
		},
	}
}

func TestEverybodySeesTheResultsOfASheetAndOnlyItsEditorsTheFormulas(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	board, card, _ := twoCards(t, client, ana)
	address := dashboards + "/" + board
	layout := showing(card)
	layout["items"] = append(layout["items"].([]any), sheetOf("s1"))
	const results, formula = `{"A":"Total","B":30}`, "=SUM(B1:B2)"
	written := owner.PatchJSON(address, map[string]any{"layout": layout}).AssertOK().Body
	contains(t, written, results)
	contains(t, written, formula)
	stored, err := tenant.Unscoped[models.Dashboard]("a test").WhereEq("ulid", board).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	contains(t, stored.Layout, formula)
	lacks(t, stored.Layout, `"block"`)

	owner.PostJSON(address+"/publish", nil).AssertOK()
	link := linked(t, owner.PostJSON(address+"/public-link", nil)).Token
	token, _ := issued(t, client, ana, board, nil)
	for name, there := range map[string]struct {
		client *laraveltest.Client
		at     string
	}{
		"a reader": {client.WithToken(leo.Token), address}, "a link": {client, public + link}, "a token": {client.WithToken(token), embed + "/dashboards/" + board},
	} {
		body := there.client.Get(there.at).AssertOK().Body
		if !strings.Contains(body, results) || strings.Contains(body, "SUM(") {
			t.Errorf("%s has %s", name, body)
		}
	}
	client.WithToken(bia.Token).Get(address).AssertNotFound()

	wrong := sheetOf("s2")
	wrong["sheet"] = map[string]any{"columns": []any{}, "rows": []any{}}
	layout["items"] = append(layout["items"].([]any), wrong)
	owner.PatchJSON(address, map[string]any{"layout": layout}).AssertStatus(http.StatusUnprocessableEntity)
	layout = showing(card)
	for i := range 11 {
		layout["items"] = append(layout["items"].([]any), sheetOf("s"+strings.Repeat("x", i+1)))
	}
	owner.PatchJSON(address, map[string]any{"layout": layout}).AssertStatus(http.StatusUnprocessableEntity)
}

func TestASheetIsCalculatedWhileSomebodyWritesIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	const address = "/api/v1/sheets/calculate"
	sent := map[string]any{"sheet": sheetOf("s")["sheet"]}
	contains(t, client.WithToken(ana.Token).PostJSON(address, sent).AssertOK().Body, `{"A":"North","B":20}`)
	client.WithToken(ana.Token).PostJSON(address, nil).AssertStatus(http.StatusUnprocessableEntity)
	client.WithToken(leo.Token).PostJSON(address, sent).AssertForbidden()
	client.PostJSON(address, sent).AssertUnauthorized()
}

func TestASheetIsInTheFileOfItsDashboard(t *testing.T) {
	settings, seen := printer(t)
	w := tell(t, settings)
	owner := w.client.WithToken(w.ana.Token)
	layout := showing(w.widget)
	layout["items"] = append(layout["items"].([]any), sheetOf("s1"))
	owner.PatchJSON(w.board, map[string]any{"layout": layout}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	owner.PostJSON(w.board+"/exports", nil).AssertStatus(http.StatusAccepted)
	contains(t, seen(), `"title":"Goals"`)
	contains(t, seen(), "R$30.00")
	lacks(t, seen(), "SUM(")
}
