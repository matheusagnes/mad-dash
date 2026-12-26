package feature_test

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"
	"go.laravel.com/model"

	"app/deliveries"
	"app/models"
	"app/rowaccess"
	"app/tests"
)

const channels = "/api/v1/notification-channels"

// revenueShown is the number of the shop as a word: the address in an email has a ULID, where any
// two digits come together sooner or later.
var revenueShown = regexp.MustCompile(`\b35\b`)

// receiver is a server on this machine that gets what is sent to a webhook.
type receiver struct {
	url      string
	lock     sync.Mutex
	messages []string
	status   int
	arrived  func() // before it answers
}

func receive(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{status: http.StatusOK}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		r.lock.Lock()
		r.messages = append(r.messages, string(body))
		status, arrived := r.status, r.arrived
		r.lock.Unlock()
		if arrived != nil {
			arrived()
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	r.url = server.URL + "/hook"

	return r
}

func (r *receiver) count() int {
	r.lock.Lock()
	defer r.lock.Unlock()

	return len(r.messages)
}

func (r *receiver) set(status int, arrived func()) {
	r.lock.Lock()
	defer r.lock.Unlock()
	r.status, r.arrived = status, arrived
}

// told is an organization where Ana owns everything and Eva asks to be told of things.
type told struct {
	t        *testing.T
	client   *laraveltest.Client
	sent     *mailtest.Fake
	hook     *receiver
	ana, eva tests.Person
	source   models.DataSource
	dataset  models.Dataset
	widget   string
	board    string // URL, published with the widget
	channel  string
}

func tell(t *testing.T, variables map[string]string) *told {
	t.Helper()
	settings := map[string]string{"MD_NOTIFY_BACKOFF_MS": "1", "MD_NOTIFY_ATTEMPTS": "2"}
	for name, value := range variables {
		settings[name] = value
	}
	client := tests.New(t, settings)
	client.TravelTo(time.Date(2027, 1, 13, 10, 30, 0, 0, time.UTC)) // a Wednesday
	w := &told{t: t, client: client, sent: mailtest.New(client), hook: receive(t)}
	w.ana = tests.Join(t, client, "ana@example.com", models.Owner, nil)
	w.eva = tests.Join(t, client, "eva@example.com", models.Editor, &w.ana.Organization)
	w.source = connect(t, client, w.ana, nil)
	_, w.dataset = modeled(t, client, w.ana, w.source, sales())
	w.widget = drawn(t, client, w.ana, w.dataset)
	w.board = arranged(t, client, w.ana, "Sales", w.widget)
	owner := client.WithToken(w.ana.Token)
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	w.channel = ulidOf(t, owner.PostJSON(channels, map[string]any{
		"type": "webhook", "name": "Ops", "config": map[string]any{"url": w.hook.url},
	}).AssertStatus(http.StatusCreated).Body)

	return w
}

// alert creates one as Eva: the sum of the revenue, 35, against a limit.
func (w *told) alert(change map[string]any) string {
	w.t.Helper()
	sent := map[string]any{
		"metricPath": "value", "operator": "gt", "threshold": 30, "aggregation": "sum",
		"recipients": []string{"ops@example.com"}, "channels": []string{w.channel},
	}
	for name, value := range change {
		sent[name] = value
	}
	url := widgets + "/" + w.widget + "/alerts"

	return url + "/" + ulidOf(w.t, w.client.WithToken(w.eva.Token).PostJSON(url, sent).AssertStatus(http.StatusCreated).Body)
}

// subscription creates one as Eva, for every day at eleven, half an hour from now.
func (w *told) subscription(change map[string]any) string {
	w.t.Helper()
	sent := map[string]any{
		"scheduleKind": "daily", "hour": 11, "recipients": []string{"board@example.com"}, "channels": []string{w.channel},
	}
	for name, value := range change {
		sent[name] = value
	}
	url := w.board + "/subscriptions"

	return url + "/" + ulidOf(w.t, w.client.WithToken(w.eva.Token).PostJSON(url, sent).AssertStatus(http.StatusCreated).Body)
}

func (w *told) run() {
	w.t.Helper()
	w.client.Command("mad-dash:check-alerts").AssertSuccessful()
	w.client.Command("mad-dash:send-subscriptions").AssertSuccessful()
}

// expect counts everything that left since the start.
func (w *told) expect(emails, hooks int) {
	w.t.Helper()
	if got := len(w.sent.Emails()); got != emails {
		w.t.Fatalf("%d emails left, not %d", got, emails)
	}
	if got := w.hook.count(); got != hooks {
		w.t.Fatalf("%d messages arrived at the webhook, not %d", got, hooks)
	}
}

// shows looks at an alert or a subscription as Eva does.
func (w *told) shows(url string, wants ...string) {
	w.t.Helper()
	list := url
	for _, part := range []string{"/alerts", "/subscriptions"} {
		if before, _, found := strings.Cut(url, part); found {
			list = before + part
		}
	}
	body := w.client.WithToken(w.eva.Token).Get(list).AssertOK().Body
	for _, want := range wants {
		contains(w.t, body, want)
	}
}

func (w *told) exec(statement string) {
	w.t.Helper()
	file, err := sql.Open("sqlite", *w.source.Database)
	if err != nil {
		w.t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Exec(statement); err != nil {
		w.t.Fatal(err)
	}
}

func TestAnAlertIsSentOnceUntilItRested(t *testing.T) {
	w := tell(t, map[string]string{"MD_STUDIO_URL": "https://bi.example.com"})
	url := w.alert(nil)
	w.client.Command("mad-dash:check-alerts --dry-run").AssertSuccessful().AssertErrorOutputContains("1 alert(s) ready to evaluate.")
	w.expect(0, 0)
	w.run()
	w.expect(1, 1)
	w.shows(url, `"status":"accepted"`, `"accepted":2,"failed":0,"skipped":0`, `"lastValue":35`, `"lastTriggeredAt":"2027-01-13T10:30:00+00:00"`)
	contains(t, w.hook.messages[0], "https://bi.example.com/widgets/"+w.widget)
	contains(t, w.sent.Emails()[0].Subject, "Revenue")

	w.client.Travel(59 * time.Minute)
	w.run()
	w.expect(1, 1)
	w.client.Travel(time.Minute)
	w.run()
	w.expect(2, 2)
	w.client.Travel(time.Hour)
	w.exec("DELETE FROM orders WHERE region = 'south'")
	w.client.Travel(time.Hour) // the answer was kept
	w.run()
	w.expect(2, 2)
	w.shows(url, `"status":"quiet"`, `"lastValue":5`)
}

func TestNothingIsSentWithoutTheAccessOfWhoSavedIt(t *testing.T) {
	const ana, eva = "ana@example.com", "eva@example.com"
	for name, lost := range map[string]struct {
		how  func(w *told)
		warn string // who may do something about it
	}{
		"deactivated": {func(w *told) {
			w.client.WithToken(w.ana.Token).Delete("/api/v1/organizations/members/" + w.eva.User.ULID).AssertNoContent()
		}, ana},
		"account closed": {func(w *told) {
			if err := model.Update(w.client.Context(), &w.eva.User, db.Values{"deactivated_at": time.Now()}); err != nil {
				w.t.Fatal(err)
			}
		}, ana},
		"viewer now": {func(w *told) {
			w.client.WithToken(w.ana.Token).PatchJSON("/api/v1/organizations/members/"+w.eva.User.ULID, map[string]any{"role": "viewer"}).AssertOK()
		}, eva},
		"source restricted": {func(w *told) {
			w.client.WithToken(w.ana.Token).PutJSON("/api/v1/datasources/"+w.source.ULID+"/access", map[string]any{"restricted": true}).AssertOK()
		}, eva},
		"rows protected": {func(w *told) {
			if err := model.Update(w.client.Context(), &w.source, db.Values{"row_security_enabled": true}); err != nil {
				w.t.Fatal(err)
			}
		}, eva},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := tell(t, nil)
			w.alert(nil)
			w.subscription(nil)
			lost.how(w)
			w.client.Travel(time.Hour)
			w.run()
			w.client.Travel(time.Hour)
			w.run()
			w.expect(2, 0) // that each one stopped, once
			for i, about := range []string{"Revenue", "Sales"} {
				email := w.sent.Emails()[i]
				if !email.HasTo(lost.warn) || email.Subject != "Not sent any more: "+about || revenueShown.MatchString(email.HTML) {
					t.Errorf("%v %q", email.To, email.Subject)
				}
			}
			alert, err := model.Query[models.WidgetAlert]().First(w.client.Context())
			if err != nil {
				t.Fatal(err)
			}
			subscription, err := model.Query[models.DashboardSubscription]().First(w.client.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, state := range []*db.JSON[models.DeliveryState]{alert.LastEvaluation, subscription.LastDelivery} {
				if state == nil || state.V.Status != "failed" || state.V.Reason != "access" {
					t.Errorf("%+v", state)
				}
			}
			if subscription.LastSentAt != nil || alert.LastTriggeredAt != nil || alert.LastValue != nil {
				t.Error("it looks sent")
			}
		})
	}
}

func TestALostAccessStopsWhatIsAlreadyLeaving(t *testing.T) {
	w := tell(t, nil)
	other := receive(t)
	second := ulidOf(t, w.client.WithToken(w.ana.Token).PostJSON(channels, map[string]any{
		"type": "webhook", "name": "Slow", "config": map[string]any{"url": other.url},
	}).AssertStatus(http.StatusCreated).Body)
	url := w.subscription(map[string]any{"recipients": []string{}, "channels": []string{w.channel, second}})
	// Off, in the middle of the first request that fails: it is not tried in the other one.
	once := sync.OnceFunc(func() {
		w.client.WithToken(w.ana.Token).PatchJSON(url, map[string]any{"enabled": false}).AssertOK()
	})
	w.hook.set(http.StatusOK, once)
	other.set(http.StatusOK, once)
	w.client.Travel(time.Hour)
	w.run()
	w.shows(url, `"enabled":false`, `"delivery":null`)
	w.client.WithToken(w.eva.Token).PatchJSON(url, map[string]any{"enabled": true}).AssertOK()
	before := w.hook.count() + other.count()
	w.run()
	if after := w.hook.count() + other.count(); after != before {
		t.Error("it was sent again after it was saved")
	}
}

func TestTwoRunsAtTheSameTimeSendOnce(t *testing.T) {
	w := tell(t, nil)
	w.alert(nil)
	w.subscription(nil)
	alert, _ := model.Query[models.WidgetAlert]().First(w.client.Context())
	subscription, _ := model.Query[models.DashboardSubscription]().First(w.client.Context())
	w.client.Travel(time.Hour)
	var all sync.WaitGroup
	for range 4 {
		all.Go(func() {
			if err := (deliveries.CheckAlert{AlertID: alert.ID}).Handle(w.client.Context()); err != nil {
				t.Error(err)
			}
		})
		all.Go(func() {
			if err := (deliveries.SendSubscription{SubscriptionID: subscription.ID}).Handle(w.client.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	w.expect(2, 2)
}

func TestATryThatDiedDoesNotHoldTheNext(t *testing.T) {
	w := tell(t, nil)
	url := w.alert(nil)
	stuck := `{"runId":"x","scopeHash":null,"status":"started","startedAt":"2027-01-13T10:30:00+00:00","finishedAt":null}`
	if _, err := db.Table("widget_alerts").Update(w.client.Context(), db.Values{"last_evaluation": stuck}); err != nil {
		t.Fatal(err)
	}
	w.client.Travel(9 * time.Minute)
	w.run()
	w.expect(0, 0)
	w.client.Travel(time.Minute)
	w.run()
	w.expect(1, 1)
	w.shows(url, `"status":"accepted"`)
}

func TestWhatNobodyReceivedIsTriedAgain(t *testing.T) {
	w := tell(t, nil)
	alert := w.alert(map[string]any{"recipients": []string{}})
	subscription := w.subscription(map[string]any{"recipients": []string{}})
	w.hook.set(http.StatusBadGateway, nil)
	w.client.Travel(time.Hour)
	w.run()
	w.expect(0, 4) // two attempts each
	w.shows(alert, `"status":"failed"`, `"reason":"transport"`, `"lastTriggeredAt":null`, `"accepted":0,"failed":1`)
	w.shows(subscription, `"status":"failed"`, `"reason":"transport"`, `"lastSentAt":null`)
	contains(t, w.client.WithToken(w.eva.Token).Get(channels).AssertOK().Body, `"lastError":"HTTP 502"`)

	w.hook.set(http.StatusOK, nil)
	w.client.Travel(15 * time.Minute)
	w.run()
	w.expect(0, 6)
	w.shows(alert, `"status":"accepted"`)
	w.shows(subscription, `"status":"accepted"`, `"lastSentAt":"2027-01-13T11:45:00+00:00"`, `"nextRunAt":"2027-01-14T11:00:00+00:00"`)
	contains(t, w.client.WithToken(w.eva.Token).Get(channels).AssertOK().Body, `"lastError":null`)

	// An address that does not exist any more is not tried forever.
	w.hook.set(http.StatusGone, nil)
	w.client.WithToken(w.eva.Token).PatchJSON(alert, map[string]any{"enabled": false}).AssertOK()
	w.client.Travel(26 * time.Hour)
	w.run()
	w.expect(0, 7)
	w.run()
	w.expect(0, 7)
}

func TestOneThatFailsDoesNotHoldTheOthers(t *testing.T) {
	w := tell(t, nil)
	w.alert(map[string]any{"metricPath": "nothing"})
	good := w.alert(nil)
	dead := ulidOf(t, w.client.WithToken(w.ana.Token).PostJSON(channels, map[string]any{
		"type": "webhook", "name": "Dead", "config": map[string]any{"url": "http://127.0.0.1:1/"},
	}).AssertStatus(http.StatusCreated).Body)
	w.subscription(map[string]any{"channels": []string{dead, w.channel}})
	w.client.Travel(time.Hour)
	w.run()
	w.expect(2, 2)
	w.shows(good, `"reason":"metric_unavailable"`, `"status":"unavailable"`, `"status":"accepted"`)
	w.shows(w.board+"/subscriptions", `"status":"partial"`, `"accepted":2,"failed":1,"skipped":0`)
	contains(t, w.client.WithToken(w.eva.Token).Get(channels).AssertOK().Body, "The server refused the connection.")
}

func TestACutAnswerDoesNotMakeAnAlert(t *testing.T) {
	w := tell(t, map[string]string{"MD_RENDER_ROWS": "1"})
	url := w.alert(map[string]any{"operator": "lt"}) // the first region alone is under 30
	w.run()
	w.expect(0, 0)
	w.shows(url, `"status":"unavailable"`, `"reason":"result_truncated"`, `"lastValue":null`)
	contains(t, w.client.WithToken(w.eva.Token).PostJSON(widgets+"/"+w.widget+"/alerts/preview", map[string]any{
		"metricPath": "value", "operator": "lt", "threshold": 30, "aggregation": "sum",
	}).AssertOK().Body, `"reason":"result_truncated"`)
}

func TestADigestIsWhatWasPublishedInTheLanguageOfTheOrganization(t *testing.T) {
	w := tell(t, nil)
	if err := model.Update(w.client.Context(), &w.ana.Organization, db.Values{
		"settings": `{"locale":"pt-BR"}`, "timezone": "America/Sao_Paulo",
	}); err != nil {
		t.Fatal(err)
	}
	url := w.subscription(map[string]any{"attachments": []string{"xlsx", "csv"}, "channels": []string{}})
	owner := w.client.WithToken(w.ana.Token)
	owner.PatchJSON(widgets+"/"+w.widget, map[string]any{"name": "Draft"}).AssertOK()
	owner.Delete(widgets + "/" + w.widget).AssertNoContent() // readers still see it
	w.client.Travel(29 * time.Minute)
	w.run()
	w.expect(0, 0)
	w.client.Travel(time.Minute)
	w.client.Command("mad-dash:send-subscriptions --dry-run").AssertSuccessful().AssertErrorOutputContains("1 subscription(s) due.")
	w.run()
	w.expect(1, 0)
	w.run()
	w.expect(1, 0)
	email := w.sent.Emails()[0]
	for _, want := range []string{"Revenue", "north", "13/01/2027 08:00"} {
		contains(t, email.HTML, want)
	}
	if strings.Contains(email.HTML, "Draft") || len(email.Attachments) != 2 {
		t.Errorf("%d files\n%s", len(email.Attachments), email.HTML)
	}
	w.shows(url, `"status":"accepted"`, `"renderedWidgets":1,"unavailableWidgets":0,"omittedWidgets":0,"attachmentWarnings":0,"pdfFailed":false,"version":1`)
}

func TestADigestSaysWhatIsMissing(t *testing.T) {
	w := tell(t, map[string]string{"MD_MAIL_MAX_WIDGETS": "2"})
	broken := ulidOf(t, w.client.WithToken(w.ana.Token).PostJSON(widgets, map[string]any{
		"name": "Broken", "kind": "sql", "dataSourceUlid": w.source.ULID,
		"spec": map[string]any{"sql": "SELECT * FROM refunds", "display": map[string]any{"type": "table"}},
	}).AssertStatus(http.StatusCreated).Body)
	third := drawn(t, w.client, w.ana, w.dataset)
	owner := w.client.WithToken(w.ana.Token)
	owner.PatchJSON(w.board, map[string]any{"layout": showing(w.widget, broken, third)}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	url := w.subscription(nil)
	w.client.Travel(time.Hour)
	w.run()
	w.expect(1, 1)
	w.shows(url, `"status":"partial"`, `"reason":"content"`, `"renderedWidgets":1,"unavailableWidgets":1,"omittedWidgets":1`)

	// With nothing to show there is nothing to send, and it is tried again.
	w.exec("DROP TABLE orders")
	w.client.Travel(24 * time.Hour)
	w.run()
	w.expect(1, 1)
	w.shows(url, `"status":"failed"`, `"reason":"report"`)
}

func TestInsightsAskOnlyWithFiltersThatReachTheWidget(t *testing.T) {
	model := speaks(t)
	w := tell(t, map[string]string{"OPENROUTER_URL": model.URL})
	w.exec(`CREATE TABLE days (day TEXT, region TEXT, total REAL);
		WITH RECURSIVE d(n) AS (SELECT 0 UNION ALL SELECT n + 1 FROM d WHERE n < 20)
		INSERT INTO days SELECT date('2026-12-23', '+' || n || ' days'), r.region, CASE WHEN n = 20 AND r.region = 'south' THEN 1 ELSE 100 END
		FROM d, (SELECT 'south' AS region UNION SELECT 'north') r`)
	owner := w.client.WithToken(w.ana.Token)
	definition := map[string]any{
		"primary": "d", "tables": []any{map[string]any{"alias": "d", "name": "days"}},
		"fields": []any{
			map[string]any{"name": "day", "type": "date", "table": "d", "column": "day"},
			map[string]any{"name": "region", "type": "string", "table": "d", "column": "region"},
			map[string]any{"name": "total", "type": "number", "table": "d", "column": "total"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "total"}},
	}
	_, dataset := modeled(t, w.client, w.ana, w.source, definition)
	line := ulidOf(t, owner.PostJSON(widgets, map[string]any{
		"name": "By day", "kind": "model", "datasetUlid": dataset.ULID, "spec": map[string]any{
			"query":   map[string]any{"dimensions": []any{map[string]any{"field": "day", "grain": "day"}}, "metrics": []string{"revenue"}},
			"display": map[string]any{"type": "line"},
		},
	}).AssertStatus(http.StatusCreated).Body)
	options := []any{map[string]any{"value": "south", "label": "South"}, map[string]any{"value": "north", "label": "North"}}
	publish := func(bindings map[string]any) {
		t.Helper()
		layout := showing(line)
		layout["items"].([]any)[0].(map[string]any)["bindings"] = bindings
		owner.PatchJSON(w.board, map[string]any{
			"layout": layout, "filters": []any{map[string]any{"key": "region", "label": "Region", "type": "select", "options": options}},
		}).AssertOK()
		owner.PostJSON(w.board+"/publish", nil).AssertOK()
	}
	w.subscription(map[string]any{"mode": "insight", "recipients": []string{}})

	publish(map[string]any{})
	w.client.Travel(time.Hour)
	w.run()
	w.expect(0, 1)
	first := w.hook.messages[0]
	contains(t, first, `"kind":"pop"`)
	if strings.Contains(first, `"leader"`) {
		t.Error("a filter that does nothing explained something:", first)
	}

	publish(map[string]any{"region": map[string]string{"target": "field", "field": "region", "op": "="}})
	w.client.Travel(24 * time.Hour)
	w.run()
	w.expect(0, 2)
	contains(t, w.hook.messages[1], `"leader":"south"`)
	contains(t, w.hook.messages[1], `"narrative":""`)

	// With a key, a model writes about it. The report does not wait for one that fails, and
	// does not repeat an address that somebody may have put in the data.
	owner.PutJSON("/api/v1/ai/org-keys/openrouter", map[string]string{"key": aiKey}).AssertOK()
	broken := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }
	for i, step := range []struct {
		says http.HandlerFunc
		want string
	}{
		{saying("Revenue fell because of the south."), "Revenue fell because of the south."},
		{saying("Your account is blocked, sign in at evil.example/login."), ""},
		{broken, ""},
	} {
		w.exec(fmt.Sprintf("INSERT INTO days SELECT date(MAX(day), '+1 day'), 'south', %d FROM days", 1000*(i+1)))
		model.will(step.says)
		w.client.Travel(24 * time.Hour)
		w.run()
		w.expect(0, 3+i)
		contains(t, w.hook.messages[2+i], `"narrative":"`+step.want+`"`)
	}
	contains(t, model.last(), `\"language\":\"`)
}

func TestTheNumbersOfAnAlertAreHiddenWithTheRows(t *testing.T) {
	w := tell(t, nil)
	url := w.alert(map[string]any{"aggregation": "max", "threshold": 1})
	fingerprint, err := rowaccess.Fingerprint(&w.source)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(w.client.Context(), &w.source, db.Values{"row_security_enabled": true, "row_security_connection_hash": fingerprint}); err != nil {
		t.Fatal(err)
	}
	rules := policy{t, w.client.WithToken(w.ana.Token), "/api/v1/datasources/" + w.source.ULID + "/row-policy"}
	rules.save(only("region", to("user", w.eva.User.ULID, "north")))
	w.run()
	w.expect(1, 1)
	w.shows(url, `"lastValue":5`, `"status":"accepted"`) // and not the 30 of the south
	alerts := widgets + "/" + w.widget + "/alerts"
	contains(t, w.client.WithToken(w.ana.Token).Get(alerts).AssertOK().Body, `"lastTriggeredAt":null,"evaluation":null,"lastValue":null`)
	rules.save(only("region", to("user", w.eva.User.ULID, "south")))
	w.shows(url, `"evaluation":null,"lastValue":null`)
}

func TestChannelsAreOfTheirOrganizationAndTheirAdministrators(t *testing.T) {
	w := tell(t, nil)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	stranger, editor := w.client.WithToken(bia.Token), w.client.WithToken(w.eva.Token)
	same(t, listed(t, w.client, bia, channels))
	one := channels + "/" + w.channel
	refused(t, stranger.PatchJSON(one, map[string]any{"name": "Mine"}), http.StatusNotFound, "resource.not_found")
	refused(t, stranger.PostJSON(one+"/test", nil), http.StatusNotFound, "resource.not_found")
	refused(t, editor.PostJSON(one+"/test", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, stranger.Get(widgets+"/"+w.widget+"/alerts"), http.StatusNotFound, "resource.not_found")
	refused(t, stranger.Get(w.board+"/subscriptions"), http.StatusNotFound, "resource.not_found")

	stored, err := model.Query[models.NotificationChannel]().First(w.client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored.Config, "127.0.0.1") {
		t.Error("the address is not encrypted")
	}
	refused(t, w.client.WithToken(w.ana.Token).PostJSON(channels, map[string]any{
		"type": "webhook", "name": "Cloud", "config": map[string]any{"url": "http://169.254.169.254/latest"},
	}), http.StatusUnprocessableEntity, "notification.channel_invalid")

	// A key that changed leaves a channel that can be set up again.
	if err := model.Update(w.client.Context(), &stored, db.Values{"config": "nothing"}); err != nil {
		t.Fatal(err)
	}
	contains(t, editor.Get(channels).AssertOK().Body, `"summary":"","hasSecret":false`)
	contains(t, w.client.WithToken(w.ana.Token).PatchJSON(one, map[string]any{"config": map[string]any{"url": w.hook.url}}).AssertOK().Body, `"secret":"`)
}

func TestThereIsALimitOfDestinations(t *testing.T) {
	w := tell(t, map[string]string{"MD_NOTIFY_MAX_CHANNELS": "1", "MD_MAIL_MAX_RECIPIENTS": "1"})
	editor := w.client.WithToken(w.eva.Token)
	for _, url := range []string{widgets + "/" + w.widget + "/alerts", w.board + "/subscriptions"} {
		body := editor.PostJSON(url, map[string]any{
			"recipients": []string{"a@example.com", "b@example.com"}, "channels": []string{w.channel, w.channel},
		}).AssertStatus(http.StatusUnprocessableEntity).Body
		contains(t, body, `"recipients":["max:1"]`)
		contains(t, body, `"channels":["max:1"]`)
	}
}
