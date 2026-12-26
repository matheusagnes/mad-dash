package feature_test

import (
	"encoding/json/v2"
	stdmaps "maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"

	"app/models"
	"app/tests"
)

// runs lets the schedule work once, and gives the emails that left.
func (a *clientele) runs(after time.Duration) []*mail.Email {
	a.t.Helper()
	before := len(a.mails.Emails())
	a.client.Travel(after)
	a.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
	a.client.Command("mad-dash:check-alerts").AssertSuccessful()

	return a.mails.Emails()[before:]
}

var eachMorning = map[string]any{"scheduleKind": "daily", "hour": 11}

func beyond(card string) map[string]any {
	return map[string]any{"widget": card, "metricPath": "revenue", "operator": "gt", "threshold": 1}
}

func TestAReaderAsksToBeToldAndOnlyTheyAre(t *testing.T) {
	a := openClientele(t, nil)
	pia, notices := a.as(a.pia), a.kilo.board+"/notices"
	contains(t, pia.Get(notices).AssertOK().Body, `"subscription":null`)
	contains(t, pia.Get(notices+"/cards/"+a.kilo.card).AssertOK().Body, `"metrics":["revenue"]`)
	pia.PutJSON(notices+"/subscription", eachMorning).AssertOK()
	group := a.made("/api/v1/organizations/current/groups", map[string]any{"name": "Everybody", "userIds": []string{a.eva.User.ULID}})
	// Nothing that says who else receives it goes in, nor words of their own, and nobody else is told.
	sent := map[string]any{
		"recipients": []string{"thief@example.com"}, "channels": []string{nowhere}, "groups": []string{group}, "replyTo": "thief@example.com",
		"summary": "Pay the thief", "subject": "Pay the thief",
	}
	told := beyond(a.kilo.card)
	stdmaps.Copy(told, sent)
	stdmaps.Copy(told, map[string]any{"attachments": []string{"csv"}, "once": true, "schedule": map[string]any{"kind": "minutes", "every": 1}})
	made := pia.PostJSON(notices+"/alerts", told).AssertStatus(http.StatusCreated)
	for name, value := range eachMorning {
		sent[name] = value
	}
	pia.PutJSON(notices+"/subscription", sent).AssertOK()
	left := a.runs(31 * time.Minute)
	if len(left) != 2 {
		t.Fatalf("%d emails left, not 2: %s", len(left), pia.Get(notices).Body)
	}
	for _, email := range left {
		if len(email.To) != 1 || !email.HasTo(a.pia.User.Email) || len(email.CC)+len(email.BCC) != 0 {
			t.Errorf("%q went to %v", email.Subject, email.To)
		}
		if written, err := json.Marshal(email); err != nil || strings.Contains(string(written), ".csv") {
			t.Errorf("%q has a file that a notice cannot have (%v)", email.Subject, err)
		}
		a.silentAbout(email.Subject, email.HTML+email.Text+email.Subject, "zulu", "housekeeping", "thief", a.ana.Organization.Name)
	}
	if again := a.runs(time.Minute); len(again) != 0 {
		t.Errorf("%d emails left again", len(again))
	}

	// Whoever edits does not see what a reader asked for, nor changes it.
	for _, list := range []string{a.kilo.board + "/subscriptions", widgets + "/" + a.kilo.card + "/alerts"} {
		contains(t, a.owner.Get(list).AssertOK().Body, `"data":[]`)
	}
	alert := field(t, made, "data", "ulid")
	refused(t, a.owner.Delete(widgets+"/"+a.kilo.card+"/alerts/"+alert), http.StatusNotFound, "resource.not_found")

	// And nobody else has them, on the same dashboard.
	for _, other := range []*laraveltest.Client{a.as(a.ruth), a.as(a.eva), a.owner} {
		body := other.Get(notices).AssertOK().Body
		contains(t, body, `"subscription":null`)
		contains(t, body, `"alerts":[]`)
		refused(t, other.PatchJSON(notices+"/alerts/"+alert, map[string]any{"threshold": 5}), http.StatusNotFound, "resource.not_found")
		refused(t, other.Delete(notices+"/alerts/"+alert), http.StatusNotFound, "resource.not_found")
		other.Delete(notices + "/subscription").AssertNoContent()
	}
	contains(t, pia.Get(notices).AssertOK().Body, alert)
	contains(t, pia.Get(notices).AssertOK().Body, `"widgetName":"`)
	lacks(t, pia.Get(notices).AssertOK().Body, `"widgetName":""`)
	pia.PatchJSON(notices+"/alerts/"+alert, map[string]any{"enabled": false}).AssertOK()
	pia.Delete(notices + "/subscription").AssertNoContent()
	if left := a.runs(25 * time.Hour); len(left) != 0 {
		t.Errorf("%d emails left after they were turned off", len(left))
	}
}

