package feature_test

import (
	stdmaps "maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/background"
	"app/models"
	"app/monitoring"
	"app/tests"
)

const center = "/api/v1/operations/"

func TestTheOperationIsForAdministrators(t *testing.T) {
	w := tell(t, nil)
	bia := outsider(t, w)
	w.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
	count := 0
	eachRoute(t, center, func(name, method, address string) {
		if strings.HasSuffix(name, "/organizations") {
			return // which only has the ones that let the person monitor them
		}
		count++
		request, _ := http.NewRequest(method, address, nil)
		refused(t, w.client.WithToken(w.eva.Token).Do(request), http.StatusForbidden, "auth.forbidden")
	})
	if count != 5 {
		t.Errorf("%d routes", count)
	}
	w.alert(nil)
	for _, address := range []string{"runs", "scheduled", "content?problem=broken", "content?problem=duplicated", "content?problem=failing", "deliveries"} {
		if body := w.client.WithToken(bia.Token).Get(center + address).AssertOK().Body; !strings.Contains(body, `"data":[]`) {
			t.Errorf("%s of another organization has %s", address, body)
		}
	}
}

type ranOnce struct {
	Task    models.Task
	Status  string
	Reason  *string
	Subject *monitoring.Subject
}

func TestHowTheBackgroundWorkWent(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	runs := func(query string) []ranOnce {
		t.Helper()

		return data[[]ranOnce](t, owner.Get(center+"runs"+query).AssertOK())
	}
	w.subscription(nil)
	w.alert(nil)
	w.client.Travel(time.Hour)
	w.run()
	got := map[models.Task]ranOnce{}
	for _, run := range runs("") {
		got[run.Task] = run
	}
	if one := got[models.ReportsTask]; one.Status != background.Done || one.Subject == nil || one.Subject.Name != "Sales" {
		t.Errorf("the report went %+v", one)
	}
	if one := got[models.AlertsTask]; one.Status != background.Done || one.Subject == nil || one.Subject.ULID != w.widget {
		t.Errorf("the alert went %+v", one)
	}

	w.client.Command("mad-dash:sync-schemas").AssertSuccessful()
	table := w.make(map[string]any{"name": "Typed", "kind": "sql", "dataSourceUlid": w.source.ULID, "spec": map[string]any{
		"sql": "SELECT region, total FROM orders", "display": map[string]any{"type": "table"},
	}})
	w.exec("DROP TABLE orders")
	owner.PostJSON(widgets+"/"+table+"/exports", map[string]any{"format": "csv", "raw": true}).AssertStatus(http.StatusAccepted)
	failed := runs("?status=failed")
	if len(failed) != 1 || failed[0].Task != models.FilesTask || failed[0].Reason == nil || failed[0].Subject != nil {
		t.Errorf("got %+v", failed)
	}
	if synced := runs("?task=tables"); len(synced) != 1 || synced[0].Status != background.Done || synced[0].Subject.Kind != models.SourceKind {
		t.Errorf("got %+v", synced)
	}
	owner.Get(center + "runs?task=everything").AssertStatus(http.StatusUnprocessableEntity)

	w.client.Travel(15 * 24 * time.Hour)
	w.client.Command("mad-dash:prune-tasks").AssertSuccessful()
	w.client.AssertDatabaseCount("background_runs", 0)
}

