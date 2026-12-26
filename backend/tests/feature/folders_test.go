package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"slices"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

const folders = "/api/v1/collections"

type cabinet struct {
	*testing.T
	*laraveltest.Client
	ana, eva, gil, vic tests.Person // an owner, two editors and somebody who only reads
}

func filing(t *testing.T) *cabinet {
	t.Helper()
	client := tests.New(t, nil)
	c := &cabinet{T: t, Client: client, ana: tests.Join(t, client, "ana@example.com", models.Owner, nil)}
	c.eva = tests.Join(t, client, "eva@example.com", models.Editor, &c.ana.Organization)
	c.gil = tests.Join(t, client, "gil@example.com", models.Editor, &c.ana.Organization)
	c.vic = tests.Join(t, client, "vic@example.com", models.Viewer, &c.ana.Organization)

	return c
}

// folder makes one, inside of another or of none.
func (c *cabinet) folder(name, parent string) string {
	c.Helper()
	body := map[string]any{"name": name}
	if parent != "" {
		body["parentUlid"] = parent
	}

	return ulidOf(c.T, c.WithToken(c.ana.Token).PostJSON(folders, body).AssertStatus(http.StatusCreated).Body)
}

func (c *cabinet) board(name, folder string) string {
	c.Helper()

	return ulidOf(c.T, c.WithToken(c.ana.Token).PostJSON(dashboards, map[string]any{"name": name, "collectionUlid": folder}).
		AssertStatus(http.StatusCreated).Body)
}

// close lets only these people in, each one with a level.
func (c *cabinet) close(folder string, levels map[string]string) {
	c.Helper()
	users := []string{}
	for ulid := range levels {
		users = append(users, ulid)
	}
	c.WithToken(c.ana.Token).PutJSON(folders+"/"+folder+"/access", map[string]any{
		"restricted": true, "userIds": users, "userPermissions": levels,
	}).AssertOK()
}

func TestAFolderIsAsClosedAsTheOnesAroundIt(t *testing.T) {
	c := filing(t)
	outer := c.folder("Outer", "")
	middle := c.folder("Middle", outer)
	inner := c.folder("Inner", middle)
	board := c.board("Deep", inner)
	eva, vic := c.WithToken(c.eva.Token), c.WithToken(c.vic.Token)

	vic.Get(folders + "/" + inner).AssertOK()
	c.close(outer, map[string]string{c.eva.User.ULID: "view"})
	for _, url := range []string{folders + "/" + inner, dashboards + "/" + board, dashboards + "?collection=" + inner} {
		refused(t, vic.Get(url), http.StatusNotFound, "resource.not_found")
	}
	lacks(t, vic.Get(folders).AssertOK().Body, "Inner")
	lacks(t, vic.Get("/api/v1/search?q=Deep").AssertOK().Body, board)

	// To read the one around is to read what is in it, and not to change it.
	contains(t, eva.Get(folders+"/"+inner).AssertOK().Body, `"canEdit":false`)
	refused(t, eva.PatchJSON(dashboards+"/"+board, map[string]any{"name": "Mine"}), http.StatusForbidden, "auth.forbidden")
	refused(t, eva.PostJSON(folders, map[string]any{"name": "More", "parentUlid": inner}), http.StatusForbidden, "auth.forbidden")

	// A folder says less than the one around it, and never more.
	c.close(inner, map[string]string{c.eva.User.ULID: "manage", c.vic.User.ULID: "view"})
	contains(t, eva.Get(folders+"/"+inner).AssertOK().Body, `"canEdit":false`)
	refused(t, vic.Get(folders+"/"+inner), http.StatusNotFound, "resource.not_found")
	c.close(inner, map[string]string{})
	refused(t, eva.Get(dashboards+"/"+board), http.StatusNotFound, "resource.not_found")

	// Whoever manages the one around decides about the ones in it.
	c.close(outer, map[string]string{c.eva.User.ULID: "manage"})
	eva.Get(folders + "/" + middle + "/access").AssertOK()
	refused(t, c.WithToken(c.gil.Token).Get(folders+"/"+middle+"/access"), http.StatusNotFound, "resource.not_found")
}

