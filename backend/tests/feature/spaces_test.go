package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/deliveries"
	"app/models"
	"app/tenant"
	"app/tests"
)

const spacesURL = "/api/v1/spaces"

type madeSpace struct {
	ULID, Name, Organization string
	LeftOut                  []string `json:"leftOut"`
}

func inData[T any](t *testing.T, answer *webtest.Response) T {
	t.Helper()
	var read struct{ Data T }
	if err := json.Unmarshal([]byte(answer.Body), &read, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatalf("%v in %s", err, answer.Body)
	}

	return read.Data
}

func TestChangesGoFromASpaceAndBack(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	modeled(t, client, ana, source, sales())
	home := client.WithToken(ana.Token)
	card := func(as *laraveltest.Client, name, region string) string {
		t.Helper()
		sources := inData[[]struct{ ULID string }](t, as.Get("/api/v1/datasources").AssertOK()) // a space has its own

		return ulidOf(t, as.PostJSON(widgets, map[string]any{"name": name, "kind": "sql", "dataSourceUlid": sources[0].ULID, "spec": map[string]any{
			"sql": "SELECT '" + region + "' AS region", "display": map[string]any{"type": "table"},
		}}).AssertStatus(http.StatusCreated).Body)
	}
	first, second := card(home, "First", "a"), card(home, "Second", "b")

	made := inData[madeSpace](t, home.PostJSON(spacesURL, map[string]any{"name": "Try"}).AssertStatus(http.StatusCreated))
	if len(made.LeftOut) != 0 {
		t.Fatalf("left out %v", made.LeftOut)
	}
	there := home.WithHeader("X-Organization", made.Organization)
	list := func(as *laraveltest.Client) map[string]string {
		found := map[string]string{}
		for _, one := range inData[[]struct{ ULID, Name string }](t, as.Get(widgets).AssertOK()) {
			found[one.Name] = one.ULID
		}

		return found
	}
	copies := list(there)
	if len(copies) != 2 || copies["First"] == first {
		t.Fatalf("the space has %v", copies)
	}
	contains(t, there.Get("/api/v1/auth/me").AssertOK().Body, `"spaceOf":"`+ana.Organization.ULID+`"`)
	there.PostJSON("/api/v1/widgets/"+copies["First"]+"/render", nil)

	// One changes there, another one here, and one in both.
	rename := func(as *laraveltest.Client, ulid, name string) {
		as.PatchJSON("/api/v1/widgets/"+ulid, map[string]any{"name": name}).AssertOK()
	}
	type compared struct {
		Conflicts []struct {
			File  string
			Taken bool
		}
		Plan struct {
			Counts map[string]int
			Review string
		}
	}
	plan := func(to string, take ...string) compared {
		t.Helper()

		return inData[compared](t, home.PostJSON(spacesURL+"/"+made.ULID+"/plan", map[string]any{"to": to, "take": append([]string{}, take...)}).AssertOK())
	}
	bring := func(to string, seen compared, take ...string) {
		t.Helper()
		home.PostJSON(spacesURL+"/"+made.ULID+"/bring", map[string]any{"to": to, "take": append([]string{}, take...), "review": seen.Plan.Review}).AssertOK()
	}
	if same := plan("home"); len(same.Conflicts) != 0 || same.Plan.Counts["updated"]+same.Plan.Counts["created"] != 0 {
		t.Fatalf("nobody changed anything, and it says %+v", same)
	}
	rename(there, copies["First"], "First of the space")
	rename(there, copies["Second"], "Second of the space")
	rename(home, second, "Second of here")
	card(there, "Third", "c")

	seen := plan("home")
	if len(seen.Conflicts) != 1 || seen.Conflicts[0].Taken || seen.Plan.Counts["updated"] != 1 || seen.Plan.Counts["created"] != 1 {
		t.Fatalf("got %+v", seen)
	}
	if _, untouched := list(home)["First"]; !untouched {
		t.Error("a plan changed something")
	}
	bring("home", seen)
	now := list(home)
	if now["First of the space"] != first || now["Second of here"] != second || now["Third"] == "" {
		t.Fatalf("here there is %v", now)
	}
	// It is the same again, but for what nobody decided.
	if again := plan("home"); len(again.Conflicts) != 1 || again.Plan.Counts["updated"]+again.Plan.Counts["created"] != 0 {
		t.Errorf("got %+v", again)
	}
	file := seen.Conflicts[0].File
	taken := plan("home", file)
	if taken.Plan.Counts["updated"] != 1 {
		t.Fatalf("got %+v", taken)
	}
	bring("home", taken, file)
	if list(home)["Second of the space"] != second {
		t.Errorf("here there is %v", list(home))
	}

	// What is deleted here goes there too, and only that.
	home.Delete("/api/v1/widgets/" + now["Third"]).AssertStatus(http.StatusNoContent)
	back := plan("copy")
	if back.Plan.Counts["removed"] != 1 || len(back.Conflicts) != 0 {
		t.Fatalf("got %+v", back)
	}
	bring("copy", back)
	if left := list(there); len(left) != 2 {
		t.Errorf("the space has %v", left)
	}
	refused(t, home.PostJSON(spacesURL+"/"+made.ULID+"/bring", map[string]any{"to": "home", "review": "another"}), http.StatusConflict, "version.conflict")
	refused(t, there.PostJSON(spacesURL, map[string]any{"name": "Inside"}), http.StatusUnprocessableEntity, "validation.failed")

	home.Delete(spacesURL + "/" + made.ULID).AssertStatus(http.StatusNoContent)
	refused(t, there.Get(widgets), http.StatusNotFound, "resource.not_found")
	if len(list(home)) != 2 {
		t.Error("erasing the space took something from here")
	}
}

