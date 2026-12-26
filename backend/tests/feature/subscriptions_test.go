package feature_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/model"

	"app/deliveries"
	"app/models"
	"app/notify"
	"app/tests"
)

func TestEveryHourOnce(t *testing.T) {
	w := tell(t, nil)
	url := w.subscription(map[string]any{"scheduleKind": "hourly", "timezone": "Asia/Kolkata"})
	w.shows(url, `"scheduleKind":"hourly"`, `"nextRunAt":"2027-01-13T11:30:00+00:00"`) // half an hour ahead of others
	w.run()
	w.expect(0, 0)
	for sent := 1; sent <= 2; sent++ {
		w.client.Travel(time.Hour)
		w.run()
		w.run()
		w.expect(sent, sent)
	}
}

func TestSendingNow(t *testing.T) {
	w := tell(t, nil)
	url := w.subscription(map[string]any{"enabled": false})
	leo := tests.Join(t, w.client, "leo@example.com", models.Viewer, &w.ana.Organization)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	refused(t, w.client.WithToken(leo.Token).PostJSON(url+"/send", nil), http.StatusForbidden, "auth.forbidden")
	refused(t, w.client.WithToken(bia.Token).PostJSON(url+"/send", nil), http.StatusNotFound, "resource.not_found")
	w.expect(0, 0)

	w.client.WithToken(w.ana.Token).PostJSON(url+"/send", nil).AssertStatus(http.StatusAccepted)
	w.expect(1, 1)
	w.shows(url, `"status":"accepted"`, `"lastSentAt":"2027-01-13T10:30:00+00:00"`)

	// It does not take the place of the one of the schedule.
	w.client.WithToken(w.eva.Token).PatchJSON(url, map[string]any{"enabled": true}).AssertOK()
	w.client.Travel(30 * time.Minute)
	w.run()
	w.expect(2, 2)
	if now, then := w.sent.Emails()[0], w.sent.Emails()[1]; now.Subject != then.Subject {
		t.Errorf("%q is not %q", now.Subject, then.Subject)
	}
}

func TestNothingLeavesWithoutRows(t *testing.T) {
	w := tell(t, nil)
	url := w.subscription(map[string]any{"onlyWithRows": true})
	alert := w.alert(map[string]any{"aggregation": "rows", "threshold": 0, "metricPath": "whatever", "cooldownMinutes": 0})
	w.shows(alert, `"metricPath":"rows"`)
	w.exec("DELETE FROM orders")
	w.client.Travel(30 * time.Minute)
	w.run()
	w.expect(0, 0)
	w.shows(url, `"status":"skipped"`, `"reason":"empty"`, `"lastSentAt":"2027-01-13T11:00:00+00:00"`)
	w.shows(alert, `"status":"quiet"`, `"lastValue":0`)

	w.exec("INSERT INTO orders (region, total) VALUES ('south', 0)")
	w.client.Travel(24 * time.Hour)
	w.run()
	w.expect(2, 2)
	contains(t, strings.Join(w.hook.messages, ""), `"aggregation":"rows"`)
	contains(t, w.sent.Emails()[0].Subject+w.sent.Emails()[1].Subject, "1 row")
}