func TestFoldersMakeNoCircle(t *testing.T) {
	c := filing(t)
	owner := c.WithToken(c.ana.Token)
	a := c.folder("A", "")
	b := c.folder("B", a)
	last := c.folder("C", b)
	for _, into := range []string{a, last} {
		refused(t, owner.PatchJSON(folders+"/"+a, map[string]any{"parentUlid": into}), http.StatusUnprocessableEntity, "validation.failed")
	}
	owner.PatchJSON(folders+"/"+last, map[string]any{"parentUlid": nil}).AssertOK()
	contains(t, owner.PatchJSON(folders+"/"+a, map[string]any{"parentUlid": last}).AssertOK().Body, `"parentUlid":"`+last+`"`)

	// There is an end to how deep they go, counting what comes along.
	for range 5 {
		last = c.folder("Deeper", b)
		b = last
	}
	refused(t, owner.PostJSON(folders, map[string]any{"name": "Too deep", "parentUlid": last}), http.StatusUnprocessableEntity, "validation.failed")
	other := c.folder("Other", c.folder("Top", ""))
	refused(t, owner.PatchJSON(folders+"/"+a, map[string]any{"parentUlid": other, "confirmAccess": true}), http.StatusUnprocessableEntity, "validation.failed")

	bia := tests.Join(t, c.Client, "bia@example.com", models.Owner, nil)
	refused(t, c.WithToken(bia.Token).PostJSON(folders, map[string]any{"name": "X", "parentUlid": a}), http.StatusNotFound, "resource.not_found")
	refused(t, c.WithToken(c.vic.Token).PostJSON(folders, map[string]any{"name": "X"}), http.StatusForbidden, "auth.forbidden")
}

func TestMovingDoesNotOpenWithoutAYes(t *testing.T) {
	c := filing(t)
	owner := c.WithToken(c.ana.Token)
	secret, team, open := c.folder("Secret", ""), c.folder("Team", ""), c.folder("Open", "")
	c.close(secret, map[string]string{c.eva.User.ULID: "edit"})
	c.close(team, map[string]string{c.eva.User.ULID: "edit", c.gil.User.ULID: "view"})
	board := dashboards + "/" + c.board("Pay", secret)
	eva := c.WithToken(c.eva.Token)

	asks := func(into any, details string) {
		t.Helper()
		answer := eva.PatchJSON(board, map[string]any{"name": "Changed", "collectionUlid": into})
		refused(t, answer, http.StatusConflict, "access.opens")
		contains(t, answer.Body, details)
		contains(t, owner.Get(board).AssertOK().Body, `"name":"Pay"`) // nothing was half done
	}
	asks(team, `"people":1`)
	asks(open, `"everybody":true,"people":2`)
	asks(nil, `"everybody":true,"people":2`)

	// What closes more, or as much, needs no yes.
	inner := c.folder("Inner", secret)
	eva.PatchJSON(board, map[string]any{"collectionUlid": inner}).AssertOK()
	eva.PatchJSON(board, map[string]any{"collectionUlid": secret}).AssertOK()

	eva.PatchJSON(board, map[string]any{"collectionUlid": team, "confirmAccess": true}).AssertOK()
	c.WithToken(c.gil.Token).Get(board).AssertOK()
	trail := owner.Get("/api/v1/organizations/current/audit?action=access_changed").AssertOK().Body
	contains(t, trail, `"moved":true`)

	// A folder takes along what is in it.
	c.board("Inside", inner)
	refused(t, owner.PatchJSON(folders+"/"+inner, map[string]any{"parentUlid": open}), http.StatusConflict, "access.opens")
	owner.PatchJSON(folders+"/"+inner, map[string]any{"parentUlid": open, "confirmAccess": true}).AssertOK()
	contains(t, c.WithToken(c.vic.Token).Get(dashboards).AssertOK().Body, "Inside")
}

