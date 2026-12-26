package deliveries

import (
	"context"
	"encoding/json/v2"
	"log/slog"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/notify"
	"app/phones"
	"app/tenant"
)

// OpenChannel is a channel ready to receive. One whose secrets can no longer be read, since
// the key of the installation changed, is as if nobody had typed them.
func OpenChannel(ctx context.Context, stored *models.NotificationChannel) notify.Channel {
	channel := notify.Channel{ULID: stored.ULID, Name: stored.Name, Type: notify.ChannelType(stored.Type), Enabled: stored.Enabled}
	if channel.Type == notify.WhatsApp {
		channel.Ledger = phones.Ledger{Channel: stored}
	}
	text, err := crypt.DecryptString(ctx, stored.Config)
	if err == nil {
		err = json.Unmarshal([]byte(text), &channel.Config)
	}
	if err != nil {
		slog.WarnContext(ctx, "the settings of a channel cannot be read", "channel", stored.ULID)
		channel.Config = notify.Config{}
	}

	return channel
}

// SealConfig is how the settings of a channel are stored.
func SealConfig(ctx context.Context, config notify.Config) (string, error) {
	text, err := json.Marshal(config)
	if err != nil {
		return "", err
	}

	return crypt.EncryptString(ctx, string(text))
}

const maxError = 500

// Stamp writes on the channel how the last delivery went.
func Stamp(ctx context.Context, channel *models.NotificationChannel, result notify.Result) error {
	now := date.Now(ctx)
	values := db.Values{"last_delivery_at": now, "last_error": nil, "last_error_at": nil}
	switch {
	case result.Skipped:
		return nil
	case !result.OK:
		text := []rune(*result.Error)
		values = db.Values{"last_error": string(text[:min(len(text), maxError)]), "last_error_at": now}
	case result.Error != nil:
		values["last_error"], values["last_error_at"] = *result.Error, now
	}
	_, err := tenant.Query[models.NotificationChannel](ctx).WhereEq("id", channel.ID).Update(ctx, values)

	return err
}
