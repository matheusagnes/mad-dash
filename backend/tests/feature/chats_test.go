package feature_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"app/models"
	"app/services"
	"app/tests"
)

const telegramToken = "123456789:AAHthis-is-a-token_of-this-test-00"

// chatService is the service of a chat on this machine, in the place of the real one.
type chatService struct {
	lock     sync.Mutex
	requests []chatRequest
	answer   func(path string) (status int, body string)
}

type chatRequest struct {
	host, path, authorization string
	fields                    map[string]string
	files                     []string
}

type toChat struct {
	server string
	next   http.RoundTripper
}

func (t toChat) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() == "127.0.0.1" {
		return t.next.RoundTrip(r)
	}
	to := r.Clone(r.Context())
	to.Header.Set("X-Host", r.URL.Host)
	to.URL.Scheme, to.URL.Host = "http", t.server

	return t.next.RoundTrip(to)
}

func (w *told) chat(answer string) *chatService {
	w.t.Helper()
	c := &chatService{answer: func(string) (int, string) { return http.StatusOK, answer }}
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		one := chatRequest{host: r.Header.Get("X-Host"), path: r.URL.Path, authorization: r.Header.Get("Authorization"), fields: map[string]string{}}
		if err := r.ParseMultipartForm(8 << 20); err == nil {
			for name, values := range r.MultipartForm.Value {
				one.fields[name] = values[0]
			}
			for _, files := range r.MultipartForm.File {
				one.files = append(one.files, files[0].Filename)
			}
		}
		c.lock.Lock()
		defer c.lock.Unlock()
		c.requests = append(c.requests, one)
		status, body := c.answer(r.URL.Path)
		out.WriteHeader(status)
		_, _ = out.Write([]byte(body))
	}))
	w.t.Cleanup(server.Close)
	in := services.From(w.client.Context())
	in.Sender = in.Sender.Through(func(next http.RoundTripper) http.RoundTripper {
		return toChat{strings.TrimPrefix(server.URL, "http://"), next}
	})

	return c
}

func TestAReportGoesToATelegramChat(t *testing.T) {
	w := tell(t, nil)
	service := w.chat(`{"ok":true}`)
	owner := w.client.WithToken(w.ana.Token)
	sent := map[string]any{"type": "telegram", "name": "Board", "config": map[string]any{"token": telegramToken, "chat": "-1001234567890"}}
	refused(t, w.client.WithToken(w.eva.Token).PostJSON(channels, sent), http.StatusForbidden, "auth.forbidden")
	made := owner.PostJSON(channels, sent).AssertStatus(http.StatusCreated).Body
	contains(t, made, `"summary":"-1001234567890"`)
	if all := made + owner.Get(channels).AssertOK().Body; strings.Contains(all, "AAHthis") {
		t.Error("the token is shown")
	}
	ulid := ulidOf(t, made)
	contains(t, owner.PostJSON(channels+"/"+ulid+"/test", nil).AssertOK().Body, `"ok":true`)
	bia := tests.Join(t, w.client, "bia@example.com", models.Owner, nil)
	refused(t, w.client.WithToken(bia.Token).PostJSON(channels+"/"+ulid+"/test", nil), http.StatusNotFound, "resource.not_found")

	service.requests = nil
	url := w.subscription(map[string]any{"summary": "Now {{Revenue · north}} <b>", "channels": []string{ulid}, "attachments": []string{"csv"}})
	w.client.Travel(time.Hour)
	w.run()
	if len(service.requests) < 2 {
		t.Fatalf("Telegram was asked for %+v", service.requests)
	}
	text, files := service.requests[0], []string{}
	for _, one := range service.requests {
		if one.host != "api.telegram.org" || one.fields["chat_id"] != "-1001234567890" {
			t.Errorf("%s of %s for %q", one.path, one.host, one.fields["chat_id"])
		}
		files = append(files, one.files...)
	}
	if !strings.HasSuffix(text.path, "/sendMessage") || !strings.Contains(text.fields["text"], "Now ") || !strings.Contains(text.fields["text"], "&lt;b&gt;") {
		t.Errorf("sent %s with %s", text.path, text.fields["text"])
	}
	if !strings.Contains(strings.Join(files, " "), ".csv") {
		t.Errorf("the files were %v", files)
	}
	w.shows(url, `"status":"accepted"`)

	// The text arrived, so the message is not sent again when a file does not.
	service.requests = nil
	service.answer = func(path string) (int, string) {
		if strings.HasSuffix(path, "/sendMessage") {
			return http.StatusOK, `{"ok":true}`
		}

		return http.StatusBadRequest, `{"ok":false,"description":"Bad Request: file is too big"}`
	}
	w.client.Travel(24 * time.Hour)
	w.run()
	w.run()
	texts := 0
	for _, one := range service.requests {
		if strings.HasSuffix(one.path, "/sendMessage") {
			texts++
		}
	}
	if texts != 1 {
		t.Errorf("the text left %d times", texts)
	}
	w.shows(url, `"status":"partial"`)
	contains(t, owner.Get(channels).AssertOK().Body, "file is too big")
}

func TestAnAlertGoesToADiscordChannel(t *testing.T) {
	w := tell(t, nil)
	service := w.chat(`{}`)
	const address = "https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz_0123456789-ABCDEFGH"
	owner := w.client.WithToken(w.ana.Token)
	made := owner.PostJSON(channels, map[string]any{"type": "discord", "name": "Board", "config": map[string]any{"url": address}}).AssertStatus(http.StatusCreated).Body
	contains(t, made, `"summary":"discord.com"`)
	if strings.Contains(made, "abcdefgh") {
		t.Error("the address is shown")
	}
	w.client.WithToken(w.eva.Token).PostJSON(widgets+"/"+w.widget+"/alerts", map[string]any{
		"metricPath": "value", "operator": "gt", "threshold": 1, "aggregation": "sum", "channels": []string{ulidOf(t, made)},
	}).AssertStatus(http.StatusCreated)
	w.client.Travel(time.Hour)
	w.run()
	if len(service.requests) == 0 || service.requests[0].host != "discord.com" {
		t.Fatalf("Discord was asked for %+v", service.requests)
	}
	contains(t, service.requests[0].fields["payload_json"], `"allowed_mentions":{"parse":[]}`)
}
