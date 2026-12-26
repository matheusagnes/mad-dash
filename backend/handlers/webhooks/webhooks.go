// Package webhooks manages the addresses of other systems that are told of what happens.
package webhooks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"slices"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
	"app/webhooks"
)

// most is how many an organization may have: each event goes to every one of them.
const most = 20

func Index(r *web.Request) *web.Response {
	found, err := tenant.Query[models.Webhook](r).With("creator").OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	user := r.User[models.User]()
	hidden := func(events []string) bool { return webhooks.Missing(user, events) != "" }
	shown := []models.WebhookSummary{}
	for i := range found {
		if !hidden(found[i].Events.V) {
			shown = append(shown, found[i].Summary())
		}
	}
	events := slices.DeleteFunc(slices.Clone(webhooks.Events), func(event string) bool { return hidden([]string{event}) })

	return api.OK(struct {
		Webhooks []models.WebhookSummary `json:"webhooks"`
		Events   []string                `json:"events"` // the ones to choose from
	}{shown, events})
}

func Show(r *web.Request) *web.Response {
	webhook, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(webhook.Summary())
}

// withSecret is only given when the secret was just made.
type withSecret struct {
	models.WebhookSummary
	Secret string `json:"secret"`
}

// Store is the only answer with the secret, beside the one that makes another.
func Store(r *web.Request) *web.Response {
	data, err := read(r,
		input.F("name", "required|string|max:120"),
		input.F("url", "required|string|max:2048"),
		input.F("events", "required|array|min:1"),
		input.F("events.*", "required|string|distinct", input.In(webhooks.Events...)),
		input.F("enabled", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	if err := mustHear(r, data.Strings("events")); err != nil {
		return web.Fail(err)
	}
	webhook := &models.Webhook{
		Name: data.String("name"), Events: db.NewJSON(data.Strings("events")), Enabled: !data.Has("enabled") || data.Bool("enabled"),
		CreatedBy: tenant.Author(r),
	}
	if webhook.URL, webhook.Host, err = address(r, data.String("url")); err != nil {
		return web.Fail(err)
	}
	secret, sealed, err := newSecret(r)
	if err != nil {
		return web.Fail(err)
	}
	webhook.Secret = sealed
	details := audit.Details{"type": "webhook", "host": webhook.Host, "events": webhook.Events.V}
	err = audit.Change(r, models.KeyCreated, audit.Subject{Kind: audit.Webhook, Name: webhook.Name}, details, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if count, err := tenant.Query[models.Webhook](ctx).Count(ctx); err != nil || count >= most {
			if err != nil {
				return err
			}

			return api.Fail(http.StatusUnprocessableEntity, api.NotificationChannelInvalid, "The organization has as many webhooks as it may.",
				map[string]any{"reason": "too_many", "max": most})
		}

		return tenant.Create(ctx, webhook)
	})
	if err != nil {
		return web.Fail(err)
	}
	webhook.Creator = r.User[models.User]()

	return api.Created(withSecret{webhook.Summary(), secret})
}

func Update(r *web.Request) *web.Response {
	webhook, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r,
		input.F("name", "sometimes|required|string|max:120"),
		input.F("url", "sometimes|required|string|max:2048"),
		input.F("events", "sometimes|required|array|min:1"),
		input.F("events.*", "required|string|distinct", input.In(webhooks.Events...)),
		input.F("enabled", "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	if data.Has("name") {
		webhook.Name = data.String("name")
	}
	if data.Has("url") {
		if webhook.URL, webhook.Host, err = address(r, data.String("url")); err != nil {
			return web.Fail(err)
		}
	}
	if data.Has("events") {
		if err := mustHear(r, data.Strings("events")); err != nil {
			return web.Fail(err)
		}
		webhook.Events = db.NewJSON(data.Strings("events"))
	}
	if data.Has("enabled") {
		webhook.Enabled = data.Bool("enabled")
		webhook.StoppedFor, webhook.GivenUp = nil, 0
	}
	if err := change(r, webhook, audit.Details{"host": webhook.Host, "events": webhook.Events.V, "enabled": webhook.Enabled}); err != nil {
		return web.Fail(err)
	}

	return api.OK(webhook.Summary())
}

// Renew makes another secret. The one before signs too for a day.
func Renew(r *web.Request) *web.Response {
	webhook, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	secret, sealed, err := newSecret(r)
	if err != nil {
		return web.Fail(err)
	}
	webhook.OldSecret, webhook.OldSecretUntil = new(webhook.Secret), new(date.Now(r).Add(webhooks.OldSecretLasts))
	webhook.Secret = sealed
	if err := change(r, webhook, audit.Details{"secret": "renewed"}); err != nil {
		return web.Fail(err)
	}

	return api.OK(withSecret{webhook.Summary(), secret})
}

func change(r *web.Request, webhook *models.Webhook, details audit.Details) error {
	details["type"] = "webhook"

	return audit.Change(r, models.KeyChanged, subject(webhook), details, func(ctx context.Context) error { return model.Save(ctx, webhook) })
}

func subject(webhook *models.Webhook) audit.Subject {
	return audit.Subject{Kind: audit.Webhook, Ref: webhook.ULID, Name: webhook.Name}
}

func Destroy(r *web.Request) *web.Response {
	webhook, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.KeyRevoked, subject(webhook), audit.Details{"type": "webhook"}, func(ctx context.Context) error {
		return model.Delete(ctx, webhook)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Test sends a message now. That it did not arrive is an answer, not an error.
func Test(r *web.Request) *web.Response {
	webhook, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	delivery, err := webhooks.Test(r, webhook)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(delivery.Summary())
}

// IndexDeliveries has what was sent lately, the last one first.
func IndexDeliveries(r *web.Request) *web.Response {
	webhook, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	page, err := deliveries(r, webhook).OrderByDesc("id").Paginate(r, r.Page(25))
	if err != nil {
		return web.Fail(err)
	}
	found := page.Items()
	shown := make([]models.WebhookDeliverySummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary()
	}

	return api.Page(page, shown)
}

// Resend sends an event again, with the same body and the same id.
func Resend(r *web.Request) *web.Response {
	webhook, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	delivery, err := deliveries(r, webhook).WhereEq("ulid", r.PathValue("delivery")).First(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := webhooks.Resend(r, &delivery); err != nil {
		return web.Fail(err)
	}

	return api.OK(delivery.Summary()).WithStatus(http.StatusAccepted)
}

func deliveries(r *web.Request, webhook *models.Webhook) *model.Builder[models.WebhookDelivery] {
	return tenant.Query[models.WebhookDelivery](r).WhereEq("webhook_id", webhook.ID)
}

func find(r *web.Request) (*models.Webhook, error) {
	found, err := tenant.Query[models.Webhook](r).WhereEq("ulid", r.PathValue("ulid")).With("creator").First(r)
	if err != nil {
		return nil, err
	}

	return &found, mustHear(r, found.Events.V)
}

// mustHear refuses a key that could not read by itself what some events tell.
func mustHear(r *web.Request, events []string) error {
	if scope := webhooks.Missing(r.User[models.User](), events); scope != "" {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "This API key was not given for those events.",
			map[string]string{"reason": "scope", "scope": scope})
	}

	return nil
}

func read(r *web.Request, fields ...input.Field) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, fields...)
}

// address checks where the messages go, and gives it as it is stored.
func address(r *web.Request, text string) (sealed, host string, err error) {
	config, err := notify.CheckWebhook(r, services.From(r).Guard, text)
	if err != nil {
		return "", "", err
	}
	sealed, err = crypt.EncryptString(r, config.URL)

	return sealed, config.Host(), err
}

func newSecret(ctx context.Context) (secret, sealed string, err error) {
	var random [32]byte
	rand.Read(random[:])
	secret = "mdwh_" + hex.EncodeToString(random[:])
	sealed, err = crypt.EncryptString(ctx, secret)

	return secret, sealed, err
}
