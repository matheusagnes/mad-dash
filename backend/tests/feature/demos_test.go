package feature_test

import (
	"encoding/json/v2"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/models"
	"app/services"
	"app/tests"
)

const visits = "/api/v1/demo/"

type visit struct {
	Token string
	User  struct{ ULID, Email string }
	Demo  struct{ DashboardULID, ExpiresAt string }
}

func visited(t *testing.T, client *laraveltest.Client, what string) visit {
	t.Helper()
	var answer struct{ Data visit }
	body := client.PostJSON(visits+what, map[string]any{"locale": "en"}).AssertStatus(http.StatusCreated).Body
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return answer.Data
}

// theater is an installation that is only for demonstrations.
func theater(t *testing.T, most string) (*laraveltest.Client, func() int) {
	t.Helper()
	root := t.TempDir()
	client := tests.New(t, map[string]string{
		"MD_DEMO_MODE": "true", "MD_SQLITE_ROOT": root, "MD_DEMO_MAX_SESSIONS": most, "MD_DEMO_STARTS_PER_MINUTE": "10",
	})

	return client, func() int {
		t.Helper()
		found, err := filepath.Glob(filepath.Join(root, "samples", "*"))
		if err != nil {
			t.Fatal(err)
		}

		return len(found)
	}
}

