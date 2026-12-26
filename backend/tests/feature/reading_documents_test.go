package feature_test

import (
	stdmaps "maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

// numbers is what the texts of a dashboard tell to a reader.
type numbers struct {
	Figures, Failed map[string]string
}

func numbersOf(t *testing.T, answer *webtest.Response) numbers {
	t.Helper()

	return data[numbers](t, answer.AssertOK())
}

func (n numbers) expect(t *testing.T, who string, want map[string]string) {
	t.Helper()
	if !stdmaps.Equal(n.Figures, want) {
		t.Errorf("%s reads %v, failed %v, and not %v", who, n.Figures, n.Failed, want)
	}
}

// reported writes a document with a text that tells the revenue of a card that is not in it, and
// a filter called place that reaches that card. It gives the address and the card.
func reported(t *testing.T, client *laraveltest.Client, as tests.Person, dataset models.Dataset) (address, cited string) {
	t.Helper()
	cited = drawn(t, client, as, dataset)
	owner := client.WithToken(as.Token)
	owner.PatchJSON(widgets+"/"+cited, map[string]any{"name": "The source of it"}).AssertOK()
	address = dashboards + "/" + ulidOf(t, owner.PostJSON(dashboards, map[string]any{"name": "The month", "form": "document"}).AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(address, map[string]any{
		"layout": map[string]any{
			"form": "document", "tabs": []any{}, "items": []any{passage("t1", "We sold {{sales.s1.total}}."), passage("t2", "In {{place}} it was {{sales.s1.max}}.")},
			"figures": []any{map[string]any{"key": "sales", "widget": cited, "bindings": map[string]any{
				"place": map[string]string{"target": "field", "field": "region", "op": "="},
			}}},
		},
		"filters": []any{map[string]any{"key": "place", "label": "Place", "type": "text"}},
	}).AssertOK()

	return address, cited
}

func passage(id, text string) map[string]any {
	return map[string]any{"kind": "text", "id": id, "variant": "text", "text": text, "x": 0, "y": 0, "w": 12, "h": 1}
}

const inEnglish = "?locale=en"

func TestADocumentTellsTheNumbersOfWhatIsNotInIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, sales())
	address, cited := reported(t, client, ana, dataset)
	owner, reader := client.WithToken(ana.Token), client.WithToken(leo.Token)
	figures := address + "/figures" + inEnglish
	all := map[string]string{"sales.s1.total": "35", "sales.s1.max": "30"}

	contains(t, owner.Get(address+"?mode=draft").AssertOK().Body, `"form":"document"`)
	contains(t, owner.Get(dashboards+"?form=document").AssertOK().Body, `"name":"The month"`)
	lacks(t, owner.Get(dashboards+"?form=dashboard").AssertOK().Body, `"name":"The month"`)
	refused(t, reader.PostJSON(dashboards, map[string]any{"name": "Mine", "form": "document"}), http.StatusForbidden, "auth.forbidden")
	refused(t, owner.PostJSON(dashboards, map[string]any{"name": "Other", "form": "slides"}), http.StatusUnprocessableEntity, "validation.failed")

	// The draft is of who writes. Asking for it gives a reader what was published.
	numbersOf(t, owner.Get(figures+"&mode=draft")).expect(t, "the author", all)
	refused(t, reader.Get(figures+"&mode=draft"), http.StatusConflict, "dashboard.not_published")
	owner.PostJSON(address+"/publish", nil).AssertOK()
	owner.PatchJSON(address, map[string]any{"layout": map[string]any{
		"form": "document", "tabs": []any{}, "items": []any{passage("t1", "At least {{sales.s1.min}}.")}, "figures": []any{map[string]any{"key": "sales", "widget": cited}},
	}}).AssertOK()
	numbersOf(t, owner.Get(figures+"&mode=draft")).expect(t, "the author", map[string]string{"sales.s1.min": "5"})
	numbersOf(t, reader.Get(figures+"&mode=draft")).expect(t, "a reader", all)
	numbersOf(t, reader.Get(figures+"&filters="+url.QueryEscape(`{"place":"north"}`))).
		expect(t, "a reader of the north", map[string]string{"sales.s1.total": "5", "sales.s1.max": "5"})

	// The question is no card of the document: only its numbers are there.
	refused(t, reader.Get(rendered(cited, address)), http.StatusNotFound, "resource.not_found")
	for name, other := range map[string]*laraveltest.Client{"another organization": client.WithToken(bia.Token), "nobody": client.WithToken("")} {
		if status := other.Get(figures).Status; status != http.StatusNotFound && status != http.StatusUnauthorized {
			t.Errorf("%s got %d", name, status)
		}
	}

	owner.PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	closed := numbersOf(t, reader.Get(figures))
	closed.expect(t, "who may not read the source", map[string]string{})
	if closed.Failed["sales"] != "auth.forbidden" {
		t.Errorf("it says %v", closed.Failed)
	}
}

