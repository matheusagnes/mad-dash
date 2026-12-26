// Package notify tells people about their numbers, by email, in the chats that they use or through a webhook.
package notify

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"

	"app/api"
	"app/engine/network"
	"app/engine/ordered"
)

// Channel is where an organization wants to be told.
type Channel struct {
	ULID, Name string
	Type       ChannelType
	Enabled    bool
	Config     Config
	Ledger     Ledger // of a WhatsApp channel
}

type ChannelType string

const (
	Email    ChannelType = "email"
	Slack    ChannelType = "slack"
	Webhook  ChannelType = "webhook"
	Telegram ChannelType = "telegram"
	Discord  ChannelType = "discord"
	SlackApp ChannelType = "slack_app"
	WhatsApp ChannelType = "whatsapp"
)

// ChannelTypes are all that an organization may choose.
var ChannelTypes = []ChannelType{Email, Slack, Webhook, Telegram, Discord, SlackApp, WhatsApp}

// TakesFiles tells whether the files of a message go there.
func (t ChannelType) TakesFiles() bool { return t != Slack && t != Webhook && t != WhatsApp }

// Config has what only its type uses. It is a secret: whoever has the address of a Slack
// channel can write there. It is kept encrypted, and printing it only gives the host.
type Config struct {
	Recipients []string `json:"recipients,omitzero"`
	URL        string   `json:"url,omitzero"`
	Secret     string   `json:"secret,omitzero"` // signs what goes to a webhook
	Token      string   `json:"token,omitzero"`  // of the bot that writes in a chat
	Chat       string   `json:"chat,omitzero"`   // where it writes, which is not a secret

	// These are of WhatsApp, beside Token and the Secret of the app: the number that sends and its account,
	// the template with what goes in each variable, and who agreed.
	Number   string   `json:"number,omitzero"`
	Business string   `json:"business,omitzero"`
	Template string   `json:"template,omitzero"`
	Language string   `json:"language,omitzero"`
	Values   []string `json:"values,omitzero"`
	People   []Person `json:"people,omitzero"`
}

func (c Config) String() string       { return "{" + c.Host() + "}" }
func (c Config) GoString() string     { return c.String() }
func (c Config) LogValue() slog.Value { return slog.StringValue(c.Host()) }
func (c Channel) LogValue() slog.Value {
	return slog.GroupValue(slog.String("ulid", c.ULID), slog.String("type", string(c.Type)), slog.String("host", c.Config.Host()))
}

// Host is all that may be shown of the address.
func (c Config) Host() string {
	address, err := url.Parse(c.URL)
	if err != nil {
		return ""
	}

	return address.Hostname()
}

// Changes are what somebody sent to a new channel or an old one. Nil keeps what there is.
type Changes struct {
	Recipients   []string
	URL          *string
	Secret       *string
	RotateSecret bool
	Token, Chat  *string

	Number, Business, Template, Language *string
	Values                               []string
	People                               []Person
	// By and At are of the consents that are new.
	By string
	At time.Time
}

// Configure checks the changes against the type. The secret it made, if it did, is to be
// shown now and never again.
func Configure(ctx context.Context, guard *network.Guard, settings Settings, kind ChannelType, changes Changes, stored Config) (config Config, secret string, err error) {
	switch kind {
	case Email:
		config.Recipients = stored.Recipients
		if changes.Recipients != nil {
			config.Recipients = changes.Recipients
		}
		config.Recipients, err = recipients(config.Recipients, settings.Recipients)

		return config, "", err
	case Slack:
		config.URL, err = slackURL(changes, stored)

		return config, "", err
	case Webhook:
		if config.URL, err = webhookURL(ctx, guard, changes, stored); err != nil {
			return Config{}, "", err
		}
		config.Secret, secret, err = signingSecret(changes, stored)

		return config, secret, err
	case Telegram:
		config, err = telegramConfig(changes, stored)

		return config, "", err
	case Discord:
		config, err = discordConfig(changes, stored)

		return config, "", err
	case SlackApp:
		config, err = slackAppConfig(changes, stored)

		return config, "", err
	case WhatsApp:
		config, err = whatsappConfig(changes, stored, settings)

		return config, "", err
	}

	return Config{}, "", invalid("type", "Unknown channel type.")
}

