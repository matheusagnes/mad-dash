package lakes_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
	"app/mails"
	"app/models"
	"app/rowaccess"
	"app/tenant"
	"app/transforms"
)

const times = "/api/v1/transform-schedules"

func (s *shop) schedule(change map[string]any) models.TransformScheduleSummary {
	s.t.Helper()
	wish := merged(map[string]any{"name": "Night", "tags": []string{"night"}, "schedule": map[string]any{"kind": "daily", "hour": 3, "timezone": "UTC"}}, change)

	return data[models.TransformScheduleSummary](s.t, s.as(s.ana).PostJSON(times, wish).AssertStatus(http.StatusCreated))
}

func (s *shop) schedules() []models.TransformScheduleSummary {
	s.t.Helper()

	return data[[]models.TransformScheduleSummary](s.t, s.as(s.ana).Get(times).AssertOK())
}

func (s *shop) tick(later time.Duration) {
	s.t.Helper()
	s.client.Travel(later)
	if err := transforms.Tick(s.client.Context()); err != nil {
		s.t.Fatal(err)
	}
}

func TestAScheduleMakesItsTablesInOrder(t *testing.T) {
	s := open(t, nil)
	orders := s.make(nil)
	sales := s.generate(nil)
	top := s.generate(map[string]any{"name": "top", "label": "Top", "sql": "SELECT customer FROM sales WHERE total > 15", "tags": []string{" Night ", "night"}})
	other := s.generate(map[string]any{"name": "other", "label": "Other", "sql": "SELECT customer FROM orders", "tags": []string{"week"}})
	if !slices.Equal(top.Tags, []string{"night"}) {
		t.Errorf("labels %v", top.Tags)
	}
	night := s.schedule(nil) // it is noon of the tenth
	if night.NextAt == nil || *night.NextAt != "2026-01-11T03:00:00+00:00" && *night.NextAt != "2026-01-11T03:00:00Z" || len(night.Tables) != 1 || night.Tables[0].ULID != top.ULID || night.Last != nil {
		t.Fatalf("%+v", night)
	}
	s.exec(s.source, `INSERT INTO orders (id, customer, total, updated_at) VALUES (4, 'Caio', 30, '2026-01-04 10:00:00')`)
	s.copy(orders, nil)
	s.tick(time.Hour)
	s.holds("top", "customer", "Bia")

	// The table that it is made of is made first, although it has no label.
	s.engine.got = nil
	s.tick(24 * time.Hour)
	s.holds("top", "customer", "Bia Caio")
	var delivered []string
	for _, one := range s.engine.got {
		delivered = append(delivered, one.Table)
	}
	if !slices.Equal(delivered, []string{"sales", "top"}) {
		t.Errorf("made %v", delivered)
	}
	if one := s.generated(sales); !one.LastRun.Scheduled {
		t.Error("nobody asked for it")
	}
	if one := s.schedules()[0]; one.Last == nil || one.Last.Made != 2 || one.Last.Failed != 0 || one.Last.Open != 0 || !strings.HasPrefix(*one.NextAt, "2026-01-12T03:00") {
		t.Errorf("%+v %+v", one, one.Last)
	}
	s.tick(time.Minute)
	if len(s.engine.got) != 2 {
		t.Error("the round was made twice")
	}

	// Without labels it takes all of them, and only when somebody asks.
	all := data[models.TransformScheduleSummary](t, s.as(s.ana).PutJSON(times+"/"+night.ULID, map[string]any{"name": "All", "tags": []string{}, "schedule": nil}).AssertOK())
	if all.NextAt != nil || all.Rhythm != nil || len(all.Tables) != 3 {
		t.Fatalf("%+v", all)
	}
	s.engine.got = nil
	s.tick(48 * time.Hour)
	if len(s.engine.got) != 0 {
		t.Error("nobody asked for it")
	}
	s.as(s.ana).PostJSON(times+"/"+night.ULID+"/runs", nil).AssertOK()
	if len(s.engine.got) != 3 || s.generated(other).LastRun.Scheduled {
		t.Errorf("made %d", len(s.engine.got))
	}
	s.as(s.ana).Delete(times + "/" + night.ULID).AssertNoContent()
	if len(s.schedules()) != 0 {
		t.Error("it is still there")
	}
	refusedWith(t, s.as(s.ana).PostJSON(times, map[string]any{"name": "x", "schedule": map[string]any{"kind": "interval", "minutes": 1}}), http.StatusUnprocessableEntity, "transform.invalid", "schedule.minutes")
}

