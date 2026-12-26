package notify_test

import (
	"encoding/json/v2"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"app/engine/network"
	"app/engine/sheet"
	"app/notify"
	"app/tests"
)

// asked is one request to a service, as it came.
type asked struct {
	path   string
	header http.Header
	fields map[string]string
	files  map[string]string // the names
	body   string
}

// service is a chat on this machine, in the place of the real one.
type service struct {
	lock     sync.Mutex
	requests []asked
	answer   func(asked, int) (status int, body string)
}

func pretend(t *testing.T, answer func(one asked, count int) (int, string)) (*notify.Sender, *service) {
	t.Helper()
	s := &service{answer: answer}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		one := asked{path: r.URL.Path, header: r.Header, fields: map[string]string{}, files: map[string]string{}}
		if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind == "multipart/form-data" {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
			}
			for name, values := range r.MultipartForm.Value {
				one.fields[name] = values[0]
			}
			for name, files := range r.MultipartForm.File {
				one.files[name] = files[0].Filename
			}
		} else {
			body, _ := io.ReadAll(r.Body)
			one.body = string(body)
		}
		s.lock.Lock()
		s.requests = append(s.requests, one)
		status, body := s.answer(one, len(s.requests))
		s.lock.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	sender := notify.NewSender(&network.Guard{}, settings).Through(func(next http.RoundTripper) http.RoundTripper { return towards{server.URL, next} })

	return sender, s
}

type towards struct {
	server string
	next   http.RoundTripper
}

func (t towards) RoundTrip(r *http.Request) (*http.Response, error) {
	to := r.Clone(r.Context())
	to.URL.Scheme, to.URL.Host = "http", strings.TrimPrefix(t.server, "http://")
	to.Header.Set("X-Host", r.URL.Scheme+"://"+r.URL.Host)

	return t.next.RoundTrip(to)
}

const telegramToken = "123456789:AAHthis-is-a-token_of-this-test-00"

func telegram() notify.Channel {
	return notify.Channel{ULID: "01c", Name: "Ops", Type: notify.Telegram, Enabled: true, Config: notify.Config{Token: telegramToken, Chat: "-1001234567890"}}
}

// withFiles is an alert that also has a chart and a file.
func withFiles(t *testing.T) notify.Message {
	t.Helper()
	m := alert(t)
	m.Summary = "Now <img src=x onerror=alert(1)> & <b>more</b>"
	m.Tables[0].Chart = &notify.Picture{PNG: []byte("png")}
	m.Files = []sheet.File{{Name: "sales.csv", Type: "text/csv", Content: []byte("a")}, {Name: "sales.xlsx", Type: "application/x", Content: []byte("b")}}

	return m
}

