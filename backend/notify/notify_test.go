package notify_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/lang"

	"app/api"
	"app/engine/block"
	"app/engine/insight"
	"app/engine/model"
	"app/engine/network"
	"app/engine/reference"
	"app/engine/sheet"
	"app/engine/widget"
	"app/notify"
	"app/tests"
)

var settings = notify.Settings{
	Recipients: 3, Rows: 2, FileRows: 3, FileBytes: 1 << 20, HeadlineCount: 4,
	Attempts: 3, Backoff: time.Millisecond, Timeout: 2 * time.Second,
}

// receiver answers with each status in turn, and then keeps to the last.
type receiver struct {
	*httptest.Server
	lock   sync.Mutex
	bodies [][]byte
	heads  []http.Header
}

func receive(t *testing.T, text string, statuses ...int) *receiver {
	t.Helper()
	r := &receiver{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		r.lock.Lock()
		defer r.lock.Unlock()
		status := statuses[min(len(r.bodies), len(statuses)-1)]
		r.bodies, r.heads = append(r.bodies, body), append(r.heads, request.Header)
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		io.WriteString(w, text)
	}))
	t.Cleanup(r.Close)

	return r
}

func (r *receiver) document(t *testing.T, i int) map[string]any {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(r.bodies[i], &document); err != nil {
		t.Fatal(err)
	}

	return document
}

func channel(kind notify.ChannelType, url string) notify.Channel {
	return notify.Channel{ULID: "01c", Name: "Ops", Type: kind, Enabled: true, Config: notify.Config{URL: url, Secret: "a-secret-of-this-test"}}
}

var check = notify.Message{
	Kind: notify.Check, Title: "Acme", URL: "http://localhost:8000/settings",
	At: time.Date(2026, 12, 25, 18, 57, 46, 0, time.UTC),
}

func alert(t *testing.T) notify.Message {
	t.Helper()
	saoPaulo, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	sales := insight.Widget{ULID: "01w", Name: "Sales <!channel>\n& co", Answer: insight.Answer{Block: &block.Table{
		Columns: []widget.Column{{Key: "day", Label: "Day"}, {Key: "total", Label: "Total", Format: &model.Format{Kind: "currency", FormatOptions: model.FormatOptions{Currency: "BRL"}}}},
		Rows:    block.TableRows{Cells: [][]any{{"2026-07-21", 1234.5}, {"2026-07-22", nil}, {"\xff", int64(1 << 60)}}},
	}}}
	condition := notify.Condition{
		Rule:    insight.Rule{Metric: "total", Aggregation: insight.PercentChange, Operator: insight.Below, Threshold: -20},
		Reading: insight.Reading{Value: -31.5, Comparison: &insight.Comparison{Previous: 300, Current: 205.5, From: "2026-07-14", To: "2026-07-21"}},
	}

	return notify.NewAlert(sales, condition, nil, "https://bi.example.com/widgets/01w", time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC).In(saoPaulo),
		notify.About{Widget: &notify.Thing{ULID: "01w", Name: "Sales"}}, settings, nil)
}

