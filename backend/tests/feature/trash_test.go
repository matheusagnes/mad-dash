package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/tests"
)

const bin = "/api/v1/trash"

func binned(kind, url string) string {
	return bin + "/" + kind + "/" + url[strings.LastIndex(url, "/")+1:]
}

// left counts the rows of a table, deleted or not.
func left(t *testing.T, client *laraveltest.Client, table string, want int) {
	t.Helper()
	if count, err := db.Table(table).Count(client.Context()); err != nil || count != want {
		t.Errorf("%d in %s, want %d (%v)", count, table, want, err)
	}
}

func TestTheTrashIsAsHiddenAsWhatIsInIt(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	collection := filed(t, client, ana, "Finance")
	access := func(sent map[string]any) {
		t.Helper()
		sent["restricted"] = true
		owner.PutJSON("/api/v1/collections/"+collection+"/access", sent).AssertOK()
	}
	access(map[string]any{})
	model, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	widget := widgets + "/" + drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales")
	for _, url := range []string{model, widget, board} {
		owner.PatchJSON(url, map[string]any{"collectionUlid": collection}).AssertOK()
	}
	timeline := "/api/v1/timelines/" + ulidOf(t, owner.PostJSON("/api/v1/timelines", map[string]any{
		"name": "Layoffs", "dashboard": strings.TrimPrefix(board, dashboards+"/"),
	}).AssertStatus(http.StatusCreated).Body)
	event := "/" + ulidOf(t, owner.PostJSON(timeline+"/events", map[string]any{"title": "Secret", "at": "2026-12-01"}).
		AssertStatus(http.StatusCreated).Body)
	for _, url := range []string{timeline, widget, model, board} {
		owner.Delete(url).AssertNoContent()
	}

	if names := listed(t, client, ana, bin); len(names) != 5 {
		t.Errorf("the owner sees %q", names)
	}
	all := map[string]string{"timeline": timeline, "event": event, "widget": widget, "dataset": model, "dashboard": board}
	for _, person := range []tests.Person{eva, bia} {
		same(t, listed(t, client, person, bin))
		for kind, url := range all {
			refused(t, client.WithToken(person.Token).Post(binned(kind, url)+"/restore", nil), http.StatusNotFound, "resource.not_found")
		}
	}
	for kind, url := range all {
		refused(t, client.WithToken(eva.Token).Delete(binned(kind, url)), http.StatusForbidden, "auth.forbidden")
		refused(t, client.WithToken(bia.Token).Delete(binned(kind, url)), http.StatusNotFound, "resource.not_found")
	}

	access(map[string]any{"userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "view"}})
	editor := client.WithToken(eva.Token)
	if names := listed(t, client, eva, bin); len(names) != 5 {
		t.Errorf("who may see the collection sees %q", names)
	}
	contains(t, editor.Post(binned("widget", widget)+"/restore", nil).Body, `"requiredPermission":"edit"`)
	contains(t, editor.Post(binned("dashboard", board)+"/restore", nil).Body, `"requiredRole":"admin"`)
	access(map[string]any{"userIds": []string{eva.User.ULID}, "userPermissions": map[string]string{eva.User.ULID: "edit"}})
	editor.Post(binned("widget", widget)+"/restore", nil).AssertOK()
	editor.Get(widget).AssertOK()

	refused(t, owner.Get(bin+"?type=secret"), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, owner.Delete(bin+"/secret/01maqjf0gjxxw9cpqkj6awmtpj"), http.StatusNotFound, "resource.not_found")
}

func TestATimelineWaitsForItsDashboard(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	board := arranged(t, client, ana, "Sales")
	timeline := "/api/v1/timelines/" + ulidOf(t, owner.PostJSON("/api/v1/timelines", map[string]any{
		"name": "Releases", "dashboard": strings.TrimPrefix(board, dashboards+"/"),
	}).AssertStatus(http.StatusCreated).Body)
	var events []string
	for _, title := range []string{"v1", "v2"} {
		events = append(events, ulidOf(t, owner.PostJSON(timeline+"/events", map[string]any{"title": title, "at": "2026-12-01"}).
			AssertStatus(http.StatusCreated).Body))
	}
	owner.Delete("/api/v1/timelines/events/" + events[0]).AssertNoContent()
	client.Travel(time.Minute)
	owner = client.WithToken(ana.Token)
	owner.Delete(timeline).AssertNoContent()
	owner.Delete(board).AssertNoContent()

	contains(t, owner.Get(bin+"?type=timeline").AssertOK().Body, `"impact":[{"key":"timeline.parentTrashed"},{"key":"timeline.events","count":1}]`)
	contains(t, owner.Post(binned("timeline", timeline)+"/restore", nil).AssertStatus(http.StatusConflict).Body, `"parent":"dashboard"`)
	owner.Post(binned("dashboard", board)+"/restore", nil).AssertOK()
	contains(t, owner.Post(binned("timeline", timeline)+"/restore", nil).AssertOK().Body, `"notes":[{"key":"timeline.events","count":1}]`)
	same(t, listed(t, client, ana, bin), "v1") // it was deleted by itself
	refused(t, owner.Post(binned("timeline", timeline)+"/restore", nil), http.StatusNotFound, "resource.not_found")
}

// months keeps the sessions of a test that goes far.
var months = map[string]string{"MD_SESSION_IDLE_MINUTES": "100000", "MD_SESSION_MAX_HOURS": "2000"}

func TestAWidgetIsNotErasedWhileAPublishedDashboardShowsIt(t *testing.T) {
	client := tests.New(t, months)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	widget := drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales", widget)
	owner := client.WithToken(ana.Token)
	owner.PostJSON(board+"/publish", nil).AssertOK()
	owner.Delete(widgets + "/" + widget).AssertNoContent()

	shown := owner.Get(bin).AssertOK().Body
	contains(t, shown, `"impact":[{"key":"widget.published","count":1},{"key":"widget.reattach"}]`)
	contains(t, shown, `"expiresAt":null`)
	refused(t, owner.Delete(binned("widget", "/"+widget)), http.StatusConflict, "trash.purge_blocked")
	client.Travel(40 * 24 * time.Hour)
	client.Command("mad-dash:prune-trash").AssertSuccessful().AssertErrorOutputContains("0 were erased")
	owner = client.WithToken(ana.Token)
	owner.Get(rendered(widget, board)).AssertOK()

	owner.PostJSON(board+"/publish", nil).AssertOK()
	owner.Delete(binned("widget", "/"+widget)).AssertNoContent()
	left(t, client, "widgets", 0)
}

func TestARestrictedCollectionIsNotErasedWithContentInside(t *testing.T) {
	client := tests.New(t, months)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	owner := client.WithToken(ana.Token)
	collection := "/api/v1/collections/" + filed(t, client, ana, "Finance")
	owner.PutJSON(collection+"/access", map[string]any{"restricted": true}).AssertOK()
	url, _ := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	owner.PatchJSON(url, map[string]any{"collectionUlid": strings.TrimPrefix(collection, "/api/v1/collections/")}).AssertOK()
	owner.Delete(collection).AssertNoContent()

	contains(t, owner.Get(bin).AssertOK().Body, `"impact":[{"key":"collection.holds","count":1}]`)
	refused(t, owner.Delete(binned("collection", collection)), http.StatusConflict, "trash.purge_blocked")
	client.Travel(40 * 24 * time.Hour)
	client.Command("mad-dash:prune-trash").AssertSuccessful()
	owner = client.WithToken(ana.Token)
	contains(t, owner.Post(binned("collection", collection)+"/restore", nil).AssertOK().Body,
		`"notes":[{"key":"collection.grantsLost"},{"key":"collection.returns","count":1}]`)
	contains(t, owner.Get(url).AssertOK().Body, `"name":"Finance"`)
	refused(t, client.WithToken(leo.Token).Get(url), http.StatusNotFound, "resource.not_found")

	owner.PatchJSON(url, map[string]any{"collectionUlid": nil, "confirmAccess": true}).AssertOK()
	owner.Delete(collection).AssertNoContent()
	owner.Delete(binned("collection", collection)).AssertNoContent()
	left(t, client, "collections", 0)
}

func TestErasingADataSourceErasesWhatReadsIt(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	file := func(name string) (string, func(*models.DataSource)) {
		t.Helper()
		content, err := os.ReadFile(shop(t))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}

		return path, func(source *models.DataSource) { source.Database = &path }
	}
	exists := func(path string, want bool) {
		t.Helper()
		if _, err := os.Stat(path); (err == nil) != want {
			t.Errorf("%s: %v", path, err)
		}
	}
	erase := func(source models.DataSource) {
		t.Helper()
		owner.Delete("/api/v1/datasources/" + source.ULID).AssertNoContent()
		owner.Delete(binned("datasource", "/"+source.ULID)).AssertNoContent()
	}

	uploads, uploaded := file("uploads/org_" + strings.ToLower(ana.Organization.ULID) + ".sqlite")
	source, other := connect(t, client, ana, uploaded), connect(t, client, ana, uploaded)
	_, dataset := modeled(t, client, ana, source, sales())
	widget := drawn(t, client, ana, dataset)
	board := arranged(t, client, ana, "Sales", widget)
	owner.Put("/api/v1/governance/favorites/dataset/"+dataset.ULID, nil).AssertOK()

	erase(source)
	for _, table := range []string{"datasets", "widgets", "favorites"} {
		left(t, client, table, 0)
	}
	left(t, client, "data_sources", 1)
	owner.PostJSON(board+"/publish", nil).AssertOK() // the card is not in the way
	exists(uploads, true)
	erase(other)
	exists(uploads, false)

	theirs, connected := file("shop.sqlite")
	erase(connect(t, client, ana, connected))
	exists(theirs, true)
}

func TestTheTrashEmptiesByItself(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_TRASH_RETENTION_DAYS": "7"})
	for _, email := range []string{"ana@example.com", "bia@example.com"} {
		person := tests.Join(t, client, email, models.Owner, nil)
		client.WithToken(person.Token).Delete(arranged(t, client, person, "Old")).AssertNoContent()
	}
	client.Travel(6 * 24 * time.Hour)
	ana := tests.Join(t, client, "ana2@example.com", models.Owner, nil)
	client.WithToken(ana.Token).Delete(arranged(t, client, ana, "New")).AssertNoContent()
	client.Command("mad-dash:prune-trash").AssertSuccessful().AssertErrorOutputContains("0 were erased")
	client.Command("mad-dash:prune-trash --days=-1").AssertExitCode(2)

	client.Travel(24*time.Hour + time.Second)
	client.Command("mad-dash:prune-trash --dry-run").AssertSuccessful().AssertOutputContains("dashboard: 2")
	left(t, client, "dashboards", 3)
	client.Command("mad-dash:prune-trash").AssertSuccessful().AssertErrorOutputContains("2 were erased")
	left(t, client, "dashboards", 1)
	var answer struct {
		Meta struct {
			RetentionDays int `json:"retentionDays"`
		} `json:"meta"`
	}
	if err := json.Unmarshal([]byte(client.WithToken(ana.Token).Get(bin).AssertOK().Body), &answer); err != nil || answer.Meta.RetentionDays != 7 {
		t.Errorf("%+v, %v", answer, err)
	}
	if _, err := model.Query[models.Dashboard]().First(client.Context()); err != nil {
		t.Error(err)
	}
}
