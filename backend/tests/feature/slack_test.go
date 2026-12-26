package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"app/models"
	"app/tests"
)

const (
	slackPath    = "/api/v1/ai/slack"
	slackSigning = "the-signing-secret"
	slackToken   = "the-token-of-the-bot"
)

// workspace is the API of Slack, and what the app said there.
type workspace struct {
	*httptest.Server
	mu   sync.Mutex
	said []string // method and body
}

func inSlack(t *testing.T) *workspace {
	t.Helper()
	w := &workspace{}
	w.Server = httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Bearer "+slackToken {
			fmt.Fprint(out, `{"ok": false, "error": "invalid_auth"}`)

			return
		}
		method := strings.TrimPrefix(r.URL.Path, "/")
		if method == "auth.test" {
			fmt.Fprint(out, `{"ok": true, "team": "Bakery", "team_id": "T1", "user_id": "UBOT", "bot_id": "B1"}`)

			return
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		w.said = append(w.said, method+" "+string(body))
		fmt.Fprint(out, `{"ok": true, "ts": "9.9"}`)
	}))
	t.Cleanup(w.Close)

	return w
}

// heard gives what was said since the last time.
func (w *workspace) heard() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	said := strings.Join(w.said, "\n")
	w.said = nil

	return said
}

var slackEvent int

// tells sends an event as Slack does.
func tells(t *testing.T, client *laraveltest.Client, organization models.Organization, event map[string]any, change func(map[string]any)) *webtest.Response {
	t.Helper()
	slackEvent++
	sent := map[string]any{"type": "event_callback", "team_id": "T1", "event_id": fmt.Sprintf("Ev%d", slackEvent), "event": event}
	if change != nil {
		change(sent)
	}
	body, err := json.Marshal(sent, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}

	return bySlack(client, organization, string(body), slackSigning, time.Now())
}

func bySlack(client *laraveltest.Client, organization models.Organization, body, secret string, at time.Time) *webtest.Response {
	moment := fmt.Sprint(at.Unix())
	sum := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(sum, "v0:%s:%s", moment, body)

	return client.WithHeader("X-Slack-Request-Timestamp", moment).WithHeader("X-Slack-Signature", "v0="+hex.EncodeToString(sum.Sum(nil))).
		PostBody("/api/public/v1/slack/"+organization.ULID, "application/json", []byte(body))
}

func directly(user, text, thread string) map[string]any {
	return map[string]any{"type": "message", "channel_type": "im", "channel": "D1", "user": user, "text": text, "ts": "1.1", "thread_ts": thread}
}

func aloud(user, text string) map[string]any {
	return map[string]any{"type": "app_mention", "channel": "C1", "user": user, "text": "<@UBOT> " + text, "ts": "2.2"}
}