func TestAScheduleIsForWhoMakesTables(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	night := s.schedule(nil)
	wish := map[string]any{"name": "Mine", "tags": []string{}}
	tries := func(who string) []int {
		client := s.client.WithToken(who)

		return []int{
			client.PostJSON(times, wish).Status, client.PutJSON(times+"/"+night.ULID, wish).Status, client.PostJSON(times+"/"+night.ULID+"/runs", nil).Status,
			client.Delete(times + "/" + night.ULID).Status,
		}
	}
	for _, status := range append(tries(s.eva.Token), s.as(s.eva).Get(times).Status) {
		if status != http.StatusForbidden {
			t.Errorf("an editor without the permission got %d", status)
		}
	}
	for _, status := range tries(s.bia.Token) {
		if status != http.StatusNotFound {
			t.Errorf("another organization got %d", status)
		}
	}
	s.lend(s.eva)
	s.as(s.eva).Get(times).AssertOK()
	s.as(s.eva).PutJSON(times+"/"+night.ULID, wish).AssertOK()
	// She may not read all that the tables have, so she neither knows their names nor makes them.
	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	if status := s.as(s.eva).Get(times).Status; status == http.StatusOK {
		t.Error("she reads the schedules of tables that are not for her")
	}
}

func TestATableThatFailsStopsTheOnesMadeOfItAndIsToldOnce(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	sales := s.generate(nil)
	top := s.generate(map[string]any{"name": "top", "label": "Top", "sql": "SELECT customer FROM sales"})
	free := s.generate(map[string]any{"name": "www", "label": "Free", "sql": "SELECT customer FROM orders"})
	s.schedule(map[string]any{"tags": []string{}})
	emails := mailtest.New(s.client)
	broken := []lake.Failure{{Code: lake.Memory, Message: "no room"}}

	s.engine.refuse = slices.Clone(broken)
	s.tick(24 * time.Hour)
	sales, top, free = s.generated(sales), s.generated(top), s.generated(free)
	if ended(sales) != "failed lake.engine_memory" || ended(top) != "failed transform.origin_failed" || ended(free) != "published" {
		t.Fatalf("sales %s, top %s, free %s", ended(sales), ended(top), ended(free))
	}
	if last := s.schedules()[0].Last; last.Made != 1 || last.Failed != 2 {
		t.Errorf("%+v", last)
	}
	emails.AssertQueuedTimes[mails.Account](1)
	emails.AssertQueued(func(m mails.Account, _ mail.QueuedEmail) bool {
		return strings.Contains(m.Subject, "Sales") && m.Text[1] == "Sales"
	})
	s.as(s.ana).PutJSON("/api/v1/organizations/members/"+s.ana.User.ULID+"/operational-monitoring", map[string]any{"enabled": true}).AssertOK()
	monitored := s.as(s.ana).Get("/api/v1/organizations/current/operational-diagnostics?category=transforms").AssertOK().Body
	if !strings.Contains(monitored, `"Sales"`) || !strings.Contains(monitored, `"Top"`) || strings.Contains(monitored, `"Free"`) {
		t.Errorf("the monitoring has %s", monitored)
	}

	// The next day it is not news.
	s.engine.refuse = slices.Clone(broken)
	s.tick(24 * time.Hour)
	emails.AssertQueuedTimes[mails.Account](1)
	s.tick(24 * time.Hour) // it works
	s.engine.refuse = slices.Clone(broken)
	s.tick(24 * time.Hour)
	emails.AssertQueuedTimes[mails.Account](2)

	// Whoever asks sees it on the screen.
	s.tick(24 * time.Hour)
	s.engine.refuse = slices.Clone(broken)
	s.again(sales, nil)
	emails.AssertQueuedTimes[mails.Account](2)
}

