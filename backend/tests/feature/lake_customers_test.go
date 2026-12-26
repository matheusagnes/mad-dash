package feature_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"app/engine/lake"
	"app/models"
	"app/services"
	"app/tenant"
	"app/tests"
)

// shoreline is a clientele with a lake: one table came from the database of Kilo, and the other from
// one of the organization itself.
type shoreline struct {
	*clientele
	lake           models.DataSource
	kilos, commons string // models
	kilo, common   string // cards that anybody of the team may use
}

func openShoreline(t *testing.T) *shoreline {
	t.Helper()
	a := openClientele(t, map[string]string{"MD_LAKE_ROOT": t.TempDir(), "MD_LAKE_SOCKET": pretend(t, `
		CREATE TABLE kilosales (id INTEGER, region TEXT, total INTEGER);
		INSERT INTO kilosales VALUES (1, 'kiloport', 1200), (2, 'kilotown', 3400);
		CREATE TABLE places (id INTEGER, region TEXT, total INTEGER);
		INSERT INTO places VALUES (1, 'kiloport', 1), (2, 'kilotown', 1)`)})
	s := &shoreline{clientele: a}
	fields := []lake.Field{{Name: "id", Type: lake.Integer}, {Name: "region", Type: lake.Text}, {Name: "total", Type: lake.Integer}}
	house := connect(t, a.client, a.ana, func(source *models.DataSource) { source.Name = "House" })
	inLake(t, a.client, a.kilo.source, "kilosales", fields...)
	inLake(t, a.client, house, "places", fields...)
	s.lake = connect(t, a.client, a.ana, asLake)
	home := tenant.WithOrganization(a.client.Context(), &a.ana.Organization)
	if err := services.From(home).Databases.Remember(home, &s.lake); err != nil {
		t.Fatal(err)
	}
	of := func(table string) (dataset, card string) {
		definition := sales()
		definition["tables"] = []any{map[string]any{"alias": "o", "name": table}}
		_, made := modeled(t, a.client, a.ana, s.lake, definition)

		return made.ULID, a.made(widgets, map[string]any{"name": table, "kind": "model", "datasetUlid": made.ULID, "spec": tableOf("region", "revenue")})
	}
	s.kilos, s.kilo = of("kilosales")
	s.commons, s.common = of("places")
	if t.Failed() {
		t.FailNow()
	}

	return s
}

// board is a published dashboard in a collection, or in none.
func (s *shoreline) board(name, collection string, cards ...string) string {
	s.t.Helper()
	url := arranged(s.t, s.client, s.ana, name, cards...)
	if collection != "" {
		s.owner.PatchJSON(url, map[string]any{"collectionUlid": collection, "confirmAccess": true}).AssertOK()
	}
	s.owner.PostJSON(url+"/publish", nil).AssertOK()

	return url
}

func TestATableCopiedFromACustomerIsOnlyForItsTeam(t *testing.T) {
	s := openShoreline(t)
	eva, bob := s.as(s.eva), s.as(s.bob)
	contains(t, eva.Get(widgets+"/"+s.kilo+"/render").AssertOK().Body, "kiloport")
	contains(t, eva.Get("/api/v1/lake/tables").AssertOK().Body, `"kilosales"`)
	// It is one data source, and Bob sees what the organization has there.
	contains(t, bob.Get(widgets+"/"+s.common+"/render").AssertOK().Body, `"rows":[{`)
	for name, person := range map[string]tests.Person{"the team of another customer": s.bob, "the team of none": s.carl} {
		refused(t, s.as(person).Get(widgets+"/"+s.kilo+"/render"), http.StatusForbidden, "auth.forbidden")
		s.silentAbout(name, s.as(person).Get("/api/v1/lake/tables").AssertOK().Body, "kilo")
		s.silentAbout(name, s.as(person).Get("/api/v1/metadata/datasources/"+s.lake.ULID+"/tables").Body, "kilo")
	}
}

