package notify

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"
)

const (
	slackAPI = "https://slack.com/api/"
	// slackFiles is the only host that takes a file. Its address comes in an answer.
	slackFiles = "files.slack.com"
)

var (
	slackToken = regexp.MustCompile(`^xoxb-[A-Za-z0-9-]{20,250}$`)
	// The id of a channel, of a private one, of a conversation or of a person, or the name of a channel.
	slackChat = regexp.MustCompile(`^([CGDU][A-Z0-9]{7,20}|#[^\s#@&<>,]{1,80})$`)

	slackLater = []string{"ratelimited", "rate_limited", "internal_error", "fatal_error", "service_unavailable", "request_timeout"}
)

type slackPost struct {
	slackMessage
	Channel string `json:"channel"`
	Unfurl  bool   `json:"unfurl_links"`
}

type slackFile struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// slackApp sends the text, then the charts beside it and the files under it. The app uploads them,
// so no picture is at an address of this server.
func (s *Sender) slackApp(ctx context.Context, channel Channel, w writer, m Message) func() *failure {
	withoutAddresses := m
	withoutAddresses.Tables = slices.Clone(m.Tables)
	for i := range withoutAddresses.Tables {
		withoutAddresses.Tables[i].Chart = nil
	}
	var posted struct {
		Channel string `json:"channel"` // by its id, which is what the files need
		At      string `json:"ts"`
	}
	steps := []func() *failure{func() *failure {
		body, err := json.Marshal(slackPost{w.slack(withoutAddresses), channel.Config.Chat, false}, anyText)
		if err != nil {
			return &failure{text: "The message could not be written."}
		}

		return s.askSlack(ctx, channel, "chat.postMessage", "application/json; charset=utf-8", body, &posted)
	}}
	for _, group := range m.pictures(10) {
		steps = append(steps, func() *failure { return s.uploadToSlack(ctx, channel, group, posted.Channel, "") })
	}
	for _, group := range m.documents(10) {
		steps = append(steps, func() *failure { return s.uploadToSlack(ctx, channel, group, posted.Channel, posted.At) })
	}

	return inSteps(steps)
}

// uploadToSlack puts some files in a conversation, or under a message of it.
func (s *Sender) uploadToSlack(ctx context.Context, channel Channel, files []upload, conversation, thread string) *failure {
	sent := make([]slackFile, len(files))
	for i, file := range files {
		var place struct {
			URL string `json:"upload_url"`
			ID  string `json:"file_id"`
		}
		about := url.Values{"filename": {file.name}, "length": {strconv.Itoa(len(file.content))}}
		if failed := s.askSlack(ctx, channel, "files.getUploadURLExternal", "application/x-www-form-urlencoded", []byte(about.Encode()), &place); failed != nil {
			return failed
		}
		if to, err := url.Parse(place.URL); err != nil || to.Scheme != "https" || to.Host != slackFiles {
			return &failure{text: "Slack gave no address for the file."}
		}
		status, header, _, failed := s.ask(ctx, place.URL, nil, "application/octet-stream", file.content)
		if failed != nil {
			return failed
		}
		if status != http.StatusOK {
			return refusal(status, "", pause(header))
		}
		sent[i] = slackFile{place.ID, file.name}
	}
	body, err := json.Marshal(struct {
		Files   []slackFile `json:"files"`
		Channel string      `json:"channel_id"`
		Thread  string      `json:"thread_ts,omitzero"`
	}{sent, conversation, thread})
	if err != nil {
		return &failure{text: "The message could not be written."}
	}

	return s.askSlack(ctx, channel, "files.completeUploadExternal", "application/json; charset=utf-8", body, nil)
}

// askSlack calls one method. Slack answers 200 to nearly everything, and says in a word what is wrong.
func (s *Sender) askSlack(ctx context.Context, channel Channel, method, kind string, body []byte, into any) *failure {
	if !slackToken.MatchString(channel.Config.Token) {
		return &failure{text: "This channel has no token."}
	}
	header := http.Header{"Authorization": {"Bearer " + channel.Config.Token}}
	status, answered, answer, failed := s.ask(ctx, slackAPI+method, header, kind, body)
	if failed != nil {
		return failed
	}
	var said struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(answer, &said); status != http.StatusOK || err != nil {
		return refusal(status, "", pause(answered))
	}
	if !said.OK {
		if !code.MatchString(said.Error) {
			said.Error = "unknown_error"
		}
		after := pause(answered)

		return &failure{text: "Slack: " + said.Error, retry: slices.Contains(slackLater, said.Error) && after <= longestWait, after: after}
	}
	if into != nil {
		if err := json.Unmarshal(answer, into); err != nil {
			return &failure{text: "Slack answered something else."}
		}
	}

	return nil
}

// pause is for how long a service asked to be left alone.
func pause(header http.Header) time.Duration {
	seconds, err := strconv.Atoi(header.Get("Retry-After"))
	if err != nil || seconds < 0 {
		return 0
	}

	return time.Duration(seconds) * time.Second
}

func slackAppConfig(changes Changes, stored Config) (Config, error) {
	config := Config{Token: chosen(changes.Token, stored.Token), Chat: chosen(changes.Chat, stored.Chat)}
	switch {
	case !slackToken.MatchString(config.Token):
		return Config{}, invalid("token", "The token of the bot of a Slack app begins with xoxb-.")
	case !slackChat.MatchString(config.Chat):
		return Config{}, invalid("chat", "A Slack channel is its id, as C0123456789, or its #name.")
	}

	return config, nil
}
