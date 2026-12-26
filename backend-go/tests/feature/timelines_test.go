package feature_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/engine/block"
	"app/models"
	"app/tenant"
	"app/tests"
	"app/timelines"
)

const timelinesURL = "/api/v1/timelines"

// board stores a dashboard in a collection, or in none.
func board(t *testing.T, client *laraveltest.Client, of tests.Person, name string, collection *int64) models.Dashboard {
	t.Helper()
	dashboard := models.Dashboard{OrganizationID: of.Organization.ID, Name: name, Slug: name, Layout: "{}", Filters: "[]", CollectionID: collection}
	if err := model.Create(client.Context(), &dashboard); err != nil {
		t.Fatal(err)
	}

	return dashboard
}

// inside is the context of a request of the person.
func inside(client *laraveltest.Client, person tests.Person) context.Context {
	membership := person.Membership
	organization := client.Find[models.Organization](person.Organization.ID)
	membership.Organization = &organization

	return tenant.WithMembership(client.Context(), &membership)
}

func restrict(t *testing.T, client *laraveltest.Client, as tests.Person, collection string, level string, who ...tests.Person) {
	t.Helper()
	ulids, levels := []string{}, map[string]string{}
	for _, person := range who {
		ulids = append(ulids, person.User.ULID)
		levels[person.User.ULID] = level
	}
	client.WithToken(as.Token).PutJSON("/api/v1/collections/"+collection+"/access", map[string]any{
		"restricted": true, "userIds": ulids, "userPermissions": levels,
	}).AssertOK()
}

func TestATimelineIsAsHiddenAsWhatItIsAbout(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	folder := filed(t, client, ana, "Finance")
	collection, err := model.Query[models.Collection]().WhereEq("ulid", folder).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	dashboard := board(t, client, ana, "payroll", &collection.ID)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, sales())

	urls, events := map[string]string{}, map[string]string{}
	for name, about := range map[string]map[string]any{
		"Everywhere": {}, "Payroll": {"dashboard": dashboard.ULID}, "Sales": {"dataset": dataset.ULID},
	} {
		about["name"] = name
		urls[name] = timelinesURL + "/" + ulidOf(t, owner.PostJSON(timelinesURL, about).AssertStatus(http.StatusCreated).Body)
		events[name] = timelinesURL + "/events/" + ulidOf(t, owner.PostJSON(urls[name]+"/events", map[string]any{"title": "in " + name, "at": "2026-08-14"}).AssertStatus(http.StatusCreated).Body)
	}
	const missing = "resource.not_found"
	hidden := func(person tests.Person, name string) {
		t.Helper()
		from := client.WithToken(person.Token)
		refused(t, from.Get(urls[name]), http.StatusNotFound, missing)
		contains(t, from.Get(timelinesURL+"/events?search=in+"+name).AssertOK().Body, `"data":[]`)
		if person.Membership.Role == models.Viewer {
			return
		}
		refused(t, from.PatchJSON(urls[name], map[string]any{"name": "Mine"}), http.StatusNotFound, missing)
		refused(t, from.Delete(urls[name]), http.StatusNotFound, missing)
		refused(t, from.PostJSON(urls[name]+"/events", map[string]any{"title": "x", "at": "2026-08-14"}), http.StatusNotFound, missing)
		refused(t, from.PostJSON(urls[name]+"/import", map[string]any{"csv": "date,title\n2026-08-14,x"}), http.StatusNotFound, missing)
		refused(t, from.PatchJSON(events[name], map[string]any{"title": "Mine"}), http.StatusNotFound, missing)
		refused(t, from.Delete(events[name]), http.StatusNotFound, missing)
	}

	same(t, listed(t, client, leo, timelinesURL), "Everywhere", "Payroll", "Sales")
	restrict(t, client, ana, folder, "view")
	for _, person := range []tests.Person{eva, leo} {
		same(t, listed(t, client, person, timelinesURL), "Everywhere", "Sales")
		hidden(person, "Payroll")
	}
	owner.PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	same(t, listed(t, client, eva, timelinesURL), "Everywhere")
	hidden(eva, "Sales")
	for name := range urls {
		hidden(bia, name)
	}
	same(t, listed(t, client, bia, timelinesURL))

	// Nor can they be reached through what one may change.
	editor := client.WithToken(eva.Token)
	refused(t, editor.PatchJSON(urls["Everywhere"], map[string]any{"dashboard": dashboard.ULID}), http.StatusNotFound, missing)
	refused(t, editor.PostJSON(timelinesURL, map[string]any{"name": "New", "dataset": dataset.ULID}), http.StatusNotFound, missing)
	refused(t, editor.PatchJSON(events["Everywhere"], map[string]any{"timeline": urls["Payroll"][len(timelinesURL)+1:]}), http.StatusNotFound, missing)
}