func TestAQuestionJoinsTwoTablesOfTheLake(t *testing.T) {
	s := openShoreline(t)
	ask := map[string]any{"kind": "model", "datasetUlid": s.commons, "spec": joinedTo(map[string]any{"model": s.kilos}, "region", "region")}
	body := s.as(s.eva).PostJSON(widgets+"/preview", ask).AssertOK().Body
	contains(t, body, "kiloport")
	contains(t, body, "kilotown")
	answer := s.as(s.bob).PostJSON(widgets+"/preview", ask)
	if answer.Status < 400 || strings.Contains(answer.Body, "kiloport") {
		t.Errorf("Bob got %d %s", answer.Status, answer.Body)
	}

	// The table is hidden in what is joined too, when it goes out.
	card := s.made(widgets, map[string]any{"name": "Both", "kind": "model", "datasetUlid": s.commons, "spec": ask["spec"]})
	contains(t, s.as(s.eva).Get(widgets+"/"+card+"/render").AssertOK().Body, "kiloport")
	refused(t, s.as(s.bob).Get(widgets+"/"+card+"/render"), http.StatusForbidden, "auth.forbidden")
	refused(t, s.owner.PostJSON(s.board("Of Zulu", s.zulu.collection, card)+"/public-link", nil), http.StatusUnprocessableEntity, "lake.other_customer")
	s.owner.PostJSON(s.board("Of Kilo", s.clientele.kilo.collection, card)+"/public-link", nil).AssertStatus(http.StatusCreated)
}

func TestWhatWasCopiedFromACustomerOnlyGoesOutInItsDashboards(t *testing.T) {
	s := openShoreline(t)
	kilo := s.clientele.kilo
	subscribed := map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"board@example.com"}}
	alerted := map[string]any{"metricPath": "revenue", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"ops@example.com"}}

	// An administrator reads everything, and still shows it to nobody else.
	for name, collection := range map[string]string{"another customer": s.zulu.collection, "no customer": ""} {
		t.Run(name, func(t *testing.T) {
			board := s.board("For "+name, collection, s.kilo)
			for _, try := range []struct {
				path string
				body any
			}{{"/public-link", nil}, {"/embed-token", nil}, {"/subscriptions", subscribed}} {
				refused(t, s.owner.PostJSON(board+try.path, try.body), http.StatusUnprocessableEntity, "lake.other_customer")
			}
			// What the organization has in the lake is another matter.
			s.owner.PostJSON(s.board("Common for "+name, collection, s.common)+"/public-link", nil).AssertStatus(http.StatusCreated)
		})
	}
	refused(t, s.owner.PostJSON(widgets+"/"+s.kilo+"/alerts", alerted), http.StatusUnprocessableEntity, "lake.other_customer")

	own := s.board("For Kilo", kilo.collection, s.kilo)
	s.owner.PostJSON(own+"/public-link", nil).AssertStatus(http.StatusCreated)
	s.owner.PostJSON(own+"/subscriptions", subscribed).AssertStatus(http.StatusCreated)
	s.owner.PatchJSON(widgets+"/"+s.kilo, map[string]any{"collectionUlid": kilo.collection, "confirmAccess": true}).AssertOK()
	s.owner.PostJSON(widgets+"/"+s.kilo+"/alerts", alerted).AssertStatus(http.StatusCreated)
}

// TestWhatWasAlreadyOutsideShowsNothingOfAnotherCustomer puts the card in a dashboard that has a link,
// a token and a subscription.
func TestWhatWasAlreadyOutsideShowsNothingOfAnotherCustomer(t *testing.T) {
	s := openShoreline(t)
	s.owner.PostJSON(s.zulu.board+"/subscriptions", map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"board@example.com"}}).AssertStatus(http.StatusCreated)
	s.owner.PatchJSON(s.zulu.board, map[string]any{"layout": showing(s.zulu.card, s.common, s.kilo)}).AssertOK()
	s.owner.PostJSON(s.zulu.board+"/publish", nil).AssertOK()

	link, token := s.client.WithToken(""), s.client.WithToken(s.zulu.token)
	for name, answer := range map[string]string{
		"the link":  link.Get(public + s.zulu.link + "/widgets/" + s.kilo + "/render").Body,
		"the token": token.Get(embed + "/widgets/" + s.kilo + "/render").Body,
	} {
		contains(t, answer, `"error"`)
		s.silentAbout(name, answer, "kilo")
	}
	contains(t, link.Get(public+s.zulu.link+"/widgets/"+s.common+"/render").AssertOK().Body, `"rows":[{`)

	s.client.Travel(31 * time.Minute)
	s.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
	for _, email := range s.mails.Emails() {
		if email.HasTo("board@example.com") {
			t.Errorf("%s left with something of another customer", email.Subject)
		}
	}
}