// byRegion publishes the dashboard with a filter that reaches its widget.
func (w *told) byRegion(key string) {
	w.t.Helper()
	layout := showing(w.widget)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{key: map[string]string{"target": "field", "field": "region", "op": "="}}
	owner := w.client.WithToken(w.ana.Token)
	owner.PatchJSON(w.board, map[string]any{
		"layout": layout, "filters": []any{map[string]any{"key": key, "label": "Region <img src=x onerror=alert(1)>", "type": "text", "default": "south"}},
	}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
}

func TestEachBranchGetsItsOwnRows(t *testing.T) {
	w := tell(t, nil)
	w.byRegion("region")
	editor := w.client.WithToken(w.eva.Token)
	body := editor.PostJSON(w.board+"/subscriptions", map[string]any{
		"scheduleKind": "daily", "hour": 11, "recipients": []string{"a@example.com"}, "filters": map[string]string{"region": "north", "secret": "x"},
	}).AssertStatus(http.StatusUnprocessableEntity).Body
	contains(t, body, `"filters.secret":["in"]`)

	north := map[string]string{"region": "north"}
	url := w.subscription(map[string]any{"channels": []string{}, "filters": north, "subject": "Branch\r\nBcc: x@example.com", "replyTo": "eva@example.com"})
	w.subscription(map[string]any{"channels": []string{}})
	w.subscription(map[string]any{"channels": []string{}, "filters": map[string]string{"region": ""}})
	w.subscription(map[string]any{"recipients": []string{}, "filters": north})
	w.shows(url, `"filters":{"region":"north"}`, `"replyTo":"eva@example.com"`)
	w.client.Travel(30 * time.Minute)
	w.run()
	w.expect(3, 1)
	for i, want := range []struct{ north, south bool }{{north: true}, {south: true}, {true, true}} {
		email := w.sent.Emails()[i]
		if strings.Contains(email.HTML, ">north<") != want.north || strings.Contains(email.HTML, ">south<") != want.south {
			t.Errorf("%d: %s", i, email.HTML)
		}
		if strings.Contains(email.HTML, "<img") {
			t.Error("a label became HTML:", email.HTML)
		}
	}
	first := w.sent.Emails()[0]
	if strings.ContainsAny(first.Subject, "\r\n") || !strings.HasPrefix(first.Subject, "Branch") || len(first.ReplyTo) != 1 || first.ReplyTo[0].Email != "eva@example.com" {
		t.Errorf("%q %v", first.Subject, first.ReplyTo)
	}
	contains(t, w.hook.messages[0], `"filters":{"region":"north"}`)

	// Without the filter everything would be sent to the branch.
	w.byRegion("place")
	w.client.Travel(24 * time.Hour)
	w.run()
	w.run()
	left := w.sent.Emails()[3:]
	stopped := slices.DeleteFunc(slices.Clone(left), func(email *mail.Email) bool { return !strings.HasPrefix(email.Subject, "Not sent any more") })
	if len(left) != 4 || len(stopped) != 3 || !stopped[0].HasTo("eva@example.com") || w.hook.count() != 1 {
		t.Errorf("%d emails, %d warnings, %d messages", len(left), len(stopped), w.hook.count())
	}
	w.shows(url, `"status":"failed"`, `"reason":"filters"`)
}

func TestAPeriodMovesWithTheDay(t *testing.T) {
	w := tell(t, nil)
	w.exec("CREATE TABLE visits (day TEXT, total REAL); INSERT INTO visits VALUES ('2027-01-13', 100), ('2027-01-14', 7)")
	_, dataset := modeled(t, w.client, w.ana, w.source, map[string]any{
		"primary": "v", "tables": []any{map[string]any{"alias": "v", "name": "visits"}},
		"fields": []any{
			map[string]any{"name": "day", "type": "date", "table": "v", "column": "day"},
			map[string]any{"name": "total", "type": "number", "table": "v", "column": "total"},
		},
		"metrics": []any{map[string]any{"name": "revenue", "agg": "sum", "field": "total"}},
	})
	total := w.make(overDays(dataset.ULID))
	layout := showing(total)
	layout["items"].([]any)[0].(map[string]any)["bindings"] = map[string]any{"when": map[string]string{"target": "field", "field": "day", "op": "between"}}
	owner := w.client.WithToken(w.ana.Token)
	owner.PatchJSON(w.board, map[string]any{
		"layout": layout, "filters": []any{map[string]any{"key": "when", "label": "When", "type": "date_range"}},
	}).AssertOK()
	owner.PostJSON(w.board+"/publish", nil).AssertOK()
	w.subscription(map[string]any{"channels": []string{}, "filters": map[string]string{"when": "today"}})
	w.client.Travel(30 * time.Minute)
	w.run()
	w.client.Travel(24 * time.Hour)
	w.run()
	w.expect(2, 0)
	contains(t, w.sent.Emails()[0].HTML, "100")
	if second := w.sent.Emails()[1].HTML; strings.Contains(second, "100<") || !strings.Contains(second, "7") {
		t.Error(second)
	}
}

// slack makes a channel of Slack that is the receiver, since only its own address may be typed.
func (w *told) slack() string {
	w.t.Helper()
	ulid := ulidOf(w.t, w.client.WithToken(w.ana.Token).PostJSON(channels, map[string]any{
		"type": "slack", "name": "Team", "config": map[string]any{"url": "https://hooks.slack.com/services/T0/B0/x"},
	}).AssertStatus(http.StatusCreated).Body)
	sealed, err := deliveries.SealConfig(w.client.Context(), notify.Config{URL: w.hook.url})
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := db.Table("notification_channels").WhereEq("ulid", ulid).Update(w.client.Context(), db.Values{"config": sealed}); err != nil {
		w.t.Fatal(err)
	}

	return ulid
}

func TestADigestWithItsChartsAndTheDashboardInPages(t *testing.T) {
	settings, seen := printer(t)
	settings["MD_SQLITE_ROOT"], settings["APP_URL"] = filepath.Dir(t.TempDir()), "https://api.example.com"
	w := tell(t, settings)
	w.toPrint()
	owner := w.client.WithToken(w.ana.Token)
	logo := stored(t, owner.Upload(current+"/brand/files", url.Values{"kind": {"picture"}}, asFile("logo.png", photo(t, 200))))
	owner.PutJSON(current+"/brand", map[string]any{"name": "Acme", "logo": logo}).AssertOK()
	digest := w.subscription(map[string]any{
		"channels": []string{w.slack()}, "attachments": []string{"pdf", "csv"}, "filters": map[string]string{"place": "north"},
	})
	w.shows(digest, `"attachments":["csv","pdf"]`)
	w.client.Travel(30 * time.Minute)
	w.run()
	w.expect(1, 1)
	w.shows(digest, `"status":"accepted"`)

	email, starts := w.sent.Emails()[0], map[string]string{}
	for _, file := range email.Attachments {
		content, err := file.Read(w.client.Context())
		if err != nil {
			t.Fatal(err)
		}
		starts[file.ContentID()+filepath.Ext(file.Name())] = string(content[:4])
	}
	if len(starts) != 4 || starts["logo"] != "\x89PNG" || starts[".pdf"] != "%PDF" || starts["chart-1.png"] != "\x89PNG" || starts[".csv"] == "" {
		t.Errorf("%q", starts)
	}
	contains(t, email.HTML, `src="cid:chart-1"`)
	contains(t, email.HTML, "north")
	contains(t, seen(), "Place: north")

	// Slack comes for the picture without an account, for a day.
	address := regexp.MustCompile(`"image_url":"https://api\.example\.com(/api/public/v1/pictures/[A-Z2-7]+)"`).FindStringSubmatch(w.hook.messages[0])
	if address == nil {
		t.Fatal(w.hook.messages[0])
	}
	picture := w.client.Get(address[1]).AssertOK().AssertHeader("Content-Type", "image/png")
	if !strings.HasPrefix(picture.Body, "\x89PNG") {
		t.Errorf("%.20q", picture.Body)
	}
	w.client.Get(address[1] + "A").AssertNotFound()

	// Slack refuses all of a message with a picture that it cannot read.
	w.hook.set(http.StatusBadRequest, func() { w.hook.set(http.StatusOK, nil) })
	w.client.WithToken(w.ana.Token).PostJSON(digest+"/send", nil).AssertStatus(http.StatusAccepted)
	last := w.hook.messages[len(w.hook.messages)-1]
	if w.hook.count() != 3 || strings.Contains(last, "image_url") {
		t.Error(w.hook.count(), last)
	}

	w.client.Travel(23 * time.Hour)
	w.client.Command("mad-dash:prune-exports").AssertSuccessful()
	w.client.Get(address[1]).AssertOK()
	w.client.Travel(time.Hour)
	w.client.Get(address[1]).AssertNotFound()
	w.client.Command("mad-dash:prune-exports").AssertSuccessful()
	if left, err := os.ReadDir(filepath.Join(settings["MD_SQLITE_ROOT"], "pictures")); err != nil || len(left) != 0 {
		t.Errorf("%d pictures stayed: %v", len(left), err)
	}
}

func TestADigestLeavesWithoutThePagesThatFailed(t *testing.T) {
	settings, _ := printer(t)
	broken := filepath.Join(t.TempDir(), "typst")
	if err := os.WriteFile(broken, fmt.Appendf(nil, "#!/bin/sh\ncase \"$1\" in --version) exec '%s' \"$@\";; esac\nexit 1\n", settings["MD_TYPST_PATH"]), 0o700); err != nil {
		t.Fatal(err)
	}
	settings["MD_TYPST_PATH"] = broken
	w := tell(t, settings)
	url := w.subscription(map[string]any{"channels": []string{}, "attachments": []string{"pdf", "csv"}})
	w.client.Travel(30 * time.Minute)
	w.run()
	w.expect(1, 0)
	w.shows(url, `"status":"partial"`, `"reason":"content"`, `"pdfFailed":true`, `"accepted":1`)
	email := w.sent.Emails()[0]
	contains(t, email.HTML, "The PDF could not be made this time.")
	contains(t, email.HTML, ">north<") // the table, in the place of its chart
	if len(email.Attachments) != 1 {
		t.Errorf("%d files", len(email.Attachments))
	}
}

func TestNoPagesWithoutThePrograms(t *testing.T) {
	w := tell(t, map[string]string{"MD_TYPST_PATH": "/nowhere"})
	refused(t, w.client.WithToken(w.eva.Token).PostJSON(w.board+"/subscriptions", map[string]any{
		"scheduleKind": "daily", "hour": 11, "recipients": []string{"a@example.com"}, "attachments": []string{"pdf"},
	}), http.StatusUnprocessableEntity, "export.no_pdf")
	count, err := model.Query[models.DashboardSubscription]().Count(w.client.Context())
	if err != nil || count != 0 {
		t.Error(count, err)
	}
}
