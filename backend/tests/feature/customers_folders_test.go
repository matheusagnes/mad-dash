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

// inner makes a collection inside of another one.
func (a *clientele) inner(as *laraveltest.Client, name, parent string) string {
	a.t.Helper()

	return ulidOf(a.t, as.PostJSON(folders, map[string]any{"name": name, "parentUlid": parent}).AssertStatus(http.StatusCreated).Body)
}

// shown makes a published dashboard with one card in a collection.
func (a *clientele) shown(name, folder, dataset string) string {
	a.t.Helper()
	card := a.made(widgets, map[string]any{"name": name + " card", "kind": "model", "datasetUlid": dataset, "collectionUlid": folder, "spec": tableOf("region", "revenue")})
	board := a.made(dashboards, map[string]any{"name": name, "collectionUlid": folder})
	a.owner.PatchJSON(dashboards+"/"+board, map[string]any{"layout": map[string]any{
		"version": 2, "tabs": []any{}, "items": []any{map[string]any{"id": "i1", "widget": card, "x": 0, "y": 0, "w": 6, "h": 4}},
	}}).AssertOK()
	a.owner.PostJSON(dashboards+"/"+board+"/publish", nil).AssertOK()

	return dashboards + "/" + board
}

func (a *clientele) sees(person *laraveltest.Client, url string, want bool) {
	a.t.Helper()
	if answer := person.Get(url); want && answer.Status != http.StatusOK || !want && answer.Status != http.StatusNotFound {
		a.t.Errorf("%s answers %d, and it should be seen: %t", url, answer.Status, want)
	}
}

