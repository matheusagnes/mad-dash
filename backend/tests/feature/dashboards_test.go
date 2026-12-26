package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

const (
	dashboards = "/api/v1/dashboards"
	widgets    = "/api/v1/widgets"
)

// drawn creates a widget with the revenue of a model, by region.
func drawn(t *testing.T, client *laraveltest.Client, as tests.Person, dataset models.Dataset) string {
	t.Helper()

	return ulidOf(t, client.WithToken(as.Token).PostJSON(widgets, map[string]any{
		"name": "Revenue", "kind": "model", "datasetUlid": dataset.ULID, "spec": bars("bar"),
	}).AssertStatus(http.StatusCreated).Body)
}

func bars(chart string) map[string]any {
	return map[string]any{
		"query": map[string]any{
			"dimensions": []any{map[string]any{"field": "region"}}, "metrics": []string{"revenue"},
			"orderBy": []any{map[string]any{"ref": "region"}},
		},
		"display": map[string]any{"type": chart},
	}
}

func showing(ulids ...string) map[string]any {
	items := []any{}
	for i, ulid := range ulids {
		items = append(items, map[string]any{"widget": ulid, "x": 0, "y": 4 * i, "w": 6, "h": 4})
	}

	return map[string]any{"tabs": []any{}, "items": items}
}

// arranged creates a dashboard with the widgets and returns its URL.
func arranged(t *testing.T, client *laraveltest.Client, as tests.Person, name string, ulids ...string) string {
	t.Helper()
	url := dashboards + "/" + ulidOf(t, client.WithToken(as.Token).PostJSON(dashboards, map[string]any{"name": name}).
		AssertStatus(http.StatusCreated).Body)
	client.WithToken(as.Token).PatchJSON(url, map[string]any{"layout": showing(ulids...)}).AssertOK()

	return url
}

func rendered(widget, dashboard string) string {
	return widgets + "/" + widget + "/render?dash=" + strings.TrimPrefix(dashboard, dashboards+"/")
}

func TestReadersSeeOnlyWhatWasPublished(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	first, second := drawn(t, client, ana, dataset), drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales", first)
	owner, reader := client.WithToken(ana.Token), client.WithToken(leo.Token)

	// Nothing was published: they know that it exists, and no more.
	contains(t, reader.Get(board+"?mode=draft").AssertOK().Body, `"layout":{"tabs":[],"items":[]}`)
	contains(t, reader.Get(dashboards).AssertOK().Body, `"widgetsCount":0`)
	refused(t, reader.Get(rendered(first, board)), http.StatusConflict, "dashboard.not_published")
	contains(t, owner.Get(rendered(first, board)).AssertOK().Body, `"type":"bar"`)

	owner.PostJSON(board+"/publish", nil).AssertOK()
	owner.PatchJSON(board, map[string]any{"layout": showing(first, second), "name": "Sales now"}).AssertOK()
	owner.PatchJSON(widgets+"/"+first, map[string]any{"name": "New", "spec": bars("donut")}).AssertOK()

	contains(t, reader.Get(board+"?mode=draft").AssertOK().Body, `"items":[{"widget":"`+first+`","x":0,"y":0,"w":6,"h":4}]`)
	contains(t, reader.Get(dashboards).AssertOK().Body, `"widgetsCount":1`)
	contains(t, owner.Get(dashboards).AssertOK().Body, `"widgetsCount":2`)
	seen := reader.Get(rendered(first, board) + "&mode=draft").AssertOK().Body
	contains(t, seen, `"name":"Revenue"`)
	contains(t, seen, `"type":"bar"`)
	refused(t, reader.Get(rendered(second, board)), http.StatusNotFound, "resource.not_found")
	contains(t, owner.Get(rendered(first, board)+"&mode=draft").AssertOK().Body, `"type":"donut"`)
	contains(t, owner.Get(rendered(second, board)+"&mode=draft").AssertOK().Body, `"type":"bar"`)

	// What was published works for as long as its data source does.
	owner.Delete(widgets + "/" + first).AssertNoContent()
	contains(t, owner.Get(board+"?mode=draft").AssertOK().Body, `"items":[{"widget":"`+second)
	contains(t, reader.Get(rendered(first, board)).AssertOK().Body, `"type":"bar"`)
}

