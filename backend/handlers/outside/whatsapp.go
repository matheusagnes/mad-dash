package outside

import (
	"context"
	"crypto/subtle"
	"io"
	"net/http"
	"regexp"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/deliveries"
	"app/engine/whatsapp"
	"app/models"
	"app/notify"
	"app/phones"
	"app/tenant"
)

var challenge = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)

// VerifyWhatsApp answers the service, which asks whether the address that somebody typed there is of this server.
func VerifyWhatsApp(r *web.Request) *web.Response {
	stored, _, err := whatsappChannel(r)
	if err != nil {
		return web.Fail(err)
	}
	query := r.URL.Query()
	if subtle.ConstantTimeCompare([]byte(query.Get("hub.verify_token")), []byte(phones.Verify(r, stored.ULID))) != 1 ||
		query.Get("hub.mode") != "subscribe" || !challenge.MatchString(query.Get("hub.challenge")) {
		return web.Text("Forbidden").WithStatus(http.StatusForbidden)
	}

	return web.Text(query.Get("hub.challenge"))
}

const mostNews = 4 << 20 // the service sends up to 3 MB

// HearWhatsApp takes the answers of people and how each message went. An error makes the service tell it again.
func HearWhatsApp(r *web.Request) *web.Response {
	stored, ctx, err := whatsappChannel(r)
	if err != nil {
		return web.Fail(err)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, mostNews))
	if err != nil {
		return web.Fail(err)
	}
	config := deliveries.OpenChannel(ctx, stored).Config
	if !whatsapp.Signed(config.Secret, r.Header.Get("X-Hub-Signature-256"), body) {
		return web.Text("Forbidden").WithStatus(http.StatusForbidden)
	}
	if err := phones.Hear(ctx, body); err != nil {
		return web.Fail(err)
	}
	if err := heard(ctx, config); err != nil {
		return web.Fail(err)
	}

	return web.NoContent().WithStatus(http.StatusOK)
}

// whatsappChannel also finds one that is in the trash: who got its messages may still ask to stop.
func whatsappChannel(r *web.Request) (*models.NotificationChannel, context.Context, error) {
	stored, err := tenant.UnscopedWithTrash[models.NotificationChannel]("the service only knows the address, and shows a secret of the channel before anything is read or written").
		WhereEq("ulid", r.PathValue("channel")).WhereEq("type", string(notify.WhatsApp)).First(r)
	if err != nil {
		return nil, nil, err
	}
	organization, err := tenant.Unscoped[models.Organization]("it is the one of the channel").WhereEq("id", stored.OrganizationID).First(r)
	if err != nil {
		return nil, nil, err
	}

	return &stored, tenant.WithOrganization(r, &organization), nil
}

// heard says that the service reaches this server. An app has one address there, so the other channels of the
// same number hear through this one.
func heard(ctx context.Context, with notify.Config) error {
	waiting, err := tenant.Query[models.NotificationChannel](ctx).WhereEq("type", string(notify.WhatsApp)).WhereNull("heard_at").Get(ctx)
	if err != nil {
		return err
	}
	for i := range waiting {
		if config := deliveries.OpenChannel(ctx, &waiting[i]).Config; config.Number != with.Number || config.Secret != with.Secret {
			continue
		}
		if _, err := tenant.Query[models.NotificationChannel](ctx).WhereEq("id", waiting[i].ID).Update(ctx, db.Values{"heard_at": date.Now(ctx)}); err != nil {
			return err
		}
	}

	return nil
}
