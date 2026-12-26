// Package notifications manages who is told of what: the channels of the organization, the
// alerts of a widget and the subscriptions of a dashboard. Package deliveries sends them.
package notifications

import (
	"context"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/deliveries"
	"app/input"
	"app/mailroom"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

type channel struct {
	ULID           string             `json:"ulid"`
	Type           notify.ChannelType `json:"type"`
	Name           string             `json:"name"`
	Enabled        bool               `json:"enabled"`
	Summary        string             `json:"summary"` // some addresses, or only the host of a URL
	HasSecret      bool               `json:"hasSecret"`
	Chat           string             `json:"chat,omitzero"` // of a bot
	Recipients     []string           `json:"recipients"`    // everybody inside may know them
	RecipientCount int                `json:"recipientCount"`
	LastDeliveryAt *string            `json:"lastDeliveryAt"`
	LastError      *string            `json:"lastError"`
	LastErrorAt    *string            `json:"lastErrorAt"`
	CreatedAt      *string            `json:"createdAt"`
	UpdatedAt      *string            `json:"updatedAt"`
	Secret         string             `json:"secret,omitzero"` // only when it was just made
}

func present(ctx context.Context, stored *models.NotificationChannel) channel {
	open := deliveries.OpenChannel(ctx, stored)
	shown := channel{
		ULID: stored.ULID, Type: open.Type, Name: stored.Name, Enabled: stored.Enabled,
		Summary: open.Config.Host(), HasSecret: open.Config.Secret != "", Recipients: []string{},
		LastDeliveryAt: api.Time(stored.LastDeliveryAt), LastError: stored.LastError, LastErrorAt: api.Time(stored.LastErrorAt),
		CreatedAt: api.Time(&stored.CreatedAt), UpdatedAt: api.Time(&stored.UpdatedAt),
	}
	if open.Config.Chat != "" {
		shown.Chat, shown.Summary = open.Config.Chat, open.Config.Chat
	}
	if open.Type == notify.WhatsApp {
		shown.Summary, shown.RecipientCount = open.Config.Template, len(open.Config.People)
	}
	if open.Type == notify.Email {
		const most = 3
		people := append(shown.Recipients, open.Config.Recipients...)
		shown.Recipients, shown.RecipientCount = people, len(people)
		shown.Summary = strings.Join(people[:min(most, len(people))], ", ")
		if more := len(people) - most; more > 0 {
			shown.Summary += " +" + strconv.Itoa(more)
		}
	}

	return shown
}

func IndexChannels(r *web.Request) *web.Response {
	found, err := tenant.Query[models.NotificationChannel](r).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]channel, len(found))
	for i := range found {
		shown[i] = present(r, &found[i])
	}

	return api.OK(shown)
}