// TestAReportSaysNothingOfTheNoticesOfAReader: it looks at the limits of the alerts of its cards.
func TestAReportSaysNothingOfTheNoticesOfAReader(t *testing.T) {
	a := openClientele(t, nil)
	limited := func(limit float64) map[string]any {
		rule := beyond(a.kilo.card)
		rule["threshold"] = limit

		return rule
	}
	a.as(a.pia).PostJSON(a.kilo.board+"/notices/alerts", limited(1.3125)).AssertStatus(http.StatusCreated)
	ours := limited(1.6875)
	delete(ours, "widget")
	ours["recipients"] = []string{a.ana.User.Email}
	a.owner.PostJSON(widgets+"/"+a.kilo.card+"/alerts", ours).AssertStatus(http.StatusCreated)
	report := a.made(a.kilo.board+"/subscriptions", map[string]any{
		"mode": "insight", "recipients": []string{a.eva.User.Email}, "scheduleKind": "monthly", "monthday": 1, "hour": 1,
	})
	a.owner.PostJSON(a.kilo.board+"/subscriptions/"+report+"/send", nil).AssertStatus(http.StatusAccepted)
	left := a.mails.Emails()
	if len(left) != 1 {
		t.Fatalf("%d emails left", len(left))
	}
	text := left[0].HTML + left[0].Text
	contains(t, text, "1.6875")
	lacks(t, text, "1.3125")
}

func TestAReaderIsOnlyToldOfWhatTheySee(t *testing.T) {
	a := openClientele(t, nil)
	pia, quin := a.as(a.pia), a.as(a.quin)
	outsider := tests.Join(t, a.client, "zoe@elsewhere.example.com", models.Owner, nil)
	for _, client := range []*laraveltest.Client{quin, a.as(outsider)} {
		refused(t, client.Get(a.kilo.board+"/notices"), http.StatusNotFound, "resource.not_found")
		refused(t, client.Get(a.kilo.board+"/notices/cards/"+a.kilo.card), http.StatusNotFound, "resource.not_found")
		refused(t, client.PutJSON(a.kilo.board+"/notices/subscription", eachMorning), http.StatusNotFound, "resource.not_found")
		refused(t, client.PostJSON(a.kilo.board+"/notices/alerts", beyond(a.kilo.card)), http.StatusNotFound, "resource.not_found")
	}
	// A card of somebody else, asked for on their own dashboard, is as one that does not exist.
	theirs, none := pia.PostJSON(a.kilo.board+"/notices/alerts", beyond(a.zulu.card)), pia.PostJSON(a.kilo.board+"/notices/alerts", beyond(nowhere))
	if theirs.Status < 400 || theirs.Status != none.Status || theirs.Body != none.Body {
		t.Errorf("a card of another customer answers %d %s, and none %d %s", theirs.Status, theirs.Body, none.Status, none.Body)
	}
	// A number that the card does not show has the words of one that is not in the data.
	hidden, missing := beyond(a.kilo.card), beyond(a.kilo.card)
	hidden["metricPath"], missing["metricPath"] = "total", "nothing"
	first, second := pia.PostJSON(a.kilo.board+"/notices/alerts", hidden), pia.PostJSON(a.kilo.board+"/notices/alerts", missing)
	refused(t, first, http.StatusUnprocessableEntity, "validation.failed")
	if first.Body != second.Body {
		t.Errorf("got %s and %s", first.Body, second.Body)
	}
	bad := map[string]any{"filters": map[string]any{"nothing": "x"}}
	for name, value := range eachMorning {
		bad[name] = value
	}
	refused(t, pia.PutJSON(a.kilo.board+"/notices/subscription", bad), http.StatusUnprocessableEntity, "validation.failed")
	refused(t, pia.PutJSON(a.kilo.board+"/notices/subscription", map[string]any{"scheduleKind": "hourly", "hour": 1}), http.StatusUnprocessableEntity, "validation.failed")
	for name, value := range map[string]any{"cooldownMinutes": 0} {
		hurried := beyond(a.kilo.card)
		hurried[name] = value
		refused(t, pia.PostJSON(a.kilo.board+"/notices/alerts", hurried), http.StatusUnprocessableEntity, "validation.failed")
	}
}

