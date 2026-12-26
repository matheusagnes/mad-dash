package notify

import (
	"context"
	"encoding/json/v2"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// telegramAPI is followed by the token of the bot, so no address of it is ever shown.
const telegramAPI = "https://api.telegram.org/bot"

var (
	telegramToken = regexp.MustCompile(`^[0-9]{5,20}:[A-Za-z0-9_-]{30,64}$`)
	// A group has a number that begins with a minus, and a public channel a name.
	telegramChat = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z][A-Za-z0-9_]{4,31})$`)
)

var telegramMarkup = markup{
	escape: html.EscapeString,
	strong: func(text string) string { return "<b>" + text + "</b>" },
	link: func(text, address string) string {
		if address == "" {
			return text
		}

		return `<a href="` + html.EscapeString(address) + `">` + text + "</a>"
	},
}

// telegram sends the text, then the charts together and then the files.
func (s *Sender) telegram(ctx context.Context, channel Channel, w writer, m Message) func() *failure {
	steps := []func() *failure{func() *failure {
		return s.askTelegram(ctx, channel, "sendMessage", map[string]string{
			"text": w.plain(m, telegramMarkup, 4096), "parse_mode": "HTML", "link_preview_options": `{"is_disabled":true}`,
		})
	}}
	for _, group := range m.pictures(10) {
		steps = append(steps, func() *failure { return s.album(ctx, channel, "photo", group) })
	}
	for _, group := range m.documents(10) {
		steps = append(steps, func() *failure { return s.album(ctx, channel, "document", group) })
	}

	return inSteps(steps)
}

// album sends some files as one message. An album has at least two.
func (s *Sender) album(ctx context.Context, channel Channel, kind string, files []upload) *failure {
	if len(files) == 1 {
		files[0].field = kind
		method := map[string]string{"photo": "sendPhoto", "document": "sendDocument"}[kind]

		return s.askTelegram(ctx, channel, method, map[string]string{}, files[0])
	}
	type item struct {
		Type  string `json:"type"`
		Media string `json:"media"`
	}
	items := make([]item, len(files))
	for i := range files {
		files[i].field = "file" + strconv.Itoa(i)
		items[i] = item{kind, "attach://" + files[i].field}
	}
	media, err := json.Marshal(items)
	if err != nil {
		return &failure{text: "The message could not be written."}
	}

	return s.askTelegram(ctx, channel, "sendMediaGroup", map[string]string{"media": string(media)}, files...)
}

func (s *Sender) askTelegram(ctx context.Context, channel Channel, method string, fields map[string]string, files ...upload) *failure {
	if !telegramToken.MatchString(channel.Config.Token) {
		return &failure{text: "This channel has no token."}
	}
	fields["chat_id"] = channel.Config.Chat
	body, kind, err := form(fields, files...)
	if err != nil {
		return &failure{text: "The message could not be written."}
	}
	status, _, answer, failed := s.ask(ctx, telegramAPI+channel.Config.Token+"/"+method, nil, kind, body)
	if failed != nil {
		return failed
	}
	var said struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Parameters  struct {
			After int `json:"retry_after"`
		} `json:"parameters"`
	}
	if err := json.Unmarshal(answer, &said); err == nil && said.OK && status == http.StatusOK {
		return nil
	}

	return refusal(status, plainWords(said.Description), time.Duration(said.Parameters.After)*time.Second)
}

func telegramConfig(changes Changes, stored Config) (Config, error) {
	config := Config{Token: chosen(changes.Token, stored.Token), Chat: chosen(changes.Chat, stored.Chat)}
	switch {
	case !telegramToken.MatchString(config.Token):
		return Config{}, invalid("token", "The token of a Telegram bot looks like 123456789:AAH…, as @BotFather gives it.")
	case !telegramChat.MatchString(config.Chat):
		return Config{}, invalid("chat", "A Telegram chat is a number, as -1001234567890, or the @name of a public channel.")
	}

	return config, nil
}