func StoreChannel(r *web.Request) *web.Response {
	data, err := read(r,
		input.F("type", "required|string", oneOf(notify.ChannelTypes)),
		input.F("name", "required|string|max:120"),
		input.F("config", "required|array"),
		input.F("enabled", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	stored := models.NotificationChannel{
		Type: data.String("type"), Name: data.String("name"), Enabled: !data.Has("enabled") || data.Bool("enabled"),
		CreatedBy: tenant.Author(r),
	}
	made, err := configure(r, &stored, data, notify.Config{})
	if err != nil {
		return web.Fail(err)
	}
	if err := tenant.Create(r, &stored); err != nil {
		return web.Fail(err)
	}
	shown := present(r, &stored)
	shown.Secret = made

	return api.Created(shown)
}

// UpdateChannel does not change the type: what is sent there would go to another place
// without anybody noticing.
func UpdateChannel(r *web.Request) *web.Response {
	stored, err := findChannel(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r,
		input.F("name", "sometimes|string|max:120"),
		input.F("config", "sometimes|array"),
		input.F("enabled", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	if data.Has("name") {
		stored.Name = data.String("name")
	}
	if data.Has("enabled") {
		stored.Enabled = data.Bool("enabled")
	}
	made := ""
	if data.Has("config") {
		if made, err = configure(r, stored, data, deliveries.OpenChannel(r, stored).Config); err != nil {
			return web.Fail(err)
		}
	}
	if err := model.Save(r, stored); err != nil {
		return web.Fail(err)
	}
	shown := present(r, stored)
	shown.Secret = made

	return api.OK(shown)
}

// configure checks the config that was sent and puts it in the channel. It gives the secret
// it made, if it made one.
func configure(r *web.Request, stored *models.NotificationChannel, data input.Data, current notify.Config) (string, error) {
	changes := notify.Changes{
		URL: data.StringOrNil("config.url"), Secret: data.StringOrNil("config.secret"), RotateSecret: data.Bool("config.rotateSecret"),
		Token: data.StringOrNil("config.token"), Chat: data.StringOrNil("config.chat"),
		Number: data.StringOrNil("config.number"), Business: data.StringOrNil("config.business"),
		Template: data.StringOrNil("config.template"), Language: data.StringOrNil("config.language"),
		By: r.User[models.User]().ULID, At: date.Now(r).UTC(),
	}
	if data.Has("config.values") {
		changes.Values = append([]string{}, data.Strings("config.values")...)
	}
	if sent, _ := data.Get("config.people"); sent != nil {
		changes.People = peopleOf(data)
	}
	if sent, _ := data.Get("config.recipients"); sent != nil {
		changes.Recipients = append([]string{}, data.Strings("config.recipients")...)
	}
	in := services.From(r)
	config, made, err := notify.Configure(r, in.Guard, in.Settings.Notify, notify.ChannelType(stored.Type), changes, current)
	if err != nil {
		return "", err
	}
	if changes.Recipients != nil {
		if err := mailroom.MustApprove(r, config.Recipients); err != nil {
			return "", err
		}
	}
	if notify.ChannelType(stored.Type) == notify.WhatsApp {
		if err := in.Sender.CheckTemplate(r, config); err != nil {
			return "", err
		}
		if config.Number != current.Number || config.Secret != current.Secret {
			stored.HeardAt = nil // the service has to show again that it reaches this server
		}
	}
	stored.Config, err = deliveries.SealConfig(r, config)

	return made, err
}

// DestroyChannel also takes the channel away from what used it, so that bringing it back
// does not send anything to where somebody decided not to.
func DestroyChannel(r *web.Request) *web.Response {
	stored, err := findChannel(r)
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		for _, pivot := range []string{ofAlerts.channels.Table, ofSubscriptions.channels.Table} {
			if _, err := db.Table(pivot).WhereEq("notification_channel_id", stored.ID).Delete(ctx); err != nil {
				return err
			}
		}

		return model.Update(ctx, stored, db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.UserID(ctx)})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// TestChannel sends a message now. That it did not arrive is an answer, not an error.
func TestChannel(r *web.Request) *web.Response {
	stored, err := findChannel(r)
	if err != nil {
		return web.Fail(err)
	}
	organization, in := tenant.Organization(r), services.From(r)
	zone, err := organization.Clock()
	if err != nil {
		return web.Fail(err)
	}
	from, err := appearance.Mail(r, organization, nil)
	if err != nil {
		return web.Fail(err)
	}
	envelope, err := mailroom.Envelope(r)
	if err != nil {
		return web.Fail(err)
	}
	result := in.Sender.Check(deliveries.Speaking(r, organization), deliveries.OpenChannel(r, stored), notify.Message{
		Kind: notify.Check, Brand: from, Envelope: envelope, Title: organization.Name, URL: in.Settings.StudioURL + "/settings", At: date.Now(r).In(zone),
		About: notify.About{Organization: &notify.Thing{ULID: organization.ULID, Name: organization.Name}},
	})
	if err := deliveries.Stamp(r, stored, result); err != nil {
		return web.Fail(err)
	}
	if stored, err = findChannel(r); err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		OK      bool    `json:"ok"`
		Error   *string `json:"error"`
		Channel channel `json:"channel"`
	}{result.OK, result.Error, present(r, stored)})
}

func findChannel(r *web.Request) (*models.NotificationChannel, error) {
	found, err := tenant.Query[models.NotificationChannel](r).WhereEq("ulid", r.PathValue("channel")).First(r)

	return &found, err
}

func read(r *web.Request, fields ...input.Field) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, fields...)
}
