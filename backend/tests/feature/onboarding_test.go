package feature_test

import (
	"encoding/json/v2"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/models"
	"app/onboarding"
	"app/tests"
)

const firstSteps = "/api/v1/onboarding"

type stepped struct {
	*onboarding.Snapshot
	t *testing.T
}

func steps(t *testing.T, client *laraveltest.Client, as tests.Person, what string) stepped {
	t.Helper()
	client = client.WithToken(as.Token)
	response := client.Get(firstSteps)
	if what != "" {
		response = client.PostJSON(firstSteps+"/"+what, nil)
	}
	var answer struct {
		Data onboarding.Snapshot `json:"data"`
	}
	if err := json.Unmarshal([]byte(response.AssertOK().Body), &answer); err != nil {
		t.Fatal(err)
	}

	return stepped{&answer.Data, t}
}

func at(moment *string) string {
	if moment == nil {
		return ""
	}

	return *moment
}

func (s stepped) is(what string, got, want any) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("%s is %v, want %v", what, got, want)
	}
}

func TestTheFirstStepsArePersonal(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)

	fresh := steps(t, client, ana, "")
	fresh.is("prompt", fresh.ShouldPrompt, true)
	fresh.is("next", *fresh.NextStep, onboarding.Connect)
	fresh.is("invited", fresh.Done[onboarding.Invite], true) // leo is there
	fresh = steps(t, client, ana, "")
	fresh.is("prompt after reading", fresh.ShouldPrompt, true)

	first := steps(t, client, ana, "steps/connect")
	client.TravelTo(date.Now(client.Context()).Add(time.Hour))
	second := steps(t, client, ana, "steps/connect")
	second.is("connected", at(second.Steps[onboarding.Connect]), at(first.Steps[onboarding.Connect]))
	second.is("started", at(second.StartedAt), at(first.StartedAt))
	second.is("prompt", second.ShouldPrompt, false)
	second.is("completed", at(second.CompletedAt), "")
	last := steps(t, client, ana, "steps/dashboard")
	last.is("completed later", at(last.CompletedAt) > at(last.StartedAt), true)
	last.is("required", last.RequiredDone, true)

	other := steps(t, client, leo, "")
	other.is("of another", at(other.StartedAt), "")
	other.is("of another", other.Done[onboarding.Connect], false)
	other = steps(t, client, leo, "skip")
	other.is("skipped", at(other.SkippedAt) != "", true)
	other.is("prompt", other.ShouldPrompt, false)
	other = steps(t, client, leo, "steps/unknown")
	other.is("steps", len(other.Steps), 3)

	reset := steps(t, client, ana, "reset")
	reset.is("prompt", reset.ShouldPrompt, true)
	reset.is("completed", at(reset.CompletedAt)+at(reset.StartedAt)+at(reset.Steps[onboarding.Connect]), "")

	if _, err := db.Table("organization_user").WhereEq("user_id", leo.User.ID).Update(client.Context(), db.Values{"deactivated_at": date.Now(client.Context())}); err != nil {
		t.Fatal(err)
	}
	alone := steps(t, client, ana, "")
	alone.is("members", alone.Facts.MemberCount, 1)
	alone.is("invited", alone.Done[onboarding.Invite], false)
}

func TestTwoTabsOpenTheFirstSteps(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	var all sync.WaitGroup
	for _, step := range []string{"steps/connect", "steps/dashboard", "steps/invite", "start"} {
		all.Go(func() { client.WithToken(ana.Token).PostJSON(firstSteps+"/"+step, nil).AssertOK() })
	}
	all.Wait()
	left(t, client, "onboarding_states", 1)
	seen := steps(t, client, ana, "")
	for step, moment := range seen.Steps {
		seen.is(string(step), moment != nil, true)
	}
	seen.is("completed", seen.CompletedAt != nil, true)
}

type example struct {
	Data struct {
		DataSource, Dataset, Dashboard struct {
			ULID string `json:"ulid"`
			Name string `json:"name"`
		}
		Created bool `json:"created"`
	} `json:"data"`
}