func TestMovingManyIsAllOrNothing(t *testing.T) {
	c := filing(t)
	owner, eva := c.WithToken(c.ana.Token), c.WithToken(c.eva.Token)
	from, to, closed := c.folder("From", ""), c.folder("To", ""), c.folder("Closed", "")
	first, second, hidden := c.board("First", from), c.board("Second", from), c.board("Hidden", closed)
	c.close(closed, map[string]string{c.gil.User.ULID: "view"})
	item := func(kind, ulid string) map[string]string { return map[string]string{"type": kind, "ulid": ulid} }
	in := func(folder string) []string { return listed(t, c.Client, c.ana, dashboards+"?collection="+folder) }

	refused(t, eva.PostJSON(folders+"/move", map[string]any{
		"collectionUlid": to, "items": []any{item("dashboard", first), item("dashboard", hidden)},
	}), http.StatusNotFound, "resource.not_found")
	refused(t, c.WithToken(c.gil.Token).PostJSON(folders+"/move", map[string]any{
		"collectionUlid": to, "items": []any{item("dashboard", first), item("dashboard", hidden)}, "confirmAccess": true,
	}), http.StatusForbidden, "auth.forbidden")
	if got := in(from); len(got) != 2 {
		t.Errorf("some moved: %q", got)
	}
	body := map[string]any{"collectionUlid": to, "items": []any{item("dashboard", first), item("dashboard", hidden), item("collection", from)}}
	refused(t, owner.PostJSON(folders+"/move", body), http.StatusConflict, "access.opens")
	if got := in(from); len(got) != 2 {
		t.Errorf("some moved: %q", got)
	}
	body["confirmAccess"] = true
	contains(t, owner.PostJSON(folders+"/move", body).AssertOK().Body, `"count":3`)
	if got := in(to); !slices.Equal(got, []string{"First", "Hidden"}) {
		t.Errorf("moved %q", got)
	}
	contains(t, owner.Get(folders+"/"+from).AssertOK().Body, `"parentUlid":"`+to+`"`)
	refused(t, owner.PostJSON(folders+"/move", map[string]any{"items": []any{item("dashboard", first)}}), http.StatusUnprocessableEntity, "validation.failed")

	// Deleting many asks for the role that deleting one asks for.
	trash := map[string]any{"items": []any{item("dashboard", first), item("dashboard", second)}}
	refused(t, eva.PostJSON(folders+"/trash", trash), http.StatusForbidden, "auth.forbidden")
	refused(t, c.WithToken(c.vic.Token).PostJSON(folders+"/trash", trash), http.StatusForbidden, "auth.forbidden")
	bia := tests.Join(t, c.Client, "bia@example.com", models.Owner, nil)
	for _, what := range []string{"/trash", "/move"} {
		trash["collectionUlid"] = nil
		refused(t, c.WithToken(bia.Token).PostJSON(folders+what, trash), http.StatusNotFound, "resource.not_found")
	}
	owner.PostJSON(folders+"/trash", trash).AssertOK()
	if got := in(to); !slices.Equal(got, []string{"Hidden"}) {
		t.Errorf("left %q", got)
	}
}

func TestDeletingAFolderDoesNotOpenWhatIsInIt(t *testing.T) {
	c := filing(t)
	owner := c.WithToken(c.ana.Token)
	outer := c.folder("Outer", "")
	middle := c.folder("Middle", outer)
	inner := c.folder("Inner", middle)
	board := c.board("Deep", middle)
	c.close(outer, map[string]string{c.eva.User.ULID: "edit"})

	owner.Delete(folders + "/" + middle).AssertStatus(http.StatusNoContent)
	contains(t, owner.Get(dashboards+"/"+board).AssertOK().Body, `"name":"Outer"`)
	contains(t, owner.Get(folders+"/"+inner).AssertOK().Body, `"parentUlid":"`+outer+`"`)

	owner.Delete(folders + "/" + outer).AssertStatus(http.StatusNoContent)
	for _, url := range []string{dashboards + "/" + board, folders + "/" + inner} {
		refused(t, c.WithToken(c.eva.Token).Get(url), http.StatusNotFound, "resource.not_found")
		owner.Get(url).AssertOK()
	}
}