func TestVersionsOfADashboard(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	widget := drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales", widget)
	owner := client.WithToken(ana.Token)
	publish := func(want ...string) {
		t.Helper()
		body := owner.PostJSON(board+"/publish", map[string]any{"notes": "As it is"}).AssertOK().Body
		for _, want := range want {
			contains(t, body, want)
		}
	}

	publish(`"version":1`, `"deduped":false`, `"current":true`)
	publish(`"version":1`, `"deduped":true`)
	// The settings are of the dashboard, and not of a version.
	owner.PatchJSON(board, map[string]any{"refreshIntervalS": 60, "timelines": []string{}}).AssertOK()
	publish(`"version":1`, `"deduped":true`)
	owner.PatchJSON(widgets+"/"+widget, map[string]any{"spec": bars("donut")}).AssertOK()
	publish(`"version":2`, `"deduped":false`)
	owner.PatchJSON(board, map[string]any{"layout": showing()}).AssertOK()
	publish(`"version":3`, `"deduped":false`)

	body := owner.PostJSON(board+"/versions/1/rollback", nil).AssertOK().Body
	contains(t, body, `"version":4,"source":"rollback","notes":"rollback to v1"`)
	shown := owner.Get(board + "?mode=draft").AssertOK().Body
	contains(t, shown, `"items":[{"widget":"`+widget)
	contains(t, shown, `"publishedVersion":4`)
	contains(t, owner.Get(rendered(widget, board)).AssertOK().Body, `"type":"bar"`)
	refused(t, owner.PostJSON(board+"/versions/9/rollback", nil), http.StatusNotFound, "resource.not_found")

	detail := owner.Get(board + "/versions/1").AssertOK().Body
	contains(t, detail, `"datasets":{"`+dataset.ULID+`":{"name":"Sales","version":1}}`)
	contains(t, detail, `"current":false`)
}

func TestPublishingAtTheSameTimeMakesOneVersion(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	board := arranged(t, client, ana, "Sales")
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			if status := client.WithToken(ana.Token).PostJSON(board+"/publish", nil).Status; status != http.StatusOK {
				t.Errorf("status %d", status)
			}
		})
	}
	all.Wait()
	if count, err := model.Query[models.DashboardVersion]().Count(client.Context()); err != nil || count != 1 {
		t.Errorf("%d versions, %v", count, err)
	}
}

