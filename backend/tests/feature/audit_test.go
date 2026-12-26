package feature_test

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/exports"
	"app/factors"
	"app/models"
	"app/tests"
)

const trail = "/api/v1/organizations/current/audit"

type line struct {
	Action, Channel, Actor, IPAddress string
	Person                            struct{ ULID string }
	Subject                           struct{ Kind, Ref, Name string }
	Details                           map[string]any
}

// lines reads the trail as a person, the last line first.
func lines(t *testing.T, client *laraveltest.Client, as tests.Person, query string) []line {
	t.Helper()
	var answer struct{ Data []line }
	body := client.WithToken(as.Token).Get(trail + "?perPage=100&" + query).AssertOK().Body
	if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}

	return answer.Data
}

// elsewhere are the actions that this test does not make: the tests of each one look for its
// line.
var elsewhere = append([]models.AuditAction{
	models.SentAction, models.ConversationRead, models.AgentActed,
	models.WritingChanged, models.WriteTargetChanged, models.RowsWritten, models.ProcedureCalled, models.WritingUndone, models.OwnCodeChanged, models.CodeAllowed,
	models.SpaceCreated, models.SpaceBrought, models.SpaceErased, models.OutletCreated, models.OutletChanged, models.OutletDeleted,
	models.LakeAdded, models.LakeEdited, models.LakeRemoved, models.LakeLetIn, models.LakeTurnedAway, models.LakeWentBack, models.LakePersonGone,
	models.LakePlanned, models.LakePlanLetIn, models.LakePlanDropped, models.UploadDeleted,
	models.TransformAdded, models.TransformEdited, models.TransformRemoved, models.PythonChanged,
	models.PostConfirmed, models.PostCancelled, models.PostWentOut, models.PostDidNot, models.PostInDoubt, models.PostResolved, models.PostReviewed,
	models.PostLoginChanged, models.PostProfileChange, models.PostLinkOpened, models.PostLinkChanged, models.PostLinkClosed,
	models.TransformOpened, models.TransformClosed, models.TimesChanged, models.TransformPlanned, models.TransformPlanLetIn, models.TransformPlanDropped,
	models.TemplateChosen, models.TemplateApplied, models.TranslationsChanged, models.CommentShared,
	models.ContentApplied, models.ContentProposed, models.RepositoryChanged, models.SourceReplaced, models.MailChanged,
	models.AdProposed, models.AdConfirmed, models.AdDiscarded, models.AdChanged, models.AdNotChanged, models.AdInDoubt, models.AdResolved, models.AdAccountChanged,
}, aboutCustomers...)

var aboutCustomers = []models.AuditAction{
	models.CustomerCreated, models.CustomerChanged, models.CustomerArchived, models.CustomerReopened, models.CustomerResumed, models.CustomerDeleted,
	models.CustomerTeamChanged, models.CustomerPersonAdded, models.CustomerPersonRemoved, models.CustomerContent, models.CustomerDatabases, models.OverviewChanged,
}