func TestATableComesBackAsItWas(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	sales := s.generate(map[string]any{"tags": []string{"night"}})
	at := made + "/" + sales.ULID
	s.as(s.ana).PutJSON(at, s.recipe(map[string]any{"label": "Few", "sql": "SELECT customer FROM orders WHERE total > 15"})).AssertOK()
	s.holds("sales", "customer", "Bia")
	type version struct {
		Version int64  `json:"version"`
		Label   string `json:"label"`
		Changes []struct {
			Changed []string `json:"changed"`
		} `json:"changes"`
		RestoredFrom *int64 `json:"restoredFrom"`
	}
	read := func() []version { t.Helper(); return data[[]version](t, s.as(s.ana).Get(at+"/versions").AssertOK()) }
	all := read()
	if len(all) != 2 || all[0].Version != 2 || !slices.Equal(all[0].Changes[0].Changed, []string{"label", "query", "tags"}) || all[1].Label != "Sales" {
		t.Fatalf("%+v", all)
	}
	s.as(s.ana).PutJSON(at, s.recipe(map[string]any{"label": "Few", "sql": "SELECT customer FROM orders WHERE total > 15"})).AssertOK()
	if len(read()) != 2 {
		t.Error("saving the same is a version")
	}
	s.as(s.ana).PostJSON(at+"/versions/1/restore", nil).AssertOK()
	s.holds("sales", "customer", "Ana Bia")
	if one := s.generated(sales); one.Label != "Sales" || !slices.Equal(one.Tags, []string{"night"}) || *one.SQL != s.recipe(nil)["sql"] {
		t.Errorf("%+v", one)
	}
	if all = read(); len(all) != 3 || all[0].RestoredFrom == nil || *all[0].RestoredFrom != 1 {
		t.Errorf("%+v", all)
	}
	for who, want := range map[string]int{s.eva.Token: http.StatusForbidden, s.bia.Token: http.StatusNotFound} {
		client := s.client.WithToken(who)
		for _, status := range []int{client.Get(at + "/versions").Status, client.PostJSON(at+"/versions/1/restore", nil).Status} {
			if status != want {
				t.Errorf("got %d and not %d", status, want)
			}
		}
	}
	s.as(s.ana).PostJSON(at+"/versions/9/restore", nil).AssertNotFound()
	s.as(s.ana).Delete(at).AssertNoContent()
	if left, err := model.Query[models.ContentVersion]().WhereEq("subject_type", models.TransformKind).Count(s.client.Context()); err != nil || left != 0 {
		t.Errorf("%d versions are left, %v", left, err)
	}
}

func TestAnAdministratorOpensATableForWhatItHasNow(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	sales := s.generate(map[string]any{"sql": "SELECT count(*) AS n FROM orders"})
	at := made + "/" + sales.ULID
	reads := func(table string) bool { return s.reads(s.eva, table) }
	decide := func(open bool) {
		t.Helper()
		s.as(s.ana).PutJSON(at+"/opening", map[string]any{"open": open}).AssertOK()
	}
	s.lend(s.eva)
	for who, want := range map[string]int{s.eva.Token: http.StatusForbidden, s.bia.Token: http.StatusNotFound} {
		if got := s.client.WithToken(who).PutJSON(at+"/opening", map[string]any{"open": true}).Status; got != want {
			t.Errorf("got %d and not %d", got, want)
		}
	}
	s.as(s.ana).PutJSON("/api/v1/datasources/"+s.source.ULID+"/access", map[string]any{"restricted": true, "grants": []any{}}).AssertOK()
	if reads("sales") {
		t.Fatal("she does not see where it comes from")
	}
	decide(true)
	if one := s.generated(sales); !reads("sales") || reads("orders") || one.Opening == nil || !one.Opening.Whole || one.Opening.By == nil {
		t.Fatalf("sales %v, orders %v, %+v", reads("sales"), reads("orders"), one.Opening)
	}
	s.again(sales, nil)
	if !reads("sales") {
		t.Error("the same rows a day later closed it")
	}
	// A table made of an open one is not open.
	s.generate(map[string]any{"name": "copy", "label": "Copy", "sql": "SELECT n FROM sales"})
	if reads("copy") {
		t.Error("nobody opened the one that is made of it")
	}
	decide(false)
	if reads("sales") {
		t.Error("it is still open")
	}

	// The decision was about the count, and not about the names.
	decide(true)
	s.as(s.ana).PutJSON(at, s.recipe(nil)).AssertOK()
	if one := s.generated(sales); reads("sales") || one.Opening != nil {
		t.Errorf("another query is open: %+v", one.Opening)
	}
	// Nor about rows that have rules since.
	decide(true)
	if !reads("sales") {
		t.Fatal("it was opened")
	}
	if err := model.Update(s.client.Context(), &s.source, db.Values{"row_security_enabled": true}); err != nil {
		t.Fatal(err)
	}
	// The first rule closes the connections that nobody reviewed, and this is not about that.
	home := s.home()
	reviewed, err := rowaccess.Fingerprint(&home)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(s.client.Context(), &home, db.Values{"row_security_connection_hash": reviewed}); err != nil {
		t.Fatal(err)
	}
	if one := s.generated(sales); reads("sales") || one.Opening == nil || one.Opening.Whole || !one.Ruled {
		t.Errorf("a new rule did not close it: %+v", one.Opening)
	}
	decide(true)
	if !reads("sales") {
		t.Error("who knows of the rule opened it")
	}
}