func TestWhoOnlyReadsADashboardDoesNotWriteOnItsTimelines(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	folder := filed(t, client, ana, "Finance")
	collection, err := model.Query[models.Collection]().WhereEq("ulid", folder).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	dashboard := board(t, client, ana, "payroll", &collection.ID)
	restrict(t, client, ana, folder, "view", eva, leo)
	owner := client.WithToken(ana.Token)
	url := timelinesURL + "/" + ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Payroll", "dashboard": dashboard.ULID}).Body)
	free := timelinesURL + "/" + ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Free"}).Body)
	event := timelinesURL + "/events/" + ulidOf(t, owner.PostJSON(url+"/events", map[string]any{"title": "x", "at": "2026-08-14"}).Body)
	moving := timelinesURL + "/events/" + ulidOf(t, owner.PostJSON(free+"/events", map[string]any{"title": "y", "at": "2026-08-14"}).Body)

	for _, person := range []tests.Person{eva, leo} {
		from := client.WithToken(person.Token)
		from.Get(url).AssertOK()
		contains(t, from.Get(timelinesURL+"/events").AssertOK().Body, `"total":2`)
		const forbidden = "auth.forbidden"
		refused(t, from.PatchJSON(url, map[string]any{"dashboard": nil}), http.StatusForbidden, forbidden)
		refused(t, from.PatchJSON(free, map[string]any{"dashboard": dashboard.ULID}), http.StatusForbidden, forbidden)
		refused(t, from.PostJSON(timelinesURL, map[string]any{"name": "New", "dashboard": dashboard.ULID}), http.StatusForbidden, forbidden)
		refused(t, from.Delete(url), http.StatusForbidden, forbidden)
		refused(t, from.PostJSON(url+"/events", map[string]any{"title": "x", "at": "2026-08-14"}), http.StatusForbidden, forbidden)
		refused(t, from.PostJSON(url+"/import", map[string]any{"csv": "date,title\n2026-08-14,x"}), http.StatusForbidden, forbidden)
		refused(t, from.PatchJSON(event, map[string]any{"title": "z"}), http.StatusForbidden, forbidden)
		refused(t, from.PatchJSON(moving, map[string]any{"timeline": url[len(timelinesURL)+1:]}), http.StatusForbidden, forbidden)
		refused(t, from.Delete(event), http.StatusForbidden, forbidden)
	}
	refused(t, client.WithToken(leo.Token).PostJSON(timelinesURL, map[string]any{"name": "New"}), http.StatusForbidden, "auth.forbidden")
	client.WithToken(eva.Token).PatchJSON(moving, map[string]any{"title": "z"}).AssertOK()
}

func TestATimelineIsAboutOneThing(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	dashboard := board(t, client, ana, "sales", nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	refused(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Both", "dashboard": dashboard.ULID, "dataset": dataset.ULID}), http.StatusUnprocessableEntity, "validation.failed")

	url := timelinesURL + "/" + ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "One", "dashboard": dashboard.ULID}).Body)
	body := owner.PatchJSON(url, map[string]any{"dataset": dataset.ULID}).AssertOK().Body
	contains(t, body, `"scope":"dataset"`)
	contains(t, body, `"dashboard":null`)
	// The form of the studio only knows of dashboards.
	contains(t, owner.PatchJSON(url, map[string]any{"name": "Two", "dashboard": nil}).AssertOK().Body, `"scope":"dataset"`)
	contains(t, owner.PatchJSON(url, map[string]any{"dataset": nil}).AssertOK().Body, `"scope":"org"`)
}

func TestAnImportGoesInWhole(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_TIMELINES_IMPORT_MAX_ROWS": "2"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	url := timelinesURL + "/" + ulidOf(t, owner.PostJSON(timelinesURL, map[string]any{"name": "Releases"}).Body)
	send := func(csv string) string { return owner.PostJSON(url+"/import", map[string]any{"csv": csv}).Body }
	contains(t, send("date,title\n2026-08-14,a\n2026-08-15,b\n2026-08-16,c"), `"details":{"reason":"too_many_rows","rows":3,"max":2}`)
	contains(t, owner.Get(url).Body, `"eventsCount":0`)
	contains(t, send("date;title\n14/08/2026;a\n31/02/2026;b"), `{"data":{"imported":1,"skipped":[{"line":3,"reason":"date_invalid"}]}}`)
	contains(t, owner.Get(url).Body, `"eventsCount":1`)
	refused(t, owner.PostJSON(url+"/events", map[string]any{"title": "x", "at": "2026-02-31"}), http.StatusUnprocessableEntity, "validation.failed")
}