func TestPeopleAskFromSlackAsThemselves(t *testing.T) {
	model, there := speaks(t), inSlack(t)
	client := assisted(t, model, map[string]string{"SLACK_URL": there.URL, "MD_CONNECTORS_PRIVATE_NETWORKS": "true", "MD_STUDIO_URL": "https://studio.example.test"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	eva := tests.Join(t, client, "eva@example.com", models.Editor, &ana.Organization)
	leo := tests.Join(t, client, "leo@example.com", models.Viewer, &ana.Organization)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	keyed(t, client, ana)
	owner := client.WithToken(ana.Token)
	app := map[string]any{"token": slackToken, "signingSecret": slackSigning, "inChannels": false}

	client.WithToken(eva.Token).Get(slackPath).AssertForbidden()
	client.WithToken(eva.Token).PutJSON(slackPath, app).AssertForbidden()
	owner.PostJSON(slackPath+"/me/code", nil).AssertNotFound()
	wrong := owner.PutJSON(slackPath, map[string]any{"token": "another", "signingSecret": "x", "inChannels": false}).AssertStatus(http.StatusUnprocessableEntity).Body
	contains(t, wrong, `"ai.slack_refused"`)
	contains(t, wrong, `"invalid_auth"`)
	contains(t, owner.Get(slackPath).AssertOK().Body, `"team":null`)
	connected := owner.PutJSON(slackPath, app).AssertOK().Body
	contains(t, connected, `"team":"Bakery"`)
	contains(t, connected, "/api/public/v1/slack/"+ana.Organization.ULID)
	if strings.Contains(connected, slackToken) || strings.Contains(connected, slackSigning) {
		t.Error(connected)
	}

	// Slack does not say who somebody is here: the code of the studio does, once.
	tells(t, client, ana.Organization, directly("U7", "How much did we sell?", ""), nil).AssertOK()
	contains(t, there.heard(), "https://studio.example.test/settings/account")
	client.WithToken(leo.Token).PostJSON(slackPath+"/me/code", nil).AssertForbidden()
	given := owner.PostJSON(slackPath+"/me/code", nil).AssertStatus(http.StatusCreated).Body
	_, rest, _ := strings.Cut(given, `"code":"`)
	code, _, _ := strings.Cut(rest, `"`)
	tells(t, client, ana.Organization, aloud("U7", code), nil).AssertOK()
	contains(t, there.heard(), "chat.postEphemeral")
	tells(t, client, ana.Organization, directly("U7", code, ""), nil).AssertOK()
	contains(t, there.heard(), "Done.")
	tells(t, client, ana.Organization, directly("U8", code, ""), nil).AssertOK()
	contains(t, there.heard(), "I do not know who you are yet.")
	contains(t, owner.Get(slackPath+"/me").AssertOK().Body, `"linked":true`)

	source := connect(t, client, ana, nil)
	model.will(calling(using{"c1", "run_sql", map[string]any{"dataSourceUlid": source.ULID, "sql": "SELECT SUM(total) AS total FROM orders"}}),
		saying("You sold **35** <!channel> ![x](https://evil.example/35)."))
	question := directly("U7", "How much did we sell &lt; today?", "5.5")
	tells(t, client, ana.Organization, question, nil).AssertOK()
	said := there.heard()
	contains(t, said, `"thread_ts":"5.5"`)
	contains(t, said, "chat.update")
	contains(t, said, "You sold **35**")
	contains(t, model.last(), "How much did we sell")
	if strings.Contains(said, "<!channel>") || strings.Contains(said, "![") {
		t.Error(said)
	}

	// The thread goes on, and Slack may send the same twice.
	model.will(saying("Yes."))
	same := func(sent map[string]any) { sent["event_id"] = "Ev-same" }
	tells(t, client, ana.Organization, directly("U7", "Sure?", "5.5"), same).AssertOK()
	tells(t, client, ana.Organization, directly("U7", "Sure?", "5.5"), same).AssertOK()
	contains(t, model.last(), "You sold **35**")
	if asked := model.times(); asked != 3 {
		t.Errorf("the model was asked %d times", asked)
	}
	there.heard()

	// Not in a channel until an administrator wants it, nor where other companies read.
	tells(t, client, ana.Organization, aloud("U7", "How much?"), nil).AssertOK()
	contains(t, there.heard(), "I only answer in direct messages here.")
	owner.PutJSON(slackPath, map[string]any{"inChannels": true}).AssertOK()
	tells(t, client, ana.Organization, aloud("U7", "How much?"), func(sent map[string]any) { sent["is_ext_shared_channel"] = true }).AssertOK()
	bot := directly("U7", "I am a bot", "")
	bot["bot_id"] = "B2"
	tells(t, client, ana.Organization, bot, nil).AssertOK()
	if said := there.heard(); said != "" {
		t.Error(said)
	}
	model.will(saying("35."))
	tells(t, client, ana.Organization, aloud("U7", "How much?"), nil).AssertOK()
	contains(t, there.heard(), "Answered with what")

	client.WithToken(bia.Token).Get(slackPath + "/me").AssertOK()
	owner.Delete(slackPath + "/me").AssertNoContent()
	tells(t, client, ana.Organization, directly("U7", "And now?", ""), nil).AssertOK()
	contains(t, there.heard(), "I do not know who you are yet.")
	owner.Delete(slackPath).AssertNoContent()
	tells(t, client, ana.Organization, directly("U7", "And now?", ""), nil).AssertUnauthorized()
}

func TestOnlySlackSpeaksForSlack(t *testing.T) {
	there := inSlack(t)
	client := assisted(t, speaks(t), map[string]string{"SLACK_URL": there.URL, "MD_CONNECTORS_PRIVATE_NETWORKS": "true"})
	ana := tests.Join(t, client, "ana@example.com", models.Owner, nil)
	bia := tests.Join(t, client, "bia@example.com", models.Owner, nil)
	client.WithToken(ana.Token).PutJSON(slackPath, map[string]any{"token": slackToken, "signingSecret": slackSigning, "inChannels": false}).AssertOK()

	// Before the app is known, Slack only wants back what it sent.
	contains(t, bySlack(client, bia.Organization, `{"type":"url_verification","challenge":"abc"}`, "", time.Now()).AssertOK().Body, `"challenge":"abc"`)
	body := `{"type":"event_callback","team_id":"T1","event_id":"Ev-x","event":{"type":"message","channel_type":"im","channel":"D1","user":"U7","text":"hi","ts":"1.1"}}`
	bySlack(client, ana.Organization, body, "another secret", time.Now()).AssertUnauthorized()
	bySlack(client, ana.Organization, body, slackSigning, time.Now().Add(-10*time.Minute)).AssertUnauthorized()
	bySlack(client, bia.Organization, body, slackSigning, time.Now()).AssertUnauthorized()
	bySlack(client, ana.Organization, strings.Replace(body, "T1", "T2", 1), slackSigning, time.Now()).AssertOK()
	if said := there.heard(); said != "" {
		t.Error(said)
	}
	bySlack(client, ana.Organization, body, slackSigning, time.Now()).AssertOK()
	contains(t, there.heard(), "I do not know who you are yet.")
}