func TestACollectionIsOfTheCustomerOfTheOneAroundIt(t *testing.T) {
	a := openClientele(t, nil)
	eva, pia, quin, carl := a.as(a.eva), a.as(a.pia), a.as(a.quin), a.as(a.carl)
	child := a.inner(eva, "Child", a.kilo.collection)
	grandchild := a.inner(eva, "Grandchild", child)
	board := a.shown("Deep", grandchild, a.kilo.dataset)
	for _, folder := range []string{child, grandchild} {
		contains(t, a.owner.Get(folders+"/"+folder).AssertOK().Body, `"restricted":true`)
		contains(t, a.owner.Get(folders+"/"+folder).AssertOK().Body, `"name":"KILO"`)
		a.sees(pia, folders+"/"+folder, true)
		a.sees(quin, folders+"/"+folder, false)
		a.sees(carl, folders+"/"+folder, false)
	}
	a.sees(pia, board, true)
	a.sees(quin, board, false)

	// It says nothing else about whose it is.
	refused(t, a.owner.PostJSON(folders, map[string]any{"name": "X", "parentUlid": child, "customerUlid": a.zulu.ulid}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PatchJSON(folders+"/"+child, map[string]any{"customerUlid": a.zulu.ulid}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PatchJSON(folders+"/"+child, map[string]any{"customerUlid": nil}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, a.owner.PutJSON(folders+"/"+child+"/access", map[string]any{"restricted": false, "userIds": []string{}}), http.StatusUnprocessableEntity, "validation.failed")

	// What is in the trash goes along, and comes back as of the new one.
	a.owner.Delete(folders + "/" + grandchild).AssertNoContent()
	a.sees(eva, board, false)
	a.owner.PatchJSON(folders+"/"+a.kilo.collection, map[string]any{"customerUlid": a.zulu.ulid}).AssertOK()
	a.owner.PostJSON("/api/v1/trash/collection/"+grandchild+"/restore", nil).AssertOK()
	a.sees(pia, folders+"/"+grandchild, false)
	a.sees(pia, board, false)
	a.sees(quin, folders+"/"+grandchild, true)
	a.sees(quin, folders+"/"+child, true)
}

func TestWhoMovesAskedAboutThePeopleOfCustomers(t *testing.T) {
	a := openClientele(t, nil)
	a.owner.PutJSON(folders+"/"+a.kilo.collection+"/access", map[string]any{
		"restricted": true, "userIds": []string{a.carl.User.ULID}, "userPermissions": map[string]string{a.carl.User.ULID: "edit"},
	}).AssertOK()
	board := a.shown("Plain", "", a.kilo.dataset)
	into := map[string]any{"collectionUlid": a.kilo.collection}
	eva, carl, pia := a.as(a.eva), a.as(a.carl), a.as(a.pia)

	// Pia and Ruth are of the customer. Nobody of the house sees more there than now.
	for _, who := range []*laraveltest.Client{a.owner, eva} {
		answer := who.PatchJSON(board, into)
		refused(t, answer, http.StatusConflict, "access.opens")
		contains(t, answer.Body, `"details":{"people":0,"customers":[{"name":"KILO","people":2}]}`)
	}
	unnamed := carl.PatchJSON(board, into)
	contains(t, unnamed.Body, `"customers":[{"people":2}]`)
	a.silentAbout("the question to Carl", unnamed.Body, "kilo")
	a.sees(pia, board, false)
	many := map[string]any{"collectionUlid": a.kilo.collection, "items": []any{map[string]any{"type": "dashboard", "ulid": strings.TrimPrefix(board, dashboards+"/")}}}
	contains(t, eva.PostJSON(folders+"/move", many).AssertStatus(http.StatusConflict).Body, `"customers":[{"name":"KILO","people":2}]`)

	into["confirmAccess"] = true
	eva.PatchJSON(board, into).AssertOK()
	a.sees(pia, board, true)
	contains(t, a.owner.Get(trail+"?action=access_changed").AssertOK().Body, `"customerPeople":2`)

	// Something new was never closed to anybody, so there is nothing to ask.
	eva.PostJSON(dashboards, map[string]any{"name": "New", "collectionUlid": a.kilo.collection}).AssertStatus(http.StatusCreated)
}

func TestACollectionThatChangesItsCustomerIsMovedByAnAdministrator(t *testing.T) {
	a := openClientele(t, nil)
	shared := connect(t, a.client, a.ana, func(s *models.DataSource) { s.Name = "Everybody" })
	_, dataset := modeled(t, a.client, a.ana, shared, sales())
	outer := a.made(folders, map[string]any{"name": "Outer"})
	deep := a.inner(a.owner, "Deep", a.inner(a.owner, "Middle", outer))
	board := a.shown("Common", deep, dataset.ULID)
	eva, pia := a.as(a.eva), a.as(a.pia)
	move := func(who *laraveltest.Client, folder string, parent any, confirmed bool) (int, string) {
		answer := who.PatchJSON(folders+"/"+folder, map[string]any{"parentUlid": parent, "confirmAccess": confirmed})

		return answer.Status, answer.Body
	}

	// To give it away is to open the cards of the ones in it too.
	people := a.group(a.kilo, "people").ULID
	give := map[string]any{"restricted": true, "groupIds": []string{people}}
	answer := a.owner.PutJSON(folders+"/"+outer+"/access", give)
	refused(t, answer, http.StatusUnprocessableEntity, "validation.failed")
	contains(t, answer.Body, `"reason":"shared_rows"`)
	contains(t, answer.Body, `"name":"Everybody"`)
	a.owner.PutJSON(folders+"/"+outer+"/access", map[string]any{"restricted": true, "groupIds": []string{people}, "confirmShared": true}).AssertOK()
	a.sees(pia, board, true) // the ones in it say nothing else
	a.owner.PutJSON(folders+"/"+outer+"/access", map[string]any{"restricted": false, "groupIds": []string{}}).AssertOK()
	a.sees(pia, board, false)

	if status, body := move(eva, outer, a.kilo.collection, true); status != http.StatusForbidden {
		t.Errorf("an editor gives a collection to a customer: %d %s", status, body)
	}
	status, body := move(a.owner, outer, a.kilo.collection, false)
	if status != http.StatusConflict || !strings.Contains(body, `"customers":[{"name":"KILO","people":2}]`) || !strings.Contains(body, `"shared":[{"dataSource":{"ulid":"`+shared.ULID) {
		t.Errorf("the question is %d %s", status, body)
	}
	if status, body = move(a.owner, outer, a.kilo.collection, true); status != http.StatusOK {
		t.Fatalf("it does not move: %d %s", status, body)
	}
	contains(t, a.owner.Get(folders+"/"+deep).AssertOK().Body, `"name":"KILO"`)
	a.sees(pia, board, true)
	a.sees(a.as(a.carl), board, false)
	contains(t, a.owner.Get(trail+"?action=access_changed").AssertOK().Body, `"shared":1`)

	// In no other one it is still of the customer, and the team may do that.
	if status, body = move(eva, outer, nil, false); status != http.StatusOK || !strings.Contains(body, `"name":"KILO"`) {
		t.Errorf("out of the other: %d %s", status, body)
	}
	a.sees(pia, board, true)
	house := a.made(folders, map[string]any{"name": "House"})
	if status, body = move(eva, outer, house, true); status != http.StatusForbidden {
		t.Errorf("an editor takes a collection from a customer: %d %s", status, body)
	}
	if status, body = move(a.owner, outer, house, true); status != http.StatusOK || strings.Contains(body, "KILO") {
		t.Errorf("to the house: %d %s", status, body)
	}
	a.sees(pia, board, false)
	a.sees(eva, board, false) // what was of a customer stays closed until somebody opens it
}

// TestThePathOfACollectionHasOnlyWhatOpens is for a person of a customer.
func TestThePathOfACollectionHasOnlyWhatOpens(t *testing.T) {
	a := openClientele(t, nil)
	pia := a.as(a.pia)
	give := func(folder string, groups ...string) {
		t.Helper()
		a.owner.PutJSON(folders+"/"+folder+"/access", map[string]any{"restricted": true, "groupIds": append([]string{}, groups...)}).AssertOK()
	}
	people := a.group(a.kilo, "people").ULID
	house := a.made(folders, map[string]any{"name": "The house"})
	given := a.inner(a.owner, "Given", house)
	middle := a.inner(a.owner, "Closed middle", given)
	last := a.inner(a.owner, "Last", middle)
	give(given, people)
	a.sees(pia, folders+"/"+house, false)
	contains(t, pia.Get(folders+"/"+given).AssertOK().Body, `"parentUlid":null`)
	a.sees(pia, folders+"/"+last, true)

	give(middle)
	give(last, people)
	for _, folder := range []string{house, middle, last} { // one that is closed closes the ones in it
		a.sees(pia, folders+"/"+folder, false)
	}
	a.silentAbout("the list of collections", pia.Get(folders).AssertOK().Body, "the house", "closed middle", house, middle)
	refused(t, pia.PostJSON(folders+"/mine", nil), http.StatusNotFound, "resource.not_found")
}

func TestTheCardsOfOneDashboardGoWithIt(t *testing.T) {
	c := filing(t)
	owner := c.WithToken(c.ana.Token)
	source := connect(t, c.Client, c.ana, nil)
	_, dataset := modeled(t, c.Client, c.ana, source, sales())
	first, second := c.folder("First", ""), c.folder("Second", "")
	board := c.board("Board", first)
	own := ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "Only here", "kind": "model", "datasetUlid": dataset.ULID, "dashboardUlid": board, "spec": tableOf("region", "revenue"),
	}).AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(dashboards+"/"+board, map[string]any{"layout": map[string]any{
		"version": 2, "tabs": []any{}, "items": []any{map[string]any{"id": "i1", "widget": own, "x": 0, "y": 0, "w": 6, "h": 4}},
	}}).AssertOK()
	row := func(ulid string) models.Widget {
		t.Helper()
		found, err := tenant.Unscoped[models.Widget]("a test").WithTrashed().WhereEq("ulid", ulid).First(c.Context())
		if err != nil {
			t.Fatal(err)
		}

		return found
	}

	// The copy cannot show it, so it has another one even when nobody asks for new cards.
	copied := owner.PostJSON(dashboards+"/"+board+"/copies", map[string]any{"name": "Copy", "collectionUlid": second}).AssertStatus(http.StatusCreated)
	lacks(t, copied.Body, own)
	copies, err := tenant.Unscoped[models.Widget]("a test").WhereEq("name", "Only here").Where("ulid", "<>", own).Get(c.Context())
	if err != nil || len(copies) != 1 {
		t.Fatalf("%d new cards: %v", len(copies), err)
	}
	contains(t, copied.Body, copies[0].ULID)
	if new, old := copies[0], row(own); new.DashboardID == nil || *new.DashboardID == *old.DashboardID || *new.CollectionID == *old.CollectionID {
		t.Errorf("the new card is of %v in %v, and the old one of %v in %v", new.DashboardID, new.CollectionID, old.DashboardID, old.CollectionID)
	}
	owner.PostJSON(dashboards+"/"+ulidOf(t, copied.Body)+"/publish", nil).AssertOK()

	// In another tab of the same dashboard it is still only of it.
	owner.PostJSON(widgets+"/copies", map[string]any{"widgets": []string{own}}).AssertStatus(http.StatusCreated)
	same, err := tenant.Unscoped[models.Widget]("a test").WhereEq("dashboard_id", *row(own).DashboardID).Get(c.Context())
	if err != nil || len(same) != 2 {
		t.Errorf("the dashboard has %d cards of its own: %v", len(same), err)
	}

	// It is in no list, and still has a name for who asks by it and may see it.
	lacks(t, owner.Get(widgets).AssertOK().Body, own)
	gil := c.WithToken(c.gil.Token)
	contains(t, gil.Get(widgets+"?ulids="+own+","+dataset.ULID).AssertOK().Body, `"name":"Only here"`)
	c.close(first, map[string]string{c.eva.User.ULID: "view"})
	lacks(t, gil.Get(widgets+"?ulids="+own).AssertOK().Body, "Only here")
	bia := tests.Join(t, c.Client, "bia@example.com", models.Owner, nil)
	lacks(t, c.WithToken(bia.Token).Get(widgets+"?ulids="+own).AssertOK().Body, "Only here")

	item := func(kind, ulid string) map[string]any {
		return map[string]any{"collectionUlid": second, "items": []any{map[string]any{"type": kind, "ulid": ulid}}}
	}
	refused(t, owner.PostJSON(folders+"/move", item("widget", own)), http.StatusUnprocessableEntity, "validation.failed")
	into := item("dashboard", board)
	into["confirmAccess"] = true
	owner.PostJSON(folders+"/move", into).AssertOK()
	if *row(own).CollectionID != *copies[0].CollectionID {
		t.Error("the card stayed in the folder that the dashboard left")
	}
	owner.PostJSON(folders+"/trash", item("dashboard", board)).AssertOK()
	if row(own).DeletedAt == nil {
		t.Error("the card is not in the trash with its dashboard")
	}
}
