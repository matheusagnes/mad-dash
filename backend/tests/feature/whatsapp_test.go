package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/webtest"

	"app/models"
	"app/services"
	"app/tests"
)

const (
	metaToken  = "EAAJB-this-is-a-token-of-the-test"
	metaSecret = "0123456789abcdef0123456789abcdef"
	metaNumber = "106540352242922"
)

// meta is the service of WhatsApp on this machine, in the place of the real one.
type meta struct {
	lock     sync.Mutex
	messages []string
	count    int
	status   int
	answer   string // instead of saying that the message left
}

func (m *meta) take() []string {
	m.lock.Lock()
	defer m.lock.Unlock()
	taken := m.messages
	m.messages = nil

	return taken
}

func (m *meta) say(status int, answer string) {
	m.lock.Lock()
	defer m.lock.Unlock()
	m.status, m.answer = status, answer
}

func (w *told) meta() *meta {
	w.t.Helper()
	m := &meta{}
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		m.lock.Lock()
		defer m.lock.Unlock()
		if r.Header.Get("X-Host") != "graph.facebook.com" || r.Header.Get("Authorization") != "Bearer "+metaToken {
			w.t.Errorf("%s was asked at %s", r.URL.Path, r.Header.Get("X-Host"))
		}
		if strings.HasSuffix(r.URL.Path, "/message_templates") {
			_, _ = io.WriteString(out, `{"data":[
				{"name":"report","parameter_format":"POSITIONAL","language":"en","status":"APPROVED","category":"UTILITY","components":[{"type":"BODY","text":"{{1}}: {{2}}"},{"type":"FOOTER","text":"Reply STOP to get no more"}]},
				{"name":"silent","language":"en","status":"APPROVED","category":"UTILITY","components":[{"type":"BODY","text":"Hello"}]}]}`)

			return
		}
		m.messages = append(m.messages, string(body))
		if m.answer != "" {
			out.WriteHeader(m.status)
			_, _ = io.WriteString(out, m.answer)

			return
		}
		m.count++
		// The account of somebody has the last digit of the number.
		_, to, _ := strings.Cut(string(body), `"to":"`)
		number, _, _ := strings.Cut(to, `"`)
		fmt.Fprintf(out, `{"contacts":[{"wa_id":"1","user_id":"BR.%s"}],"messages":[{"id":"wamid.%d"}]}`, number[len(number)-1:], m.count)
	}))
	w.t.Cleanup(server.Close)
	in := services.From(w.client.Context())
	in.Sender = in.Sender.Through(func(next http.RoundTripper) http.RoundTripper {
		return toChat{strings.TrimPrefix(server.URL, "http://"), next}
	})

	return m
}

func whatsappChannel(change map[string]any) map[string]any {
	config := map[string]any{
		"number": metaNumber, "business": "102290129340398", "token": metaToken, "secret": metaSecret,
		"template": "report", "language": "en", "values": []string{"title", "numbers"},
		"people": []map[string]any{
			{"phone": "+55 (11) 98765-4321", "name": "Bia", "how": "signed the contract"},
			{"phone": "+16505551234", "name": "Leo", "how": "asked by email"},
		},
	}
	for name, value := range change {
		config[name] = value
	}

	return map[string]any{"type": "whatsapp", "name": "Board", "config": config}
}

func (w *told) hears(ulid, secret, value string) *webtest.Response {
	w.t.Helper()
	body := `{"object":"whatsapp_business_account","entry":[{"id":"1","changes":[{"field":"messages","value":{"metadata":{"phone_number_id":"` + metaNumber + `"},` + value + `}}]}]}`
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))

	return w.client.WithHeader("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil))).
		PostBody("/api/whatsapp/v1/"+ulid, "application/json", []byte(body))
}

func wrote(from, user, text string, at time.Time) string {
	return fmt.Sprintf(`"messages":[{"from":%q,"from_user_id":%q,"id":"a","timestamp":"%d","type":"text","text":{"body":%q}}]`, from, user, at.Unix(), text)
}

func went(id, status string, code int) string {
	return fmt.Sprintf(`"statuses":[{"id":%q,"status":%q,"timestamp":"1","errors":[{"code":%d}]}]`, id, status, code)
}