func TestAPersonalFolderIsOfOnePerson(t *testing.T) {
	c := filing(t)
	eva, owner := c.WithToken(c.eva.Token), c.WithToken(c.ana.Token)
	mine := ulidOf(t, eva.PostJSON(folders+"/mine", nil).AssertOK().Body)
	if again := ulidOf(t, eva.PostJSON(folders+"/mine", nil).AssertOK().Body); again != mine {
		t.Error("there are two")
	}
	contains(t, eva.Get(folders+"/"+mine).AssertOK().Body, `"you":true`)
	board := dashboards + "/" + ulidOf(t, eva.PostJSON(dashboards, map[string]any{"name": "Draft", "collectionUlid": mine}).
		AssertStatus(http.StatusCreated).Body)
	eva.PatchJSON(board, map[string]any{"description": "Still thinking"}).AssertOK()

	gil := c.WithToken(c.gil.Token)
	refused(t, gil.Get(folders+"/"+mine), http.StatusNotFound, "resource.not_found")
	refused(t, gil.Get(board), http.StatusNotFound, "resource.not_found")
	refused(t, gil.PostJSON(dashboards, map[string]any{"name": "X", "collectionUlid": mine}), http.StatusNotFound, "resource.not_found")
	refused(t, c.WithToken(c.vic.Token).PostJSON(folders+"/mine", nil), http.StatusForbidden, "auth.forbidden")

	// Nobody shares it, moves it or throws it away. What is in it goes out with a yes.
	for _, person := range []*tests.Person{&c.eva, &c.ana} {
		as := c.WithToken(person.Token)
		if status := as.PutJSON(folders+"/"+mine+"/access", map[string]any{"restricted": false}).Status; status == http.StatusOK {
			t.Error("the folder of a person was opened")
		}
		if status := as.PatchJSON(folders+"/"+mine, map[string]any{"parentUlid": nil}).Status; status == http.StatusOK {
			t.Error("the folder of a person was moved")
		}
	}
	refused(t, owner.Delete(folders+"/"+mine), http.StatusConflict, "version.conflict")
	refused(t, eva.PatchJSON(board, map[string]any{"collectionUlid": nil}), http.StatusConflict, "access.opens")

	// It stays closed when the person is not there any more.
	if _, err := db.Table("collections").WhereEq("ulid", mine).Update(c.Context(), db.Values{"person_id": nil}); err != nil {
		t.Fatal(err)
	}
	refused(t, gil.Get(board), http.StatusNotFound, "resource.not_found")
	owner.Get(board).AssertOK()
}

func TestOnlyAnAdministratorSaysWhatIsOfficial(t *testing.T) {
	c := filing(t)
	folder := folders + "/" + c.folder("Numbers", "")
	eva, owner := c.WithToken(c.eva.Token), c.WithToken(c.ana.Token)
	refused(t, eva.PatchJSON(folder, map[string]any{"official": true}), http.StatusForbidden, "auth.forbidden")
	refused(t, eva.PostJSON(folders, map[string]any{"name": "Mine", "official": true}), http.StatusForbidden, "auth.forbidden")
	contains(t, owner.PatchJSON(folder, map[string]any{"official": true}).AssertOK().Body, `"official":true`)
	refused(t, eva.PatchJSON(folder, map[string]any{"official": false}), http.StatusForbidden, "auth.forbidden")
	contains(t, eva.PatchJSON(folder, map[string]any{"name": "All numbers", "official": true}).AssertOK().Body, `"official":true`)
}

