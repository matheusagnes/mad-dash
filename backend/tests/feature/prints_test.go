package feature_test

import (
	"archive/zip"
	"encoding/json/v2"
	"fmt"
	"io"
	stdmaps "maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/queuetest"
	"go.laravel.com/webtest"
	"golang.org/x/image/font/gofont/gomono"

	"app/exports"
	"app/models"
	"app/tenant"
	"app/tests"
)

// printer is an installation that makes PDF files. Seen is what the last page was made of: a
// PDF does not have its texts as they are.
func printer(t *testing.T) (settings map[string]string, seen func() string) {
	t.Helper()
	program, seen := watched(t)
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

	return map[string]string{"MD_TYPST_PATH": program, "MD_CHARTS_PATH": charts}, seen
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
	if got := lines(t, w.client, w.ana, "action=downloaded"); len(got) != 1 || got[0].Subject.Kind != "dashboard" || got[0].Details["format"] != "pdf" {
		t.Errorf("the trail has %+v", got)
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
	refused(t, leo.Get(files+"/"+made.ULID+"/file"), http.StatusForbidden, "export.outdated")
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

func TestAnEmbedTakesTheDashboard(t *testing.T) {
	settings, seen := printer(t)
	w := tell(t, settings)
	board := w.toPrint()
	const address = "/api/embed/v1/exports"
	token, jti := issued(t, w.client, w.ana, board, map[string]any{"downloads": true, "params": map[string]string{"place": "north"}})
	another, _ := issued(t, w.client, w.ana, board, map[string]any{"downloads": true})
	without, _ := issued(t, w.client, w.ana, board, map[string]any{"downloads": false})
	visitor := w.client.WithToken(token)

	// What the token locks stays locked, whatever the page sends.
	body := visitor.PostJSON(address, map[string]any{"filters": map[string]string{"place": "south"}, "params": map[string]string{"place": "south"}, "mode": "draft"}).
		AssertStatus(http.StatusAccepted).Body
	contains(t, seen(), ">north<")
	lacks(t, seen(), ">south<")
	made := address + "/" + ulidOf(t, body)
	contains(t, visitor.Get(made).AssertOK().Body, `"status":"ready"`)
	contains(t, visitor.Get(made+"/file").AssertOK().Body, "%PDF")
	if got := lines(t, w.client, w.ana, "action=downloaded"); len(got) != 1 || got[0].Channel != "embed" || got[0].Details["format"] != "pdf" {
		t.Errorf("the trail has %+v", got)
	}
	w.client.WithToken(another).PostJSON(address, nil).AssertStatus(http.StatusAccepted)
	contains(t, seen(), "south")

	w.client.WithToken(another).Get(made + "/file").AssertStatus(http.StatusNotFound)
	w.client.WithToken(w.ana.Token).Get(made + "/file").AssertStatus(http.StatusUnauthorized)
	refused(t, w.client.WithToken(without).PostJSON(address, nil), http.StatusForbidden, "download.forbidden")

	// A token that ends before the queue gets to the file makes nothing.
	queued := queuetest.New(w.client, queuetest.Only(exports.Write{}))
	visitor.PostJSON(address, nil).AssertStatus(http.StatusAccepted)
	before := seen()
	w.client.WithToken(w.ana.Token).Delete("/api/v1/embed-tokens/" + jti).AssertNoContent()
	w.client.Attempt(queued.Pushed[exports.Write]()[0].Job).AssertSucceeded()
	if seen() != before {
		t.Error("a token without effect made a file")
	}
	visitor.Get(made + "/file").AssertStatus(http.StatusUnauthorized)
}

func TestAFileHasTheBrand(t *testing.T) {
	settings, seen := printer(t)
	w := tell(t, settings)
	board := w.toPrint()
	owner := w.client.WithToken(w.ana.Token)
	brand := func(kind, name string, content []byte) string {
		t.Helper()

		return stored(t, owner.Upload(current+"/brand/files", url.Values{"kind": {kind}}, asFile(name, content)))
	}
	owner.PutJSON(current+"/brand", map[string]any{
		"accent": "#c2410c", "logo": brand("picture", "logo.png", photo(t, 9)), "font": brand("font", "font.ttf", gomono.TTF),
	}).AssertOK()
	picture := stored(t, owner.Upload(current+"/pictures", nil, asFile("shop.png", photo(t, 1))))
	night := ulidOf(t, owner.PostJSON(current+"/themes", themed("Night", map[string]any{"accent": "#1d4ed8"})).AssertStatus(http.StatusCreated).Body)
	var kept struct {
		Data struct{ Layout map[string]any }
	}
	if err := json.Unmarshal([]byte(owner.Get(w.board).AssertOK().Body), &kept, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	layout := kept.Data.Layout
	layout["items"] = append(layout["items"].([]any), map[string]any{
		"kind": "text", "id": "photo", "variant": "image", "picture": picture, "text": "The shop in {{place}} " + hostile, "url": "https://example.com", "x": 0, "y": 5, "w": 6, "h": 2,
	})
	owner.PatchJSON(w.board, map[string]any{"layout": layout}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()

	const letters, logo = `"font":["Go Mono","Inter"]`, `"logo":true`
	owner.PostJSON(w.board+"/exports", map[string]any{"filters": map[string]string{"place": "north"}}).AssertStatus(http.StatusAccepted)
	page := seen()
	for _, want := range []string{letters, logo, `"accent":"#c2410c"`, `"kind":"image"`, `"file":"picture-` + picture + `"`, "The shop in north <img src=x", `"width":40`} {
		contains(t, page, want)
	}

	// The page around an embed is of somebody else, and its token may name a theme.
	token, _ := issued(t, w.client, w.ana, board, map[string]any{"downloads": true, "theme": "Night"})
	w.client.WithToken(token).PostJSON("/api/embed/v1/exports", nil).AssertStatus(http.StatusAccepted)
	page = seen()
	contains(t, page, letters)
	contains(t, page, `"file":"picture-`+picture)
	lacks(t, page, logo)
	lacks(t, page, "#c2410c")
	owner.Delete(current + "/themes/" + night).AssertNoContent()

	// A picture that is gone leaves its text.
	if _, err := tenant.Unscoped[models.Attachment]("a test").WhereEq("ulid", picture).Delete(w.client.Context()); err != nil {
		t.Fatal(err)
	}
	owner.PostJSON(w.board+"/exports", nil).AssertStatus(http.StatusAccepted)
	lacks(t, seen(), `"kind":"image","parts"`)
	contains(t, seen(), "The shop in")
}

func TestVisitorsDoNotFillTheQueue(t *testing.T) {
	settings, _ := printer(t)
	w := tell(t, settings)
	w.toPrint()
	_, address := w.link()
	visitor := w.client.WithToken("")
	queued := queuetest.New(w.client, queuetest.Only(exports.Write{}))
	asked := 0
	ask := func(place string) string {
		if asked++; asked%6 == 0 {
			w.client.Travel(time.Minute)
		}

		return ulidOf(t, visitor.PostJSON(address, map[string]any{"filters": map[string]string{"place": place}}).AssertStatus(http.StatusAccepted).Body)
	}
	first := ask("north")
	if again := ask("north"); again != first {
		t.Error("two visitors who ask for the same wait for two files")
	}
	for i := range 9 {
		ask(fmt.Sprint("place ", i))
	}
	w.client.Travel(time.Minute) // the network is slowed down before
	refused(t, visitor.PostJSON(address, map[string]any{"filters": map[string]string{"place": "west"}}), http.StatusTooManyRequests, "export.too_many")

	// Without the link nobody waits for the file.
	w.client.WithToken(w.ana.Token).Delete(w.board + "/public-link").AssertNoContent()
	w.client.Attempt(queued.Pushed[exports.Write]()[0].Job).AssertSucceeded()
	if waiting, err := db.Table("exports").WhereEq("status", models.ExportWaiting).Count(w.client.Context()); err != nil || waiting != 9 {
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

func TestTheFileHasOnlyWhatTheLinkOpens(t *testing.T) {
	settings, seen := printer(t)
	client := tests.New(t, settings)
	client.TravelTo(time.Date(2027, 1, 13, 12, 0, 0, 0, time.UTC))
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board, first, _ := twoCards(t, client, ana)
	owner, sharing := client.WithToken(ana.Token), dashboards+"/"+board+"/public-link"
	// file asks for one as a visitor, and returns it when it is made at once.
	file := func(visitor *laraveltest.Client, address string) *webtest.Response {
		t.Helper()
		made := visitor.PostJSON(address, map[string]any{"filters": map[string]string{"kind": "north"}}).AssertStatus(http.StatusAccepted)

		return visitor.Get(address + "/" + ulidOf(t, made.Body) + "/file")
	}

	// Of one card, there is only the card, in a file with its name.
	card := linked(t, owner.PostJSON(sharing, map[string]any{"widget": first}))
	token, _ := issued(t, client, ana, board, map[string]any{"widget": first, "downloads": true})
	for name, answer := range map[string]*webtest.Response{
		"link":  file(client.WithToken(""), public+card.Token+"/exports"),
		"token": file(client.WithToken(token), "/api/embed/v1/exports"),
	} {
		contains(t, answer.AssertOK().Header.Get("Content-Disposition"), "First")
		page := seen()
		contains(t, page, "First card")
		for _, unwanted := range []string{"Second card", "The whole board", "About everything", "A secret note", "Hidden kind"} {
			if strings.Contains(page, unwanted) {
				t.Errorf("%s: the file of one card has %q", name, unwanted)
			}
		}
	}

	// Without the key of its password, a link asks for no file and gives none.
	locked := linked(t, owner.PostJSON(sharing, map[string]any{"password": "a long password", "lastDay": "2027-01-13"}))
	address := public + locked.Token
	var opened struct{ Data struct{ Key string } }
	body := client.PostJSON(address+"/unlock", map[string]any{"password": "a long password"}).AssertOK().Body
	if err := json.Unmarshal([]byte(body), &opened, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	visitor := client.WithToken("").WithHeader("X-Link-Key", opened.Data.Key)
	made := address + "/exports/" + ulidOf(t, visitor.PostJSON(address+"/exports", nil).AssertStatus(http.StatusAccepted).Body)
	visitor.Get(made + "/file").AssertOK()
	refused(t, client.Get(made+"/file"), http.StatusUnauthorized, "link.password_required")
	refused(t, client.Get(made), http.StatusUnauthorized, "link.password_required")
	refused(t, client.PostJSON(address+"/exports", nil), http.StatusUnauthorized, "link.password_required")

	// A link that ends before the queue gets to the file makes nothing.
	queued := queuetest.New(client, queuetest.Only(exports.Write{}))
	visitor.PostJSON(address+"/exports", map[string]any{"locale": "es"}).AssertStatus(http.StatusAccepted)
	before := seen()
	client.TravelTo(time.Date(2027, 1, 14, 0, 1, 0, 0, time.UTC))
	client.Attempt(queued.Pushed[exports.Write]()[0].Job).AssertSucceeded()
	if seen() != before {
		t.Error("a link that is over made a file")
	}
	if stopped, err := db.Table("exports").WhereEq("status", models.ExportFailed).Count(client.Context()); err != nil || stopped != 1 {
		t.Errorf("%d files stopped waiting: %v", stopped, err)
	}
}

// words are all the texts of a workbook, one after the other.
func (w *told) words(made models.ExportSummary, as string) string {
	w.t.Helper()
	file := w.client.WithToken(as).Get(files + "/" + made.ULID + "/file").AssertOK()
	if got := file.Header.Get("Content-Disposition"); !strings.Contains(got, ".xlsx") {
		w.t.Errorf("it is sent as %q", got)
	}
	book, err := zip.NewReader(strings.NewReader(file.Body), int64(len(file.Body)))
	if err != nil {
		w.t.Fatal(err)
	}
	var all strings.Builder
	for _, part := range book.File {
		opened, err := part.Open()
		if err != nil {
			w.t.Fatal(err)
		}
		if _, err := io.Copy(&all, opened); err != nil {
			w.t.Fatal(err)
		}
		opened.Close()
	}

	return all.String()
}

func TestADashboardInAWorkbook(t *testing.T) {
	// It needs none of the programs that make pages.
	w := tell(t, map[string]string{"MD_TYPST_PATH": "no-such-file", "MD_CHARTS_PATH": "no-such-file"})
	w.toPrint()
	owner := w.client.WithToken(w.ana.Token)
	ask := func(token string, more map[string]any) models.ExportSummary {
		t.Helper()
		asking := map[string]any{"format": "xlsx", "locale": "en"}
		stdmaps.Copy(asking, more)

		return summaryOf(t, w.client.WithToken(token).PostJSON(w.board+"/exports", asking).AssertStatus(http.StatusAccepted).Body)
	}
	made := ask(w.ana.Token, map[string]any{"filters": map[string]string{"place": "north"}})
	if made.Status != models.ExportReady || made.Format != "xlsx" || made.Rows != 2 || made.Truncated || made.DashboardULID == nil {
		t.Fatalf("got %+v", made)
	}
	book := w.words(made, w.ana.Token)
	for _, want := range []string{`name="Filters"`, "place: north", `name="Revenue"`, ">north<"} {
		contains(t, book, want)
	}
	for _, unwanted := range []string{"south", "Without rows"} {
		lacks(t, book, unwanted)
	}
	contains(t, w.words(ask(w.ana.Token, nil), w.ana.Token), ">south<")
	refused(t, owner.PostJSON(w.board+"/exports", map[string]any{"format": "csv"}), http.StatusUnprocessableEntity, "validation.failed")

	// Another organization has no such dashboard, nor the file.
	bia := w.client.WithToken(tests.Join(t, w.client, "bia@example.com", models.Owner, nil).Token)
	bia.PostJSON(w.board+"/exports", map[string]any{"format": "xlsx"}).AssertStatus(http.StatusNotFound)
	bia.Get(files + "/" + made.ULID + "/file").AssertStatus(http.StatusNotFound)

	// Who loses the connection has neither the old file nor a new one.
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization).Token
	before := ask(leo, nil)
	contains(t, w.words(before, leo), ">south<")
	owner.PutJSON("/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	refused(t, w.client.WithToken(leo).Get(files+"/"+before.ULID+"/file"), http.StatusForbidden, "export.outdated")
	if after := ask(leo, nil); after.Status != models.ExportFailed || after.Error == nil || *after.Error != "auth.forbidden" {
		t.Errorf("got %+v", after)
	}

	// A visitor has the pages, and not the numbers behind them.
	_, address := w.link()
	refused(t, w.client.WithToken("").PostJSON(address, map[string]any{"format": "xlsx"}), http.StatusUnprocessableEntity, "export.no_pdf")
}

// ordered puts the 2500 tickets on the dashboard, in a table for each way of reading them, and in
// one whose author does not show the revenue. It gives the order of all of them by it.
func (w *told) ordered() map[string]any {
	w.t.Helper()
	w.exec(tickets)
	_, stored := modeled(w.t, w.client, w.ana, w.source, ticketModel())
	tables := ticketTables(w.source.ULID, stored.ULID)
	tables["hidden"] = ticketTables(w.source.ULID, stored.ULID)["sql"]
	tables["hidden"]["name"] = "Hidden"
	tables["hidden"]["spec"].(map[string]any)["map"] = map[string]any{"columns": []any{map[string]any{"key": "id", "label": "Id"}}}
	cards, sorts := []string{}, map[string]any{}
	for _, kind := range []string{"sql", "model", "steps", "hidden"} {
		card := w.make(tables[kind])
		cards, sorts[card] = append(cards, card), map[string]any{"column": "revenue", "dir": "desc"}
	}
	owner := w.client.WithToken(w.ana.Token)
	owner.PatchJSON(w.board, map[string]any{"layout": showing(cards...)}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()

	return sorts
}

func TestAWorkbookKeepsTheOrderOfTheReader(t *testing.T) {
	w := tell(t, map[string]string{"MD_SQLITE_ROOT": filepath.Dir(t.TempDir()), "MD_RENDER_ROWS": "1000"})
	sorts := w.ordered()
	owner := w.client.WithToken(w.ana.Token)
	ask := func(sorts any) models.ExportSummary {
		return summaryOf(t, owner.PostJSON(w.board+"/exports", map[string]any{"format": "xlsx", "locale": "en", "sorts": sorts}).AssertStatus(http.StatusAccepted).Body)
	}
	made := ask(sorts)
	if made.Status != models.ExportReady || made.Rows != 4 || !made.Truncated {
		t.Fatalf("got %+v", made)
	}
	sheets := strings.Split(w.words(made, w.ana.Token), "<sheetData>")[1:]
	if len(sheets) != 4 {
		t.Fatalf("%d sheets", len(sheets))
	}
	for i, sheet := range sheets[:3] {
		// The order is of every row, and not only of the ones that came first.
		first, second := strings.Index(sheet, "<v>2502</v>"), strings.Index(sheet, "<v>2501</v>")
		if first < 0 || second < first || strings.Contains(sheet, "<v>3</v></c></row>") {
			t.Errorf("the table %d is in another order: %d, %d", i, first, second)
		}
	}
	// What the author does not show gives no order, and says nothing of itself.
	contains(t, sheets[3], "This card could not be drawn.")
	lacks(t, sheets[3], "revenue")

	if another := ask(nil); another.ULID == made.ULID {
		t.Error("the file in another order is the same one")
	}
	for _, wrong := range []any{"revenue", map[string]any{"x": "revenue"}, map[string]any{"x": map[string]any{"column": "revenue", "dir": "down"}}} {
		refused(t, owner.PostJSON(w.board+"/exports", map[string]any{"format": "xlsx", "sorts": wrong}), http.StatusUnprocessableEntity, "params.invalid")
	}
	// The order of a card that is not there is of nobody.
	if made := ask(map[string]any{"01JZZZZZZZZZZZZZZZZZZZZZZ1": map[string]any{"column": "id", "dir": "asc"}}); made.Status != models.ExportReady {
		t.Errorf("got %+v", made)
	}
}

func TestThePagesKeepTheOrderOfTheReader(t *testing.T) {
	settings, seen := printer(t)
	settings["MD_SQLITE_ROOT"] = filepath.Dir(t.TempDir())
	w := tell(t, settings)
	sorts := w.ordered()
	board := strings.TrimPrefix(w.board, dashboards+"/")
	_, address := w.link()
	token, _ := issued(t, w.client, w.ana, board, map[string]any{"downloads": true})
	for name, ask := range map[string]func(){
		"the studio": func() {
			w.client.WithToken(w.ana.Token).PostJSON(w.board+"/exports", map[string]any{"locale": "en", "sorts": sorts}).AssertStatus(http.StatusAccepted)
		},
		"a public link": func() {
			w.client.WithToken("").PostJSON(address, map[string]any{"locale": "en", "sorts": sorts}).AssertStatus(http.StatusAccepted)
		},
		"an embed": func() {
			w.client.WithToken(token).PostJSON("/api/embed/v1/exports", map[string]any{"locale": "en", "sorts": sorts}).AssertStatus(http.StatusAccepted)
		},
	} {
		ask()
		page := seen()
		if first, second := strings.Index(page, "2,502"), strings.Index(page, "2,501"); first < 0 || second < first {
			t.Errorf("%s has another order: %d, %d", name, first, second)
		}
		contains(t, page, "This card could not be drawn.")
	}
}