func TestAReportGoesToWhoAgreedOnWhatsApp(t *testing.T) {
	w := tell(t, nil)
	service := w.meta()
	owner := w.client.WithToken(w.ana.Token)
	refused(t, w.client.WithToken(w.eva.Token).PostJSON(channels, whatsappChannel(nil)), http.StatusForbidden, "auth.forbidden")
	made := owner.PostJSON(channels, whatsappChannel(nil)).AssertStatus(http.StatusCreated).Body
	ulid := ulidOf(t, made)
	if all := made + owner.Get(channels).AssertOK().Body; strings.Contains(all, metaToken) || strings.Contains(all, metaSecret) || strings.Contains(all, "98765") {
		t.Error("a secret or a number is in the list that every member reads")
	}

	// Only who looks after the channels of the same organization sees the people.
	details := channels + "/" + ulid + "/whatsapp"
	refused(t, w.client.WithToken(w.eva.Token).Get(details), http.StatusForbidden, "auth.forbidden")
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	refused(t, w.client.WithToken(bia.Token).Get(details), http.StatusNotFound, "resource.not_found")
	refused(t, owner.Get(channels+"/"+w.channel+"/whatsapp"), http.StatusNotFound, "resource.not_found")
	shown := owner.Get(details).AssertOK().Body
	for _, want := range []string{`"heard":false`, `"phone":"+5511987654321"`, `"how":"signed the contract"`, `"by":"` + w.ana.User.ULID + `"`, `/api/whatsapp/v1/` + ulid} {
		contains(t, shown, want)
	}
	lacks(t, shown, metaToken)

	// Nobody could ask to stop yet, so a report does not leave, and a test goes to one person.
	report := w.subscription(map[string]any{"channels": []string{ulid}})
	w.client.Travel(time.Hour)
	w.run()
	if sent := service.take(); len(sent) != 0 {
		t.Fatalf("sent %v", sent)
	}
	contains(t, owner.PostJSON(channels+"/"+ulid+"/test", nil).AssertOK().Body, `"ok":true`)
	if sent := service.take(); len(sent) != 1 || !strings.Contains(sent[0], "+5511987654321") {
		t.Fatalf("the test sent %v", sent)
	}

	// Without the secret of the app nothing is heard.
	if got := w.hears(ulid, "another", went("wamid.1", "delivered", 0)).Status; got != http.StatusForbidden {
		t.Errorf("a false signature got %d", got)
	}
	contains(t, owner.Get(details).Body, `"heard":false`)
	w.hears(ulid, metaSecret, went("wamid.1", "delivered", 0)).AssertOK()
	contains(t, owner.Get(details).Body, `"heard":true`)

	w.client.Travel(24 * time.Hour)
	w.run()
	sent := service.take()
	if len(sent) != 2 || !strings.Contains(sent[0], `"text":"Sales"`) || !strings.Contains(sent[0], `"name":"report"`) {
		t.Fatalf("sent %v", sent)
	}
	w.shows(report, `"status":"accepted"`)
	w.client.Travel(time.Minute)
	w.run()
	if again := service.take(); len(again) != 0 {
		t.Errorf("sent again: %v", again)
	}
	contains(t, owner.Get(details).Body, `"sentToday":2`)

	// The service took it and did not deliver it.
	w.hears(ulid, metaSecret, went("wamid.3", "failed", 131026)).AssertOK()
	contains(t, owner.Get(channels).Body, "error 131026")
}

func TestWhoAsksToStopGetsNothingMore(t *testing.T) {
	w := tell(t, nil)
	service := w.meta()
	owner := w.client.WithToken(w.ana.Token)
	ulid := ulidOf(t, owner.PostJSON(channels, whatsappChannel(nil)).AssertStatus(http.StatusCreated).Body)
	details, now := channels+"/"+ulid+"/whatsapp", w.client.Now()
	w.hears(ulid, metaSecret, went("x", "sent", 0)).AssertOK()
	w.subscription(map[string]any{"channels": []string{ulid}})
	day := func() []string {
		t.Helper()
		w.client.Travel(24 * time.Hour)
		w.run()

		return service.take()
	}
	if sent := day(); len(sent) != 2 {
		t.Fatalf("sent %v", sent)
	}

	// In Brazil the service writes the same number without one of its digits.
	w.hears(ulid, metaSecret, wrote("551187654321", "BR.1", "Sair!", now)).AssertOK()
	if sent := day(); len(sent) != 1 || strings.Contains(sent[0], "5511") {
		t.Fatalf("sent %v", sent)
	}
	contains(t, owner.Get(details).Body, `"stopped":true`)
	// Another channel, or the number typed again, does not bring anybody back.
	second := ulidOf(t, owner.PostJSON(channels, whatsappChannel(map[string]any{
		"people": []map[string]any{{"phone": "+5511987654321", "how": "agreed again, they say"}},
	})).AssertStatus(http.StatusCreated).Body)
	contains(t, owner.PostJSON(channels+"/"+second+"/test", nil).AssertOK().Body, "asked to stop")
	// An old message that comes late changes nothing.
	w.hears(ulid, metaSecret, wrote("551187654321", "BR.1", "voltar", now.Add(-time.Hour))).AssertOK()
	// The second one hides the number: the service only tells the account.
	w.hears(ulid, metaSecret, wrote("", "BR.4", "STOP", now)).AssertOK()
	if sent := day(); len(sent) != 0 {
		t.Fatalf("sent %v", sent)
	}
	w.hears(ulid, metaSecret, wrote("551187654321", "BR.1", "voltar", now.Add(time.Hour))).AssertOK()
	if sent := day(); len(sent) != 1 || !strings.Contains(sent[0], "+5511987654321") {
		t.Fatalf("sent %v", sent)
	}

	// The service itself says that somebody stopped, and a channel in the trash still hears.
	service.say(http.StatusBadRequest, `{"error":{"code":131050,"message":"no"}}`)
	day()
	service.say(0, "")
	if sent := day(); len(sent) != 0 {
		t.Fatalf("sent %v", sent)
	}
	owner.Delete(channels + "/" + ulid).AssertStatus(http.StatusNoContent)
	w.hears(ulid, metaSecret, wrote("551187654321", "BR.1", "sair", now.Add(2*time.Hour))).AssertOK()
}