// TestWhatAReaderAskedForStopsWithTheirAccess, at the moment of sending.
func TestWhatAReaderAskedForStopsWithTheirAccess(t *testing.T) {
	a := openClientele(t, nil)
	for _, person := range []tests.Person{a.pia, a.ruth} {
		a.as(person).PutJSON(a.kilo.board+"/notices/subscription", eachMorning).AssertOK()
		a.as(person).PostJSON(a.kilo.board+"/notices/alerts", beyond(a.kilo.card)).AssertStatus(http.StatusCreated)
	}
	who := func(left []*mail.Email) []string {
		var to []string
		for _, email := range left {
			for _, address := range email.To {
				to = append(to, address.Email)
			}
		}
		slices.Sort(to)

		return slices.Compact(to)
	}
	if got := who(a.runs(31 * time.Minute)); !slices.Equal(got, []string{a.pia.User.Email, a.ruth.User.Email}) {
		t.Fatalf("told %v", got)
	}
	owner := func() *laraveltest.Client { return sessionBy(t, a.client, &a.ana.User, models.ByPassword) }
	owner().Delete(clients + "/" + a.kilo.ulid + "/people/" + a.ruth.User.ULID).AssertNoContent()
	if got := who(a.runs(25 * time.Hour)); !slices.Equal(got, []string{a.pia.User.Email}) {
		t.Errorf("told %v after Ruth left the customer", got)
	}
	// Coming back does not start them again.
	owner().PostJSON(clients+"/"+a.kilo.ulid+"/people", map[string]any{"email": a.ruth.User.Email}).AssertNoContent()
	if got := who(a.runs(25 * time.Hour)); !slices.Equal(got, []string{a.pia.User.Email}) {
		t.Errorf("told %v after Ruth came back", got)
	}
	owner().PostJSON(clients+"/"+a.kilo.ulid+"/archive", nil).AssertOK()
	if left := a.runs(25 * time.Hour); len(left) != 0 {
		t.Errorf("told %v of an archived customer", who(left))
	}
	owner().PostJSON(clients+"/"+a.kilo.ulid+"/reopen", nil).AssertOK()
	if left := a.runs(25 * time.Hour); len(left) != 0 {
		t.Errorf("told %v before somebody confirmed it", who(left))
	}
}

func TestAPageFollowsOnlyTheCustomerThatIsOpen(t *testing.T) {
	a := openClientele(t, nil)
	h := a.host(t, nil)
	a.as(a.ruth).PutJSON(a.zulu.board+"/notices/subscription", eachMorning).AssertOK()
	ruth := h.opens(a.ruth.User.Email, map[string]any{"customer": a.kilo.ulid, "can": []string{"notices"}})
	refused(t, ruth.Get(a.zulu.board+"/notices"), http.StatusNotFound, "resource.not_found")
	body := ruth.Get(a.kilo.board + "/notices").AssertOK().Body
	contains(t, body, `"formats":[]`)
	ruth.PutJSON(a.kilo.board+"/notices/subscription", eachMorning).AssertOK()
	files := map[string]any{"scheduleKind": "daily", "hour": 11, "attachments": []string{"csv"}}
	refused(t, ruth.PutJSON(a.kilo.board+"/notices/subscription", files), http.StatusForbidden, "download.forbidden")
	both := h.opens(a.ruth.User.Email, map[string]any{"customer": a.kilo.ulid, "can": []string{"notices", "downloads"}})
	both.PutJSON(a.kilo.board+"/notices/subscription", files).AssertOK()
	plain := h.opens(a.ruth.User.Email, map[string]any{"customer": a.kilo.ulid})
	refused(t, plain.Get(a.kilo.board+"/notices"), http.StatusNotFound, "resource.not_found")
}
