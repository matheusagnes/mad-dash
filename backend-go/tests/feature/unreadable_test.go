package feature_test

import (
	"archive/zip"
	"encoding/json/v2"
	"net/http"
	"slices"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/bootstrap"
	"app/models"
	"app/tests"
)

// lists are all the routes that show many things at once.
func lists(t *testing.T) []string {
	t.Helper()
	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	var found []string
	for _, route := range app.Routes() {
		if strings.HasPrefix(route.URI, "/api/v1/") && !strings.Contains(route.URI, "{") && route.Methods[0] == http.MethodGet {
			found = append(found, route.URI)
		}
	}

	return found
}

// One thing that cannot be read is shown as that, or left out. It never takes with it the
// answer about all the others.
func TestOneThingThatCannotBeReadDoesNotHideTheOthers(t *testing.T) {
	addresses := lists(t)
	for _, broken := range []struct{ table, column string }{
		{"datasets", "definition"}, {"datasets", "materialization"}, {"widgets", "spec"},
		{"dashboards", "layout_json"}, {"dashboards", "filters_json"}, {"dashboards", "cache_policy"}, {"dashboards", "timelines_json"},
		{"dashboard_versions", "snapshot"}, {"dataset_rollups", "definition"}, {"dataset_rollups", "schedule"},
		{"widget_alerts", "recipients"}, {"dashboard_subscriptions", "recipients"},
		{"data_sources", "options"}, {"data_sources", "cache_policy"}, {"notification_channels", "config"},
	} {
		for _, wreck := range wrecks() {
			t.Run(broken.table+" "+broken.column+" "+wreck, func(t *testing.T) {
				client := tests.New(t, nil)
				ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
				leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
				owner := client.WithToken(ana.Token)
				var others []string
				for range 2 {
					source := connect(t, client, ana, nil)
					_, dataset := modeled(t, client, ana, source, sales())
					board, widget := shown(t, client, ana, dataset)
					model := "/api/v1/datasets/" + dataset.ULID
					owner.PutJSON(model+"/materialization", map[string]any{"mode": "table", "schedule": daily}).AssertOK()
					owner.PostJSON(model+"/rollups", map[string]any{"name": "By region", "schedule": daily, "definition": map[string]any{
						"dimensions": []string{"region"}, "metrics": []string{"revenue"}, "timeDimension": nil, "filters": []any{},
					}}).AssertStatus(http.StatusCreated)
					owner.PostJSON(widgets+"/"+widget+"/alerts", map[string]any{"metricPath": "value", "operator": "gt", "threshold": 1, "aggregation": "sum", "recipients": []string{"a@example.com"}}).AssertStatus(http.StatusCreated)
					owner.PostJSON(dashboards+"/"+board+"/subscriptions", map[string]any{"scheduleKind": "daily", "hour": 3, "recipients": []string{"a@example.com"}}).AssertStatus(http.StatusCreated)
					owner.PostJSON(channels, map[string]any{"type": "webhook", "name": "Ops", "config": map[string]any{"url": "https://8.8.8.8/x"}}).AssertStatus(http.StatusCreated)
					others = append(others, model+"/rollups", widgets+"/"+widget+"/alerts",
						dashboards+"/"+board+"/subscriptions", dashboards+"/"+board+"/versions", dashboards+"/"+board+"/timelines")
				}
				addresses := slices.Concat(addresses, others)
				if broken.column == "definition" && broken.table == "datasets" || broken.column == "options" {
					// The rollups of a model are only about that one.
					addresses = slices.DeleteFunc(addresses, func(address string) bool { return address == others[0] })
				}
				statuses := func() map[string]int {
					all := map[string]int{}
					for _, address := range addresses {
						for _, person := range []tests.Person{ana, leo} {
							all[string(person.Membership.Role)+" "+address] = client.WithToken(person.Token).Get(address).Status
						}
					}

					return all
				}
				before := statuses()
				if changed := spoil(t, client, broken.table, broken.column, wreck); changed != 1 {
					t.Fatalf("%d rows to spoil", changed)
				}
				for address, status := range statuses() {
					if status != before[address] {
						t.Errorf("%s: %d, and it was %d", address, status, before[address])
					}
				}
				for _, command := range []string{"mad-dash:check-alerts", "mad-dash:send-subscriptions", "mad-dash:materialize-datasets", "mad-dash:refresh-rollups", "mad-dash:warm-cache"} {
					client.Command(command).AssertSuccessful()
				}
			})
		}
	}
}