func TestSlackGetsWhatPHPSentIt(t *testing.T) {
	client, slack := tests.New(t, nil), receive(t, "ok", 200)
	sender := notify.NewSender(&network.Guard{}, settings)
	if result := sender.Check(client.Context(), channel(notify.Slack, slack.URL), check); !result.OK || result.Attempts != 1 || result.Error != nil {
		t.Fatalf("got %+v", result)
	}

	files, err := filepath.Glob(filepath.Join(reference.Dir(t), "cases/Feature/NotificationChannelTest/*slack*-01.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("got %v %v", files, err)
	}
	content, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Outgoing []struct {
			Body struct{ Value string }
		}
	}
	if err := json.Unmarshal(content, &recorded, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal([]byte(recorded.Outgoing[0].Body.Value), &want); err != nil {
		t.Fatal(err)
	}
	if got := slack.document(t, 0); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestSlackDoesNotReadANameAsACommand(t *testing.T) {
	client, slack := tests.New(t, nil), receive(t, "ok", 200)
	ctx := lang.WithLocale(client.Context(), "pt_BR")
	sender := notify.NewSender(&network.Guard{}, settings)
	message := alert(t)
	message.Title += strings.Repeat("&", 400)
	if result := sender.Send(ctx, channel(notify.Slack, slack.URL), message); !result.OK {
		t.Fatalf("got %+v", result)
	}
	body := string(slack.bodies[0])
	if strings.Contains(body, "<!channel>") || !strings.Contains(body, "&lt;!channel&gt; &amp; co") {
		t.Errorf("got %s", body)
	}
	for _, want := range []string{
		"-31,5% < -20% (14/07/2026: 300 → 21/07/2026: 205,5)", "variação em relação ao período anterior", "21/07/2026 09:00 UTC-03", "Abrir a análise",
	} {
		if !strings.Contains(strings.NewReplacer("&lt;", "<", "&gt;", ">").Replace(body), want) {
			t.Errorf("without %q: %s", want, body)
		}
	}
	header := slack.document(t, 0)["blocks"].([]any)[0].(map[string]any)["text"].(map[string]any)["text"].(string)
	if n := len([]rune(header)); n > 150 || !strings.HasSuffix(header, ";…") {
		t.Errorf("the header has %d: %s", n, header)
	}
}

func TestAWebhookCanTrustWhatItGets(t *testing.T) {
	client, webhook := tests.New(t, nil), receive(t, "secret of the inside", 500, 429, 204)
	sender := notify.NewSender(&network.Guard{}, settings)
	target := channel(notify.Webhook, webhook.URL)
	if result := sender.Send(client.Context(), target, alert(t)); !result.OK || result.Attempts != 3 {
		t.Fatalf("got %+v", result)
	}

	ids := map[string]bool{}
	for i, body := range webhook.bodies {
		mac := hmac.New(sha256.New, []byte(target.Config.Secret))
		mac.Write(body)
		if got := webhook.heads[i].Get("X-MadDash-Signature"); got != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			t.Errorf("the signature is %q", got)
		}
		document := webhook.document(t, i)
		sent := int64(document["sentAt"].(float64))
		if age := time.Now().Unix() - sent; age < 0 || age > 5 || webhook.heads[i].Get("X-MadDash-Timestamp") != fmt.Sprint(sent) {
			t.Errorf("sent at %d", sent)
		}
		if webhook.heads[i].Get("X-MadDash-Event") != "alert.triggered" || document["event"] != "alert.triggered" {
			t.Errorf("the event is %v", document["event"])
		}
		ids[document["deliveryId"].(string)] = true
	}
	// PHP made another id each time, so a message that came twice looked like two.
	if len(ids) != 1 {
		t.Errorf("the ids are %v", ids)
	}

	data := webhook.document(t, 0)["data"].(map[string]any)
	table := data["tables"].([]any)[0].(map[string]any)
	// PHP sent every cell as text. A number stays one here, and null is not an empty text.
	if want := []any{[]any{"2026-07-21", 1234.5}, []any{"2026-07-22", nil}}; !reflect.DeepEqual(table["rows"], want) || table["total"] != 3.0 || table["truncated"] != true {
		t.Errorf("the table is %v", table)
	}
	condition := data["condition"].(map[string]any)
	if condition["value"] != -31.5 || condition["threshold"] != -20.0 || condition["operator"] != "lt" || condition["comparison"].(map[string]any)["previous"] != 300.0 {
		t.Errorf("the condition is %v", condition)
	}
	if data["widget"].(map[string]any)["ulid"] != "01w" || data["insights"] != nil || data["generatedAt"] != "2026-07-21T09:00:00-03:00" {
		t.Errorf("the data is %v", data)
	}
}

func TestWhatFailsIsToldWithoutTheAddress(t *testing.T) {
	client := tests.New(t, nil)
	var log strings.Builder
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(old)

	const secret = "/services/T0/B0/very-secret"
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // or it does not notice that the client left
		<-r.Context().Done()
	}))
	defer slow.Close()
	closed := httptest.NewServer(nil)
	closed.Close()
	secure := httptest.NewTLSServer(nil)
	secure.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, 0)
	defer secure.Close()
	for name, c := range map[string]struct {
		kind     notify.ChannelType
		url      string
		block    bool
		want     string
		attempts int
	}{
		"slack says why":        {notify.Slack, receive(t, "no_service", 404).URL, false, "HTTP 404: no_service", 1},
		"slack says too much":   {notify.Slack, receive(t, "see "+secret, 400).URL, false, "HTTP 400", 1},
		"a page of the inside":  {notify.Webhook, receive(t, "internal", 403).URL, false, "HTTP 403", 1},
		"it goes on failing":    {notify.Webhook, receive(t, "", 503).URL, false, "HTTP 503", 3},
		"nobody there":          {notify.Webhook, closed.URL, false, "The server refused the connection.", 3},
		"too slow":              {notify.Slack, slow.URL, false, "The server did not answer in time.", 3},
		"certificate":           {notify.Slack, secure.URL, false, "The connection could not be made secure.", 3},
		"no such host":          {notify.Webhook, "http://nothing.invalid", false, "The host was not found.", 3},
		"the machine itself":    {notify.Webhook, closed.URL, true, "The address is private or reserved.", 1},
		"through a name":        {notify.Webhook, "http://localhost:1", true, "The address is private or reserved.", 1},
		"metadata of the cloud": {notify.Webhook, "http://169.254.169.254", false, "The address is private or reserved.", 1},
		"as IPv6":               {notify.Webhook, "http://[::ffff:169.254.169.254]", false, "The address is private or reserved.", 1},
		"not an address":        {notify.Webhook, "http://a b", false, "This channel has no valid address.", 1},
		"nothing":               {notify.Webhook, "", false, "This channel has no valid address.", 1},
	} {
		t.Run(name, func(t *testing.T) {
			url := c.url
			if url != "" {
				url += secret
			}
			settings := settings
			if name == "too slow" { // the others would be too slow too, in a busy machine
				settings.Timeout = 50 * time.Millisecond
			}
			result := notify.NewSender(&network.Guard{BlockPrivate: c.block}, settings).Send(client.Context(), channel(c.kind, url), check)
			if result.OK || result.Error == nil || *result.Error != c.want || result.Attempts != c.attempts {
				t.Errorf("got %+v %q", result, *result.Error)
			}
		})
	}
	if text := log.String(); strings.Contains(text, "very-secret") || strings.Contains(text, "a-secret-of") || !strings.Contains(text, "HTTP 404") {
		t.Errorf("the log has %s", text)
	}
	target := channel(notify.Slack, "https://hooks.slack.com"+secret)
	if text := fmt.Sprintf("%v %+v %#v %s", target, target, target, target.Config); strings.Contains(text, "secret") || !strings.Contains(text, "hooks.slack.com") {
		t.Errorf("printed as %s", text)
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	client, webhook := tests.New(t, nil), receive(t, "", http.StatusFound)
	result := notify.NewSender(&network.Guard{}, settings).Send(client.Context(), channel(notify.Webhook, webhook.URL), check)
	// PHP went where it was told, with the body.
	if result.OK || *result.Error != "HTTP 302" || len(webhook.bodies) != 1 {
		t.Errorf("got %+v after %d requests", result, len(webhook.bodies))
	}
}