func TestEachVisitorHasADemonstrationOfTheirOwn(t *testing.T) {
	client, files := theater(t, "50")
	config := client.Get(visits + "config").AssertOK().Body
	contains(t, config, `"enabled":true`)
	contains(t, config, `"minutes":30`)
	refused(t, client.PostJSON(visits+"sessions", map[string]any{"locale": "xx"}), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, client.PostJSON(visits+"reset", nil), http.StatusUnauthorized, "auth.unauthenticated")

	one, other := visited(t, client, "sessions"), visited(t, client, "sessions")
	if files() != 2 {
		t.Errorf("%d files", files())
	}
	first, second := client.WithToken(one.Token), client.WithToken(other.Token)
	board := dashboards + "/" + one.Demo.DashboardULID
	first.Get(board).AssertOK()
	first.PatchJSON(board, map[string]any{"name": "Mine"}).AssertOK()
	refused(t, second.Get(board), http.StatusNotFound, "resource.not_found")
	refused(t, second.PatchJSON(board, map[string]any{"name": "Theirs"}), http.StatusNotFound, "resource.not_found")
	for _, closed := range []string{"/api/v1/onboarding/sample-data", "/api/v1/uploads/csv", "/api/v1/solution-packages/plan"} {
		refused(t, first.PostJSON(closed, nil), http.StatusForbidden, "auth.forbidden")
	}

	// They choose a goal in the builder, and only read the ones that there are.
	first.Get("/api/v1/goals").AssertOK()
	const nobody = "/api/v1/goals/01arz3ndektsv4rrffq69g5fav"
	for _, answer := range []*webtest.Response{
		first.PostJSON("/api/v1/goals", nil), first.PostJSON("/api/v1/goals/spreadsheet", nil), first.PatchJSON(nobody, nil),
		first.PutJSON(nobody+"/values", nil), first.Delete(nobody), first.Get(nobody), first.Get(nobody + "/now"),
	} {
		refused(t, answer, http.StatusForbidden, "auth.forbidden")
	}

	// Another start ends the one before, and only that.
	again := visited(t, first, "reset")
	refused(t, first.Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")
	client.WithToken(again.Token).Get(dashboards + "/" + again.Demo.DashboardULID).AssertOK()
	refused(t, client.WithToken(again.Token).Get(board), http.StatusNotFound, "resource.not_found")
	second.Get("/api/v1/auth/me").AssertOK()
}

// A visitor is anybody, and types SQL that runs in the memory of this server.
func TestADemonstrationAnswersLittle(t *testing.T) {
	client, _ := theater(t, "50")
	visitor := client.WithToken(visited(t, client, "sessions").Token)
	var found struct{ Data []struct{ ULID string } }
	if err := json.Unmarshal([]byte(visitor.Get("/api/v1/datasources").AssertOK().Body), &found, json.MatchCaseInsensitiveNames(true)); err != nil || len(found.Data) != 1 {
		t.Fatal(found, err)
	}
	url := "/api/v1/datasources/" + found.Data[0].ULID + "/query"
	for _, large := range []string{
		"SELECT zeroblob(300000) AS a",
		"SELECT 1" + strings.Repeat(", 1", 100),
		"WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n) SELECT zeroblob(200000) AS a FROM n",
	} {
		refused(t, visitor.PostJSON(url, map[string]any{"sql": large}), http.StatusUnprocessableEntity, "query.failed")
		visitor.PostJSON(url, map[string]any{"sql": "SELECT zeroblob(200000) AS a"}).AssertOK()
	}
}

func TestAnInstallationThatIsNoDemonstrationStartsNone(t *testing.T) {
	client := tests.New(t, map[string]string{"MD_SQLITE_ROOT": t.TempDir()})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	contains(t, client.Get(visits+"config").AssertOK().Body, `"enabled":false`)
	refused(t, client.PostJSON(visits+"sessions", map[string]any{"locale": "en"}), http.StatusNotFound, "resource.not_found")
	refused(t, client.WithToken(ana.Token).PostJSON(visits+"reset", nil), http.StatusNotFound, "resource.not_found")
	left(t, client, "organizations", 1)
}

func TestThereAreOnlySoManyDemonstrations(t *testing.T) {
	client, files := theater(t, "2")
	var all sync.WaitGroup
	statuses := make(chan int, 5)
	for range 5 {
		all.Go(func() { statuses <- client.PostJSON(visits+"sessions", map[string]any{"locale": "en"}).Status })
	}
	all.Wait()
	close(statuses)
	made := 0
	for status := range statuses {
		switch status {
		case http.StatusCreated:
			made++
		case http.StatusTooManyRequests:
		default:
			t.Errorf("got %d", status)
		}
	}
	if made != 2 || files() != 2 {
		t.Errorf("%d were made, with %d files", made, files())
	}

	// Who has one may start again, and when they are over there is room.
	client.Travel(31 * time.Minute)
	last := visited(t, client, "sessions")
	visited(t, client, "sessions")
	client.Travel(time.Minute)
	visited(t, client.WithToken(last.Token), "reset")
	if files() != 3 {
		t.Errorf("%d files", files())
	}

	for range 11 {
		client.PostJSON(visits+"sessions", nil)
	}
	refused(t, client.PostJSON(visits+"sessions", nil), http.StatusTooManyRequests, "rate_limit.exceeded")
}

func TestADemonstrationThatCannotStartLeavesTheOneBefore(t *testing.T) {
	client, files := theater(t, "50")
	one := visited(t, client, "sessions")
	first := client.WithToken(one.Token)
	never := []string{"CREATE TRIGGER never BEFORE INSERT ON demo_sessions BEGIN SELECT RAISE(ABORT, 'no'); END", "DROP TRIGGER never"}
	if tests.Server() != "" {
		never = []string{"ALTER TABLE demo_sessions ADD CONSTRAINT never CHECK (false) NOT VALID", "ALTER TABLE demo_sessions DROP CONSTRAINT never"}
	}
	if _, err := db.Exec(client.Context(), never[0]); err != nil {
		t.Fatal(err)
	}
	if status := first.PostJSON(visits+"reset", nil).Status; status != http.StatusInternalServerError {
		t.Errorf("got %d", status)
	}
	first.Get(dashboards + "/" + one.Demo.DashboardULID).AssertOK()
	left(t, client, "organizations", 1)
	left(t, client, "users", 1)
	if files() != 1 {
		t.Errorf("%d files", files())
	}
}

func TestWhatIsOverIsErased(t *testing.T) {
	client, files := theater(t, "50")
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	over, shared := visited(t, client, "sessions"), visited(t, client, "sessions")
	find := func(v visit) models.User {
		t.Helper()
		user, err := model.Query[models.User]().WhereEq("ulid", v.User.ULID).First(client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return user
	}
	// Somebody else works there too, so it is not only of the visitor.
	stays := find(shared)
	if err := model.Create(client.Context(), &models.Membership{OrganizationID: *stays.CurrentOrganizationID, UserID: ana.User.ID, Role: models.Viewer}); err != nil {
		t.Fatal(err)
	}
	client.Command("mad-dash:prune-demos").AssertSuccessful()
	left(t, client, "demo_sessions", 2)

	client.Travel(20 * time.Minute)
	active := visited(t, client, "sessions")
	client.Travel(11 * time.Minute)
	refused(t, client.WithToken(over.Token).Get("/api/v1/auth/me"), http.StatusUnauthorized, "auth.unauthenticated")

	// A file that cannot be deleted keeps the rest for another time.
	gone := find(over)
	organization := client.Find[models.Organization](*gone.CurrentOrganizationID)
	session, err := model.Query[models.DemoSession]().WhereEq("user_id", gone.ID).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(session.DatabasePath); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(session.DatabasePath, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	client.Command("mad-dash:prune-demos").AssertExitCode(1)
	left(t, client, "organizations", 4)
	visited(t, client, "sessions") // nobody has to wait for it
	if err := os.RemoveAll(session.DatabasePath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(session.DatabasePath, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	copied := services.From(client.Context()).Databases.Copies(&organization).Path
	if err := errors.Join(os.MkdirAll(filepath.Dir(copied), 0o700), os.WriteFile(copied, nil, 0o600)); err != nil {
		t.Fatal(err)
	}

	client.Command("mad-dash:prune-demos").AssertSuccessful().AssertErrorOutputContains("Removed 1 expired")
	if _, err := os.Stat(copied); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the copies of the visitor are still there: %v", err)
	}
	left(t, client, "organizations", 4)
	left(t, client, "users", 4)
	left(t, client, "dashboards", 3)
	if files() != 3 {
		t.Errorf("%d files", files())
	}
	for table, column := range map[string]string{"query_runs": "organization_id", "data_sources": "organization_id", "widgets": "organization_id", "demo_sessions": "organization_id"} {
		count, err := db.Table(table).WhereEq(column, organization.ID).Count(client.Context())
		if err != nil || count != 0 {
			t.Errorf("%d in %s (%v)", count, table, err)
		}
	}
	if tokens, err := db.Table("personal_access_tokens").WhereEq("user_id", gone.ID).Count(client.Context()); err != nil || tokens != 0 {
		t.Errorf("%d tokens (%v)", tokens, err)
	}
	left(t, client, "query_runs", 3)
	client.WithToken(active.Token).Get(dashboards + "/" + active.Demo.DashboardULID).AssertOK()
	if !strings.HasSuffix(over.User.Email, "@demo.invalid") {
		t.Error(over.User.Email)
	}
}