// Whoever is in a space reads with the connections of the organization, so it only opens to its administrators.
func TestOnlyAdministratorsEnterASpace(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	connect(t, client, ana, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Admin, &ana.Organization)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	stranger := tests.Join(t, client, "zoe@example.com", models.Owner, nil)
	made := inData[madeSpace](t, client.WithToken(ana.Token).PostJSON(spacesURL, map[string]any{"name": "Try"}).AssertStatus(http.StatusCreated))
	enter := spacesURL + "/" + made.ULID + "/enter"

	refused(t, client.WithToken(eva.Token).PostJSON(enter, nil), http.StatusForbidden, "auth.forbidden")
	refused(t, client.WithToken(eva.Token).Get(spacesURL), http.StatusForbidden, "auth.forbidden")
	for _, path := range []string{enter, spacesURL + "/" + made.ULID + "/plan", spacesURL + "/" + made.ULID + "/bring"} {
		refused(t, client.WithToken(stranger.Token).PostJSON(path, map[string]any{"to": "home", "review": "x"}), http.StatusNotFound, "resource.not_found")
	}
	refused(t, client.WithToken(stranger.Token).Delete(spacesURL+"/"+made.ULID), http.StatusNotFound, "resource.not_found")

	there := client.WithToken(bia.Token).WithHeader("X-Organization", made.Organization)
	refused(t, there.Get("/api/v1/datasources"), http.StatusNotFound, "resource.not_found")
	client.WithToken(bia.Token).PostJSON(enter, nil).AssertOK()
	there.Get("/api/v1/datasources").AssertOK()

	// The rules of the organization are the ones of its spaces.
	set := func(values db.Values) {
		t.Helper()
		if _, err := db.Table("organizations").WhereEq("id", ana.Organization.ID).Update(client.Context(), values); err != nil {
			t.Fatal(err)
		}
	}
	set(db.Values{"requires_second_factor": true})
	refused(t, there.Get("/api/v1/datasources"), http.StatusForbidden, "auth.second_factor_required")
	set(db.Values{"requires_second_factor": false})

	client.WithToken(ana.Token).PatchJSON("/api/v1/organizations/members/"+bia.User.ULID, map[string]any{"role": "editor"}).AssertOK()
	refused(t, there.Get("/api/v1/datasources"), http.StatusNotFound, "resource.not_found")
	if strings.Contains(client.WithToken(bia.Token).Get("/api/v1/auth/me").AssertOK().Body, made.Organization) {
		t.Error("the space is still in the list of who is no administrator")
	}
}

// Whoever tries things in a space does not send them to anybody.
func TestNothingLeavesASpaceByItself(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	source := connect(t, client, ana, nil)
	home := client.WithToken(ana.Token)
	home.PostJSON(widgets, map[string]any{"name": "Watched", "kind": "sql", "dataSourceUlid": source.ULID, "spec": map[string]any{
		"sql": "SELECT 1 AS n", "display": map[string]any{"type": "table"},
	}}).AssertStatus(http.StatusCreated)
	made := inData[madeSpace](t, home.PostJSON(spacesURL, map[string]any{"name": "Try"}).AssertStatus(http.StatusCreated))

	all, err := tenant.Unscoped[models.Widget]("the test looks at both organizations").Get(client.Context())
	if err != nil || len(all) != 2 {
		t.Fatalf("got %d cards and %v", len(all), err)
	}
	var here string
	for _, widget := range all {
		alert := models.WidgetAlert{
			OrganizationID: widget.OrganizationID, WidgetID: widget.ID, MetricPath: "n", Aggregation: "last", Operator: "gt",
			Enabled: true, RunAsUserID: &ana.User.ID, ExecutionBound: true, CooldownMinutes: 60,
		}
		if err := model.Create(client.Context(), &alert); err != nil {
			t.Fatal(err)
		}
		if widget.OrganizationID == ana.Organization.ID {
			here = alert.ULID
		}
	}
	due, err := deliveries.DueAlerts(client.Context())
	if err != nil || len(due) != 1 || due[0].ULID != here {
		t.Errorf("due are %v (%v), and not only the one that is not of %s", due, err, made.Name)
	}
}