func TestAChannelThatIsOff(t *testing.T) {
	client, slack := tests.New(t, nil), receive(t, "ok", 200)
	sender := notify.NewSender(&network.Guard{}, settings)
	off := channel(notify.Slack, slack.URL)
	off.Enabled = false
	if result := sender.Send(client.Context(), off, check); !result.Skipped || result.OK || result.Attempts != 0 || len(slack.bodies) != 0 {
		t.Errorf("got %+v", result)
	}
	if result := sender.Check(client.Context(), off, check); !result.OK {
		t.Errorf("got %+v", result)
	}
}

func TestADigest(t *testing.T) {
	client, slack, webhook := tests.New(t, nil), receive(t, "ok", 200), receive(t, "", 200)
	rows := [][]any{{"BR", 10.0}, {"DE", 20.0}, {"JP", 30.0}, {"US", 40.0}}
	widgets := []notify.Rendered{
		{Widget: insight.Widget{ULID: "1", Name: "Countries", Answer: insight.Answer{Block: &block.Table{
			Columns: []widget.Column{{Key: "c", Label: "Country"}, {Key: "n", Label: "Sales"}}, Rows: block.TableRows{Cells: rows},
		}}}},
		{Widget: insight.Widget{ULID: "2", Name: "Broken"}, Failed: true},
	}
	report := &notify.Report{Inspected: 1, Findings: []insight.Finding{{
		Widget: "Daily", Metric: "sales", Kind: insight.Moved, At: "2026-07-21", Value: 205, Baseline: new(300.0), ComparedTo: "2026-07-14", Delta: new(-95.0), DeltaPct: new(-31.6667),
	}}}
	message := notify.NewDigest("Sales", widgets, report, []sheet.Format{sheet.CSV}, "https://bi.example.com/d/1", check.At, notify.About{}, settings, nil)
	if len(message.Files) != 1 || strings.Count(string(message.Files[0].Content), "\r\n") != 4 || !reflect.DeepEqual(message.Cut, []string{"Countries"}) {
		t.Errorf("the files are %+v, cut %v", message.Files, message.Cut)
	}
	sender := notify.NewSender(&network.Guard{}, settings)
	for _, target := range []notify.Channel{channel(notify.Slack, slack.URL), channel(notify.Webhook, webhook.URL)} {
		if result := sender.Send(client.Context(), target, message); !result.OK {
			t.Fatalf("got %+v", result)
		}
	}
	for _, want := range []string{"Sales — 1 change found.", "Daily · sales: 205 on Jul 21, 2026 (-31.7% from Jul 14, 2026)", "Could not be shown: Broken", "2 analyses"} {
		if !strings.Contains(string(slack.bodies[0]), want) {
			t.Errorf("Slack has no %q: %s", want, slack.bodies[0])
		}
	}
	data := webhook.document(t, 0)["data"].(map[string]any)
	broken := data["tables"].([]any)[1].(map[string]any)
	insights := data["insights"].(map[string]any)
	if broken["error"] != "This analysis could not be shown." || len(broken["rows"].([]any)) != 0 || insights["aiUsed"] != false || len(insights["findings"].([]any)) != 1 {
		t.Errorf("the data is %v", data)
	}
}

