package signon

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"go.laravel.com/auth/social"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/handlers/accounts"
	"app/mails"
	"app/models"
	"app/passkeys"
	"app/services"
	"app/signins"
)

var titles = map[social.Provider]string{social.Google: "Google", social.Microsoft: "Microsoft", social.GitHub: "GitHub"}

type shownProvider struct {
	Provider social.Provider `json:"provider"`
	// Opens is false after the person refused it.
	Opens bool `json:"opens"`
	// Email and LinkedAt are of the account there. Without them, any whose checked address is the
	// one of the person opens the account.
	Email    *string `json:"email"`
	LinkedAt *string `json:"linkedAt"`
}

// IndexProviders are the ones that this installation offers, and what each one opens.
func IndexProviders(r *web.Request) *web.Response {
	user := r.User[models.User]()
	mine, err := accounts.DecidesDoors(r, user)
	if err != nil {
		return web.Fail(err)
	}
	linked, err := model.Query[models.SocialAccount]().WhereEq("user_id", user.ID).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	list := []shownProvider{}
	for _, provider := range offered(r) {
		one := shownProvider{Provider: provider, Opens: !user.Refuses(methods[provider])}
		found := false
		for _, account := range linked {
			if account.Provider == methods[provider] {
				one.Email, one.LinkedAt = account.Email, api.Time(&account.CreatedAt)
				list, found = append(list, one), true
			}
		}
		if !found {
			list = append(list, one)
		}
	}

	return api.OK(struct {
		// Mine is false when it is up to who vouched for the person.
		Mine      bool            `json:"mine"`
		Providers []shownProvider `json:"providers"`
	}{mine, list})
}

func offeredIn(r *web.Request) (social.Provider, error) {
	provider := social.Provider(r.PathValue("provider"))
	if !slices.Contains(offered(r), provider) {
		return "", api.NotFound()
	}

	return provider, nil
}

// RefuseProvider keeps a provider from opening the account, and ends what it opened. It asks for
// nothing, since it only takes a way in away, but never the last one.
func RefuseProvider(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if err := accounts.OwnFactor(user); err != nil {
		return web.Fail(err)
	}
	provider, err := offeredIn(r)
	if err != nil {
		return web.Fail(err)
	}
	method := methods[provider]
	var which string
	err = db.Transaction(r, func(ctx context.Context) error {
		// Alone: two at once could each leave the other as the only way in.
		locked, err := model.Query[models.User]().WhereEq("id", user.ID).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		if locked.Refuses(method) {
			return nil
		}
		linked, err := model.Query[models.SocialAccount]().WhereEq("user_id", user.ID).Get(ctx)
		if err != nil {
			return err
		}
		if err := anotherWay(ctx, &locked, linked, method); err != nil {
			return err
		}
		for _, account := range linked {
			if account.Provider == method && account.Email != nil {
				which = *account.Email
			}
		}
		if _, err := model.Query[models.SocialAccount]().WhereEq("user_id", user.ID).WhereEq("provider", method).Delete(ctx); err != nil {
			return err
		}
		refused := []models.Method{method}
		if locked.RefusedProviders != nil {
			refused = append(refused, locked.RefusedProviders.V...)
		}
		if err := model.Update(ctx, &locked, db.Values{"refused_providers": db.NewJSON(refused)}); err != nil {
			return err
		}
		// Whoever has the account there may be in here too. Who asks stays.
		_, err = model.Query[models.AccessToken]().WhereEq("user_id", user.ID).WhereEq("method", method).WhereNe("id", user.SessionID).Delete(ctx)
		if err != nil {
			return err
		}

		return signins.Record(r.WithContext(ctx), &user.ID, user.Method, models.ProviderRefused, nil)
	})
	if err != nil {
		return web.Fail(err)
	}
	if err := tellProvider(r, user, provider, false, which); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// anotherWay refuses to leave somebody outside.
func anotherWay(ctx context.Context, user *models.User, linked []models.SocialAccount, but models.Method) error {
	if user.HasPassword() || services.From(ctx).OIDC.Enabled() {
		return nil
	}
	for _, account := range linked {
		for _, provider := range offered(ctx) {
			if account.Provider != but && account.Provider == methods[provider] {
				return nil
			}
		}
	}
	keys, err := passkeys.Of(ctx, user.ID)
	if err != nil || len(keys) > 0 {
		return err
	}

	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Nothing else opens this account.",
		map[string][]string{"provider": {"only_way_in"}})
}

// AllowProvider undoes RefuseProvider. The next sign-in there links the account again, so it asks
// for all that adding a passkey asks.
func AllowProvider(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if err := accounts.ProveAll(r, user); err != nil {
		return web.Fail(err)
	}
	provider, err := offeredIn(r)
	if err != nil {
		return web.Fail(err)
	}
	method := methods[provider]
	changed := false
	err = db.Transaction(r, func(ctx context.Context) error {
		locked, err := model.Query[models.User]().WhereEq("id", user.ID).LockForUpdate().First(ctx)
		if err != nil || !locked.Refuses(method) {
			return err
		}
		changed = true
		left := slices.DeleteFunc(locked.RefusedProviders.V, func(one models.Method) bool { return one == method })
		if err := model.Update(ctx, &locked, db.Values{"refused_providers": db.NewJSON(left)}); err != nil {
			return err
		}

		return signins.Record(r.WithContext(ctx), &user.ID, user.Method, models.ProviderAllowed, nil)
	})
	if err == nil && changed {
		err = tellProvider(r, user, provider, true, user.Email)
	}
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// tellProvider writes to the person, for whom it may be news.
func tellProvider(ctx context.Context, user *models.User, provider social.Provider, opens bool, email string) error {
	settings := services.From(ctx).Settings
	if !settings.SendsEmail {
		return nil
	}
	from, err := appearance.DoorstepMail(ctx)
	if err != nil {
		return err
	}

	return mails.Provider(ctx, from, user, opens, titles[provider]+" · "+cmp.Or(email, user.Email), date.Now(ctx), settings.StudioURL)
}