func TestTheTrailHasEveryActionAndNoSecret(t *testing.T) {
	w := tell(t, nil)
	client := w.client
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &w.ana.Organization)
	mia := tests.Join(t, client, "mia@example.com", models.Viewer, nil)
	owner := client.WithToken(w.ana.Token)
	organization, member := "/api/v1/organizations/current", "/api/v1/organizations/members/"+leo.User.ULID
	did := func(method, address string, body any) string {
		t.Helper()
		client.Travel(61 * time.Second)
		text := ""
		if body != nil {
			written, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			text = string(written)
		}
		request, _ := http.NewRequest(method, address, strings.NewReader(text))
		request.Header.Set("Content-Type", "application/json")
		answer := owner.Do(request)
		if answer.Status >= 300 {
			t.Fatalf("%s %s answers %d: %s", method, address, answer.Status, answer.Body)
		}

		return answer.Body
	}
	idOf := func(body string) string {
		t.Helper()
		var answer struct{ Data struct{ ID int64 } }
		if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}

		return fmt.Sprint(answer.Data.ID)
	}
	var secrets []string
	secret := func(body, field string) string {
		t.Helper()
		var answer struct{ Data map[string]any }
		if err := json.Unmarshal([]byte(body), &answer, json.MatchCaseInsensitiveNames(true)); err != nil {
			t.Fatal(err)
		}
		value, _ := answer.Data[field].(string)
		if value == "" {
			t.Fatalf("no %s in %s", field, body)
		}
		secrets = append(secrets, value)

		return body
	}

	// People.
	client.PostJSON("/api/v1/auth/login", map[string]any{"email": "leo@example.com", "password": tests.Password}).AssertOK()
	secrets = append(secrets, tests.Password)
	did("POST", organization+"/invitations", map[string]any{"email": "new@example.com", "role": "viewer"})
	invitation := ulidOf(t, did("POST", organization+"/invitations", map[string]any{"email": "other@example.com", "role": "viewer"}))
	did("DELETE", organization+"/invitations/"+invitation, nil)
	did("POST", "/api/v1/organizations/members", map[string]any{"email": "mia@example.com", "role": "viewer"})
	did("DELETE", "/api/v1/organizations/members/"+mia.User.ULID, nil)
	did("PATCH", member, map[string]any{"role": "editor"})
	did("PATCH", member, map[string]any{"role": "viewer"})
	did("PUT", member+"/operational-monitoring", map[string]any{"enabled": true})
	did("PUT", member+"/attributes", map[string]any{"attributes": []any{map[string]any{"name": "area", "values": []string{"qxvalue"}}}})
	did("PUT", organization+"/sign-in-rules", map[string]any{"requireSecondFactor": false})
	enroll(t, client.WithToken(leo.Token))
	if factor, err := factors.Of(client.Context(), leo.User.ID); err != nil || factor == nil {
		t.Fatal("no second factor", err)
	}
	did("DELETE", member+"/second-factor", nil)
	did("DELETE", member+"/sessions", nil)

	// Access.
	group := ulidOf(t, did("POST", organization+"/groups", map[string]any{"name": "Sales", "userIds": []string{leo.User.ULID}}))
	did("PUT", organization+"/groups/"+group, map[string]any{"name": "Sales", "userIds": []string{}, "downloads": false})
	did("PUT", "/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{"restricted": true, "userIds": []string{w.eva.User.ULID}})
	rules := policy{t, owner, "/api/v1/datasources/" + w.source.ULID + "/row-policy"}
	rules.save(only("region", to("group", group, "qxvalue")))
	did("PUT", rules.url+"/protection", map[string]any{"mode": "rules", "baseline": rules.baseline(), "open": []any{}})
	did("PUT", rules.url+"/protection", map[string]any{"mode": "open", "baseline": rules.baseline(), "open": []any{}})
	did("DELETE", organization+"/row-security", nil)
	did("DELETE", organization+"/groups/"+unused(t, did, organization), nil)
	did("PUT", "/api/v1/sso/connection", map[string]any{"defaultRole": "viewer"})

	// Looks.
	did("PUT", organization+"/brand", map[string]any{"name": "Acme", "accent": "#c2410c"})
	look := ulidOf(t, did("POST", organization+"/themes", map[string]any{"name": "Night", "theme": map[string]any{"mode": "dark"}}))
	did("PUT", organization+"/themes/"+look, map[string]any{"name": "Night", "theme": map[string]any{"mode": "auto"}})
	did("DELETE", organization+"/themes/"+look, nil)

	// Keys.
	key := idOf(secret(did("POST", organization+"/api-keys", map[string]any{"name": "Server", "role": "admin"}), "key"))
	did("DELETE", organization+"/api-keys/"+key, nil)
	agent := idOf(secret(did("POST", "/api/v1/mcp/tokens", map[string]any{"name": "Agent"}), "token"))
	did("PATCH", "/api/v1/mcp/tokens/"+agent, map[string]any{"name": "Agent two"})
	did("DELETE", "/api/v1/mcp/tokens/"+agent, nil)
	did("PUT", "/api/v1/ai/org-keys/openrouter", map[string]any{"key": "sk-qxsecret-1234"})
	did("DELETE", "/api/v1/ai/org-keys/openrouter", nil)
	did("PUT", "/api/v1/ai/settings", map[string]any{"name": "Nina"})
	scim := idOf(secret(did("POST", "/api/v1/sso/scim/tokens", map[string]any{"name": "Directory"}), "token"))
	did("DELETE", "/api/v1/sso/scim/tokens/"+scim, nil)

	// Results.
	did("POST", "/api/v1/datasources/"+w.source.ULID+"/query", map[string]any{"sql": "SELECT 'qxvalue' AS qxsql"})
	did("GET", w.board, nil)
	did("POST", "/api/v1/downloads", map[string]any{"widget": w.widget, "format": "csv"})
	secret(did("POST", w.board+"/public-link", nil), "token")
	did("POST", w.board+"/public-link", map[string]any{"downloads": false})
	client.Get("/api/public/v1/dashboards/" + secrets[len(secrets)-1]).AssertOK()
	did("POST", w.board+"/public-link", map[string]any{"password": "qxsecret"})
	did("DELETE", w.board+"/public-link", nil)
	did("PUT", w.board+"/share", map[string]any{"embedOrigins": []string{"https://shop.example.com"}})
	token, jti := issued(t, client, w.ana, strings.TrimPrefix(w.board, dashboards+"/"), map[string]any{"subject": "qxvalue"})
	secrets = append(secrets, token, "qxsecret", "qxvalue", "qxsql", "SELECT")
	client.WithToken(token).Get("/api/embed/v1/dashboards/" + strings.TrimPrefix(w.board, dashboards+"/")).AssertOK()
	did("DELETE", "/api/v1/embed-tokens/"+jti, nil)

	told := lines(t, client, w.ana, "")
	for _, action := range models.AuditActions {
		if !slices.Contains(elsewhere, action) && !slices.ContainsFunc(told, func(l line) bool { return l.Action == string(action) }) {
			t.Errorf("nothing in the trail says %q", action)
		}
	}
	for _, channel := range []models.Channel{models.StudioChannel, models.PublicChannel, models.EmbedChannel} {
		if !slices.ContainsFunc(told, func(l line) bool { return l.Action == "viewed" && l.Channel == string(channel) }) {
			t.Errorf("nothing says that the dashboard was seen through %q", channel)
		}
	}
	rows, err := db.Table("audit_events").Get[struct{ SubjectName, Details, SubjectRef *string }](client.Context())
	if err != nil {
		t.Fatal(err)
	}
	written, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range secrets {
		if strings.Contains(string(written), value) {
			t.Errorf("the trail has %q", value)
		}
	}
}