func TestConfigure(t *testing.T) {
	stored := notify.Config{URL: "https://example.com/hook", Secret: "0123456789abcdef"}
	for name, c := range map[string]struct {
		kind    notify.ChannelType
		changes notify.Changes
		stored  notify.Config
		block   bool
		want    notify.Config
		field   string
	}{
		"recipients":          {kind: notify.Email, changes: notify.Changes{Recipients: []string{" a@x.com ", "A@x.com", "", "b@x.com"}}, want: notify.Config{Recipients: []string{"a@x.com", "b@x.com"}}},
		"kept recipients":     {kind: notify.Email, stored: notify.Config{Recipients: []string{"a@x.com"}}, want: notify.Config{Recipients: []string{"a@x.com"}}},
		"no recipients":       {kind: notify.Email, changes: notify.Changes{Recipients: []string{}}, stored: notify.Config{Recipients: []string{"a@x.com"}}, field: "recipients"},
		"too many":            {kind: notify.Email, changes: notify.Changes{Recipients: []string{"a@x.com", "b@x.com", "c@x.com", "d@x.com"}}, field: "recipients"},
		"not a recipient":     {kind: notify.Email, changes: notify.Changes{Recipients: []string{"Ana <a@x.com>"}}, field: "recipients"},
		"a header":            {kind: notify.Email, changes: notify.Changes{Recipients: []string{"a@x.com\r\nBcc: b@x.com"}}, field: "recipients"},
		"slack":               {kind: notify.Slack, changes: notify.Changes{URL: new(" https://hooks.slack.com/services/T/B/x ")}, want: notify.Config{URL: "https://hooks.slack.com/services/T/B/x"}},
		"not slack":           {kind: notify.Slack, changes: notify.Changes{URL: new("https://hooks.slack.com.evil.com/services/x")}, field: "url"},
		"slack as a user":     {kind: notify.Slack, changes: notify.Changes{URL: new("https://hooks.slack.com@evil.com/x")}, field: "url"},
		"slack elsewhere":     {kind: notify.Slack, changes: notify.Changes{URL: new("https://hooks.slack.com:8443/x")}, field: "url"},
		"slack in the clear":  {kind: notify.Slack, changes: notify.Changes{URL: new("http://hooks.slack.com/services/x")}, field: "url"},
		"webhook":             {kind: notify.Webhook, changes: notify.Changes{URL: new("http://10.0.0.1/x"), Secret: new("fedcba9876543210")}, want: notify.Config{URL: "http://10.0.0.1/x", Secret: "fedcba9876543210"}},
		"webhook as it was":   {kind: notify.Webhook, stored: stored, want: stored},
		"webhook of a file":   {kind: notify.Webhook, changes: notify.Changes{URL: new("file:///etc/passwd")}, field: "url"},
		"webhook of nothing":  {kind: notify.Webhook, field: "url"},
		"webhook too long":    {kind: notify.Webhook, changes: notify.Changes{URL: new("https://x.com/" + strings.Repeat("a", 2048))}, field: "url"},
		"webhook in private":  {kind: notify.Webhook, changes: notify.Changes{URL: new("https://10.0.0.1/x")}, block: true, field: "url"},
		"webhook in clear":    {kind: notify.Webhook, changes: notify.Changes{URL: new("http://93.184.216.34/x")}, block: true, field: "url"},
		"webhook of metadata": {kind: notify.Webhook, changes: notify.Changes{URL: new("http://169.254.169.254/x")}, field: "url"},
		"short secret":        {kind: notify.Webhook, changes: notify.Changes{Secret: new("short")}, stored: stored, field: "secret"},
		"unknown type":        {kind: "fax", field: "type"},
	} {
		t.Run(name, func(t *testing.T) {
			config, secret, err := notify.Configure(t.Context(), &network.Guard{BlockPrivate: c.block}, settings, c.kind, c.changes, c.stored)
			if c.field == "" {
				if err != nil || secret != "" || !reflect.DeepEqual(config, c.want) {
					t.Errorf("got %q %q %v", config.URL, config.Recipients, err)
				}

				return
			}
			failure, ok := errors.AsType[*api.Error](err)
			if !ok || failure.Status != 422 || failure.Code != "notification.channel_invalid" {
				t.Fatalf("got %v", err)
			}
			if details, err := json.Marshal(failure.Details); err != nil || string(details) != `{"field":"`+c.field+`"}` {
				t.Errorf("the details are %s %v", details, err)
			}
		})
	}

	config, first, err := notify.Configure(t.Context(), &network.Guard{}, settings, notify.Webhook, notify.Changes{RotateSecret: true}, stored)
	if err != nil || len(first) != 64 || config.Secret != first || first == stored.Secret {
		t.Errorf("a new secret gave %d characters, %v", len(first), err)
	}
}
