package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"go.laravel.com/db"
	"go.laravel.com/queuetest"

	"app/exports"
	"app/models"
	"app/tests"
)

// printer is an installation that makes PDF files. Seen is what the last page was made of: a
// PDF does not have its texts as they are.
func printer(t *testing.T) (settings map[string]string, seen func() string) {
	t.Helper()
	program := typst(t)
	charts, err := filepath.Abs("../../../frontend/dist/server/charts.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(charts); err != nil {
		if os.Getenv("MD_TEST_CHARTS") != "" {
			t.Fatal(err)
		}
		t.Skip("run `npm run build:charts` in frontend first")
	}
	directory := t.TempDir()
	kept, wrapped := filepath.Join(directory, "seen.json"), filepath.Join(directory, "typst")
	if err := os.WriteFile(wrapped, fmt.Appendf(nil, "#!/bin/sh\n/bin/cp board.json '%s'\nexec '%s' \"$@\"\n", kept, program), 0o700); err != nil {
		t.Fatal(err)
	}

	return map[string]string{"MD_TYPST_PATH": wrapped, "MD_CHARTS_PATH": charts}, func() string {
		t.Helper()
		text, err := os.ReadFile(kept)
		if err != nil {
			t.Fatal(err)
		}

		return string(text)
	}
}