func TestTheFirstPageOfTheOrganization(t *testing.T) {
	c := filing(t)
	owner, vic := c.WithToken(c.ana.Token), c.WithToken(c.vic.Token)
	closed := c.folder("Closed", "")
	board := c.board("Start", closed)
	const home, settings = "/api/v1/governance/home", "/api/v1/organizations/current"
	begins := `"dashboard":"` + board + `"`

	refused(t, c.WithToken(c.eva.Token).PatchJSON(settings, map[string]any{"homeDashboardUlid": board}), http.StatusForbidden, "auth.forbidden")
	bia := tests.Join(t, c.Client, "bia@example.com", models.Owner, nil)
	refused(t, c.WithToken(bia.Token).PatchJSON(settings, map[string]any{"homeDashboardUlid": board}), http.StatusNotFound, "resource.not_found")
	owner.PatchJSON(settings, map[string]any{"homeDashboardUlid": board}).AssertOK()
	contains(t, owner.Get(home).AssertOK().Body, begins)
	lacks(t, vic.Get(home).AssertOK().Body, begins) // it was not published
	owner.PostJSON(dashboards+"/"+board+"/publish", nil).AssertOK()
	contains(t, vic.Get(home).AssertOK().Body, begins)
	c.close(closed, map[string]string{})
	lacks(t, vic.Get(home).AssertOK().Body, board)

	// Who only has the settings does not learn of a dashboard by choosing it, and still changes the rest.
	owner.PostJSON(groupsURL, map[string]any{"name": "Settings", "userIds": []string{c.eva.User.ULID}, "abilities": []string{"settings"}}).AssertStatus(http.StatusCreated)
	eva := c.WithToken(c.eva.Token)
	eva.PatchJSON(settings, map[string]any{"name": "North", "homeDashboardUlid": board}).AssertOK()
	owner.PatchJSON(settings, map[string]any{"homeDashboardUlid": nil}).AssertOK()
	refused(t, eva.PatchJSON(settings, map[string]any{"homeDashboardUlid": board}), http.StatusNotFound, "resource.not_found")
	lacks(t, owner.Get(home).AssertOK().Body, begins)
}

