// Package signon signs people in with an identity provider. Browsers come here by
// themselves, so what goes wrong is told to the studio, in the address they are sent to.
package signon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/auth/social"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/attributes"
	"app/captcha"
	"app/handlers/accounts"
	"app/handlers/invitations"
	"app/models"
	"app/oidc"
	"app/passkeys"
	"app/services"
	"app/signins"
	"app/tenant"
	"app/tokens"
)

type samlOption struct {
	Name     string `json:"name"`
	LoginURL string `json:"loginUrl"`
}

// Options tells the sign-in page which buttons to show.
func Options(r *web.Request) *web.Response {
	settings := services.From(r).Settings
	saml := []samlOption{}
	if settings.SAMLOnLogin {
		connections, err := tenant.Unscoped[models.SsoConnection]("the sign-in page shows a button for each organization").
			WhereEq("enabled", true).
			WhereIn("organization_id", db.Table("organizations").WhereNull("deleted_at").Select("id")).
			With("organization").OrderBy("id").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		for i := range connections {
			if c := &connections[i]; c.Usable() {
				saml = append(saml, samlOption{c.Organization.Name, c.Addresses(settings.URL).Login})
			}
		}
	}

	keys, err := passkeys.Offered(r)
	if err != nil {
		return web.Fail(err)
	}
	door, err := appearance.Doorstep(r)
	if err != nil {
		return web.Fail(err)
	}
	var brand *models.BrandSummary
	if door != nil {
		brand = door.Brand().Summary()
	}

	return api.OK(struct {
		Enabled             bool         `json:"enabled"`
		Label               string       `json:"label"`
		RegistrationEnabled bool         `json:"registrationEnabled"`
		Referrals           bool         `json:"referrals,omitzero"`
		SAML                []samlOption `json:"saml"`
		// PasswordReset is false when there is no email to send the link in.
		PasswordReset bool `json:"passwordReset"`
		PasswordMin   int  `json:"passwordMin"`
		// Social are the providers that anybody may have an account at.
		Social []social.Provider `json:"social,omitempty"`
		// Passkeys is whether anybody has one.
		Passkeys bool           `json:"passkeys,omitzero"`
		Captcha  *captchaOption `json:"captcha,omitzero"`
		// Brand is of the organization of the whole installation, and is left out without one.
		Brand *models.BrandSummary `json:"brand,omitzero"`
	}{services.From(r).OIDC.Enabled(), settings.OIDCLabel, settings.RegistrationEnabled, settings.Referrals, saml, settings.SendsEmail, settings.Passwords.Min, offered(r), keys, captchaOf(settings.Captcha), brand})
}

type captchaOption struct {
	Provider string `json:"provider"`
	SiteKey  string `json:"siteKey"`
}

func captchaOf(settings captcha.Settings) *captchaOption {
	if !settings.Enabled() {
		return nil
	}

	return &captchaOption{settings.Provider, settings.SiteKey}
}

const handshakeCookie = "md_oidc"

func handshake(r *web.Request, value string, seconds int) *http.Cookie {
	callback, _ := url.Parse(services.From(r).OIDC.Callback())

	return &http.Cookie{
		Name: handshakeCookie, Value: value, MaxAge: seconds, Path: callback.Path,
		HttpOnly: true, Secure: callback.Scheme == "https", SameSite: http.SameSiteLaxMode,
	}
}

// Redirect sends the browser to the provider.
func Redirect(r *web.Request) *web.Response {
	client := services.From(r).OIDC
	if !client.Enabled() {
		return web.Fail(api.Fail(http.StatusNotFound, api.SSODisabled, "Single sign-on is not configured on this instance."))
	}
	// The cookie has to be of the host the provider comes back to. The mark avoids a loop
	// behind a proxy that hides the name of the host.
	callback, err := url.Parse(client.Callback())
	if err != nil {
		return web.Fail(err)
	}
	if r.Hostname() != callback.Hostname() && !r.URL.Query().Has("here") {
		return web.Redirect(strings.TrimSuffix(client.Callback(), "callback") + "redirect?here=1")
	}

	now := date.Now(r)
	lasts := services.From(r).Settings.OIDCHandshake
	address, started, err := client.Start(r, now.Add(lasts), now)
	if err != nil {
		return failed(r, err)
	}
	content, err := json.Marshal(started)
	if err != nil {
		return web.Fail(err)
	}
	sealed, err := crypt.EncryptString(r, string(content))
	if err != nil {
		return web.Fail(err)
	}

	return web.Redirect(address).WithCookie(handshake(r, sealed, int(lasts.Seconds()))).WithHeader("Cache-Control", "no-store")
}

