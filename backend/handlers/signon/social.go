package signon

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"go.laravel.com/auth/social"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/directory"
	"app/factors"
	"app/handlers/accounts"
	"app/models"
	"app/oidc"
	"app/referrals"
	"app/services"
	"app/signins"
)

var methods = map[social.Provider]models.Method{
	social.Google: models.ByGoogle, social.Microsoft: models.ByMicrosoft, social.GitHub: models.ByGitHub,
}

// clientOf returns the program that this installation registered at a provider, or nil.
func clientOf(ctx context.Context, provider social.Provider) *config.OAuthClient {
	settings := config.From(ctx).Social
	registered := map[social.Provider]*config.OAuthClient{
		social.Google: settings.Google, social.Microsoft: settings.Microsoft, social.GitHub: settings.GitHub,
	}[provider]
	if registered == nil || registered.ClientID == "" || registered.ClientSecret == "" {
		return nil
	}
	client := *registered
	client.RedirectURI = cmp.Or(client.RedirectURI, services.From(ctx).Settings.URL+"/api/v1/auth/social/"+string(provider)+"/callback")

	return &client
}

func offered(ctx context.Context) []social.Provider {
	var found []social.Provider
	for _, provider := range []social.Provider{social.Google, social.Microsoft, social.GitHub} {
		if clientOf(ctx, provider) != nil {
			found = append(found, provider)
		}
	}

	return found
}

// RedirectSocial sends the browser to Google, Microsoft or GitHub.
func RedirectSocial(r *web.Request) *web.Response {
	provider := social.Provider(r.PathValue("provider"))
	client := clientOf(r, provider)
	if client == nil {
		return back(r, "error", api.SSODisabled)
	}
	// The cookie has to be of the host that the provider comes back to: see Redirect.
	callback, err := url.Parse(client.RedirectURI)
	if err != nil {
		return web.Fail(err)
	}
	referral := r.URL.Query().Get(referrals.Param)
	if r.Hostname() != callback.Hostname() && !r.URL.Query().Has("here") {
		return web.Redirect(strings.TrimSuffix(client.RedirectURI, "callback") + "redirect?" + url.Values{"here": {"1"}, referrals.Param: {referral}}.Encode())
	}

	options := social.Options{Client: client}
	if provider != social.GitHub {
		// Many people have one account of theirs and one of the company in the same browser.
		options.Params = url.Values{"prompt": {"select_account"}}
	}

	answer := social.RedirectWith(r, provider, options).WithHeader("Cache-Control", "no-store")
	if referral != "" && len(referral) <= 64 && services.From(r).Settings.Referrals {
		answer = answer.WithCookie(&http.Cookie{
			Name: referralCookie, Value: referral, MaxAge: 3600, Path: callback.Path,
			HttpOnly: true, Secure: callback.Scheme == "https", SameSite: http.SameSiteLaxMode,
		})
	}

	return answer
}

// referralCookie keeps the code of who brought the person while they are at the provider.
const referralCookie = "md_referral"

type referralKey struct{}

func referralOf(ctx context.Context) string {
	code, _ := ctx.Value(referralKey{}).(string)

	return code
}

var (
	errUnverified = errors.New("the provider does not say that the address is of this person")
	errManaged    = errors.New("the organization of this person decides how they sign in")
)

// CallbackSocial receives the browser back.
func CallbackSocial(r *web.Request) *web.Response {
	provider := social.Provider(r.PathValue("provider"))
	client := clientOf(r, provider)
	if client == nil {
		return back(r, "error", api.SSODisabled)
	}
	profile, err := social.UserWith(r, provider, social.Options{Client: client})
	if errors.Is(err, social.ErrDenied) {
		return back(r, "error", api.SSOCancelled)
	}
	if err != nil {
		return failed(r, err)
	}

	method := methods[provider]
	type entrance struct{ token, challenge string }
	opened, err := db.TransactionValue(r, func(ctx context.Context) (entrance, error) {
		user, err := socialAccount(context.WithValue(ctx, referralKey{}, r.CookieValue(referralCookie)), method, profile)
		if err != nil {
			return entrance{}, err
		}
		r := r.WithContext(ctx)
		// Nobody here knows whether the account at the provider has a second step.
		challenge, err := accounts.Challenge(r, user, method)
		if challenge != "" || err != nil {
			return entrance{challenge: challenge}, err
		}
		token, err := signins.Start(r, user, method, nil)

		return entrance{token: token}, err
	})
	switch {
	case errors.Is(err, errStranger):
		return back(r, "error", api.SSONoAccount)
	case errors.Is(err, errUnverified):
		return back(r, "error", api.SSOEmailUnverified)
	case errors.Is(err, errManaged):
		return back(r, "error", api.SSOUseOrganization)
	case err != nil:
		return failed(r, err)
	case opened.challenge != "":
		return back(r, "challenge", opened.challenge)
	}

	return back(r, "token", opened.token)
}

// socialAccount finds the person by their id at the provider. The first time it goes by the
// address, which only counts when the provider checked it: otherwise anybody could write
// the address of somebody else there.
func socialAccount(ctx context.Context, method models.Method, profile *social.Profile) (*models.User, error) {
	known, err := model.Query[models.SocialAccount]().WhereEq("provider", method).WhereEq("provider_id", profile.ID).With("user").First(ctx)
	if err == nil {
		if known.User.DeactivatedAt != nil || known.User.DemoExpiresAt != nil || known.User.Service {
			return nil, errRefused
		}

		return known.User, managed(ctx, known.User)
	}
	if !db.IsNotFound(err) {
		return nil, err
	}

	email := strings.ToLower(profile.VerifiedEmail())
	if email == "" || profile.ID == "" {
		return nil, errUnverified
	}
	if user, err := halfway(ctx, email); user != nil || err != nil {
		return user, err
	}
	name := []rune(cmp.Or(strings.TrimSpace(profile.Name), profile.Nickname, strings.Split(email, "@")[0]))
	user, err := account(ctx, oidc.Identity{Email: email, Name: string(name[:min(len(name), 255)])}, services.From(ctx).Settings.SocialSignUp)
	if err != nil {
		return nil, err
	}
	if err := managed(ctx, user); err != nil {
		return nil, err
	}

	return user, model.Create(ctx, &models.SocialAccount{UserID: user.ID, Provider: method, ProviderID: profile.ID, CreatedAt: date.Now(ctx)})
}

// halfway finds who still has to give the code of their second factor. Until then nothing
// changes in the account: who only reads the emails of somebody must not take their password
// away, nor leave an account of their own linked to it.
func halfway(ctx context.Context, email string) (*models.User, error) {
	found, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", email).Limit(2).Get(ctx)
	if err != nil || len(found) != 1 {
		return nil, err
	}
	user := &found[0]
	factor, err := factors.Of(ctx, user.ID)
	if factor == nil || err != nil {
		return nil, err
	}
	if user.DeactivatedAt != nil {
		return nil, errRefused
	}

	return user, managed(ctx, user)
}

func managed(ctx context.Context, user *models.User) error {
	found, err := directory.Manages(ctx, user.ID)
	if found {
		return errManaged
	}

	return err
}
