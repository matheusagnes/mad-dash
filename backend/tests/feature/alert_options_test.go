package feature_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/models"
	"app/tests"
)

const (
	groupsOfPeople  = "/api/v1/organizations/current/groups"
	recipientGroups = "/api/v1/recipient-groups"
)

// group makes one with people in it, as Ana.
func (w *told) group(name string, downloads bool, people ...tests.Person) string {
	w.t.Helper()

	return ulidOf(w.t, w.client.WithToken(w.ana.Token).PostJSON(groupsOfPeople, map[string]any{
		"name": name, "downloads": downloads, "userIds": ulidsOf(people),
	}).AssertStatus(http.StatusCreated).Body)
}

func ulidsOf(people []tests.Person) []string {
	all := make([]string, len(people))
	for i, person := range people {
		all[i] = person.User.ULID
	}

	return all
}

func (w *told) addressees() []string {
	var all []string
	for _, email := range w.sent.Emails() {
		for _, to := range slices.Concat(email.To, email.CC, email.BCC) {
			all = append(all, to.Email)
		}
	}
	slices.Sort(all)

	return all
}

func TestAnAlertIsLookedAtWhenItsScheduleSays(t *testing.T) {
	w := tell(t, nil)
	url := w.alert(map[string]any{"cooldownMinutes": 0, "schedule": map[string]any{"kind": "minutes", "every": 5}})
	w.run()
	w.expect(1, 1)
	w.client.Travel(4 * time.Minute)
	w.run()
	w.expect(1, 1)
	w.client.Travel(time.Minute)
	w.run()
	w.expect(2, 2)

	eva := w.client.WithToken(w.eva.Token)
	eva.PatchJSON(url, map[string]any{"schedule": map[string]any{"kind": "cron", "cron": "0 9 * * 1-5", "timezone": "America/Sao_Paulo"}}).AssertOK()
	w.shows(url, `"cron":"0 9 * * 1-5"`, `"nextCheckAt":"2027-01-13T12:00:00+00:00"`)
	w.client.Travel(time.Hour) // 11:35
	w.run()
	w.expect(2, 2)
	w.client.Travel(25 * time.Minute)
	w.run()
	w.run()
	w.expect(3, 3)

	for field, wrong := range map[string]map[string]any{
		"schedule.every": {"kind": "minutes", "every": 3},
		"schedule.cron":  {"kind": "cron", "cron": "* * 31 2 *"},
		"schedule.hour":  {"kind": "daily", "hour": 24},
		"schedule.kind":  {"kind": "yearly"},
	} {
		contains(t, eva.PatchJSON(url, map[string]any{"schedule": wrong}).AssertStatus(http.StatusUnprocessableEntity).Body, `"field":"`+field+`"`)
	}
}

func TestAnAlertThatNobodyGotIsTriedAgainOnTheSameDay(t *testing.T) {
	w := tell(t, nil)
	w.alert(map[string]any{"recipients": []string{}, "schedule": map[string]any{"kind": "daily", "hour": 11}})
	w.run()
	w.expect(0, 0)
	w.hook.set(http.StatusBadGateway, nil)
	w.client.Travel(30 * time.Minute)
	w.run()
	w.expect(0, 2)
	w.hook.set(http.StatusOK, nil)
	w.client.Travel(5 * time.Minute)
	w.run()
	w.expect(0, 2)
	w.client.Travel(10 * time.Minute)
	w.run()
	w.expect(0, 3)
	w.client.Travel(2 * time.Hour)
	w.run()
	w.expect(0, 3)
}

func TestAnAlertThatTellsOnce(t *testing.T) {
	w := tell(t, nil)
	url := w.alert(map[string]any{"recipients": []string{}, "cooldownMinutes": 0, "once": true})
	w.hook.set(http.StatusBadGateway, nil)
	w.run()
	w.shows(url, `"enabled":true`)
	w.hook.set(http.StatusOK, nil)
	w.client.Travel(15 * time.Minute)
	w.run()
	w.expect(0, 3)
	w.shows(url, `"enabled":false`, `"once":true`)
	w.client.Travel(time.Hour)
	w.run()
	w.expect(0, 3)
}

func TestTheRowsGoWithAnAlert(t *testing.T) {
	w := tell(t, nil)
	url := w.alert(map[string]any{"attachments": []string{"xlsx", "csv"}})
	w.shows(url, `"attachments":["csv","xlsx"]`)
	w.run()
	files := w.sent.Emails()[0].Attachments
	if len(files) != 2 || !strings.HasSuffix(files[0].Name(), ".xlsx") || !strings.HasSuffix(files[1].Name(), ".csv") {
		t.Fatalf("%d files left", len(files))
	}
	eva := w.client.WithToken(w.eva.Token)
	eva.PatchJSON(url, map[string]any{"attachments": []string{"pdf"}}).AssertStatus(http.StatusUnprocessableEntity)

	// Who may not download anything does not send it to others.
	w.group("No files", false, w.eva)
	eva.PatchJSON(url, map[string]any{"attachments": []string{"csv"}}).AssertForbidden()
	w.client.Travel(time.Hour)
	w.run()
	if email := w.sent.Emails()[1]; len(email.Attachments) != 0 {
		t.Errorf("sent %+v", email.Attachments)
	}
}

