package notify

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	discordURL = regexp.MustCompile(`^https://(?:(?:ptb|canary)\.)?discord(?:app)?\.com/api/(?:v[0-9]{1,2}/)?webhooks/[0-9]{5,25}/[A-Za-z0-9_-]{30,120}$`)
	// What begins a list, a quote or a title only counts at the start of a line, and an escape is
	// harmless elsewhere.
	discordMarks = regexp.MustCompile("[\\\\*_~`|>\\[\\]()#<:@-]")
)

var discordMarkup = markup{
	escape: func(text string) string { return discordMarks.ReplaceAllString(text, `\$0`) },
	strong: func(text string) string { return "**" + text + "**" },
	link: func(text, address string) string {
		if address == "" {
			return text
		}

		return "[" + text + "](" + strings.NewReplacer("(", "%28", ")", "%29", " ", "%20").Replace(address) + ")"
	},
}

type discordMessage struct {
	Embeds []discordEmbed `json:"embeds,omitzero"`
	// Nobody is called by what somebody wrote in a name.
	Mentions struct {
		Parse []string `json:"parse"`
	} `json:"allowed_mentions"`
}

type discordEmbed struct {
	Description string `json:"description"`
}

// discord sends the text, then the charts together and then the files.
func (s *Sender) discord(ctx context.Context, channel Channel, w writer, m Message) func() *failure {
	steps := []func() *failure{func() *failure {
		return s.askDiscord(ctx, channel, discordMessage{Embeds: []discordEmbed{{w.plain(m, discordMarkup, 4096)}}})
	}}
	for _, group := range append(m.pictures(10), m.documents(10)...) {
		steps = append(steps, func() *failure { return s.askDiscord(ctx, channel, discordMessage{}, group...) })
	}

	return inSteps(steps)
}

func (s *Sender) askDiscord(ctx context.Context, channel Channel, message discordMessage, files ...upload) *failure {
	if !discordURL.MatchString(channel.Config.URL) {
		return &failure{text: "This channel has no valid address."}
	}
	message.Mentions.Parse = []string{}
	written, err := json.Marshal(message)
	if err != nil {
		return &failure{text: "The message could not be written."}
	}
	for i := range files {
		files[i].field = "files[" + strconv.Itoa(i) + "]"
	}
	body, kind, err := form(map[string]string{"payload_json": string(written)}, files...)
	if err != nil {
		return &failure{text: "The message could not be written."}
	}
	// Without waiting, it would say yes before it reads the message.
	status, _, answer, failed := s.ask(ctx, channel.Config.URL+"?wait=true", nil, kind, body)
	if failed != nil {
		return failed
	}
	if status == http.StatusOK || status == http.StatusNoContent {
		return nil
	}
	var said struct {
		Message string  `json:"message"`
		After   float64 `json:"retry_after"` // seconds
	}
	_ = json.Unmarshal(answer, &said)

	return refusal(status, plainWords(said.Message), time.Duration(said.After*float64(time.Second)))
}

func discordConfig(changes Changes, stored Config) (Config, error) {
	config := Config{URL: chosen(changes.URL, stored.URL)}
	if !discordURL.MatchString(config.URL) {
		return Config{}, invalid("url", "A Discord webhook looks like https://discord.com/api/webhooks/…, as the settings of the channel give it.")
	}

	return config, nil
}