func TestWhatWillBeDone(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	w.subscription(nil) // at eleven, and it is half past ten
	owner.PutJSON("/api/v1/datasets/"+w.dataset.ULID+"/materialization", map[string]any{"mode": "table", "schedule": map[string]any{"kind": "daily", "hour": 5, "timezone": "UTC"}}).AssertOK()
	owner.PutJSON("/api/v1/cache/dashboards/"+strings.TrimPrefix(w.board, dashboards+"/"), map[string]any{
		"policy": map[string]any{"mode": "scheduled", "schedule": map[string]any{"kind": "daily", "hour": 12, "timezone": "UTC"}},
	}).AssertOK()
	planned := data[[]monitoring.Planned](t, owner.Get(center+"scheduled").AssertOK())
	var got []string
	for _, one := range planned {
		got = append(got, string(one.Task)+" "+(*one.NextAt)[:16])
	}
	want := []string{"reports 2027-01-13T11:00", "warming 2027-01-13T12:00", "copies 2027-01-14T05:00"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

type finding struct {
	Kind, ULID, Name, Reason, Group string
	Missing                         []string
	Failures, People                int
}

func (w *told) findings(problem string) []finding {
	w.t.Helper()

	return data[[]finding](w.t, w.client.WithToken(w.ana.Token).Get(center+"content?problem="+problem).AssertOK())
}

func (w *told) unused() (found []string) {
	w.t.Helper()
	answer := data[struct {
		Items []struct{ Type, ULID string }
	}](w.t, w.client.WithToken(w.ana.Token).Get("/api/v1/collections/unused?days=90").AssertOK())
	for _, one := range answer.Items {
		found = append(found, one.Type+" "+one.ULID)
	}

	return found
}

func TestWhatOfTheContentNeedsAHand(t *testing.T) {
	w := tell(t, months)
	owner := w.client.WithToken(w.ana.Token)
	for _, problem := range []string{"failing", "broken", "duplicated"} {
		if got := w.findings(problem); len(got) != 0 {
			t.Errorf("a new organization has %s content: %+v", problem, got)
		}
	}

	twin := drawn(t, w.client, w.ana, w.dataset)
	if got := w.findings("duplicated"); len(got) != 2 || got[0].Group != got[1].Group {
		t.Errorf("two equal cards are %+v", got)
	}
	owner.PatchJSON(widgets+"/"+twin, map[string]any{"spec": bars("donut")}).AssertOK()
	if got := w.findings("duplicated"); len(got) != 0 {
		t.Errorf("two different cards are %+v", got)
	}

	// Time goes by, and only one dashboard is opened.
	empty := arranged(t, w.client, w.ana, "Nobody opens it")
	w.client.Travel(100 * 24 * time.Hour)
	w.ana.Token = another(t, w.client, &w.ana.User, nil) // the other one ended
	owner = w.client.WithToken(w.ana.Token)
	owner.Get(w.board).AssertOK()
	nobody := strings.TrimPrefix(empty, dashboards+"/")
	if got, want := w.unused(), []string{"dashboard " + nobody, "widget " + twin}; !slices.Equal(got, want) {
		t.Errorf("got %q, not %q", got, want)
	}
	// Everybody lands on it.
	owner.PatchJSON(current, map[string]any{"homeDashboardUlid": nobody}).AssertOK()
	if got, want := w.unused(), []string{"widget " + twin}; !slices.Equal(got, want) {
		t.Errorf("got %q, not %q", got, want)
	}

	// A question that fails is here until it works again.
	w.exec("ALTER TABLE orders RENAME TO purchases")
	render := widgets + "/" + w.widget + "/render"
	owner.Get(render)
	owner.Get(render)
	if got := w.findings("failing"); len(got) != 1 || got[0].ULID != w.widget || got[0].Reason != "query.failed" || got[0].Failures != 2 || got[0].People != 1 {
		t.Errorf("got %+v", got)
	}
	w.client.Command("mad-dash:sync-schemas").AssertSuccessful()
	if got := w.findings("broken"); len(got) != 1 || got[0].Reason != "missing_tables" || !slices.Equal(got[0].Missing, []string{"orders"}) {
		t.Errorf("got %+v", got)
	}
	w.exec("ALTER TABLE purchases RENAME TO orders")
	owner.Get(render).AssertOK()
	if got := w.findings("failing"); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
	w.client.Command("mad-dash:sync-schemas").AssertSuccessful()

	change(t, w.client, "datasets", w.dataset.ULID, db.Values{"deleted_at": date.Now(w.client.Context())})
	if got := w.findings("broken"); len(got) != 2 || got[0].Reason != "missing_model" || got[1].Reason != "missing_model" {
		t.Errorf("got %+v", got)
	}
}

func TestWhatIsOnlyReadFromOutsideIsUsed(t *testing.T) {
	w := tell(t, nil)
	board := func(name, card string) string {
		url := arranged(t, w.client, w.ana, name, card)
		w.client.WithToken(w.ana.Token).PostJSON(url+"/publish", nil).AssertOK()

		return strings.TrimPrefix(url, dashboards+"/")
	}
	card := func() string { return drawn(t, w.client, w.ana, w.dataset) }
	byLink, byEmbed, byKey, warmed, alone, never := board("Link", card()), board("Embed", card()), card(), board("Warmed", card()), card(), card()
	onlyCards := board("Read by a program", byKey)
	w.client.Travel(100 * 24 * time.Hour)
	w.ana.Token = another(t, w.client, &w.ana.User, nil) // the other one ended
	owner := w.client.WithToken(w.ana.Token)

	link := linked(t, owner.PostJSON(dashboards+"/"+byLink+"/public-link", nil))
	w.client.Get(public + link.Token).AssertOK()
	token, _ := issued(t, w.client, w.ana, byEmbed, map[string]any{})
	w.client.WithToken(token).Get(embed + "/dashboards/" + byEmbed).AssertOK()
	key := keyOf(t, w.client, w.ana, "Portal", models.Viewer, nil)
	w.client.WithToken(key.Key).Get(rendered(byKey, dashboards+"/"+onlyCards)).AssertOK()
	w.client.WithToken(key.Key).Get(widgets + "/" + alone + "/render").AssertOK()
	owner.PostJSON("/api/v1/cache/dashboards/"+warmed+"/warm", nil).AssertOK()

	found := map[string]bool{}
	for _, one := range w.unused() {
		_, ulid, _ := strings.Cut(one, " ")
		found[ulid] = true
	}
	for name, ulid := range map[string]string{"a link": byLink, "an embed": byEmbed, "a program": onlyCards, "a program, by itself": alone} {
		if found[ulid] {
			t.Errorf("what is read by %s is said to be unused", name)
		}
	}
	if !found[warmed] || !found[never] {
		t.Errorf("what only the server reads is said to be used: %v, and what nobody does: %v", !found[warmed], !found[never])
	}
}

// What a question reads is used by it, and missed by it when it is gone.
func TestWhatAnotherCardReadsIsNeeded(t *testing.T) {
	r := reused(t, nil)
	w := &told{t: t, client: r.client, ana: r.ana, source: r.source}
	wanted := r.make(t, "Wanted", map[string]any{"query": map[string]any{"metrics": []string{"revenue"}}, "display": map[string]any{"type": "kpis"}}, map[string]any{"datasetUlid": r.sales.ULID})
	toReach := map[string]any{"type": "kpis", "style": map[string]any{"goals": []any{map[string]any{"card": wanted}}}}
	board := arranged(t, r.client, r.ana, "Bosses",
		r.make(t, "By goal", map[string]any{"query": map[string]any{"metrics": []string{"revenue"}}, "display": toReach}, map[string]any{"datasetUlid": r.sales.ULID}),
		r.make(t, "By question", about(r.ofSales), nil),
		r.make(t, "By model", joinedTo(map[string]any{"model": r.regions.ULID}, "called", "boss"), map[string]any{"datasetUlid": r.sales.ULID}),
		r.make(t, "By table", joinedTo(map[string]any{"table": "regions"}, "name", "boss"), map[string]any{"datasetUlid": r.sales.ULID}),
	)
	r.client.Travel(100 * 24 * time.Hour)
	w.ana.Token = another(t, r.client, &r.ana.User, nil) // the other one ended
	r.client.WithToken(w.ana.Token).Get(board).AssertOK()
	if got := w.unused(); len(got) != 0 {
		t.Errorf("what others read is unused: %+v", got)
	}
	r.client.Command("mad-dash:sync-schemas").AssertSuccessful()
	if got := w.findings("broken"); len(got) != 0 {
		t.Errorf("nothing is gone, and got %+v", got)
	}

	w.exec("DROP TABLE regions")
	r.client.Command("mad-dash:sync-schemas").AssertSuccessful()
	gone := db.Values{"deleted_at": date.Now(r.client.Context())}
	change(t, r.client, "widgets", r.ofSales, gone)
	change(t, r.client, "widgets", wanted, gone)
	change(t, r.client, "datasets", r.regions.ULID, gone)
	reasons := map[string]string{}
	for _, one := range w.findings("broken") {
		reasons[one.Name] = one.Reason
	}
	if want := map[string]string{"By question": "missing_card", "By goal": "missing_card", "By model": "missing_model", "By table": "missing_tables"}; !stdmaps.Equal(reasons, want) {
		t.Errorf("got %v", reasons)
	}
}

func TestSearchingInSQLFindsNothingOfAClosedConnection(t *testing.T) {
	w := tell(t, nil)
	w.make(map[string]any{
		"name": "Typed", "kind": "sql", "dataSourceUlid": w.source.ULID,
		"spec": map[string]any{"sql": "SELECT region FROM orders WHERE total > 7", "display": map[string]any{"type": "table"}},
	})
	owner, eva := w.client.WithToken(w.ana.Token), w.client.WithToken(w.eva.Token)
	const query = "/api/v1/search?in=sql&limit=50&q=total"
	contains(t, eva.Get(query).AssertOK().Body, `"Typed"`)
	owner.PutJSON("/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{"restricted": true, "userIds": []string{}}).AssertOK()
	if body := eva.Get(query).AssertOK().Body; strings.Contains(body, `"ulid"`) {
		t.Errorf("Eva finds %s", body)
	}
	contains(t, owner.Get(query).AssertOK().Body, `"Typed"`)
}

func TestEveryAlertAndReportWithItsOwner(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	alert, report := w.alert(nil), w.subscription(nil)
	type shown struct {
		Kind, ULID string
		Enabled    bool
		Owner      *monitoring.Person
		Signal     monitoring.Signal
	}
	list := func(query string) []shown {
		t.Helper()

		return data[[]shown](t, owner.Get(center+"deliveries"+query).AssertOK())
	}
	if all := list(""); len(all) != 2 || all[0].Kind != "alert" || all[0].Owner == nil || all[0].Owner.ULID != w.eva.User.ULID {
		t.Fatalf("got %+v", all)
	}
	if none := list("?show=ownerless"); len(none) != 0 {
		t.Errorf("got %+v", none)
	}

	// Eva leaves, and nobody is told of anything any more. Ana takes them over by saving them.
	owner.Delete("/api/v1/organizations/members/" + w.eva.User.ULID).AssertNoContent()
	if left := list("?show=ownerless"); len(left) != 2 || left[0].Signal.Code != "delivery_ownerless" || left[0].Signal.State != monitoring.Attention {
		t.Errorf("got %+v", left)
	}
	owner.PatchJSON(alert, map[string]any{}).AssertOK()
	owner.PatchJSON(report, map[string]any{"enabled": false}).AssertOK()
	if left := list("?show=ownerless"); len(left) != 0 {
		t.Errorf("got %+v", left)
	}
	if paused := list("?show=paused&kind=report"); len(paused) != 1 || paused[0].Signal.Code != "delivery_paused" {
		t.Errorf("got %+v", paused)
	}
	if none := list("?search=nothing"); len(none) != 0 {
		t.Errorf("got %+v", none)
	}
}

func TestWhatIsOpenAndWhatIsOff(t *testing.T) {
	w := tell(t, map[string]string{"MD_STUDIO_URL": "https://bi.example.com"})
	owner := w.client.WithToken(w.ana.Token)
	checks := func() map[string]monitoring.Check {
		t.Helper()
		all := map[string]monitoring.Check{}
		for _, one := range data[[]monitoring.Check](t, owner.Get(center+"security").AssertOK()) {
			all[one.Code] = one
		}

		return all
	}
	before := checks()
	for code, risk := range map[string]monitoring.Risk{
		"links_without_password": monitoring.Guarded, "keys_without_limits": monitoring.Guarded, "admins_without_second_factor": monitoring.Open,
		"second_factor_required": monitoring.Off, "second_owner": monitoring.Off, "reports_to_strangers": monitoring.Guarded, "writable_connections": monitoring.Guarded, "systems_open_studio": monitoring.Guarded,
	} {
		if before[code].Risk != risk {
			t.Errorf("%s is %q", code, before[code].Risk)
		}
	}

	owner.PostJSON(w.board+"/public-link", nil).AssertStatus(http.StatusCreated)
	owner.PostJSON("/api/v1/organizations/current/api-keys", map[string]any{"name": "Portal", "role": "editor"}).AssertStatus(http.StatusCreated)
	w.alert(nil) // for ops@example.com, who is nobody here
	hosted(t, w.client, owner, map[string]any{"name": "Portal", "opensStudio": true})
	hosted(t, w.client, owner, map[string]any{"name": "Only a page"})
	hosted(t, w.client, owner, map[string]any{"name": "Turned off", "opensStudio": true, "enabled": false})
	tests.Join(t, w.client, "rui@example.com", models.Owner, &w.ana.Organization)
	if err := model.Update(w.client.Context(), &w.source, db.Values{"read_only": false}); err != nil {
		t.Fatal(err)
	}
	after := checks()
	for _, code := range []string{"links_without_password", "links_without_end", "keys_without_limits", "reports_to_strangers", "writable_connections", "systems_open_studio"} {
		if one := after[code]; one.Risk != monitoring.Open || one.Count != 1 || len(one.Subjects) != 1 || one.Subjects[0].Name == "" {
			t.Errorf("%s is %+v", code, one)
		}
	}
	if after["second_owner"].Risk != monitoring.Guarded {
		t.Error("two owners are not enough")
	}
}

// Somebody of a customer is not of the house: only what is of their customer may go to them.
func TestAReportToAnotherCustomerGoesOutside(t *testing.T) {
	a := openClientele(t, nil)
	strangers := func() int {
		t.Helper()
		a.client.Travel(time.Minute)
		for _, one := range data[[]monitoring.Check](t, a.owner.Get(center+"security").AssertOK()) {
			if one.Code == "reports_to_strangers" {
				return one.Count
			}
		}
		t.Fatal("there is no such check")

		return 0
	}
	report := map[string]any{"scheduleKind": "daily", "hour": 9, "recipients": []string{"pia@one.example.com"}}
	made := a.made(a.kilo.board+"/subscriptions", report)
	if count := strangers(); count != 0 {
		t.Errorf("what is of her customer goes outside: %d", count)
	}
	a.owner.PatchJSON(a.kilo.board+"/subscriptions/"+made, map[string]any{"recipients": []string{"quin@two.example.com"}}).AssertOK()
	if count := strangers(); count != 1 {
		t.Errorf("what goes to another customer is not told: %d", count)
	}
}

func TestAnAnswerIsKeptForAsLongAsItCost(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	policy := func(mode map[string]any) *struct{ Policy struct{ Times int64 } } {
		t.Helper()

		return new(data[struct{ Policy struct{ Times int64 } }](t, owner.PutJSON("/api/v1/cache/organization", map[string]any{"policy": mode}).AssertOK()))
	}
	render := widgets + "/" + w.widget + "/render"
	cached := func() bool {
		t.Helper()

		return strings.Contains(owner.Get(render).AssertOK().Body, `"cache":"hit"`)
	}
	if got := policy(map[string]any{"mode": "adaptive"}); got.Policy.Times != 60 {
		t.Errorf("got %+v", got)
	}
	for _, wrong := range []any{0, -1, 10001, "x"} {
		refused(t, owner.PutJSON("/api/v1/cache/organization", map[string]any{"policy": map[string]any{"mode": "adaptive", "times": wrong}}), http.StatusUnprocessableEntity, "cache.policy_invalid")
	}
	// Reading a file of three rows takes no time, so there is nothing to spare.
	cached()
	if cached() {
		t.Error("a quick answer was kept")
	}

	policy(map[string]any{"mode": "ttl", "ttlS": 3600})
	cached()
	if !cached() {
		t.Fatal("nothing is kept")
	}
	for _, address := range []string{"organization", "datasources/" + w.source.ULID} {
		owner.PostJSON("/api/v1/cache/"+address+"/clear", nil).AssertOK()
		if cached() {
			t.Errorf("clearing %s changes nothing", address)
		}
		w.client.Travel(2 * time.Second)
		cached()
		if !cached() {
			t.Errorf("after clearing %s nothing is kept any more", address)
		}
	}
	board := "/api/v1/cache/dashboards/" + strings.TrimPrefix(w.board, dashboards+"/")
	owner.PostJSON(board+"/clear", nil).AssertOK()
	if strings.Contains(owner.Get(rendered(w.widget, w.board)).AssertOK().Body, `"cache":"hit"`) {
		t.Error("clearing the dashboard changes nothing")
	}
	if !cached() {
		t.Error("clearing one dashboard clears the rest")
	}
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	refused(t, w.client.WithToken(leo.Token).PostJSON(board+"/clear", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, w.client.WithToken(w.eva.Token).PostJSON("/api/v1/cache/organization/clear", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, w.client.WithToken(outsider(t, w).Token).PostJSON(board+"/clear", nil), http.StatusNotFound, "resource.not_found")
}

func TestUseIsCountedInOtherWays(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	w.client.WithToken(w.eva.Token).Get(w.board).AssertOK()
	w.client.WithToken(w.eva.Token).Get(rendered(w.widget, w.board)).AssertOK()
	type summary struct {
		Totals       struct{ DashboardViews int }
		TopWidgets   []struct{ ULID string }
		QuietMembers struct{ Items []monitoring.Person }
	}
	ask := func(query string) summary {
		t.Helper()

		return data[summary](t, owner.Get("/api/v1/usage/summary"+query).AssertOK())
	}
	all := ask("")
	if all.Totals.DashboardViews != 1 || len(all.TopWidgets) != 1 || all.TopWidgets[0].ULID != w.widget {
		t.Errorf("got %+v", all)
	}
	if quiet := all.QuietMembers.Items; len(quiet) != 1 || quiet[0].ULID != w.ana.User.ULID {
		t.Errorf("got %+v", quiet)
	}
	if ask("?user="+w.ana.User.ULID).Totals.DashboardViews != 0 || ask("?channel=public").Totals.DashboardViews != 0 ||
		ask("?dashboard="+strings.TrimPrefix(w.board, dashboards+"/")).Totals.DashboardViews != 1 {
		t.Error("the filters do not filter")
	}
	bia := outsider(t, w)
	refused(t, owner.Get("/api/v1/usage/summary?user="+bia.User.ULID), http.StatusNotFound, "resource.not_found")
	refused(t, w.client.WithToken(bia.Token).Get("/api/v1/usage/summary?dashboard="+strings.TrimPrefix(w.board, dashboards+"/")), http.StatusNotFound, "resource.not_found")

	file := owner.Get("/api/v1/usage/file").AssertOK().Body
	contains(t, file, "eva@example.com")
	contains(t, file, "dashboard_view")
	if strings.Contains(w.client.WithToken(bia.Token).Get("/api/v1/usage/file").AssertOK().Body, "eva@") {
		t.Error("the file has the use of another organization")
	}
	refused(t, w.client.WithToken(w.eva.Token).Get("/api/v1/usage/file"), http.StatusForbidden, "auth.forbidden")
	w.client.AssertDatabaseHas("audit_events", db.Values{"action": models.DownloadedAction, "subject_kind": "usage"})
}

func TestSearchingWithFilters(t *testing.T) {
	w := tell(t, nil)
	owner := w.client.WithToken(w.ana.Token)
	w.make(map[string]any{
		"name": "Typed", "kind": "sql", "dataSourceUlid": w.source.ULID,
		"spec": map[string]any{"sql": "SELECT region FROM orders WHERE total > 7", "display": map[string]any{"type": "table"}},
	})
	type hits struct{ Dashboards, Widgets, Datasets, DataSources, Collections []struct{ Name string } }
	search := func(query string) hits {
		t.Helper()

		return data[hits](t, owner.Get("/api/v1/search?"+query).AssertOK())
	}
	if got := search("types=dashboards&q=sales"); len(got.Dashboards) != 1 || len(got.Datasets) != 0 {
		t.Errorf("got %+v", got)
	}
	if got := search("author=" + w.eva.User.ULID); len(got.Dashboards)+len(got.Widgets)+len(got.Datasets) != 0 {
		t.Errorf("Eva made %+v", got)
	}
	if got := search("author=" + w.ana.User.ULID); len(got.Widgets) != 2 {
		t.Errorf("Ana made %+v", got)
	}
	if got := search("from=2027-01-14"); len(got.Widgets) != 0 {
		t.Errorf("tomorrow has %+v", got)
	}
	if got := search("from=2027-01-13&to=2027-01-13&limit=1"); len(got.Widgets) != 1 {
		t.Errorf("today has %+v", got)
	}
	if got := search("verified=1"); len(got.Dashboards)+len(got.Widgets) != 0 {
		t.Errorf("nobody verified %+v", got)
	}
	if got := search("in=sql&limit=10&q=TOTAL+%3E+7"); len(got.Widgets) != 1 || got.Widgets[0].Name != "Typed" {
		t.Errorf("got %+v", got)
	}
	if got := search("in=sql&limit=10&q=display"); len(got.Widgets) != 0 {
		t.Errorf("what is around the SQL is searched too: %+v", got)
	}
	owner.Get("/api/v1/search?from=yesterday").AssertStatus(http.StatusUnprocessableEntity)
	owner.Get("/api/v1/search?types=passwords").AssertStatus(http.StatusUnprocessableEntity)
	owner.Get("/api/v1/search").AssertStatus(http.StatusUnprocessableEntity)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	refused(t, w.client.WithToken(leo.Token).Get("/api/v1/search?in=sql&limit=10&q=total"), http.StatusForbidden, "auth.forbidden")
}

// Finding a card by a word of its SQL would tell that the word is there.
func TestSearchingInSQLTellsNothingThatARuleHides(t *testing.T) {
	m := openMarket(t, nil)
	const query = "/api/v1/search?in=sql&limit=50&q=qxpay"
	contains(t, m.client.WithToken(m.ana.Token).Get(query).AssertOK().Body, `"asked"`)
	if body := m.client.WithToken(m.eva.Token).Get(query).AssertOK().Body; strings.Contains(body, `"ulid"`) {
		t.Errorf("Eva finds %s", body)
	}
}