func TestWhoIsInTheGroupGetsIt(t *testing.T) {
	w := tell(t, nil)
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	mia := tests.Join(t, w.client, "mia@example.com", models.Viewer, &w.ana.Organization)
	gone := tests.Join(t, w.client, "gone@example.com", models.Viewer, &w.ana.Organization)
	team := w.group("Team", true, leo, gone)
	w.group("No files", false, mia)
	owner := w.client.WithToken(w.ana.Token)
	owner.Delete("/api/v1/organizations/members/" + gone.User.ULID).AssertNoContent()

	contains(t, w.client.WithToken(w.eva.Token).Get(recipientGroups).AssertOK().Body, team)
	url := w.alert(map[string]any{"recipients": []string{"LEO@example.com"}, "groups": []string{team}, "attachments": []string{"csv"}, "channels": []string{}})
	board := w.subscription(map[string]any{"recipients": []string{}, "groups": []string{team}, "channels": []string{}})
	w.shows(url, `"groups":["`+team+`"]`)
	w.client.Travel(time.Hour)
	w.run()
	if got := w.addressees(); !slices.Equal(got, []string{"LEO@example.com", "leo@example.com"}) {
		t.Errorf("sent to %v", got)
	}

	// Who came later gets the next one, without anybody saving it again, and without the file.
	owner.PutJSON(groupsOfPeople+"/"+team+"/members", map[string]any{"userIds": ulidsOf([]tests.Person{mia})}).AssertOK()
	w.client.Travel(24 * time.Hour)
	w.run()
	w.shows(url, `"status":"accepted"`)
	w.shows(board, `"status":"accepted"`)
	emails := w.sent.Emails()[2:]
	if len(emails) != 3 {
		t.Fatalf("%d emails left", len(emails))
	}
	for _, email := range emails {
		if email.HasTo("mia@example.com") == (len(email.Attachments) > 0) {
			t.Errorf("%v got %d files", email.To, len(email.Attachments))
		}
	}

	// A group that is gone leaves nobody.
	owner.Delete(groupsOfPeople + "/" + team).AssertNoContent()
	w.client.Travel(24 * time.Hour)
	w.run()
	w.shows(board, `"groups":[]`)
}

func TestTheGroupsOfOthersAreNotThere(t *testing.T) {
	w := tell(t, nil)
	other := tests.Join(t, w.client, "zoe@example.net", models.Owner, nil)
	theirs := ulidOf(t, w.client.WithToken(other.Token).PostJSON(groupsOfPeople, map[string]any{"name": "Theirs", "userIds": []string{}}).AssertStatus(http.StatusCreated).Body)
	eva := w.client.WithToken(w.eva.Token)
	if body := eva.Get(recipientGroups).AssertOK().Body; strings.Contains(body, theirs) {
		t.Error(body)
	}
	for url, sent := range map[string]map[string]any{
		widgets + "/" + w.widget + "/alerts": {"metricPath": "value", "operator": "gt", "threshold": 30, "groups": []string{theirs}},
		w.board + "/subscriptions":           {"scheduleKind": "daily", "hour": 11, "groups": []string{theirs}},
	} {
		contains(t, eva.PostJSON(url, sent).AssertNotFound().Body, theirs)
	}
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	w.client.WithToken(leo.Token).Get(recipientGroups).AssertForbidden()
	w.client.WithToken(leo.Token).PostJSON(w.board+"/subscriptions/summary", map[string]any{}).AssertForbidden()
}

func TestTheSameSummaryInEveryChannel(t *testing.T) {
	w := tell(t, nil)
	eva := w.client.WithToken(w.eva.Token)
	const text = "Revenue is {{Revenue · north}} <img src=x onerror=alert(1)> {{nothing}}"
	preview := eva.PostJSON(w.board+"/subscriptions/summary", map[string]any{"summary": text}).AssertOK().Body
	for _, want := range []string{`"name":"Revenue · north"`, `"missing":["nothing"]`, "Revenue is 5 "} {
		contains(t, preview, want)
	}
	if count, err := db.Table("dashboard_subscriptions").Count(w.client.Context()); err != nil || count != 0 {
		t.Errorf("%d stored, %v", count, err)
	}
	url := w.subscription(map[string]any{"summary": text, "channels": []string{w.channel, w.slack()}})
	w.client.Travel(time.Hour)
	w.run()
	w.expect(1, 2)
	html := w.sent.Emails()[0].HTML
	contains(t, html, "Revenue is 5 ")
	contains(t, html, "&lt;img src=x onerror=alert(1)&gt; —")
	if strings.Contains(html, "<img src=x") {
		t.Error("what somebody wrote is HTML")
	}
	for _, message := range w.hook.messages {
		contains(t, message, "Revenue is 5 ")
	}
	w.shows(url, `"status":"partial"`, `"unsaid":1`)

	alerts := widgets + "/" + w.widget + "/alerts"
	contains(t, eva.PostJSON(alerts+"/preview", map[string]any{
		"metricPath": "value", "operator": "gt", "threshold": 30, "aggregation": "sum", "summary": "It is {{value}}",
	}).AssertOK().Body, `"text":"It is 35"`)
	eva.PostJSON(w.board+"/subscriptions/summary", map[string]any{"summary": strings.Repeat("a", 1501)}).AssertStatus(http.StatusUnprocessableEntity)
}