func TestTheEventsOfAChart(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_TIMELINES_MAX_EVENTS_PER_BLOCK": "3"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	mine, other := board(t, client, ana, "mine", nil), board(t, client, ana, "other", nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	chart := &block.Line{XLabels: []string{"2026-08-13", "2026-08-14", "2026-08-15"}}
	drawn := func(person tests.Person, dashboard *models.Dashboard, dataset *int64) ([]string, int) {
		t.Helper()
		b, err := timelines.Annotate(inside(client, person), chart, dashboard, dataset)
		if err != nil {
			t.Fatal(err)
		}
		titles := []string{}
		for _, event := range b.(*block.Line).Events {
			titles = append(titles, event.Title)
		}

		return titles, b.(*block.Line).EventsDropped
	}
	expect := func(dashboard *models.Dashboard, dataset *int64, want ...string) {
		t.Helper()
		if got, _ := drawn(ana, dashboard, dataset); !slices.Equal(got, want) {
			t.Errorf("drew %q, want %q", got, want)
		}
	}
	expect(nil, nil)

	ulids := map[string]string{}
	for _, about := range []map[string]any{
		{"name": "everywhere"}, {"name": "mine", "dashboard": mine.ULID}, {"name": "model", "dataset": dataset.ULID}, {"name": "archived", "archived": true},
	} {
		name := about["name"].(string)
		ulids[name] = ulidOf(t, owner.PostJSON(timelinesURL, about).AssertStatus(http.StatusCreated).Body)
		for at, title := range map[string]string{"2026-08-14": name, "2026-07-14": "too early"} {
			owner.PostJSON(timelinesURL+"/"+ulids[name]+"/events", map[string]any{"title": title, "at": at}).AssertStatus(http.StatusCreated)
		}
	}
	expect(nil, nil, "everywhere")
	expect(&other, nil, "everywhere")
	expect(&mine, nil, "everywhere", "mine")
	expect(&other, &dataset.ID, "everywhere", "model")
	for chosen, want := range map[string][]string{`null`: {"everywhere", "mine"}, `[]`: {}, `["` + ulids["mine"] + `"]`: {"mine"}} {
		mine.Timelines = &chosen
		expect(&mine, nil, want...)
	}
	mine.Timelines = nil
	if got, _ := drawn(bia, nil, nil); len(got) != 0 {
		t.Errorf("another organization sees %q", got)
	}

	for range 2 {
		owner.PostJSON(timelinesURL+"/"+ulids["mine"]+"/events", map[string]any{"title": "more", "at": "2026-08-15"}).AssertStatus(http.StatusCreated)
	}
	if got, dropped := drawn(ana, &mine, nil); len(got) != 3 || dropped != 1 {
		t.Errorf("drew %q and dropped %d", got, dropped)
	}
	owner.Delete(timelinesURL + "/" + ulids["mine"]).AssertNoContent()
	expect(&mine, nil, "everywhere")
	if len(chart.Events) != 0 {
		t.Error("the chart that is kept changed")
	}

	// Another clock moves what has a time, and not a whole day.
	owner.PostJSON(timelinesURL+"/"+ulids["everywhere"]+"/events", map[string]any{"title": "at night", "at": "2026-08-14T01:00"}).AssertStatus(http.StatusCreated)
	owner.PostJSON(timelinesURL+"/"+ulids["everywhere"]+"/import", map[string]any{"csv": "date,title\n15/08/2026,imported"}).AssertOK()
	if _, err := model.Query[models.Organization]().WhereEq("id", ana.Organization.ID).Update(client.Context(), map[string]any{"timezone": "America/Sao_Paulo"}); err != nil {
		t.Fatal(err)
	}
	b, err := timelines.Annotate(inside(client, ana), chart, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if events := b.(*block.Line).Events; len(events) != 3 || events[0].Date != "2026-08-13T22:00:00" ||
		events[1].X != 1 || events[1].Date != "2026-08-14T00:00:00" || events[2].X != 2 {
		t.Errorf("drew %+v", events)
	}
	list := owner.Get(timelinesURL + "/events?search=everywhere").AssertOK().Body
	contains(t, list, `"at":"2026-08-14","atUtc":null`)
	contains(t, owner.Get(timelinesURL+"/events?search=imported").AssertOK().Body, `"at":"2026-08-15"`)
	contains(t, owner.Get(timelinesURL+"/events?search=night").AssertOK().Body, `"at":"2026-08-13T22:00","atUtc":"2026-08-14T01:00:00+00:00"`)
	// Changing the title does not move it.
	contains(t, owner.PatchJSON(timelinesURL+"/events/"+ulidOf(t, owner.PostJSON(timelinesURL+"/"+ulids["everywhere"]+"/events",
		map[string]any{"title": "a", "at": "2026-08-14"}).Body), map[string]any{"title": "b"}).AssertOK().Body, `"at":"2026-08-14"`)
}