// chosen is what somebody typed, or else what there is.
func chosen(typed *string, stored string) string {
	if typed == nil || strings.TrimSpace(*typed) == "" {
		return stored
	}

	return strings.TrimSpace(*typed)
}

func invalid(field, message string) error {
	details := &ordered.Map{}
	details.Set("field", field)

	return api.Fail(http.StatusUnprocessableEntity, api.NotificationChannelInvalid, message, details)
}

func recipients(addresses []string, most int) ([]string, error) {
	var kept []string
	for _, address := range addresses {
		address = strings.TrimSpace(address)
		if address == "" || slices.ContainsFunc(kept, func(one string) bool { return strings.EqualFold(one, address) }) {
			continue
		}
		if parsed, err := mail.ParseAddress(address); err != nil || parsed.Address != address {
			return nil, invalid("recipients", `"`+address+`" is not a valid email address.`)
		}
		kept = append(kept, address)
	}
	if len(kept) == 0 {
		return nil, invalid("recipients", "An email channel needs at least one recipient.")
	}
	if len(kept) > most {
		return nil, invalid("recipients", "There are too many recipients.")
	}

	return kept, nil
}

func address(changes Changes, stored Config, missing string) (string, *url.URL, error) {
	text := stored.URL
	if changes.URL != nil {
		text = strings.TrimSpace(*changes.URL)
	}
	if text == "" {
		return "", nil, invalid("url", missing)
	}
	parsed, err := url.Parse(text)
	// The error would have the address in it.
	if err != nil || parsed.Hostname() == "" || strings.ContainsAny(text, " \t") {
		return "", nil, invalid("url", "That does not look like a URL.")
	}
	if len(text) > 2048 {
		return "", nil, invalid("url", "The URL is too long.")
	}

	return text, parsed, nil
}

func slackURL(changes Changes, stored Config) (string, error) {
	const host = "hooks.slack.com"
	text, parsed, err := address(changes, stored, "A Slack channel needs its incoming-webhook URL.")
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, host) || parsed.User != nil || len(parsed.Path) < 2 {
		return "", invalid("url", "A Slack incoming webhook looks like https://"+host+`/services/… — use a "webhook" channel for any other receiver.`)
	}

	return text, nil
}

func webhookURL(ctx context.Context, guard *network.Guard, changes Changes, stored Config) (string, error) {
	text, parsed, err := address(changes, stored, "A webhook channel needs a target URL.")
	switch {
	case err != nil:
		return "", err
	case parsed.Scheme != "http" && parsed.Scheme != "https":
		return "", invalid("url", "The target URL must be http:// or https://.")
	case guard.BlockPrivate && parsed.Scheme != "https":
		return "", invalid("url", "This instance requires https:// webhook targets.")
	case guard.CheckHost(ctx, parsed.Hostname()) != nil:
		return "", invalid("url", "The target resolves to a private or reserved network address.")
	}

	return text, nil
}

// CheckWebhook checks an address that somebody typed for a system of theirs.
func CheckWebhook(ctx context.Context, guard *network.Guard, text string) (Config, error) {
	url, err := webhookURL(ctx, guard, Changes{URL: &text}, Config{})

	return Config{URL: url}, err
}

func signingSecret(changes Changes, stored Config) (kept, made string, err error) {
	if changes.Secret != nil {
		if secret := strings.TrimSpace(*changes.Secret); secret != "" {
			if len([]rune(secret)) < 16 {
				return "", "", invalid("secret", "The signing secret must be at least 16 characters.")
			}

			return secret, "", nil
		}
	}
	if stored.Secret != "" && !changes.RotateSecret {
		return stored.Secret, "", nil
	}
	random := make([]byte, 32)
	rand.Read(random)
	made = hex.EncodeToString(random)

	return made, made, nil
}
