package signon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/attributes"
	"app/directory"
	"app/input"
	"app/models"
	"app/saml"
	"app/services"
	"app/signins"
	"app/tenant"
	"app/tokens"
)

// Metadata is what the administrator of the provider uploads there.
func Metadata(r *web.Request) *web.Response {
	connection, err := byAddress(r)
	if err != nil {
		return web.Fail(err)
	}
	if connection == nil {
		return web.Text("Not found").WithStatus(http.StatusNotFound)
	}
	ours := connection.Addresses(services.From(r).Settings.URL)
	service := saml.Service{
		EntityID: ours.EntityID, ACS: ours.ACS, Logout: ours.Logout, NameIDFormat: connection.NameIDFormat,
		SignsRequests: connection.SignAuthnRequests, WantsSigned: connection.WantAssertionsSigned,
	}
	if connection.SPCertificate != nil {
		if service.Certificate, err = saml.ParseCertificate(*connection.SPCertificate); err != nil {
			return web.Fail(err)
		}
	}

	return web.Text(service.Metadata()).
		WithHeader("Content-Type", "application/samlmetadata+xml").
		WithHeader("Content-Disposition", `inline; filename="mad-dash-sp-metadata.xml"`)
}

// samlHandshake is what the browser keeps while the person is at the provider.
type samlHandshake struct {
	Connection string    `json:"connection"`
	Request    string    `json:"request"`
	RelayState string    `json:"relayState"`
	Until      time.Time `json:"until"`
}

const samlCookie = "md_saml"

// The answer is a form sent from the site of the provider. Browsers only send along the
// cookies that say so, and only over TLS.
func samlHandshakeCookie(value string, seconds int) *http.Cookie {
	return &http.Cookie{
		Name: samlCookie, Value: value, MaxAge: seconds, Path: "/api/v1/auth/saml",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode,
	}
}

// Login sends the browser to the provider of one organization.
func Login(r *web.Request) *web.Response {
	connection, err := byAddress(r)
	if err != nil {
		return web.Fail(err)
	}
	if connection == nil || !connection.Usable() {
		return back(r, "error", api.SSODisabled)
	}
	settings := services.From(r).Settings
	ours := connection.Addresses(settings.URL)
	now := date.Now(r)
	request := saml.NewRequest(ours.EntityID, ours.ACS, connection.NameIDFormat, *connection.IDPSSOURL, now)

	content, err := json.Marshal(samlHandshake{connection.ULID, request.ID, request.RelayState, now.Add(settings.SAMLHandshake)})
	if err != nil {
		return web.Fail(err)
	}
	sealed, err := crypt.EncryptString(r, string(content))
	if err != nil {
		return web.Fail(err)
	}
	cookie := samlHandshakeCookie(sealed, int(settings.SAMLHandshake.Seconds()))

	if connection.RequestBinding == "post" {
		page, err := request.Page()
		if err != nil {
			return web.Fail(err)
		}

		return web.HTML(page).WithCookie(cookie).WithHeader("Cache-Control", "no-store").
			WithHeader("X-Frame-Options", "DENY").WithHeader("Content-Security-Policy", saml.Policy)
	}
	trust, err := connection.Trust(r, settings.URL)
	if err != nil {
		return failed(r, err)
	}
	if !connection.SignAuthnRequests {
		trust.Key = nil
	} else if trust.Key == nil {
		return failed(r, errors.New("the requests have to be signed, and there is no key to do it"))
	}
	address, err := request.Address(trust.Key)
	if err != nil {
		return failed(r, err)
	}

	return web.Redirect(address).WithCookie(cookie).WithHeader("Cache-Control", "no-store")
}

// Consume receives the answer of the provider. It comes from another site, so nothing
// about the request can be trusted, only what is signed in it.
func Consume(r *web.Request) *web.Response {
	connection, err := byAddress(r)
	if err != nil {
		return web.Fail(err)
	}
	if connection == nil || !connection.Usable() {
		return back(r, "error", api.SSODisabled)
	}
	forget := samlHandshakeCookie("", -1)
	data, err := input.Read(r)
	if err != nil {
		return failed(r, err).WithCookie(forget)
	}
	token, err := enter(r, connection, data.String("SAMLResponse"), started(r, connection, data.String("RelayState")))
	if err != nil {
		return failed(r, err).WithCookie(forget)
	}

	return back(r, "token", token).WithCookie(forget)
}