func TestATextWithoutItsQuestionIsNotPublished(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	address, cited := reported(t, client, ana, dataset)
	owner := client.WithToken(ana.Token)
	owner.PostJSON(address+"/publish", nil).AssertOK()

	// Deleting the question takes it off the draft, and the text still names it.
	owner.Delete(widgets + "/" + cited).AssertNoContent()
	contains(t, owner.PostJSON(address+"/publish", nil).AssertStatus(http.StatusUnprocessableEntity).Body, "layout.unknown_figure")
	numbersOf(t, owner.Get(address+"/figures"+inEnglish)).expect(t, "who reads what was published", map[string]string{"sales.s1.total": "35", "sales.s1.max": "30"})
	owner.PostJSON(address+"/versions/1/rollback", nil).AssertStatus(http.StatusOK)
}

func TestEachPersonReadsTheNumbersOfTheirRows(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	vic := tests.Join(t, client, "vic@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, sales())
	address, _ := reported(t, client, ana, dataset)
	owner := client.WithToken(ana.Token)
	owner.PostJSON(address+"/publish", nil).AssertOK()
	link := linked(t, owner.PostJSON(address+"/public-link", nil))
	client.Get(public + link.Token + "/figures").AssertOK()

	rules := policy{t, owner, "/api/v1/datasources/" + source.ULID + "/row-policy"}
	rules.save(only("region", to("user", ana.User.ULID, "south", "north"), to("user", vic.User.ULID, "north")))
	owner.PutJSON(rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline()}).AssertOK()
	numbersOf(t, client.WithToken(vic.Token).Get(address+"/figures"+inEnglish)).
		expect(t, "who has the rows of the north", map[string]string{"sales.s1.total": "5", "sales.s1.max": "5"})
	// A visitor has no rows of their own, so nothing with rules goes out.
	if body := client.WithToken("").Get(public + link.Token + "/figures" + inEnglish).Body; strings.Contains(body, `"35"`) || strings.Contains(body, `"5"`) {
		t.Errorf("a visitor reads %s", body)
	}
}