// The decision is about the rows that the administrator saw, and others may come at the same time.
func TestNobodyOpensRowsThatTheyDidNotSee(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	sales := s.generate(map[string]any{"sql": "SELECT count(*) AS n FROM orders"})
	ctx := tenant.WithMembership(s.client.Context(), &models.Membership{OrganizationID: s.ana.Organization.ID, Organization: &s.ana.Organization, Role: models.Admin})
	seen := func() *models.Transform {
		t.Helper()
		one, err := model.Query[models.Transform]().WhereEq("ulid", sales.ULID).First(ctx)
		if err != nil {
			t.Error(err)
		}

		return &one
	}
	tries := func(one *models.Transform, want string) {
		t.Helper()
		err := transforms.Open(ctx, one)
		if refused, ok := errors.AsType[*api.Error](err); want == "" && err != nil || want != "" && (!ok || refused.Details.(map[string]string)["reason"] != want) {
			t.Errorf("it was %v, and not %q", err, want)
		}
		if is := s.row("sales").Opened != nil; is != (want == "") {
			t.Errorf("open is %v after %v", is, err)
		}
	}

	// The names came after the page of the count was read.
	count := seen()
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(nil)).AssertOK()
	tries(count, "changed")

	// While the count comes back, the names are still there, and then they are not.
	names := seen()
	s.engine.during = func() {
		tries(names, "changed")
		tries(seen(), "empty")
	}
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(map[string]any{"sql": "SELECT count(*) AS n FROM orders"})).AssertOK()
	if s.engine.during != nil {
		t.Fatal("nothing was delivered")
	}

	// It closes before the names come. The lake refuses them, so the count is still there to be opened.
	tries(seen(), "")
	s.engine.refuse = []lake.Failure{{Code: lake.Refused, Message: "no"}}
	s.as(s.ana).PutJSON(made+"/"+sales.ULID, s.recipe(nil)).AssertOK()
	if one := s.generated(sales); one.LastRun.Status != models.TransformFailed || one.Opening != nil {
		t.Errorf("%+v, %+v", one.LastRun, one.Opening)
	}
	tries(seen(), "")
}

// What is made of another generated table changes when the other one does.
func TestAnOpenTableClosesWithWhatItIsMadeOf(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	below := s.generate(map[string]any{"name": "below", "label": "Below", "sql": "SELECT customer AS word FROM orders WHERE total > 15"})
	above := s.generate(map[string]any{"name": "above", "label": "Above", "sql": "SELECT word FROM below"})
	s.as(s.ana).PutJSON(made+"/"+above.ULID+"/opening", map[string]any{"open": true}).AssertOK()
	s.again(below, nil)
	if above = s.again(above, nil); above.Opening == nil {
		t.Fatal("nothing changed")
	}
	s.as(s.ana).PutJSON(made+"/"+below.ULID, s.recipe(map[string]any{"name": "below", "label": "Below", "sql": "SELECT email AS word FROM orders"})).AssertOK()
	if above = s.again(above, nil); above.Opening != nil {
		t.Error("it has the emails now, and is still open")
	}
}