// started returns what the answer has to be for. Without a sign-in that this browser
// started, that is nothing, and only some connections take it.
func started(r *web.Request, connection *models.SsoConnection, relayState string) saml.Answers {
	var kept samlHandshake
	if content, err := crypt.DecryptString(r, r.CookieValue(samlCookie)); err == nil {
		// One that cannot be read is the same as none.
		_ = json.Unmarshal([]byte(content), &kept)
	}
	if kept.Connection == connection.ULID && kept.RelayState != "" && kept.RelayState == relayState && date.Now(r).Before(kept.Until) {
		return saml.AnswersTo(kept.Request)
	}
	if connection.AllowIDPInitiated {
		return saml.Unsolicited
	}

	return func(string) error {
		return errors.New("this browser did not start signing in, and the connection does not take answers without it")
	}
}

func enter(r *web.Request, connection *models.SsoConnection, response string, answers saml.Answers) (string, error) {
	trust, err := connection.Trust(r, services.From(r).Settings.URL)
	if err != nil {
		return "", err
	}
	now := date.Now(r)
	said, err := trust.Read(response, answers, now)
	if err != nil {
		return "", err
	}
	// Remembered for as long as it would be accepted.
	first, err := cache.Add(r, "md-dash:saml:"+connection.ULID+":"+said.ID, true, said.Until.Sub(now)+time.Second)
	if err != nil {
		return "", err
	}
	if !first {
		return "", errors.New("the assertion was already used")
	}
	names := connection.Attributes()
	person := directory.PersonOf(said, names)
	if person.Email == "" {
		return "", errors.New("the assertion has no email address")
	}

	ctx := tenant.WithOrganization(r, connection.Organization)

	return directory.Change(ctx, func(ctx context.Context) (string, error) {
		user, err := directory.SignIn(ctx, directory.Provider{Source: models.SAML, Adds: connection.JITProvisioning, Role: connection.Role}, person, said.Values(names.Groups))
		if err != nil {
			return "", err
		}
		if err := attributes.Set(ctx, user.ID, models.SAML, attributes.From(names.Others, said.Values)); err != nil {
			return "", err
		}
		if err := model.Update(ctx, connection, db.Values{"last_login_at": now}); err != nil {
			return "", err
		}

		// This provider answers for one organization. If the person is in others too, their
		// session here does not open those.
		return signins.StartSAML(r.WithContext(ctx), user, connection.OrganizationID, models.ProviderSession{Connection: connection.ULID, Subject: said.Subject})
	})
}

// Leave is where the provider sends the browser of somebody who left there, or in another of
// its services. It also gets the answer to what directory.Farewell asked, which changes nothing here.
func Leave(r *web.Request) *web.Response {
	connection, err := byAddress(r)
	if err != nil {
		return web.Fail(err)
	}
	home := web.Redirect(services.From(r).Settings.StudioURL+"/login").WithHeader("Cache-Control", "no-store")
	if connection == nil || !connection.Usable() {
		return home
	}
	trust, err := connection.Trust(r, services.From(r).Settings.URL)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return home
	}
	if !data.Has("SAMLRequest") {
		return home
	}
	now := date.Now(r)
	var asked *saml.Logout
	if r.Method == http.MethodPost {
		asked, err = trust.ReadLogoutForm(data.String("SAMLRequest"), data.String("RelayState"), now)
	} else {
		asked, err = trust.ReadLogoutQuery(r.URL.RawQuery, now)
	}
	if err != nil {
		slog.WarnContext(r, "The request of a provider to end a session was refused.", "error", err)

		return home
	}
	// The same request again would end a session that began after it.
	first, err := cache.Add(r, "md-dash:saml:leave:"+connection.ULID+":"+asked.ID, true, asked.Until.Sub(now)+time.Second)
	if err != nil {
		return web.Fail(err)
	}
	if first {
		if err := tokens.RevokeProvider(r, connection.ULID, asked.NameID, asked.Sessions); err != nil {
			return web.Fail(err)
		}
	}
	if connection.IDPSLOURL == nil {
		return home
	}
	to, err := asked.Answer(trust.EntityID, *connection.IDPSLOURL, now).Address(trust.Key)
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(to).WithHeader("Cache-Control", "no-store")
}

// byAddress finds the connection named in the address, or nil.
func byAddress(r *web.Request) (*models.SsoConnection, error) {
	found, err := tenant.Unscoped[models.SsoConnection]("the address says which one, and nobody is signed in yet").
		WhereEq("ulid", r.PathValue("connection")).
		WhereIn("organization_id", db.Table("organizations").WhereNull("deleted_at").Select("id")).
		With("organization").First(r)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &found, err
}