func TestThePeopleOfACustomerSeeTheCardAndNotTheLake(t *testing.T) {
	s := openShoreline(t)
	kilo := s.clientele.kilo
	pia := s.as(s.pia)
	board := s.board("For Kilo", kilo.collection, s.kilo, s.common)
	for _, one := range []string{widgets + "/" + s.kilo, "/api/v1/datasets/" + s.kilos} {
		s.owner.PatchJSON(one, map[string]any{"collectionUlid": kilo.collection, "confirmAccess": true}).AssertOK()
	}
	pia.Get(board).AssertOK()
	refused(t, pia.Get(rendered(s.kilo, board)), http.StatusNotFound, "resource.not_found")

	// Nothing to confirm: a table of the lake opens with the connection that it came from.
	groups := []string{s.group(kilo, "people").ULID, s.group(kilo, "team").ULID, s.group(s.zulu, "people").ULID}
	s.owner.PutJSON("/api/v1/datasources/"+s.lake.ULID+"/access", map[string]any{"restricted": true, "groupIds": groups}).AssertOK()
	contains(t, pia.Get(rendered(s.kilo, board)).AssertOK().Body, "kiloport")
	lacks(t, pia.Get(rendered(s.common, board)).Body, `"rows":[{`)
	refused(t, s.as(s.quin).Get(rendered(s.kilo, board)), http.StatusNotFound, "resource.not_found")

	for _, address := range []string{"/api/v1/lake", "/api/v1/lake/tables", "/api/v1/datasources", "/api/v1/datasources/" + s.lake.ULID, "/api/v1/metadata/datasources/" + s.lake.ULID + "/tables"} {
		answer := pia.Get(address)
		lacks(t, answer.Body, `"Lake"`)
		s.silentAbout(address, answer.Body, "kilosales")
	}
	refused(t, pia.Get("/api/v1/lake"), http.StatusNotFound, "resource.not_found")
}

// TestWhatOthersHaveInTheLakeClosesNothingElse is the everyday of who works for some customers: the
// lake has a table of another one, and what they do has nothing to do with it.
func TestWhatOthersHaveInTheLakeClosesNothingElse(t *testing.T) {
	s := openShoreline(t)
	bob, zulu := s.as(s.bob), s.zulu
	packing := func(board string) string {
		return "/api/v1/solution-packages/export?dashboard=" + strings.TrimPrefix(board, dashboards+"/")
	}

	files := unpacked(t, bob.Get(code+"archive").AssertOK())
	contains(t, files, "zulu sales")
	contains(t, files, "table: places")
	s.silentAbout("the files of the models", files, "kilo")
	contains(t, unpacked(t, s.as(s.eva).Get(code+"archive").AssertOK()), "kilosales")

	contains(t, bob.Get(packing(zulu.board)).AssertOK().Body, "zulu card")
	bob.Get(packing(s.board("Common", "", s.common))).AssertOK()
	mixed := s.board("Mixed", "", s.common, s.kilo)
	answer := bob.Get(packing(mixed))
	refused(t, answer, http.StatusForbidden, "auth.forbidden")
	s.silentAbout("a package that is refused", answer.Body, "kilosales", "kiloport")
	contains(t, s.as(s.eva).Get(packing(mixed)).AssertOK().Body, "kilosales")

	// A version says what its cards ask, unless it has something of the lake.
	contains(t, bob.Get(zulu.board+"/versions/1").AssertOK().Body, `"spec":{`)
	lacks(t, bob.Get(mixed+"/versions/1").AssertOK().Body, `"spec":{`)
	contains(t, s.as(s.eva).Get(mixed+"/versions/1").AssertOK().Body, `"spec":{`)

	// How the subscription of somebody else went is told, unless it may be about the other table.
	daily := map[string]any{"scheduleKind": "daily", "hour": 11, "recipients": []string{"board@example.com"}}
	for board, told := range map[string]bool{zulu.board: true, s.board("Lake of Zulu", zulu.collection, s.common): false} {
		sent := s.made(board+"/subscriptions", daily)
		s.owner.PostJSON(board+"/subscriptions/"+sent+"/send", nil).AssertStatus(http.StatusAccepted)
		body := bob.Get(board + "/subscriptions").AssertOK().Body
		if strings.Contains(body, `"delivery":null`) == told {
			t.Errorf("Bob should hear how it went (%v), and got %s", told, body)
		}
	}
}