func TestAModelBecomesATable(t *testing.T) {
	s := open(t, nil)
	s.make(nil)
	type stored struct {
		ULID       string `json:"ulid"`
		Definition struct {
			Tables []struct {
				Name string `json:"name"`
			} `json:"tables"`
		} `json:"definition"`
	}
	definition := map[string]any{
		"primary": "o", "tables": []any{map[string]any{"alias": "o", "name": "orders"}},
		"fields": []any{
			map[string]any{"name": "buyer", "type": "string", "table": "o", "column": "customer"}, map[string]any{"name": "paid", "type": "number", "table": "o", "column": "total"},
			map[string]any{"name": "net", "type": "number", "expression": "paid * 2"},
		},
		"metrics": []any{map[string]any{"name": "bought", "agg": "sum", "field": "net"}},
	}
	dataset := data[stored](t, s.as(s.ana).PostJSON("/api/v1/datasets", map[string]any{"name": "Orders", "dataSourceUlid": s.home().ULID, "definition": definition}).AssertStatus(http.StatusCreated))
	wish := map[string]any{"datasetUlid": dataset.ULID, "name": "flat", "label": "Flat"}
	if got := s.as(s.eva).PostJSON(made+"/from-model", wish).Status; got != http.StatusForbidden {
		t.Errorf("an editor without the permission got %d", got)
	}
	if got := s.as(s.bia).PostJSON(made+"/from-model", wish).Status; got != http.StatusNotFound {
		t.Errorf("another organization got %d", got)
	}
	flat := s.generated(data[models.TransformSummary](t, s.as(s.ana).PostJSON(made+"/from-model", wish).AssertStatus(http.StatusCreated)))
	if ended(flat) != "published" || flat.Converts == nil || flat.Converts.ULID != dataset.ULID {
		t.Fatalf("%s %+v", ended(flat), flat)
	}
	s.holds("flat", "buyer", "<nil> Ana Bia")

	answer := func() string {
		t.Helper()

		return s.as(s.ana).PostJSON("/api/v1/datasets/"+dataset.ULID+"/preview", map[string]any{"query": map[string]any{
			"dimensions": []any{map[string]any{"field": "buyer"}}, "metrics": []string{"bought"},
		}}).AssertOK().Body
	}
	before := rowsOf(t, answer())
	for who, want := range map[string]int{s.eva.Token: http.StatusForbidden, s.bia.Token: http.StatusNotFound} {
		if got := s.client.WithToken(who).PostJSON(made+"/"+flat.ULID+"/model", nil).Status; got != want {
			t.Errorf("got %d and not %d", got, want)
		}
	}
	if flat = data[models.TransformSummary](t, s.as(s.ana).PostJSON(made+"/"+flat.ULID+"/model", nil).AssertOK()); flat.Converts != nil {
		t.Error("the model reads it already")
	}
	now := data[stored](t, s.as(s.ana).Get("/api/v1/datasets/"+dataset.ULID).AssertOK())
	if len(now.Definition.Tables) != 1 || now.Definition.Tables[0].Name != "flat" {
		t.Fatalf("%+v", now)
	}
	if after := rowsOf(t, answer()); after != before || !strings.Contains(after, "Bia") {
		t.Errorf("before %s, after %s", before, after)
	}
	refusedWith(t, s.as(s.ana).PostJSON(made+"/"+flat.ULID+"/model", nil), http.StatusConflict, "model_gone")

	// A model that changed since is not what the table was written from.
	again := s.generated(data[models.TransformSummary](t, s.as(s.ana).PostJSON(made+"/from-model", merged(wish, map[string]any{"name": "again"})).AssertStatus(http.StatusCreated)))
	s.as(s.ana).PatchJSON("/api/v1/datasets/"+dataset.ULID, map[string]any{"definition": definition}).AssertOK()
	refusedWith(t, s.as(s.ana).PostJSON(made+"/"+again.ULID+"/model", nil), http.StatusConflict, "model_changed")
}

func rowsOf(t *testing.T, body string) string {
	t.Helper()
	at := strings.Index(body, `"rows":`)
	if at < 0 {
		t.Fatalf("got %s", body)
	}
	rows, _, _ := strings.Cut(body[at:], "]]")

	return rows
}