func TestACopyIsADraftWithNothingOfTheFirst(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	layout := map[string]any{"tabs": []any{}, "width": "fixed", "items": []any{map[string]any{
		"widget": w.widget, "x": 0, "y": 0, "w": 6, "h": 4, "bindings": map[string]any{"where": map[string]any{"target": "field", "field": "region"}},
	}}}
	owner.PatchJSON(w.board, map[string]any{"layout": layout, "filters": []any{map[string]any{"key": "where", "label": "Region", "type": "text"}}}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	owner.PostJSON(w.board+"/public-link", nil).AssertStatus(http.StatusCreated)

	type shown struct {
		Data struct {
			ULID             string `json:"ulid"`
			PublishedVersion *int   `json:"publishedVersion"`
			Layout           struct {
				Width string
				Items []struct {
					Widget   string
					Bindings map[string]any
				}
			}
			Filters []any
		}
	}
	copied := func(body map[string]any) shown {
		t.Helper()
		var answer shown
		text := owner.PostJSON(w.board+"/copies", body).AssertStatus(http.StatusCreated).Body
		if err := json.Unmarshal([]byte(text), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}

		return answer
	}
	same := copied(map[string]any{"name": "Again"})
	item := same.Data.Layout.Items[0]
	if same.Data.PublishedVersion != nil || item.Widget != w.widget || item.Bindings["where"] == nil || len(same.Data.Filters) != 1 || same.Data.Layout.Width != "fixed" {
		t.Errorf("got %+v", same)
	}
	for _, more := range []string{"public_links", "embed_tokens", "dashboard_subscriptions", "dashboard_versions"} {
		id, err := db.Table("dashboards").WhereEq("ulid", same.Data.ULID).Value[int64](w.client.Context(), "id")
		if err != nil {
			t.Fatal(err)
		}
		if count, err := db.Table(more).WhereEq("dashboard_id", id).Count(w.client.Context()); err != nil || count != 0 {
			t.Errorf("%s: %d, %v", more, count, err)
		}
	}
	own := copied(map[string]any{"name": "Own", "copyCards": true}).Data.Layout.Items[0]
	if own.Widget == w.widget || own.Bindings["where"] == nil {
		t.Errorf("got %+v", own)
	}
	owner.PatchJSON(widgets+"/"+own.Widget, map[string]any{"name": "Mine now"}).AssertOK()
	lacks(t, owner.Get(widgets+"/"+w.widget).AssertOK().Body, "Mine now")

	copies := owner.PostJSON(widgets+"/copies", map[string]any{"widgets": []string{w.widget}}).AssertStatus(http.StatusCreated).Body
	contains(t, copies, `"`+w.widget+`":"`)

	byAgent := connected(t, w.client, w.ana).must("duplicate_dashboard", map[string]any{"dashboardUlid": same.Data.ULID, "name": "By an agent"})
	contains(t, owner.Get(dashboards+"/"+byAgent["dashboard"].(map[string]any)["ulid"].(string)).AssertOK().Body, `"name":"By an agent"`)

	viewer := tests.Join(t, w.client, "vic@example.com", models.Viewer, &w.ana.Organization)
	other := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	refused(t, w.client.WithToken(viewer.Token).PostJSON(w.board+"/copies", map[string]any{"name": "X"}), http.StatusForbidden, "auth.forbidden")
	refused(t, w.client.WithToken(viewer.Token).PostJSON(widgets+"/copies", map[string]any{"widgets": []string{w.widget}}), http.StatusForbidden, "auth.forbidden")
	refused(t, w.client.WithToken(other.Token).PostJSON(w.board+"/copies", map[string]any{"name": "X"}), http.StatusNotFound, "resource.not_found")
	contains(t, w.client.WithToken(other.Token).PostJSON(widgets+"/copies", map[string]any{"widgets": []string{w.widget}}).
		AssertStatus(http.StatusCreated).Body, `"copies":{}`)

	// A copy does not take a dashboard out of a closed folder without a yes.
	folder := ulidOf(t, owner.PostJSON(folders, map[string]any{"name": "Closed"}).AssertStatus(http.StatusCreated).Body)
	owner.PutJSON(folders+"/"+folder+"/access", map[string]any{
		"restricted": true, "userIds": []string{w.eva.User.ULID}, "userPermissions": map[string]string{w.eva.User.ULID: "view"},
	}).AssertOK()
	owner.PatchJSON(w.board, map[string]any{"collectionUlid": folder}).AssertOK()
	eva := w.client.WithToken(w.eva.Token)
	refused(t, eva.PostJSON(w.board+"/copies", map[string]any{"name": "X"}), http.StatusForbidden, "auth.forbidden")
	refused(t, eva.PostJSON(w.board+"/copies", map[string]any{"name": "X", "collectionUlid": nil}), http.StatusConflict, "access.opens")
	eva.PostJSON(w.board+"/copies", map[string]any{"name": "X", "collectionUlid": nil, "confirmAccess": true}).AssertStatus(http.StatusCreated)
}

func TestWhatNobodyUses(t *testing.T) {
	w := tell(t, nil)
	ctx := w.client.Context()
	owner := w.client.WithToken(w.ana.Token)
	loose := w.make(overDays(w.dataset.ULID))
	seen := ulidOf(t, owner.PostJSON(dashboards, map[string]any{"name": "Seen"}).AssertStatus(http.StatusCreated).Body)
	for _, table := range []string{"dashboards", "widgets", "datasets"} {
		if _, err := db.Table(table).Update(ctx, db.Values{"updated_at": date.Now(ctx).AddDate(0, 0, -200)}); err != nil {
			t.Fatal(err)
		}
	}
	board, err := model.Query[models.Dashboard]().WhereEq("ulid", seen).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	view := models.UsageEvent{
		OrganizationID: w.ana.Organization.ID, Channel: models.PublicChannel, Kind: "dashboard_view",
		SubjectType: models.DashboardKind, SubjectID: board.ID, OccurredAt: date.Now(ctx).Add(-48 * time.Hour),
	}
	if err := model.Create(ctx, &view); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("usage_events").Where("id", "<>", view.ID).Delete(ctx); err != nil {
		t.Fatal(err)
	}

	found := owner.Get(folders + "/unused?days=90").AssertOK().Body
	contains(t, found, `"counting":true`)
	contains(t, found, `"ulid":"`+loose+`"`)
	for name, used := range map[string]string{"visited": seen, "on a dashboard": w.widget, "asked by a card": w.dataset.ULID} {
		if lacks(t, found, `"ulid":"`+used+`"`); t.Failed() {
			t.Log(name)
		}
	}
	other := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	contains(t, w.client.WithToken(other.Token).Get(folders+"/unused").AssertOK().Body, `"items":[]`)
	viewer := tests.Join(t, w.client, "vic@example.com", models.Viewer, &w.ana.Organization)
	refused(t, w.client.WithToken(viewer.Token).Get(folders+"/unused"), http.StatusForbidden, "auth.forbidden")
}