func sampled(t *testing.T, client *laraveltest.Client, as tests.Person, locale string) (found example) {
	t.Helper()
	body := client.WithToken(as.Token).PostJSON(firstSteps+"/sample-data", map[string]any{"locale": locale}).AssertOK().Body
	if err := json.Unmarshal([]byte(body), &found, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return found
}

func TestTheExampleOfASmallBusiness(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	load := func(as tests.Person) (int, string) {
		answer := client.WithToken(as.Token).PostJSON(firstSteps+"/sample-data", nil)

		return answer.Status, answer.Body
	}
	files := func() int {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(root, "samples", "*"))
		if err != nil {
			t.Fatal(err)
		}

		return len(found)
	}
	if status, _ := load(leo); status != http.StatusForbidden || files() != 0 {
		t.Errorf("a viewer got %d", status)
	}

	// What was chosen for the organization stays.
	if err := model.Update(client.Context(), &ana.Organization, db.Values{"settings": `{"locale":"es"}`}); err != nil {
		t.Fatal(err)
	}
	made := sampled(t, client, eva, "en")
	if !made.Data.Created || made.Data.Dashboard.Name != "My business · sample" {
		t.Errorf("got %+v", made)
	}
	organization := client.Find[models.Organization](ana.Organization.ID)
	if locale := organization.Locale(); locale == nil || *locale != "es" {
		t.Errorf("the settings are %s", *organization.Settings)
	}

	// The numbers that the texts say, for somebody who only reads.
	reader := client.WithToken(leo.Token)
	board := dashboards + "/" + made.Data.Dashboard.ULID
	var shown struct {
		Data struct {
			Layout struct {
				Items []struct{ Widget string }
			}
		}
	}
	if err := json.Unmarshal([]byte(reader.Get(board).AssertOK().Body), &shown, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	wants := [][]string{
		{`"value":"10"`, `"value":"5060"`, `"value":"506"`}, {`5060`}, {`5060`, `6000`},
		{`"value":"3"`, `"value":"1350"`, `"value":"450"`}, nil, {`600`, `450`, `300`},
	}
	if len(shown.Data.Layout.Items) != len(wants) {
		t.Fatalf("%d cards", len(shown.Data.Layout.Items))
	}
	for i, item := range shown.Data.Layout.Items {
		body := reader.Get(rendered(item.Widget, board)).AssertOK().Body
		for _, want := range wants[i] {
			contains(t, body, want)
		}
	}
	facts := steps(t, client, leo, "").Facts
	if !facts.SampleData || at(facts.SampleDashboard) != made.Data.Dashboard.ULID || at(facts.SampleModel) != made.Data.Dataset.ULID {
		t.Errorf("got %+v", facts)
	}

	// Asking again changes nothing, whatever the language.
	client.WithToken(ana.Token).PatchJSON(board, map[string]any{"name": "Ours"}).AssertOK()
	again := sampled(t, client, ana, "pt-BR")
	if again.Data.Created || again.Data.Dashboard.ULID != made.Data.Dashboard.ULID || again.Data.Dashboard.Name != "Ours" {
		t.Errorf("got %+v", again)
	}
	left(t, client, "dashboards", 1)

	// Another organization has its own, even when its settings point here.
	if err := model.Update(client.Context(), &bia.Organization, db.Values{"settings": organization.Settings}); err != nil {
		t.Fatal(err)
	}
	if facts := steps(t, client, bia, "").Facts; facts.SampleData || facts.SampleDashboard != nil {
		t.Errorf("got %+v", facts)
	}
	theirs := sampled(t, client, bia, "pt-BR")
	if !theirs.Data.Created || theirs.Data.Dashboard.Name != "Minha empresa · exemplo" || files() != 2 {
		t.Errorf("got %+v, %d files", theirs, files())
	}

	// Who may not see all of it does not hear of it.
	change(t, client, "data_sources", made.Data.DataSource.ULID, db.Values{"restricted": true})
	if facts := steps(t, client, eva, "").Facts; facts.SampleData || facts.SampleDashboard != nil || facts.SampleModel != nil {
		t.Errorf("got %+v", facts)
	}
	if status, body := load(eva); status != http.StatusNotFound {
		t.Errorf("got %d: %s", status, body)
	}
	change(t, client, "data_sources", made.Data.DataSource.ULID, db.Values{"restricted": false})
	for table, ulid := range map[string]string{"dashboards": made.Data.Dashboard.ULID, "datasets": made.Data.Dataset.ULID} {
		folder := filed(t, client, ana, "Secret "+table)
		restrict(t, client, ana, folder, "view")
		collection, err := model.Query[models.Collection]().WhereEq("ulid", folder).First(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		change(t, client, table, ulid, db.Values{"collection_id": collection.ID})
		if status, body := load(eva); status != http.StatusNotFound {
			t.Errorf("got %d: %s", status, body)
		}
		change(t, client, table, ulid, db.Values{"collection_id": nil})
	}
	sampled(t, client, eva, "en")
}

func TestAnExampleThatCannotBeMadeLeavesNothing(t *testing.T) {
	root := t.TempDir()
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": root})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	nothing := func(root string) {
		t.Helper()
		for _, table := range []string{"data_sources", "datasets", "widgets", "dashboards"} {
			left(t, client, table, 0)
		}
		if found, _ := filepath.Glob(filepath.Join(root, "samples", "*")); len(found) > 0 {
			t.Errorf("left %v", found)
		}
	}

	never := []string{"CREATE TRIGGER never BEFORE INSERT ON dashboard_versions BEGIN SELECT RAISE(ABORT, 'no'); END", "DROP TRIGGER never"}
	if tests.Server() != "" {
		never = []string{"ALTER TABLE dashboard_versions ADD CONSTRAINT never CHECK (false) NOT VALID", "ALTER TABLE dashboard_versions DROP CONSTRAINT never"}
	}
	if _, err := db.Exec(client.Context(), never[0]); err != nil {
		t.Fatal(err)
	}
	if status := client.WithToken(ana.Token).PostJSON(firstSteps+"/sample-data", nil).Status; status != http.StatusInternalServerError {
		t.Errorf("got %d", status)
	}
	nothing(root)
	if _, err := db.Exec(client.Context(), never[1]); err != nil {
		t.Fatal(err)
	}

	// While rows are protected, only administrators connect to databases.
	change(t, client, "organizations", ana.Organization.ULID, db.Values{"row_security_enforced": true})
	refused(t, client.WithToken(eva.Token).PostJSON(firstSteps+"/sample-data", nil), http.StatusForbidden, "auth.forbidden")
	nothing(root)
	sampled(t, client, ana, "en")

	client = tests.New(t, map[string]string{"MD_SQLITE_ROOT": root, "MD_ALLOW_SQLITE": "false"})
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	refused(t, client.WithToken(bia.Token).PostJSON(firstSteps+"/sample-data", nil), http.StatusUnprocessableEntity, "datasource.invalid")
	if _, err := os.Stat(filepath.Join(root, "samples", "org_"+strings.ToLower(bia.Organization.ULID)+".sqlite")); err == nil {
		t.Error("the file was made")
	}
	left(t, client, "data_sources", 0)
}