func TestADashboardIsAsHiddenAsItsCollection(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	collection := filed(t, client, ana, "Finance")
	allow := func(sent map[string]any) {
		t.Helper()
		sent["restricted"] = true
		owner.PutJSON("/api/v1/collections/"+collection+"/access", sent).AssertOK()
	}
	allow(map[string]any{})
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	widget := drawn(t, client, ana, dataset)
	board := dashboards + "/" + ulidOf(t, owner.PostJSON(dashboards, map[string]any{"name": "Sales", "collectionUlid": collection}).
		AssertStatus(http.StatusCreated).Body)
	owner.PatchJSON(board, map[string]any{"layout": showing(widget)}).AssertOK()
	owner.PostJSON(board+"/publish", nil).AssertOK()

	changes := func(person *laraveltest.Client, status int, code string) {
		t.Helper()
		refused(t, person.PatchJSON(board, map[string]any{"name": "Mine"}), status, code)
		refused(t, person.PostJSON(board+"/publish", nil), status, code)
		refused(t, person.PostJSON(board+"/versions/1/rollback", nil), status, code)
		refused(t, person.PutJSON(board+"/share", map[string]any{"orgShare": true}), status, code)
	}
	for _, person := range []tests.Person{eva, bia} {
		stranger := client.WithToken(person.Token)
		same(t, listed(t, client, person, dashboards))
		for _, path := range []string{"", "/versions", "/versions/1", "/share"} {
			refused(t, stranger.Get(board+path), http.StatusNotFound, "resource.not_found")
		}
		refused(t, stranger.Get(rendered(widget, board)), http.StatusNotFound, "resource.not_found")
		changes(stranger, http.StatusNotFound, "resource.not_found")
	}
	refused(t, client.WithToken(bia.Token).Delete(board), http.StatusNotFound, "resource.not_found")

	allow(map[string]any{"userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "view"}})
	editor := client.WithToken(eva.Token)
	contains(t, editor.Get(board).AssertOK().Body, `"canEdit":false`)
	editor.Get(rendered(widget, board)).AssertOK()
	changes(editor, http.StatusForbidden, "auth.forbidden")

	// A widget out of the collection is still on a page that they may not change.
	refused(t, editor.Delete(widgets+"/"+widget), http.StatusForbidden, "auth.forbidden")
	contains(t, owner.Get(board+"?mode=draft").AssertOK().Body, widget)

	// Nor does a widget name a model that is hidden.
	contains(t, editor.Get(widgets+"/"+widget).AssertOK().Body, dataset.ULID)
	owner.PatchJSON("/api/v1/datasets/"+dataset.ULID, map[string]any{"collectionUlid": collection}).AssertOK()
	allow(map[string]any{})
	contains(t, editor.Get(widgets+"/"+widget).AssertOK().Body, `"dataset":null`)
	contains(t, editor.Get(widgets).AssertOK().Body, `"dataset":null`)

	// What it is drawn as is not of the model.
	contains(t, editor.Get(widgets).AssertOK().Body, `"chart":"bar"`)
}

// A card on a page that somebody may see is refused, and not missing, when they may not
// read what it reads.
func TestACardIsAsHiddenAsItsDataSource(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, nil)
	_, dataset := modeled(t, client, ana, source, sales())
	widget := drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales", widget)
	owner, reader := client.WithToken(ana.Token), client.WithToken(leo.Token)
	owner.PostJSON(board+"/publish", nil).AssertOK()
	reader.Get(rendered(widget, board)).AssertOK() // and its answer is kept

	owner.PutJSON("/api/v1/datasources/"+source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
	refused(t, reader.Get(rendered(widget, board)), http.StatusForbidden, "auth.forbidden")
	refused(t, reader.Get(widgets+"/"+widget+"/render"), http.StatusNotFound, "resource.not_found")
	contains(t, reader.Get(board).AssertOK().Body, widget)

	owner.Delete("/api/v1/datasources/" + source.ULID).AssertNoContent()
	refused(t, reader.Get(rendered(widget, board)), http.StatusForbidden, "auth.forbidden")
	refused(t, owner.Get(rendered(widget, board)), http.StatusUnprocessableEntity, "datasource.invalid")
	refused(t, owner.PostJSON(board+"/publish", nil), http.StatusUnprocessableEntity, "dashboard.invalid_draft")
}

func TestReadersDoNotLearnTheSQL(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	source := connect(t, client, ana, nil)
	widget := ulidOf(t, client.WithToken(ana.Token).PostJSON(widgets, map[string]any{
		"name": "Orders", "kind": "sql", "dataSourceUlid": source.ULID,
		"spec": map[string]any{"sql": "SELECT region AS secret_name, total FROM orders", "display": map[string]any{"type": "table"}},
	}).AssertStatus(http.StatusCreated).Body)
	board := arranged(t, client, ana, "Orders", widget)
	client.WithToken(ana.Token).PostJSON(board+"/publish", nil).AssertOK()
	contains(t, client.WithToken(ana.Token).Get(widgets+"/"+widget).AssertOK().Body, "SELECT")
	contains(t, client.WithToken(ana.Token).Get(board+"/versions/1").AssertOK().Body, "SELECT")

	reader := client.WithToken(leo.Token)
	for _, path := range []string{widgets, widgets + "/" + widget, board, rendered(widget, board), board + "/versions", board + "/versions/1"} {
		if body := reader.Get(path).AssertOK().Body; strings.Contains(body, "SELECT") {
			t.Errorf("%s shows it: %s", path, body)
		}
	}
	refused(t, reader.PostJSON(widgets+"/preview", map[string]any{
		"kind": "sql", "dataSourceUlid": source.ULID, "spec": map[string]any{"sql": "SELECT 1 AS n", "display": map[string]any{"type": "table"}},
	}), http.StatusForbidden, "auth.forbidden")
}

// The studio sends the values as JSON in one parameter, and people write addresses by hand.
func TestAFilterReachesTheCardsItIsBoundTo(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	widget := drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales")
	layout := showing(widget)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{
		"place": map[string]string{"target": "field", "field": "region", "op": "="},
	}
	owner := client.WithToken(ana.Token)
	owner.PatchJSON(board, map[string]any{
		"layout": layout, "filters": []any{map[string]any{"key": "place", "label": "Place", "type": "text"}},
	}).AssertOK()

	labels := func(query string) int {
		t.Helper()
		var answer struct {
			Data struct {
				Block struct {
					Data []struct{ Label string }
				} `json:"block"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(owner.Get(rendered(widget, board)+query).AssertOK().Body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}

		return len(answer.Data.Block.Data)
	}
	all := labels("")
	if all < 2 {
		t.Fatalf("%d bars", all)
	}
	for _, query := range []string{
		"&filters=" + url.QueryEscape(`{"place":"north"}`), "&filters[place]=north", "&filters%5Bplace%5D=north",
	} {
		if got := labels(query); got != 1 {
			t.Errorf("%s: %d bars", query, got)
		}
	}
	refused(t, owner.Get(rendered(widget, board)+"&filters=north"), http.StatusUnprocessableEntity, "params.invalid")
}

func TestTheDemoHasRoomForExamplesOnly(t *testing.T) {
	client, visitor, _ := demonstration(t)
	person := client.WithToken(visitor.Token)
	for i := range 10 {
		person.PostJSON(dashboards, map[string]any{"name": fmt.Sprint("Example ", i)}).AssertStatus(http.StatusCreated)
	}
	refused(t, person.PostJSON(dashboards, map[string]any{"name": "One more"}), http.StatusUnprocessableEntity, "request.malformed")
	refused(t, person.PostJSON(dashboards, map[string]any{"name": strings.Repeat("x", 256<<10)}), http.StatusRequestEntityTooLarge, "request.malformed")
	refused(t, person.PutJSON(dashboards+"/x/share", nil), http.StatusForbidden, "auth.forbidden")
	if count, err := db.Table("dashboards").Count(client.Context()); err != nil || count != 10 {
		t.Errorf("%d dashboards, %v", count, err)
	}
}