func TestAVisitorReadsOnlyTheNumbersOfTheTexts(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	address, cited := reported(t, client, ana, dataset)
	owner := client.WithToken(ana.Token)
	owner.PostJSON(address+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(address, dashboards+"/")
	link := linked(t, owner.PostJSON(address+"/public-link", map[string]any{"downloads": true}))
	locked, _ := issued(t, client, ana, board, map[string]any{"params": map[string]string{"place": "north"}, "downloads": true})
	owner.PatchJSON(address, map[string]any{"layout": map[string]any{
		"form": "document", "tabs": []any{}, "items": []any{passage("t1", "A draft of {{sales.s1.min}}.")}, "figures": []any{map[string]any{"key": "sales", "widget": cited}},
	}}).AssertOK()

	for name, c := range map[string]struct {
		visitor           *laraveltest.Client
		page, card, files string
		want              string
		status            int
	}{
		"link":  {client.WithToken(""), public + link.Token, public + link.Token + "/widgets/", public + link.Token + "/downloads", "35", http.StatusNotFound},
		"embed": {client.WithToken(locked), embed + "/dashboards/" + board, embed + "/widgets/", embed + "/downloads", "5", http.StatusForbidden},
	} {
		page := c.visitor.Get(c.page).AssertOK().Body
		contains(t, page, "We sold {{sales.s1.total}}.")
		lacks(t, page, "A draft")
		lacks(t, page, "The source of it")

		got := numbersOf(t, c.visitor.Get(c.page+"/figures"+inEnglish+"&mode=draft"))
		if len(got.Figures) != 2 || got.Figures["sales.s1.total"] != c.want {
			t.Errorf("%s: got %v, failed %v", name, got.Figures, got.Failed)
		}
		if name == "embed" { // the lock holds what is typed by hand too
			body := c.visitor.Get(c.page + "/figures" + inEnglish + "&filters=" + url.QueryEscape(`{"place":"south"}`)).AssertOK().Body
			contains(t, body, `"sales.s1.total":"5"`)
		}

		for what, answer := range map[string]*webtest.Response{
			"render":   c.visitor.Get(c.card + cited + "/render"),
			"summary":  c.visitor.Get(c.card + cited + "/summary?reading={}&column=revenue"),
			"download": c.visitor.PostJSON(c.files, map[string]any{"widget": cited, "format": "csv"}),
		} {
			if answer.Status != c.status {
				t.Errorf("%s: the %s of what is only named gives %d %s", name, what, answer.Status, answer.Body)
			}
		}
	}
	// It is no card that a link could be of, either.
	refused(t, owner.PostJSON(address+"/public-link", map[string]any{"widget": cited}), http.StatusNotFound, "resource.not_found")
}

// A link to a dashboard that the reader may not open is not on the page, and the number in its
// name may say what that dashboard is about.
func TestTheNumberInTheNameOfAClosedLinkIsNotTold(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	address, cited := reported(t, client, ana, dataset)
	owner := client.WithToken(ana.Token)
	secret := arranged(t, client, ana, "Secret")
	owner.PostJSON(secret+"/publish", nil).AssertOK()
	folder := ulidOf(t, owner.PostJSON("/api/v1/collections", map[string]any{"name": "Board only"}).AssertStatus(http.StatusCreated).Body)
	owner.PutJSON("/api/v1/collections/"+folder+"/access", map[string]any{"restricted": true}).AssertOK()
	owner.PatchJSON(secret, map[string]any{"collectionUlid": folder, "confirmAccess": true}).AssertOK()
	owner.PatchJSON(address, map[string]any{"layout": map[string]any{
		"form": "document", "tabs": []any{}, "items": []any{passage("t1", "Good news."), map[string]any{
			"kind": "text", "id": "l1", "variant": "link", "title": "How we made {{sales.s1.total}}", "text": "", "dashboard": strings.TrimPrefix(secret, dashboards+"/"), "h": 1,
		}}, "figures": []any{map[string]any{"key": "sales", "widget": cited}},
	}}).AssertOK()
	owner.PostJSON(address+"/publish", nil).AssertOK()
	board := strings.TrimPrefix(address, dashboards+"/")
	link := linked(t, owner.PostJSON(address+"/public-link", nil))
	token, _ := issued(t, client, ana, board, nil)

	numbersOf(t, owner.Get(address+"/figures"+inEnglish)).expect(t, "who may open it", map[string]string{"sales.s1.total": "35"})
	for who, c := range map[string]struct {
		reader *laraveltest.Client
		page   string
	}{
		"a member":        {client.WithToken(leo.Token), address},
		"the public link": {client.WithToken(""), public + link.Token},
		"the embed":       {client.WithToken(token), embed + "/dashboards/" + board},
	} {
		numbersOf(t, c.reader.Get(c.page+"/figures"+inEnglish)).expect(t, who, map[string]string{})
		page := c.reader.Get(c.page).AssertOK().Body
		contains(t, page, "Good news.")
		lacks(t, page, "How we made")
		lacks(t, page, cited)
	}
}

func TestTheNumberOfAnotherCustomerIsInNoDocument(t *testing.T) {
	a := openClientele(t, nil)
	address, _ := reported(t, a.client, a.ana, models.Dataset{ULID: a.zulu.dataset})
	a.owner.PatchJSON(address, map[string]any{"collectionUlid": a.kilo.collection, "confirmAccess": true}).AssertOK()
	a.owner.PostJSON(address+"/publish", nil).AssertOK()
	pia := a.as(a.pia)
	if answer := pia.Get(address + "/figures" + inEnglish); answer.Status == http.StatusOK {
		numbersOf(t, answer).expect(t, "Pia", map[string]string{})
	}
	// The layout has the id of what is refused, as it has of a card, and nothing else about it.
	a.silentAbout("the document", pia.Get(address).Body, "zulu", "the source of it")
	refused(t, a.owner.PostJSON(address+"/public-link", nil), http.StatusUnprocessableEntity, "validation.failed")
}

func TestADocumentGoesInAFileToAnotherOrganization(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	connect(t, client, bia, nil)
	address, cited := reported(t, client, ana, dataset)
	owner, other := client.WithToken(ana.Token), client.WithToken(bia.Token)

	files := asFiles(t, client, ana)
	written := files["dashboards/the-month.yaml"]
	contains(t, written, "form: document")
	contains(t, written, "widget: revenue")
	lacks(t, written, cited)
	plan := planFiles(t, client, bia, map[string]any{"files": files})
	if !plan.CanApply {
		t.Fatalf("got %+v", plan)
	}
	for what, c := range map[string]struct{ from, to, reason string }{
		"a card that does not exist": {"widget: revenue", "widget: nobody", "unknown_reference"},
		"a number of nothing":        {"{{sales.s1.total}}", "{{ghost.s1.total}}", "unknown_figure"},
	} {
		broken := stdmaps.Clone(files)
		broken["dashboards/the-month.yaml"] = strings.Replace(written, c.from, c.to, 1)
		if plan := planFiles(t, client, bia, map[string]any{"files": broken}); plan.CanApply {
			t.Errorf("%s: it may be applied", what)
		}
		contains(t, other.PostJSON(contentCode+"import", map[string]any{"files": broken}).AssertStatus(http.StatusUnprocessableEntity).Body, c.reason)
	}
	other.PostJSON(contentCode+"import", map[string]any{"files": files, "review": plan.Review, "publish": true}).AssertOK()
	if copied := asFiles(t, client, bia); !stdmaps.Equal(copied, files) {
		t.Errorf("it became\n%s\nand was\n%s", copied["dashboards/the-month.yaml"], written)
	}
	there := dashboards + "/" + firstULID(t, other.Get(dashboards+"?form=document").AssertOK().Body)
	numbersOf(t, other.Get(there+"/figures"+inEnglish+"&mode=draft")).
		expect(t, "the other organization", map[string]string{"sales.s1.total": "35", "sales.s1.max": "30"})

	// The same goes for a package, and for a copy with cards of its own.
	document := data[map[string]any](t, other.Get(there).AssertOK())
	if document["form"] != "document" {
		t.Errorf("it has the form %v", document["form"])
	}
	packed := owner.Get(packages + "export?dashboard=" + strings.TrimPrefix(address, dashboards+"/")).AssertOK().Body
	contains(t, packed, `"form":"document"`)
	contains(t, packed, `"name":"The source of it"`)
	lacks(t, packed, cited)
	double := dashboards + "/" + ulidOf(t, owner.PostJSON(address+"/copies", map[string]any{"name": "Mine", "copyCards": true}).AssertStatus(http.StatusCreated).Body)
	owner.Delete(widgets + "/" + cited).AssertNoContent()
	numbersOf(t, owner.Get(double+"/figures"+inEnglish+"&mode=draft")).
		expect(t, "the copy", map[string]string{"sales.s1.total": "35", "sales.s1.max": "30"})
}

func TestADocumentOnPaperHasItsNumbers(t *testing.T) {
	settings, seen := printer(t)
	w := tell(t, settings)
	address, _ := reported(t, w.client, w.ana, w.dataset)
	owner := w.client.WithToken(w.ana.Token)
	owner.PostJSON(address+"/publish", nil).AssertOK()
	made := summaryOf(t, owner.PostJSON(address+"/exports", map[string]any{"locale": "en", "filters": map[string]string{"place": "north"}}).AssertStatus(http.StatusAccepted).Body)
	if made.Status != models.ExportReady {
		t.Fatalf("got %+v", made)
	}
	page := seen()
	contains(t, page, "We sold 5.")
	contains(t, page, "In north it was 5.")
	lacks(t, page, "The source of it")
}