func TestAnOrganizationSendsSoManyMessagesInADay(t *testing.T) {
	w := tell(t, map[string]string{"MD_WHATSAPP_DAILY": "1"})
	service := w.meta()
	owner := w.client.WithToken(w.ana.Token)
	ulid := ulidOf(t, owner.PostJSON(channels, whatsappChannel(nil)).AssertStatus(http.StatusCreated).Body)
	w.hears(ulid, metaSecret, went("x", "sent", 0)).AssertOK()
	report := w.subscription(map[string]any{"channels": []string{ulid}})
	w.client.Travel(time.Hour)
	w.run()
	if sent := service.take(); len(sent) != 1 {
		t.Fatalf("sent %v", sent)
	}
	w.shows(report, `"status":"partial"`)
	contains(t, owner.Get(channels).Body, "in one day")
	w.client.Travel(24 * time.Hour)
	w.run()
	if sent := service.take(); len(sent) != 1 {
		t.Errorf("the next day sent %v", sent)
	}
}

func TestTheSettingsOfAWhatsAppChannel(t *testing.T) {
	w := tell(t, nil)
	w.meta()
	owner := w.client.WithToken(w.ana.Token)
	for field, change := range map[string]map[string]any{
		"number":   {"number": "+5511987654321"},
		"secret":   {"secret": "short"},
		"token":    {"token": "a b"},
		"template": {"template": "silent", "values": []string{}},
		"values":   {"values": []string{"title"}},
		"people":   {"people": []map[string]any{{"phone": "+5511987654321", "how": ""}}},
	} {
		answer := owner.PostJSON(channels, whatsappChannel(change))
		refused(t, answer, http.StatusUnprocessableEntity, "notification.channel_invalid")
		contains(t, answer.Body, `"field":"`+field+`"`)
	}
	refused(t, owner.PostJSON(channels, whatsappChannel(map[string]any{"values": []string{"title", "password"}})), http.StatusUnprocessableEntity, "notification.channel_invalid")

	ulid := ulidOf(t, owner.PostJSON(channels, whatsappChannel(nil)).AssertStatus(http.StatusCreated).Body)
	details := channels + "/" + ulid + "/whatsapp"
	first := data[struct {
		VerifyToken string
		People      []struct{ At time.Time }
	}](t, owner.Get(details))
	query := url.Values{"hub.mode": {"subscribe"}, "hub.challenge": {"1158201444"}, "hub.verify_token": {first.VerifyToken}}
	if got := w.client.Get("/api/whatsapp/v1/" + ulid + "?" + query.Encode()).AssertOK().Body; got != "1158201444" {
		t.Errorf("answered %q", got)
	}
	query.Set("hub.verify_token", "guess")
	if got := w.client.Get("/api/whatsapp/v1/" + ulid + "?" + query.Encode()).Status; got != http.StatusForbidden {
		t.Errorf("a guess got %d", got)
	}
	if got := w.client.Get("/api/whatsapp/v1/" + w.channel).Status; got != http.StatusNotFound {
		t.Errorf("a channel of another type got %d", got)
	}

	// What was agreed stays as it was written, and another number has to be heard again.
	w.hears(ulid, metaSecret, went("x", "sent", 0)).AssertOK()
	w.client.Travel(time.Hour)
	owner.PatchJSON(channels+"/"+ulid, map[string]any{"config": map[string]any{"people": []map[string]any{
		{"phone": "+5511987654321", "name": "Bia", "how": "signed the contract"}, {"phone": "+351912345678", "how": "a form"},
	}}}).AssertOK()
	second := data[struct {
		Heard  bool
		People []struct{ At time.Time }
	}](t, owner.Get(details))
	if !second.Heard || len(second.People) != 2 || !second.People[0].At.Equal(first.People[0].At) || !second.People[1].At.After(first.People[0].At) {
		t.Errorf("got %+v after %+v", second, first)
	}
	owner.PatchJSON(channels+"/"+ulid, map[string]any{"config": map[string]any{"number": "2065403522429"}}).AssertOK()
	contains(t, owner.Get(details).Body, `"heard":false`)

	asked := map[string]any{"channel": ulid}
	contains(t, owner.PostJSON(channels+"/whatsapp/templates", asked).AssertOK().Body, `"problem":"no_way_out"`)
	refused(t, w.client.WithToken(w.eva.Token).PostJSON(channels+"/whatsapp/templates", asked), http.StatusForbidden, "auth.forbidden")
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	refused(t, w.client.WithToken(bia.Token).PostJSON(channels+"/whatsapp/templates", asked), http.StatusNotFound, "resource.not_found")
}