func TestTelegramGetsTheTextThePicturesAndTheFiles(t *testing.T) {
	sender, server := pretend(t, func(asked, int) (int, string) { return 200, `{"ok":true}` })
	ctx := tests.New(t, nil).Context()
	if result := sender.Send(ctx, telegram(), withFiles(t)); !result.OK || result.Error != nil {
		t.Fatalf("got %+v", result)
	}
	var paths []string
	for _, one := range server.requests {
		paths = append(paths, strings.TrimPrefix(one.path, "/bot"+telegramToken+"/"))
		if one.fields["chat_id"] != "-1001234567890" || one.header.Get("X-Host") != "https://api.telegram.org" {
			t.Errorf("%s went to %q at %s", one.path, one.fields["chat_id"], one.header.Get("X-Host"))
		}
	}
	if got := strings.Join(paths, " "); got != "sendMessage sendPhoto sendMediaGroup" {
		t.Fatalf("asked for %s", got)
	}
	text := server.requests[0].fields["text"]
	for _, want := range []string{"<b>🚨 Sales &lt;!channel&gt; &amp; co</b>", `<a href="https://bi.example.com/widgets/01w">`, "&lt;img src=x onerror=alert(1)&gt; &amp; &lt;b&gt;more", "31.5"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
	if strings.Contains(text, "<img") {
		t.Errorf("somebody else's HTML: %s", text)
	}
	if files := server.requests[2].files; files["file0"] != "sales.csv" || files["file1"] != "sales.xlsx" {
		t.Errorf("sent %v", files)
	}
}

func TestAMessageThatArrivedIsNotSentAgainForItsFiles(t *testing.T) {
	sender, server := pretend(t, func(one asked, _ int) (int, string) {
		if strings.HasSuffix(one.path, "sendPhoto") {
			return 502, "<html>"
		}

		return 200, `{"ok":true}`
	})
	result := sender.Send(tests.New(t, nil).Context(), telegram(), withFiles(t))
	if !result.OK || result.Error == nil || !strings.Contains(*result.Error, "HTTP 502") || strings.Contains(*result.Error, "html") {
		t.Fatalf("got %+v", result)
	}
	texts := 0
	for _, one := range server.requests {
		if strings.HasSuffix(one.path, "sendMessage") {
			texts++
		}
	}
	if texts != 1 {
		t.Errorf("the text left %d times", texts)
	}
}

func TestWhatTelegramSaysIsWrong(t *testing.T) {
	ctx := tests.New(t, nil).Context()
	for name, test := range map[string]struct {
		status   int
		body     string
		want     string
		attempts int
	}{
		"no chat":  {400, `{"ok":false,"description":"Bad Request: chat not found"}`, "HTTP 400: Bad Request: chat not found", 1},
		"markup":   {403, `{"ok":false,"description":"<a href=https://x>click</a>"}`, "HTTP 403", 1},
		"too soon": {429, `{"ok":false,"description":"Too Many Requests","parameters":{"retry_after":3600}}`, "HTTP 429: Too Many Requests", 1},
		"broken":   {500, `oops`, "HTTP 500", settings.Attempts},
		"not ok":   {200, `{"ok":false}`, "HTTP 200", 1},
	} {
		sender, server := pretend(t, func(asked, int) (int, string) { return test.status, test.body })
		result := sender.Send(ctx, telegram(), alert(t))
		if result.OK || *result.Error != test.want || result.Attempts != test.attempts || len(server.requests) != test.attempts {
			t.Errorf("%s: got %+v %q", name, result, *result.Error)
		}
		if strings.Contains(*result.Error, telegramToken) {
			t.Errorf("%s says the token", name)
		}
	}
}

func TestTheChatOfATelegramChannel(t *testing.T) {
	ctx := tests.New(t, nil).Context()
	configure := func(token, chat *string, stored notify.Config) (notify.Config, error) {
		config, _, err := notify.Configure(ctx, &network.Guard{}, settings, notify.Telegram, notify.Changes{Token: token, Chat: chat}, stored)

		return config, err
	}
	for _, chat := range []string{"-1001234567890", "42", "@sales_team"} {
		if config, err := configure(new(" "+telegramToken+" "), &chat, notify.Config{}); err != nil || config.Chat != chat || config.Token != telegramToken {
			t.Errorf("%s: %+v %v", chat, config, err)
		}
	}
	for _, wrong := range [][2]string{{"", "42"}, {telegramToken + "/../getMe", "42"}, {telegramToken, ""}, {telegramToken, "sales team"}, {telegramToken, "@a"}, {telegramToken, "42&text=x"}} {
		if _, err := configure(&wrong[0], &wrong[1], notify.Config{}); err == nil {
			t.Errorf("%q is taken", wrong)
		}
	}
	// What is left empty stays.
	stored := notify.Config{Token: telegramToken, Chat: "42"}
	if config, err := configure(new(""), new("43"), stored); err != nil || config.Token != telegramToken || config.Chat != "43" {
		t.Errorf("got %+v %v", config, err)
	}
}

func TestALongMessageIsCutByItsLines(t *testing.T) {
	sender, server := pretend(t, func(asked, int) (int, string) { return 200, `{"ok":true}` })
	m := alert(t)
	m.Filters = []string{strings.Repeat("<", 4000)}
	m.Summary = strings.Repeat("&", 1500)
	if result := sender.Send(tests.New(t, nil).Context(), telegram(), m); !result.OK {
		t.Fatalf("got %+v", result)
	}
	text := server.requests[0].fields["text"]
	if len([]rune(text)) > 4096 || strings.Count(text, "<b>") != strings.Count(text, "</b>") || strings.HasSuffix(text, "&am") {
		t.Errorf("%d letters: %s", len([]rune(text)), text)
	}
}

const discordWebhook = "https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwxyz_0123456789-ABCDEFGH"

func discord() notify.Channel {
	return notify.Channel{ULID: "01d", Name: "Ops", Type: notify.Discord, Enabled: true, Config: notify.Config{URL: discordWebhook}}
}

func TestDiscordGetsTheTextThePicturesAndTheFiles(t *testing.T) {
	sender, server := pretend(t, func(asked, int) (int, string) { return 200, `{"id":"1"}` })
	m := withFiles(t)
	m.Summary = "@everyone **now** [go](https://evil.example)"
	if result := sender.Send(tests.New(t, nil).Context(), discord(), m); !result.OK || result.Error != nil {
		t.Fatalf("got %+v", result)
	}
	if len(server.requests) != 3 {
		t.Fatalf("asked %d times", len(server.requests))
	}
	var message struct {
		Embeds []struct {
			Description string `json:"description"`
		} `json:"embeds"`
		Mentions struct {
			Parse []string `json:"parse"`
		} `json:"allowed_mentions"`
	}
	if err := json.Unmarshal([]byte(server.requests[0].fields["payload_json"]), &message); err != nil || len(message.Embeds) != 1 || message.Mentions.Parse == nil || len(message.Mentions.Parse) != 0 {
		t.Fatalf("sent %s", server.requests[0].fields["payload_json"])
	}
	text := message.Embeds[0].Description
	for _, want := range []string{"](https://bi.example.com/widgets/01w)", `\@everyone \*\*now\*\* \[go\]\(https\://evil.example\)`, "31.5"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
	if server.requests[1].files["files[0]"] == "" || server.requests[2].files["files[0]"] != "sales.csv" || server.requests[2].files["files[1]"] != "sales.xlsx" {
		t.Errorf("sent %v and %v", server.requests[1].files, server.requests[2].files)
	}
}

func TestWhatDiscordSaysIsWrong(t *testing.T) {
	ctx := tests.New(t, nil).Context()
	sender, _ := pretend(t, func(asked, int) (int, string) { return 404, `{"message":"Unknown Webhook","code":10015}` })
	if result := sender.Send(ctx, discord(), alert(t)); result.OK || *result.Error != "HTTP 404: Unknown Webhook" || result.Attempts != 1 {
		t.Errorf("got %+v", result)
	}
	sender, _ = pretend(t, func(_ asked, count int) (int, string) {
		if count == 1 {
			return 429, `{"message":"You are being rate limited.","retry_after":0.01}`
		}

		return 200, "{}"
	})
	if result := sender.Send(ctx, discord(), alert(t)); !result.OK || result.Attempts != 2 {
		t.Errorf("got %+v", result)
	}
}

func TestTheAddressOfADiscordChannel(t *testing.T) {
	ctx := tests.New(t, nil).Context()
	configure := func(address string, stored notify.Config) error {
		_, _, err := notify.Configure(ctx, &network.Guard{}, settings, notify.Discord, notify.Changes{URL: &address}, stored)

		return err
	}
	if err := configure(discordWebhook, notify.Config{}); err != nil {
		t.Error(err)
	}
	if err := configure("", notify.Config{URL: discordWebhook}); err != nil {
		t.Error(err)
	}
	for _, wrong := range []string{"", "http" + discordWebhook[5:], "https://discord.com.evil.example" + discordWebhook[19:], discordWebhook + "/../x", discordWebhook + "?a=b", "https://x@discord.com" + discordWebhook[19:]} {
		if err := configure(wrong, notify.Config{}); err == nil {
			t.Errorf("%q is taken", wrong)
		}
	}
}

const slackBot = "xoxb-this-is-a-token-of-this-test-0000"

func slackApp() notify.Channel {
	return notify.Channel{ULID: "01s", Name: "Ops", Type: notify.SlackApp, Enabled: true, Config: notify.Config{Token: slackBot, Chat: "#sales"}}
}

// slackAnswers answers as Slack does to a message with files.
func slackAnswers(one asked, count int) (int, string) {
	switch one.path {
	case "/api/chat.postMessage":
		return 200, `{"ok":true,"channel":"C0123456789","ts":"1700000000.0001"}`
	case "/api/files.getUploadURLExternal":
		return 200, `{"ok":true,"upload_url":"https://files.slack.com/upload/v1/` + strconv.Itoa(count) + `","file_id":"F` + strconv.Itoa(count) + `"}`
	}

	return 200, `{"ok":true}`
}

func TestTheAppOfSlackUploadsThePictures(t *testing.T) {
	sender, server := pretend(t, slackAnswers)
	m := withFiles(t)
	m.Tables[0].Chart.URL = "https://bi.example.com/api/public/v1/pictures/x"
	if result := sender.Send(tests.New(t, nil).Context(), slackApp(), m); !result.OK || result.Error != nil {
		t.Fatalf("got %+v", result)
	}
	var paths []string
	for _, one := range server.requests {
		paths = append(paths, one.path)
		isUpload := strings.HasPrefix(one.path, "/upload/")
		if got := one.header.Get("Authorization"); isUpload != (got == "") || !isUpload && got != "Bearer "+slackBot {
			t.Errorf("%s was asked with %q", one.path, got)
		}
		if strings.Contains(one.body, "/pictures/") {
			t.Errorf("%s has the address of a picture: %s", one.path, one.body)
		}
	}
	const address, done = "/api/files.getUploadURLExternal", "/api/files.completeUploadExternal"
	want := []string{"/api/chat.postMessage", address, "/upload/v1/2", done, address, "/upload/v1/5", address, "/upload/v1/7", done}
	if !slices.Equal(paths, want) {
		t.Fatalf("asked for %v", paths)
	}
	for at, wanted := range map[int][]string{
		0: {`"channel":"#sales"`, `"unfurl_links":false`, "&lt;img src=x", "&lt;!channel&gt;"},
		2: {"png"},
		3: {`"id":"F2"`, `"channel_id":"C0123456789"`},
		8: {`"title":"sales.csv"`, `"thread_ts":"1700000000.0001"`},
	} {
		for _, text := range wanted {
			if !strings.Contains(server.requests[at].body, text) {
				t.Errorf("no %q in %s", text, server.requests[at].body)
			}
		}
	}
	if strings.Contains(server.requests[3].body, "thread_ts") {
		t.Error("the charts are hidden under the message")
	}
}

func TestWhatSlackSaysIsWrong(t *testing.T) {
	ctx := tests.New(t, nil).Context()
	sender, _ := pretend(t, func(asked, int) (int, string) { return 200, `{"ok":false,"error":"not_in_channel"}` })
	if result := sender.Send(ctx, slackApp(), alert(t)); result.OK || *result.Error != "Slack: not_in_channel" || result.Attempts != 1 {
		t.Errorf("got %+v", result)
	}
	sender, _ = pretend(t, func(asked, int) (int, string) { return 200, `{"ok":false,"error":"internal_error"}` })
	if result := sender.Send(ctx, slackApp(), alert(t)); result.OK || result.Attempts != settings.Attempts {
		t.Errorf("got %+v", result)
	}
	// Somebody in the middle may not choose where a file goes.
	sender, server := pretend(t, func(one asked, count int) (int, string) {
		if one.path == "/api/files.getUploadURLExternal" {
			return 200, `{"ok":true,"upload_url":"https://files.slack.com.evil.example/x","file_id":"F1"}`
		}

		return slackAnswers(one, count)
	})
	if result := sender.Send(ctx, slackApp(), withFiles(t)); !result.OK || result.Error == nil {
		t.Errorf("got %+v", result)
	}
	for _, one := range server.requests {
		if strings.Contains(one.header.Get("X-Host"), "evil") {
			t.Error("a file left to another place")
		}
	}
}

func TestTheChatOfTheAppOfSlack(t *testing.T) {
	ctx := tests.New(t, nil).Context()
	for _, one := range []struct {
		token, chat string
		isRight     bool
	}{
		{slackBot, "C0123456789", true}, {slackBot, "#vendas-são-paulo", true},
		{"xoxp-this-is-a-token-of-a-person-0000", "C0123456789", false}, {slackBot, "sales", false}, {slackBot, "#a b", false}, {slackBot + "\r\nX: y", "#sales", false},
	} {
		_, _, err := notify.Configure(ctx, &network.Guard{}, settings, notify.SlackApp, notify.Changes{Token: &one.token, Chat: &one.chat}, notify.Config{})
		if (err == nil) != one.isRight {
			t.Errorf("%q in %q: %v", one.token, one.chat, err)
		}
	}
}