// toPrint makes a dashboard with the revenue by region, a card that hides without rows
// and a text, with a filter that may leave only one region. It gives the ULID.
func (w *told) toPrint() string {
	w.t.Helper()
	owner := w.client.WithToken(w.ana.Token)
	card := func(widget string, x int) map[string]any {
		return map[string]any{"widget": widget, "x": x, "y": 0, "w": 6, "h": 4, "bindings": map[string]any{
			"place": map[string]string{"target": "field", "field": "region", "op": "="},
		}}
	}
	table := bars("table")
	table["query"].(map[string]any)["filters"] = []any{map[string]any{"field": "region", "op": "=", "value": "nowhere"}}
	empty := w.make(map[string]any{"name": "Without rows", "kind": "model", "datasetUlid": w.dataset.ULID, "spec": table})
	hidden := card(empty, 6)
	hidden["style"] = map[string]any{"hideEmpty": true}
	owner.PatchJSON(w.board, map[string]any{
		"layout": map[string]any{"tabs": []any{}, "items": []any{card(w.widget, 0), hidden, map[string]any{
			"kind": "text", "id": "note", "text": "Only **{{place}}** <img src=x onerror=alert(1)>", "x": 0, "y": 4, "w": 12, "h": 1,
		}}},
		"filters": []any{map[string]any{"key": "place", "label": "Place", "type": "text"}},
	}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()

	return strings.TrimPrefix(w.board, dashboards+"/")
}

func summaryOf(t *testing.T, body string) (got models.ExportSummary) {
	t.Helper()
	read := struct{ Data *models.ExportSummary }{&got}
	if err := json.Unmarshal([]byte(body), &read, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return got
}

func TestADashboardInPages(t *testing.T) {
	settings, seen := printer(t)
	w := tell(t, settings)
	w.toPrint()
	owner := w.client.WithToken(w.ana.Token)
	asking := map[string]any{"locale": "pt-BR", "filters": map[string]string{"place": "north"}, "reading": map[string]any{"size": 1}}
	made := summaryOf(t, owner.PostJSON(w.board+"/exports", asking).AssertStatus(http.StatusAccepted).Body)
	if made.Status != models.ExportReady || made.Rows != 2 || made.Total == nil || *made.Total != 2 || made.WidgetULID != nil || made.DashboardULID == nil || made.Format != "pdf" {
		t.Fatalf("got %+v", made)
	}
	file := owner.Get(files + "/" + made.ULID + "/file").AssertOK()
	if pages, err := api.PageCount(t.Context(), strings.NewReader(file.Body), nil); err != nil || pages != 1 || file.Header.Get("Content-Type") != "application/pdf" {
		t.Errorf("%d pages as %s: %v", pages, file.Header.Get("Content-Type"), err)
	}
	page := seen()
	for _, want := range []string{`"title":"Sales"`, `"title":"Revenue"`, "Filtros: Place: north", "Dados de 13/01/2027", ">north<", "<img src=x onerror=alert(1)>"} {
		contains(t, page, want)
	}
	for _, unwanted := range []string{"south", "Without rows", "{{place}}"} {
		lacks(t, page, unwanted)
	}
	owner.PostJSON(w.board+"/exports", nil).AssertStatus(http.StatusAccepted)
	contains(t, seen(), ">south<")

	// The file is of Ana, and only while she sees the dashboard.
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	w.client.WithToken(bia.Token).PostJSON(w.board+"/exports", nil).AssertStatus(http.StatusNotFound)
	for _, other := range []tests.Person{w.eva, bia} {
		w.client.WithToken(other.Token).Get(files + "/" + made.ULID + "/file").AssertStatus(http.StatusNotFound)
	}
	w.client.PostJSON(w.board+"/exports", nil).AssertStatus(http.StatusUnauthorized)
	refused(t, owner.PostJSON(w.board+"/exports", map[string]any{"locale": "xx"}), http.StatusUnprocessableEntity, "validation.failed")
	owner.Delete(w.board).AssertNoContent()
	owner.Get(files + "/" + made.ULID + "/file").AssertStatus(http.StatusNotFound)
}

func TestACardThatThePersonMayNotSee(t *testing.T) {
	settings, seen := printer(t)
	w := tell(t, settings)
	w.toPrint()
	leo := w.client.WithToken(tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization).Token)
	made := summaryOf(t, leo.PostJSON(w.board+"/exports", nil).AssertStatus(http.StatusAccepted).Body)
	if made.Status != models.ExportReady {
		t.Fatalf("got %+v", made)
	}

	w.client.WithToken(w.ana.Token).PutJSON("/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	before := seen()
	made = summaryOf(t, leo.PostJSON(w.board+"/exports", nil).AssertStatus(http.StatusAccepted).Body)
	if made.Status != models.ExportFailed || made.Error == nil || *made.Error != "auth.forbidden" || seen() != before {
		t.Errorf("got %+v", made)
	}
}

func (w *told) link() (token, address string) {
	w.t.Helper()
	var answer struct {
		Data struct{ Token string } `json:"data"`
	}
	body := w.client.WithToken(w.ana.Token).PostJSON(w.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		w.t.Fatal(err)
	}

	return answer.Data.Token, public + answer.Data.Token + "/exports"
}

func TestAVisitorTakesTheDashboard(t *testing.T) {
	settings, seen := printer(t)
	w := tell(t, settings)
	w.toPrint()
	_, address := w.link()
	first := w.board
	w.board = arranged(t, w.client, w.ana, "Another", w.widget)
	w.client.WithToken(w.ana.Token).PostJSON(w.board+"/publish", nil).AssertOK()
	_, another := w.link()
	w.board = first

	visitor := w.client.WithToken("")
	body := visitor.PostJSON(address, map[string]any{"locale": "es", "filters": map[string]string{"place": "north", "secret": "x"}, "mode": "draft"}).
		AssertStatus(http.StatusAccepted).Body
	lacks(t, body, strings.TrimPrefix(w.board, dashboards+"/"))
	made := ulidOf(t, body)
	contains(t, visitor.Get(address+"/"+made).AssertOK().Body, `"status":"ready"`)
	contains(t, visitor.Get(address+"/"+made+"/file").AssertOK().Body, "%PDF")
	page := seen()
	contains(t, page, "Filtros: Place: north")
	for _, unwanted := range []string{"south", "secret"} {
		lacks(t, page, unwanted)
	}

	// It is of the link: nobody else has it, not even who made the link.
	visitor.Get(another + "/" + made + "/file").AssertStatus(http.StatusNotFound)
	visitor.Get(another + "/" + made).AssertStatus(http.StatusNotFound)
	w.client.WithToken(w.ana.Token).Get(files + "/" + made + "/file").AssertStatus(http.StatusNotFound)
	lacks(t, w.client.WithToken(w.ana.Token).Get(files).AssertOK().Body, made)

	w.client.WithToken(w.ana.Token).Delete(w.board + "/public-link").AssertNoContent()
	visitor.Get(address + "/" + made + "/file").AssertStatus(http.StatusNotFound)
	visitor.PostJSON(address, nil).AssertStatus(http.StatusNotFound)
}

func TestVisitorsDoNotFillTheQueue(t *testing.T) {
	settings, _ := printer(t)
	w := tell(t, settings)
	w.toPrint()
	_, address := w.link()
	visitor := w.client.WithToken("")
	queued := queuetest.New(w.client, queuetest.Only(exports.Write{}))
	ask := func(place string) string {
		return ulidOf(t, visitor.PostJSON(address, map[string]any{"filters": map[string]string{"place": place}}).AssertStatus(http.StatusAccepted).Body)
	}
	first := ask("north")
	if again := ask("north"); again != first {
		t.Error("two visitors who ask for the same wait for two files")
	}
	ask("south")
	ask("east")
	refused(t, visitor.PostJSON(address, map[string]any{"filters": map[string]string{"place": "west"}}), http.StatusTooManyRequests, "export.too_many")

	// Without the link nobody waits for the file.
	w.client.WithToken(w.ana.Token).Delete(w.board + "/public-link").AssertNoContent()
	w.client.Attempt(queued.Pushed[exports.Write]()[0].Job).AssertSucceeded()
	if waiting, err := db.Table("exports").WhereEq("status", models.ExportWaiting).Count(w.client.Context()); err != nil || waiting != 3 {
		t.Errorf("%d are waiting: %v", waiting, err)
	}
}

func TestADashboardWithoutThePrograms(t *testing.T) {
	for _, missing := range []string{"MD_TYPST_PATH", "MD_CHARTS_PATH"} {
		settings, _ := printer(t)
		settings[missing] = "no-such-file"
		w := tell(t, settings)
		refused(t, w.client.WithToken(w.ana.Token).PostJSON(w.board+"/exports", nil), http.StatusUnprocessableEntity, "export.no_pdf")
	}
}