// Callback receives the browser back.
func Callback(r *web.Request) *web.Response {
	client := services.From(r).OIDC
	if !client.Enabled() {
		return back(r, "error", api.SSODisabled)
	}
	var started oidc.Handshake
	if sealed := r.CookieValue(handshakeCookie); sealed != "" {
		// One that cannot be read is the same as none.
		if content, err := crypt.DecryptString(r, sealed); err == nil {
			_ = json.Unmarshal([]byte(content), &started)
		}
	}
	forget := handshake(r, "", -1)

	identity, err := client.Finish(r, r.URL.Query(), started, date.Now(r))
	if err != nil {
		return failed(r, err).WithCookie(forget)
	}
	token, err := db.TransactionValue(r, func(ctx context.Context) (string, error) {
		user, err := account(ctx, identity, true)
		if err != nil {
			return "", err
		}
		if err := attributes.SetEverywhere(ctx, user.ID, models.OIDC, identity.Attributes); err != nil {
			return "", err
		}

		return signins.Start(r.WithContext(ctx), user, models.ByOIDC, nil)
	})
	if err != nil {
		return failed(r, err).WithCookie(forget)
	}

	return back(r, "token", token).WithCookie(forget)
}

var (
	errRefused  = errors.New("the account of this address cannot be used")
	errStranger = errors.New("nobody here has this address, and it was not invited")
)

// account finds who the provider vouched for, or opens an account for them: in the
// organization that invited them, or else in a new one, if strangers are welcome.
func account(ctx context.Context, identity oidc.Identity, strangers bool) (*models.User, error) {
	existing, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", identity.Email).LockForUpdate().Limit(2).Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(existing) == 0 {
		return open(ctx, identity, strangers)
	}
	user := &existing[0]
	// Two accounts whose addresses only differ in the case could be of two people.
	if len(existing) > 1 || user.DeactivatedAt != nil || user.DemoExpiresAt != nil || user.Service {
		return nil, errRefused
	}
	if user.EmailVerifiedAt != nil {
		return user, nil
	}

	// Signing up does not check the address, so somebody else could have made the account
	// and be waiting for its owner. From here on it only opens for who has the address.
	user.Password, user.RefusedProviders = "", nil
	if err := tokens.RevokeAll(ctx, user.ID); err != nil {
		return nil, err
	}
	if err := passkeys.Forget(ctx, user.ID); err != nil {
		return nil, err
	}

	now := date.Now(ctx)
	user.EmailVerifiedAt = &now

	return user, model.Save(ctx, user)
}

func open(ctx context.Context, identity oidc.Identity, strangers bool) (*models.User, error) {
	now := date.Now(ctx)
	user := &models.User{Name: identity.Name, Email: identity.Email, EmailVerifiedAt: &now, Locale: "en"}
	name := []rune(identity.Name)
	owner := string(name[:min(len(name), 200)]) // the name of the organization has to fit too
	workspace := owner + "'s workspace"
	switch language, _, _ := strings.Cut(strings.ReplaceAll(identity.Locale, "_", "-"), "-"); strings.ToLower(language) {
	case "pt":
		user.Locale, workspace = "pt-BR", "Espaço de "+owner
	case "es":
		user.Locale, workspace = "es", "Espacio de "+owner
	case "fr":
		user.Locale, workspace = "fr", "Espace de "+owner
	}
	invitation, err := invitations.Pending(ctx, identity.Email)
	if err != nil {
		return nil, err
	}
	if invitation == nil && !strangers {
		return nil, errStranger
	}
	if invitation == nil {
		return user, accounts.Open(ctx, user, workspace, owner+"-workspace", referralOf(ctx))
	}
	if err := model.Create(ctx, user); err != nil {
		return nil, err
	}

	return user, invitations.Join(ctx, invitation, user)
}

// failed keeps the reason in the log. Whoever tries to get in would learn from it.
func failed(r *web.Request, err error) *web.Response {
	slog.WarnContext(r, "Single sign-on failed.", "error", err)

	return back(r, "error", api.SSOFailed)
}

// back returns to the studio, and never to an address the request chose. The part after #
// does not reach any server, so the token is in no log.
func back(r *web.Request, name, value string) *web.Response {
	return web.Redirect(services.From(r).Settings.StudioURL+"/sso/callback#"+name+"="+url.PathEscape(value)).
		WithHeader("Cache-Control", "no-store")
}