// unused makes a group that nothing uses.
func unused(t *testing.T, did func(method, address string, body any) string, organization string) string {
	return ulidOf(t, did("POST", organization+"/groups", map[string]any{"name": "Nobody", "userIds": []string{}}))
}

func TestTheTrailIsReadByAdministratorsAndChangedByNobody(t *testing.T) {
	w := tell(t, nil)
	stranger := tests.Join(t, w.client, "zoe@example.com", models.Owner, nil)
	owner := w.client.WithToken(w.ana.Token)
	w.client.WithToken(w.eva.Token).Get(w.board).AssertOK()

	mine := lines(t, w.client, w.ana, "action=viewed")
	if len(mine) != 1 || mine[0].Person.ULID != w.eva.User.ULID || mine[0].Subject.Kind != "dashboard" || mine[0].Subject.Name != "Sales" || mine[0].Channel != "studio" {
		t.Fatalf("got %+v", mine)
	}
	if theirs := lines(t, w.client, stranger, ""); len(theirs) != 0 {
		t.Errorf("another organization reads %+v", theirs)
	}
	for _, address := range []string{trail, trail + "/file"} {
		refused(t, w.client.WithToken(w.eva.Token).Get(address), http.StatusForbidden, "auth.forbidden")
		w.client.Get(address).AssertStatus(http.StatusUnauthorized)
	}

	// The clock is at the thirteenth of January.
	for query, want := range map[string]int{
		"person=" + w.eva.User.ULID:                         1,
		"person=" + stranger.User.ULID:                      0,
		"subject=" + mine[0].Subject.Ref + "&action=viewed": 1,
		"action=viewed&from=2027-01-13&to=2027-01-13":       1,
		"action=viewed&from=2027-01-14":                     0,
		"action=viewed&to=2027-01-12":                       0,
	} {
		if got := lines(t, w.client, w.ana, query); len(got) != want {
			t.Errorf("%s has %d lines, not %d", query, len(got), want)
		}
	}
	for _, query := range []string{"action=nothing", "from=yesterday", "to=2027-02-31"} {
		owner.Get(trail + "?" + query).AssertStatus(http.StatusUnprocessableEntity)
	}

	// The file has what the filters let through, and says that it was taken.
	file := owner.Get(trail + "/file?action=viewed").AssertOK().Body
	if !strings.Contains(file, "eva@example.com") || strings.Contains(file, "published") || strings.Count(file, "\r\n") != 2 {
		t.Errorf("got %s", file)
	}
	contains(t, owner.Get(trail+"/file?format=json&action=viewed").AssertOK().Body, `"action":"viewed"`)
	if got := lines(t, w.client, w.ana, "action=downloaded"); len(got) != 2 || got[0].Subject.Kind != "audit" {
		t.Errorf("got %+v", got)
	}

	eachRoute(t, trail, func(name, method, _ string) {
		if method != http.MethodGet {
			t.Errorf("%s could change the trail", name)
		}
	})
	event, err := model.Query[models.AuditEvent]().First(w.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if model.Update(w.client.Context(), &event, db.Values{"action": "viewed"}) == nil || model.Delete(w.client.Context(), &event) == nil {
		t.Error("a line changed")
	}
}

func TestTheTrailIsForgottenWithTime(t *testing.T) {
	w := tell(t, map[string]string{"MD_AUDIT_RETENTION_DAYS": "30"})
	count := func() int {
		t.Helper()
		lines, err := db.Table("audit_events").Count(w.client.Context())
		if err != nil {
			t.Fatal(err)
		}

		return lines
	}
	before := count()
	if before == 0 {
		t.Fatal("nothing was written down")
	}
	w.client.Travel(29 * 24 * time.Hour)
	w.client.Command("mad-dash:prune-audit").AssertSuccessful()
	if got := count(); got != before {
		t.Errorf("%d lines are left of %d", got, before)
	}
	w.client.Travel(2 * 24 * time.Hour)
	w.client.Command("mad-dash:prune-audit").AssertSuccessful()
	if got := count(); got != 0 {
		t.Errorf("%d lines are left", got)
	}
}

// A key and an agent are not the person at the screen.
func TestTheTrailTellsTheWayIn(t *testing.T) {
	w := tell(t, nil)
	key := keyOf(t, w.client, w.ana, "Server", models.Editor, nil)
	w.client.WithToken(key.Key).Get(w.board).AssertOK()
	got := lines(t, w.client, w.ana, "action=viewed")
	if len(got) != 1 || got[0].Channel != "api" || got[0].Actor != "Server" || got[0].Person.ULID != "" {
		t.Errorf("got %+v", got)
	}
}

func TestALongTrailLeavesWhole(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	const all = 2345 // it is read in parts of a thousand
	for from := 0; from < all; from += 100 {
		rows := make([]db.Values, min(100, all-from))
		for i := range rows {
			// As they come in, and with the same moment for all, which says nothing of the order.
			rows[i] = db.Values{
				"organization_id": ana.Organization.ID, "channel": "studio", "action": "viewed", "subject_kind": "dashboard",
				"subject_name": fmt.Sprintf("n%04d", from+i), "created_at": "2027-01-01 00:00:00",
			}
		}
		if err := db.Table("audit_events").Insert(client.Context(), rows...); err != nil {
			t.Fatal(err)
		}
	}
	file := client.WithToken(ana.Token).Get(trail + "/file?action=viewed").AssertOK().Body
	got := regexp.MustCompile(`\bn\d{4}\b`).FindAllString(file, -1)
	if len(got) != all {
		t.Fatalf("%d lines left, and not %d", len(got), all)
	}
	for i, name := range got {
		if name != fmt.Sprintf("n%04d", i) {
			t.Fatalf("%s is in place %d", name, i)
		}
	}
}

func TestALinkMadeAtTheSameTimeKeepsDownloadsOff(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	for range 8 {
		w.client.Travel(61 * time.Second) // there is a limit of requests
		owner.Delete(w.board + "/public-link").AssertNoContent()
		var both sync.WaitGroup
		for _, body := range []map[string]any{{"downloads": false}, {}, {}} {
			both.Go(func() {
				if answer := owner.PostJSON(w.board+"/public-link", body); answer.Status >= 300 {
					t.Errorf("got %d %s", answer.Status, answer.Body)
				}
			})
		}
		both.Wait()
		contains(t, owner.Get(w.board+"/public-link").AssertOK().Body, `"downloads":false`)
	}
}

func inAGroup(t *testing.T, w *told, downloads bool, people ...tests.Person) string {
	t.Helper()
	ulids := []string{}
	for _, person := range people {
		ulids = append(ulids, person.User.ULID)
	}

	return ulidOf(t, w.client.WithToken(w.ana.Token).PostJSON("/api/v1/organizations/current/groups", map[string]any{
		"name": fmt.Sprint("Group ", time.Now().UnixNano()), "userIds": ulids, "downloads": downloads,
	}).AssertStatus(http.StatusCreated).Body)
}

func TestAGroupKeepsResultsFromLeaving(t *testing.T) {
	c := clerkWith(t, "model", nil)
	const code = "download.forbidden"
	board := strings.TrimPrefix(c.board, dashboards+"/")
	eva := c.client.WithToken(c.eva.Token)
	csv := map[string]any{"format": "csv"}
	ready := c.ask(c.eva, csv)
	address := files + "/" + ready.ULID + "/file"
	eva.Get(address).AssertOK()
	subscription := c.subscription(map[string]any{"attachments": []string{"csv"}})

	inAGroup(t, c.told, true, c.eva)
	eva.Get(address).AssertOK()
	inAGroup(t, c.told, false, c.eva, c.ana) // one that says no is enough

	refused(t, eva.Get(address), http.StatusForbidden, code)
	refused(t, eva.PostJSON(widgets+"/"+c.card+"/exports", csv), http.StatusForbidden, code)
	refused(t, eva.PostJSON(widgets+"/"+c.card+"/exports", map[string]any{"format": "pdf"}), http.StatusForbidden, code)
	refused(t, eva.PostJSON(c.board+"/exports", nil), http.StatusForbidden, code)
	for _, sent := range []map[string]any{{"widget": c.card}, {"dashboard": board}, {"dashboard": board, "widget": c.widget}} {
		sent["format"] = "png"
		refused(t, eva.PostJSON("/api/v1/downloads", sent), http.StatusForbidden, code)
	}
	refused(t, eva.PostJSON("/api/v1/downloads", map[string]any{"widget": "01hzzzzzzzzzzzzzzzzzzzzzzz", "format": "png"}), http.StatusNotFound, "resource.not_found")
	refused(t, eva.PatchJSON(subscription, map[string]any{"attachments": []string{"xlsx"}}), http.StatusForbidden, code)
	contains(t, eva.Get("/api/v1/auth/me").AssertOK().Body, `"downloads":false`)
	eva.Get(widgets + "/" + c.card + "/render").AssertOK()

	// Nor through somebody without an account.
	refused(t, eva.PostJSON(c.board+"/public-link", map[string]any{"downloads": true}), http.StatusForbidden, code)
	refused(t, eva.PostJSON(c.board+"/embed-token", map[string]any{"downloads": true}), http.StatusForbidden, code)
	contains(t, eva.PostJSON(c.board+"/public-link", nil).AssertStatus(http.StatusCreated).Body, `"downloads":false`)

	// Whoever decides it is above it.
	c.client.WithToken(c.ana.Token).PostJSON("/api/v1/downloads", map[string]any{"dashboard": board, "format": "xlsx"}).AssertStatus(http.StatusNoContent)
	contains(t, c.client.WithToken(c.ana.Token).Get("/api/v1/auth/me").AssertOK().Body, `"downloads":true`)

	// The message still goes, without the files.
	c.client.Travel(time.Hour)
	c.run()
	emails := c.sent.Emails()
	if len(emails) == 0 {
		t.Fatal("nothing was sent")
	}
	for _, email := range emails {
		if text := fmt.Sprintf("%+v", email); strings.Contains(text, ".csv") {
			t.Error("a file left")
		}
	}
	if got := lines(t, c.client, c.ana, "action=sent"); len(got) != 1 || got[0].Channel != "server" || got[0].Person.ULID != c.eva.User.ULID || len(got[0].Details["formats"].([]any)) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestAVisitorDownloadsOnlyWhereItIsOn(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	_, dataset := modeled(t, client, ana, connect(t, client, ana, nil), sales())
	board, widget := shown(t, client, ana, dataset)
	hidden := drawn(t, client, ana, dataset) // on no dashboard
	owner := client.WithToken(ana.Token)

	try := func(visitor *laraveltest.Client, page, address string, on bool) {
		t.Helper()
		contains(t, visitor.Get(page).AssertOK().Body, fmt.Sprintf(`"downloads":%t`, on))
		for _, sent := range []map[string]any{{"format": "xlsx"}, {"format": "csv", "widget": widget}} {
			answer := visitor.PostJSON(address, sent)
			if on {
				answer.AssertStatus(http.StatusNoContent)
			} else {
				refused(t, answer, http.StatusForbidden, "download.forbidden")
			}
		}
		if status := visitor.PostJSON(address, map[string]any{"format": "csv", "widget": hidden}).Status; status != http.StatusForbidden && status != http.StatusNotFound {
			t.Errorf("a card of nowhere answers %d", status)
		}
	}
	for _, on := range []bool{true, false} {
		token, _ := issued(t, client, ana, board, map[string]any{"downloads": on})
		try(client.WithToken(token), "/api/embed/v1/dashboards/"+board, "/api/embed/v1/downloads", on)

		body := owner.PostJSON(dashboards+"/"+board+"/public-link", map[string]any{"downloads": on}).Body
		contains(t, body, fmt.Sprintf(`"downloads":%t`, on))
		link := policy{t, owner, ""}.field(body, "token")
		try(client, "/api/public/v1/dashboards/"+url.PathEscape(link), "/api/public/v1/dashboards/"+link+"/downloads", on)
		pdf := client.PostJSON("/api/public/v1/dashboards/"+link+"/exports", nil)
		if on {
			refused(t, pdf, http.StatusUnprocessableEntity, "export.no_pdf") // Typst is not in this test
		} else {
			refused(t, pdf, http.StatusForbidden, "download.forbidden")
		}
	}
	got := lines(t, client, ana, "action=downloaded")
	if len(got) != 4 {
		t.Errorf("%d downloads were written down, not 4: %+v", len(got), got)
	}
	for _, one := range got {
		if one.Actor != "" || one.Channel != "embed" && one.Channel != "public" {
			t.Errorf("got %+v", one)
		}
	}
}

func TestAFileInTheQueueObeysTheGroupOfWhenItRuns(t *testing.T) {
	c := clerkWith(t, "model", nil)
	queued := queuetest.New(c.client, queuetest.Only(exports.Write{}))
	asked := c.ask(c.eva, map[string]any{"format": "csv"})
	inAGroup(t, c.told, false, c.eva)
	for _, job := range queued.Pushed[exports.Write]() {
		c.client.Attempt(job.Job).AssertSucceeded()
	}
	var after models.ExportSummary
	c.read(c.client.WithToken(c.eva.Token).Get(files+"/"+asked.ULID).AssertOK().Body, &after)
	if after.Status != models.ExportFailed || after.Error == nil || *after.Error != "download.forbidden" {
		t.Errorf("got %+v", after)
	}
	if left := c.left(); len(left) != 0 {
		t.Errorf("%v stayed on the disk", left)
	}
}

func TestTheTrailTellsWhatADirectoryAndAProviderDid(t *testing.T) {
	client := tests.New(t, nil)
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	directory := directoryOf(t, client, ana)
	id := directory.create("rui@example.com", "")
	directory.patch("/Users/"+id, `{"op":"replace","path":"active","value":false}`)
	for _, action := range []string{"member_added", "member_removed"} {
		got := lines(t, client, ana, "action="+action)
		if len(got) != 1 || got[0].Channel != "scim" || got[0].Actor != "" || got[0].Subject.Kind != "member" || got[0].Details["by"] != "scim" {
			t.Errorf("%s: got %+v", action, got)
		}
	}

	// A provider answers for one organization, and the others are not told.
	saml := tests.New(t, samlVariables)
	acme := federate(t, saml, "acme", nil)
	acme.mustSignIn("bia@acme.example.com", "Staff")
	if got := lines(t, saml, acme.admin, "action=signed_in"); len(got) != 1 || got[0].Details["method"] != "saml" {
		t.Errorf("got %+v", got)
	}
}

// recorded are the routes that leave a line of what they change, and unrecorded the ones that do not:
// the content and the settings of a person are not about who may do what.
var (
	recorded = strings.Fields(`
	POST /api/v1/auth/login POST /api/v1/auth/login/code POST /api/v1/auth/passkey POST /api/v1/auth/register
	POST /api/v1/auth/password/reset POST /api/v1/auth/saml/{connection}/acs POST /api/v1/invitations/{token}/accept
	PUT /api/v1/ai/org-keys/{provider} DELETE /api/v1/ai/org-keys/{provider}
	PUT /api/v1/ai/settings PUT /api/v1/ai/slack DELETE /api/v1/ai/slack POST /api/v1/connectors/links DELETE /api/v1/connectors/links/{link}
	POST /api/v1/mcp/tokens PATCH /api/v1/mcp/tokens/{id} PUT /api/v1/mcp/config POST /api/v1/mcp/authorization DELETE /api/v1/mcp/tokens/{id}
	POST /api/v1/organizations/current/api-keys POST /api/v1/organizations/current/api-keys/{id}/secret DELETE /api/v1/organizations/current/api-keys/{id}
	POST /api/v1/webhooks PATCH /api/v1/webhooks/{ulid} DELETE /api/v1/webhooks/{ulid} POST /api/v1/webhooks/{ulid}/secret
	POST /api/v1/organizations/current/groups PUT /api/v1/organizations/current/groups/{ulid} DELETE /api/v1/organizations/current/groups/{ulid} PUT /api/v1/organizations/current/groups/{ulid}/members
	POST /api/v1/organizations/current/invitations DELETE /api/v1/organizations/current/invitations/{ulid}
	PUT /api/v1/organizations/current/own-code POST /api/v1/organizations/current/own-code/allowed
	POST /api/v1/spaces POST /api/v1/spaces/{ulid}/bring DELETE /api/v1/spaces/{ulid}
	PUT /api/v1/organizations/current/sign-in-rules PUT /api/v1/organizations/current/mail DELETE /api/v1/organizations/current/row-security
	POST /api/v1/organizations/members PATCH /api/v1/organizations/members/{userUlid} DELETE /api/v1/organizations/members/{userUlid}
	PUT /api/v1/organizations/members/{userUlid}/attributes PUT /api/v1/organizations/members/{userUlid}/operational-monitoring
	DELETE /api/v1/organizations/members/{userUlid}/sessions DELETE /api/v1/organizations/members/{userUlid}/sessions/{id}
	DELETE /api/v1/organizations/members/{userUlid}/second-factor
	PUT /api/v1/organizations/current/brand POST /api/v1/organizations/current/themes
	PUT /api/v1/organizations/current/themes/{theme} DELETE /api/v1/organizations/current/themes/{theme}
	POST /api/v1/lake/tables PUT /api/v1/lake/tables/{ulid} POST /api/v1/lake/tables/{ulid}/changes DELETE /api/v1/lake/tables/{ulid}
	PUT /api/v1/organizations/current/python
	POST /api/v1/transforms PUT /api/v1/transforms/{ulid} DELETE /api/v1/transforms/{ulid}
	POST /api/v1/transforms/from-model POST /api/v1/transforms/{ulid}/model POST /api/v1/transforms/{ulid}/versions/{version}/restore PUT /api/v1/transforms/{ulid}/opening
	POST /api/v1/transform-plans POST /api/v1/transform-plans/{ulid}/approve POST /api/v1/transform-plans/{ulid}/refuse
	POST /api/v1/transform-schedules PUT /api/v1/transform-schedules/{ulid} DELETE /api/v1/transform-schedules/{ulid}
	POST /api/v1/lake/plans POST /api/v1/lake/plans/{ulid}/approve POST /api/v1/lake/plans/{ulid}/refuse
	POST /api/v1/lake/erasures POST /api/v1/lake/erasures/{ulid}/again
	POST /api/v1/lake/tables/{ulid}/runs/{run}/publish POST /api/v1/lake/tables/{ulid}/runs/{run}/discard
	POST /api/v1/auth/host POST /api/v1/sso/host-logins PUT /api/v1/sso/host-logins/{ulid} DELETE /api/v1/sso/host-logins/{ulid}
	PUT /api/v1/sso/connection POST /api/v1/sso/connection/keypair POST /api/v1/sso/scim/tokens DELETE /api/v1/sso/scim/tokens/{id}
	POST /api/v1/customers PATCH /api/v1/customers/{ulid} DELETE /api/v1/customers/{ulid} PUT /api/v1/customers/{ulid}/team
	POST /api/v1/customers/{ulid}/archive POST /api/v1/customers/{ulid}/reopen POST /api/v1/customers/{ulid}/resume
	PUT /api/v1/customers/overview/indicators PUT /api/v1/organizations/current/translations/{locale}
	POST /api/v1/customers/{ulid}/people DELETE /api/v1/customers/{ulid}/people/{userUlid}
	PUT /api/v1/templates/{ulid} POST /api/v1/templates/{ulid}/copies
	PUT /api/v1/datasources/{ulid}/writing POST /api/v1/writes PUT /api/v1/writes/{ulid} DELETE /api/v1/writes/{ulid}
	POST /api/v1/writes/{ulid}/changes POST /api/v1/writes/{ulid}/calls POST /api/v1/writes/{ulid}/changes/{change}/undo
	POST /api/v1/widgets/{widget}/outlets PATCH /api/v1/widgets/{widget}/outlets/{outlet} DELETE /api/v1/widgets/{widget}/outlets/{outlet}
	PUT /api/v1/collections/{ulid}/access PUT /api/v1/datasources/{ulid}/access
	PUT /api/v1/datasources/{ulid}/row-policy PUT /api/v1/datasources/{ulid}/row-policy/protection
	POST /api/v1/datasources/{ulid}/query POST /api/v1/datasets/{ulid}/preview POST /api/v1/downloads
	POST /api/v1/dashboards/{ulid}/publish POST /api/v1/dashboards/{ulid}/versions/{version}/rollback PUT /api/v1/dashboards/{ulid}/share
	POST /api/v1/dashboards/{ulid}/public-link DELETE /api/v1/dashboards/{ulid}/public-link
	POST /api/v1/timelines/{ulid}/links/public DELETE /api/v1/timelines/{ulid}/links/public
	PUT /api/v1/timelines/{ulid}/embed/sites POST /api/v1/timelines/{ulid}/embed/token
	POST /api/v1/posts/logins/finish DELETE /api/v1/posts/logins/{login} PUT /api/v1/posts/apps/{app} DELETE /api/v1/posts/apps/{app}
	POST /api/v1/posts/profiles PATCH /api/v1/posts/profiles/{profile} DELETE /api/v1/posts/profiles/{profile}
	POST /api/v1/posts/links PATCH /api/v1/posts/links/{link} DELETE /api/v1/posts/links/{link}
	POST /api/v1/posts/{post}/confirm POST /api/v1/posts/{post}/cancel POST /api/v1/posts/{post}/notes POST /api/v1/posts/{post}/places/{place}/resolve
	POST /api/v1/campaigns/accounts PATCH /api/v1/campaigns/accounts/{account} DELETE /api/v1/campaigns/accounts/{account}
	POST /api/v1/campaigns/changes POST /api/v1/campaigns/boosts DELETE /api/v1/campaigns/changes/{change}
	POST /api/v1/campaigns/changes/{change}/confirm POST /api/v1/campaigns/changes/{change}/resolve
	POST /api/v1/dashboards/{ulid}/embed-token DELETE /api/v1/embed-tokens/{jti} POST /api/v1/dashboards/{ulid}/integration-preview`)
	unrecorded = []string{
		"/api/v1/auth/logout", "/api/v1/auth/saml/{connection}/logout", "/api/v1/auth/passkey/question", "/api/v1/auth/password/forgot", "/api/v1/me/", "/api/v1/demo/", "/api/v1/onboarding/",
		"/api/v1/organizations/switch", "/api/v1/organizations/current/invitations/{ulid}/resend", "/api/v1/ai/chat", "/api/v1/ai/ask", "/api/v1/ai/slack/me", "/api/v1/referrals", "/api/v1/ai/conversations", "/api/v1/ai/studies", "/api/v1/ai/org-keys/{provider}/test",
		"/api/v1/spaces/{ulid}/enter", "/api/v1/spaces/{ulid}/plan", "/api/v1/organizations/current/own-code/asked", "/api/v1/organizations/current/brand/files", "/api/v1/organizations/current/mail/test", "/api/v1/organizations/current/themes/check", "/api/v1/organizations/current/pictures",
		"/api/v1/sso/connection/metadata", "/api/v1/sso/connection/test",
		"/api/v1/webhooks/{ulid}/test", "/api/v1/webhooks/{ulid}/deliveries/",
		"/api/v1/datasources/{ulid}/row-policy/review", "/api/v1/datasources/{ulid}/row-policy/preview", "/api/v1/datasources/{ulid}/replacement/plan",
		// When a table is copied, and how fast: not what is in it, and each copy is in its history.
		"/api/v1/lake/tables/{ulid}/runs", "/api/v1/lake/datasources/{ulid}/pace",
		// It makes the same table again, with what is new in the ones that it reads.
		"/api/v1/transforms/{ulid}/runs", "/api/v1/transforms/try", "/api/v1/transform-schedules/{ulid}/runs",
		// They write a query as blocks and back, and keep nothing.
		"/api/v1/transforms/flow",
		// An administrator sees in which columns somebody is, and what is erased is recorded.
		"/api/v1/lake/people/search",
		// They only ask the network how the ads are now.
		"/api/v1/campaigns/changes/{change}/refresh", "/api/v1/campaigns/changes/{change}/look",
		// The content.
		"/api/v1/templates/{ulid}/plan", "/api/v1/browse/", "/api/v1/cache/", "/api/v1/collections", "/api/v1/connectors", "/api/v1/dashboards", "/api/v1/datasets", "/api/v1/datasources",
		"/api/v1/exports/", "/api/v1/formulas/", "/api/v1/glossary", "/api/v1/goals", "/api/v1/letterheads", "/api/v1/regions", "/api/v1/governance/", "/api/v1/metadata/", "/api/v1/notification-channels", "/api/v1/semantic-code/", "/api/v1/content-code/", "/api/v1/sheets/", "/api/v1/posts",
		"/api/v1/snippets", "/api/v1/solution-packages/", "/api/v1/timelines", "/api/v1/trash/", "/api/v1/uploads/", "/api/v1/widgets",
	}
)

func TestEveryRouteThatDecidesWhoMayDoWhatLeavesALine(t *testing.T) {
	routes := strings.Join(recorded, " ") + " "
	eachRoute(t, "/api/v1/", func(name, method, _ string) {
		_, uri, _ := strings.Cut(name, " ")
		if method == http.MethodGet || strings.Contains(routes, name+" ") || name == "PATCH /api/v1/organizations/current" { // its name and language
			return
		}
		decides := strings.Contains(uri, "access") || strings.Contains(uri, "token") || strings.Contains(uri, "share") || strings.Contains(uri, "publi")
		if decides || !slices.ContainsFunc(unrecorded, func(prefix string) bool { return strings.HasPrefix(uri, prefix) }) {
			t.Errorf("%s is new: write it down with package audit, or say here that it is not about access", name)
		}
	})
}
