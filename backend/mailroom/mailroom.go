// Package mailroom knows how an organization sends its reports and alerts by email: from whom,
// through which server, and to which addresses it may.
package mailroom

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/db"

	"app/api"
	"app/models"
	"app/notify"
	"app/services"
	"app/smtp"
	"app/tenant"
)

// Of gives the settings of the organization, or the ones of who never changed them.
func Of(ctx context.Context) (*models.MailSettings, error) {
	found, err := tenant.Query[models.MailSettings](ctx).First(ctx)
	if db.IsNotFound(err) {
		return &models.MailSettings{Style: models.OneEach}, nil
	}

	return &found, err
}

// Envelope is for the emails of a delivery.
func Envelope(ctx context.Context) (notify.Envelope, error) {
	settings, err := Of(ctx)
	if err != nil {
		return notify.Envelope{}, err
	}

	return Seal(ctx, settings)
}

func Seal(ctx context.Context, settings *models.MailSettings) (notify.Envelope, error) {
	envelope := notify.Envelope{Style: settings.Style}
	if settings.SenderName != nil {
		envelope.Name = *settings.SenderName
	}
	if settings.ReplyTo != nil {
		envelope.ReplyTo = *settings.ReplyTo
	}
	refuses, err := outside(ctx, settings)
	if err != nil {
		return envelope, err
	}
	envelope.Refuses = refuses
	if settings.Host == nil {
		return envelope, nil
	}
	in := services.From(ctx)
	envelope.Address = *settings.SenderAddress
	server := smtp.Transport{
		Host: *settings.Host, Port: int(*settings.Port), Domain: "localhost", Dial: in.Guard.DialContext,
		Implicit: *settings.Encryption == models.MailTLS, Encrypted: *settings.Encryption != models.MailOpen,
	}
	if studio, err := url.Parse(in.Settings.StudioURL); err == nil && studio.Hostname() != "" {
		server.Domain = studio.Hostname()
	}
	if settings.Username != nil {
		server.Username = *settings.Username
	}
	if settings.Password != nil {
		if server.Password, err = crypt.DecryptString(ctx, *settings.Password); err != nil {
			// The key of the installation changed. The server says that the password is wrong.
			server.Password = ""
		}
	}
	envelope.Server = server

	return envelope, nil
}

// outside tells which addresses may not receive. It is nil when all may.
func outside(ctx context.Context, settings *models.MailSettings) (func(string) bool, error) {
	domains := settings.Approved()
	if len(domains) == 0 {
		return nil, nil
	}
	members, err := db.Table("users").WhereIn("id", tenant.People(ctx).WhereNull("deactivated_at").Select("user_id")).Pluck[string](ctx, "email")
	if err != nil {
		return nil, err
	}

	return func(address string) bool {
		_, domain, _ := strings.Cut(address, "@")
		is := func(one string) bool { return strings.EqualFold(one, address) }

		return !slices.Contains(domains, strings.ToLower(domain)) && !slices.ContainsFunc(members, is)
	}, nil
}

// MustApprove refuses to save an address that the organization does not send to.
func MustApprove(ctx context.Context, addresses []string) error {
	if len(addresses) == 0 {
		return nil
	}
	settings, err := Of(ctx)
	if err != nil {
		return err
	}
	refuses, err := outside(ctx, settings)
	if err != nil || refuses == nil {
		return err
	}
	refused := slices.DeleteFunc(slices.Clone(addresses), func(one string) bool { return !refuses(one) })
	if len(refused) == 0 {
		return nil
	}

	return api.Fail(http.StatusUnprocessableEntity, api.NotificationChannelInvalid,
		"This organization only sends to members and to the domains that it approved.",
		map[string]any{"field": "recipients", "reason": "domain_not_approved", "refused": refused, "domains": settings.Approved()})
}
