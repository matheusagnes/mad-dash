package notifications

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/deliveries"
	"app/input"
	"app/mailroom"
	"app/models"
	"app/notify"
	"app/services"
	"app/tenant"
)

type mailServer struct {
	Host          string `json:"host"`
	Port          int64  `json:"port"`
	Encryption    string `json:"encryption"`
	Username      string `json:"username"`
	HasPassword   bool   `json:"hasPassword"`
	SenderAddress string `json:"senderAddress"`
}

type mailSettings struct {
	SenderName *string     `json:"senderName"`
	ReplyTo    *string     `json:"replyTo"`
	Style      string      `json:"style"`
	Domains    []string    `json:"domains"`
	Server     *mailServer `json:"server"` // nil is for the one of the installation
}

func ShowMail(r *web.Request) *web.Response {
	settings, err := mailroom.Of(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(presentMail(settings))
}

func presentMail(m *models.MailSettings) mailSettings {
	shown := mailSettings{SenderName: m.SenderName, ReplyTo: m.ReplyTo, Style: m.Style, Domains: m.Approved()}
	if m.Host != nil {
		shown.Server = &mailServer{
			Host: *m.Host, Port: *m.Port, Encryption: *m.Encryption, HasPassword: m.Password != nil, SenderAddress: *m.SenderAddress,
		}
		if m.Username != nil {
			shown.Server.Username = *m.Username
		}
	}

	return shown
}

func UpdateMail(r *web.Request) *web.Response {
	next, err := readMail(r)
	if err != nil {
		return web.Fail(err)
	}
	host := ""
	if next.Host != nil {
		host = *next.Host
	}
	details := audit.Details{"server": host, "domains": len(next.Approved()), "style": next.Style}
	err = audit.Change(r, models.MailChanged, audit.OfOrganization(r), details, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if _, err := tenant.Query[models.MailSettings](ctx).Delete(ctx); err != nil {
			return err
		}
		next.ID = 0

		return tenant.Create(ctx, next)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(presentMail(next))
}

// TestMail sends an email to who asks, and to nobody else, with what is in the form: it is
// known to work before anything is saved. That it did not arrive is an answer, not an error.
func TestMail(r *web.Request) *web.Response {
	settings, err := readMail(r)
	if err != nil {
		return web.Fail(err)
	}
	envelope, err := mailroom.Seal(r, settings)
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
	user, err := model.Find[models.User](r, tenant.UserID(r))
	if err != nil {
		return web.Fail(err)
	}
	result := in.Sender.Check(deliveries.Speaking(r, organization), notify.Channel{
		Type: notify.Email, Enabled: true, Config: notify.Config{Recipients: []string{user.Email}},
	}, notify.Message{
		Kind: notify.Check, Brand: from, Envelope: envelope, Title: organization.Name, URL: in.Settings.StudioURL + "/settings/email", At: date.Now(r).In(zone),
		About: notify.About{Organization: &notify.Thing{ULID: organization.ULID, Name: organization.Name}},
	})

	return api.OK(struct {
		OK    bool    `json:"ok"`
		Error *string `json:"error"`
		To    string  `json:"to"`
	}{result.OK, result.Error, user.Email})
}

var (
	domainName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)
	hostName   = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.:-]{0,250}[A-Za-z0-9])?$`)
)

func readMail(r *web.Request) (*models.MailSettings, error) {
	data, err := read(r,
		input.F("senderName", "present|nullable|string|max:120", input.Matching(isLine)),
		input.F("replyTo", "present|nullable|email:rfc|max:255"),
		input.F("style", "required", input.In(models.MailStyles...)),
		input.F("domains", "present|array|max:100"),
		input.F("domains.*", "required|string|max:255"),
		input.F("server", "present|nullable|array:host,port,encryption,username,password,senderAddress"),
	)
	if err != nil {
		return nil, err
	}
	next := &models.MailSettings{SenderName: data.StringOrNil("senderName"), ReplyTo: data.StringOrNil("replyTo"), Style: data.String("style")}
	domains := []string{}
	for _, one := range data.Strings("domains") {
		one = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(one), "@"))
		if !domainName.MatchString(one) {
			return nil, refuseMail("domains", "domain", "A domain looks like example.com.")
		}
		if !slices.Contains(domains, one) {
			domains = append(domains, one)
		}
	}
	if len(domains) > 0 {
		next.Domains = new(db.NewJSON(domains))
	}
	if server, _ := data.Get("server"); server == nil {
		return next, nil
	}
	if data, err = data.Validate(r,
		input.F("server.host", "required|string|max:253", input.Matching(hostName.MatchString)),
		input.F("server.port", "required|integer|between:1,65535"),
		input.F("server.encryption", "required", input.In(models.MailTLS, models.MailStartTLS, models.MailOpen)),
		input.F("server.username", "sometimes|nullable|string|max:255"),
		input.F("server.password", "sometimes|nullable|string|max:1000"),
		input.F("server.senderAddress", "required|email:rfc|max:255"),
	); err != nil {
		return nil, err
	}
	next.Host, next.Port = data.StringOrNil("server.host"), data.IntOrNil("server.port")
	next.Encryption, next.SenderAddress = data.StringOrNil("server.encryption"), data.StringOrNil("server.senderAddress")
	if username := data.String("server.username"); username != "" {
		next.Username = &username
	}
	if services.From(r).Guard.CheckHost(r, *next.Host) != nil {
		return nil, refuseMail("server.host", "private", "The server resolves to a private or reserved network address.")
	}
	if next.Username == nil {
		return next, nil
	}
	if *next.Encryption == models.MailOpen {
		return nil, refuseMail("server.encryption", "open_password", "A password does not go through a connection that is not encrypted.")
	}
	if password := data.String("server.password"); password != "" {
		sealed, err := crypt.EncryptString(r, password)
		next.Password = &sealed

		return next, err
	}
	stored, err := mailroom.Of(r)
	if err != nil {
		return nil, err
	}
	// The one that is stored only goes to the server that it was typed for: whoever changes the
	// address would read it otherwise.
	if stored.Password == nil || *stored.Host != *next.Host || *stored.Port != *next.Port || *stored.Encryption != *next.Encryption ||
		stored.Username == nil || *stored.Username != *next.Username {
		return nil, refuseMail("server.password", "password_again", "Type the password of this server.")
	}
	next.Password = stored.Password

	return next, nil
}

func isLine(text string) bool { return !strings.ContainsAny(text, "\r\n") }

func refuseMail(field, reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string]string{"field": field, "reason": reason})
}