func TestWhatCannotBeReadIsShownAsThat(t *testing.T) {
	for _, wreck := range wrecks() {
		t.Run(wreck, func(t *testing.T) { shownAsThat(t, wreck) })
	}
}

func shownAsThat(t *testing.T, wreck string) {
	const inventory = "/api/v1/organizations/current/data-access-inventory"

	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	owner := client.WithToken(ana.Token)
	source := connect(t, client, ana, nil)
	model, dataset := modeled(t, client, ana, source, sales())
	_, other := modeled(t, client, ana, source, sales())
	board, widget := shown(t, client, ana, dataset)
	arranged(t, client, ana, "Whole", drawn(t, client, ana, other))

	// whole tells which of the two things in a list can be read.
	whole := func(address, broken string) {
		t.Helper()
		var answer struct {
			Data []struct {
				ULID       string
				Unreadable bool
			}
		}
		body := owner.Get(address).AssertOK().Body
		if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		if len(answer.Data) != 2 {
			t.Fatalf("%s: %s", address, body)
		}
		for _, one := range answer.Data {
			if one.Unreadable != (one.ULID == broken) {
				t.Errorf("%s: %+v", address, one)
			}
		}
	}

	spoil(t, client, "datasets", "definition", wreck)
	whole("/api/v1/datasets", dataset.ULID)
	whole(widgets, widget)
	contains(t, owner.Get(inventory).AssertOK().Body, `"sqlBased":false,"tables":[],"unreadable":true`)
	refused(t, owner.Get(model), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, owner.Get(widgets+"/"+widget), http.StatusUnprocessableEntity, "validation.failed")

	// The archive says what is missing, and a file cannot take the place of that model.
	archive := owner.Get("/api/v1/semantic-code/archive").AssertOK().Body
	files, err := zip.NewReader(strings.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, file := range files.File {
		names = append(names, file.Name)
	}
	if !slices.Contains(names, "models/"+dataset.Slug+".unreadable.txt") || !slices.Contains(names, "models/"+other.Slug+".yaml") {
		t.Errorf("the archive has %q", names)
	}

	// Whoever writes the definition again gets the model back.
	owner.PatchJSON(model, map[string]any{"definition": sales()}).AssertOK()
	whole("/api/v1/datasets", "")

	spoil(t, client, "datasets", "materialization", wreck)
	owner.Delete(model).AssertNoContent()

	spoil(t, client, "dashboard_versions", "snapshot", wreck)
	contains(t, owner.Get(inventory).AssertOK().Body, `"reason":"unreadable"`)
	spoil(t, client, "dashboards", "layout_json", wreck)
	whole(dashboards, board)

	// Nobody could delete the rows that are kept of a source if this stopped it.
	if _, err := db.Table("datasets").WhereEq("id", other.ID).Update(client.Context(), db.Values{"materialization": wreck}); err != nil {
		t.Fatal(err)
	}
	owner.Delete("/api/v1/datasources/" + source.ULID).AssertNoContent()
}

// wrecks are not even JSON, and JSON that is something else. PostgreSQL only stores the second.
func wrecks() []string {
	if tests.Server() != "" {
		return []string{`"half"`}
	}

	return []string{`{"half":`, `"half"`}
}

// spoil leaves this in the first row of the table.
func spoil(t *testing.T, client *laraveltest.Client, table, column, wreck string) int64 {
	t.Helper()
	first, err := db.Table(table).OrderBy("id").Limit(1).Pluck[int64](client.Context(), "id")
	if err != nil || len(first) == 0 {
		t.Fatalf("nothing in %s: %v", table, err)
	}
	changed, err := db.Table(table).WhereEq("id", first[0]).Update(client.Context(), db.Values{column: wreck})
	if err != nil {
		t.Fatal(err)
	}

	return changed
}
