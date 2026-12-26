package accounts

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/directory"
	"app/factors"
	"app/input"
	"app/mails"
	"app/models"
	"app/passkeys"
	"app/services"
	"app/signins"
)

func passkeyFailure(err error) error {
	switch {
	case errors.Is(err, passkeys.ErrRefused):
		return api.Fail(http.StatusUnprocessableEntity, api.AuthPasskeyRefused, "This passkey was not accepted.")
	case errors.Is(err, passkeys.ErrMost):
		return api.Fail(http.StatusConflict, api.AuthForbidden, "Remove a passkey before adding another.")
	case errors.Is(err, passkeys.ErrNoName):
		return api.Fail(http.StatusNotFound, api.AuthPasskeyRefused, "Passkeys need the studio to have a name, not an IP address.")
	}

	return err
}

// PasskeyQuestion is what the browser asks a device for.
func PasskeyQuestion(r *web.Request) *web.Response {
	options, sealed, err := passkeys.Ask(r)
	if err != nil {
		return web.Fail(passkeyFailure(err))
	}

	return api.OK(asked{sealed, options.Response})
}

type asked struct {
	Question string `json:"question"`
	Options  any    `json:"options"`
}

// LoginPasskey opens a session without another step: the device already checked the person.
func LoginPasskey(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("question", "required|string|max:4096"), input.F("credential", "required|string|max:16384"))
	if err != nil {
		return web.Fail(err)
	}
	user, err := passkeys.Check(r, data.String("question"), data.String("credential"))
	if err == nil && (user.DeactivatedAt != nil || user.DemoExpiresAt != nil || user.Service) {
		err = passkeys.ErrRefused
	}
	if err != nil {
		return web.Fail(passkeyFailure(err))
	}
	managed, err := directory.Manages(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if managed {
		return web.Fail(api.Fail(http.StatusForbidden, api.SSOUseOrganization, "The organization of this person decides how they sign in."))
	}

	return enter(r, signins.NewGuard(r, user.Email), user, models.ByPasskey)
}

type shownPasskey struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	CreatedAt  *string `json:"createdAt"`
	LastUsedAt *string `json:"lastUsedAt"`
}

func shown(key *models.Passkey) shownPasskey {
	return shownPasskey{key.ID, key.Name, api.Time(&key.CreatedAt), api.Time(key.LastUsedAt)}
}

// DecidesDoors tells whether the person decides what opens their account, such as passkeys.
// Whoever a directory put here signs in as their company says.
func DecidesDoors(r *web.Request, user *models.User) (bool, error) {
	if !hasFactor(user) {
		return false, nil
	}
	managed, err := directory.Manages(r, user.ID)

	return !managed, err
}

func IndexPasskeys(r *web.Request) *web.Response {
	user := r.User[models.User]()
	mine, err := DecidesDoors(r, user)
	if err != nil {
		return web.Fail(err)
	}
	keys, err := passkeys.Of(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	list := make([]shownPasskey, len(keys))
	for i := range keys {
		list[i] = shown(&keys[i])
	}

	return api.OK(struct {
		// Mine is false when it is up to who vouched for the person.
		Mine     bool           `json:"mine"`
		Passkeys []shownPasskey `json:"passkeys"`
	}{mine, list})
}

// BeginPasskey asks for all that signing in asks, since the new key opens the account alone.
func BeginPasskey(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if err := ProveAll(r, user); err != nil {
		return web.Fail(err)
	}
	options, sealed, err := passkeys.Begin(r, user)
	if err != nil {
		return web.Fail(passkeyFailure(err))
	}

	return api.OK(asked{sealed, options.Response})
}

// ProveAll asks for the password and, when it is on, for the code.
func ProveAll(r *web.Request, user *models.User) error {
	mine, err := DecidesDoors(r, user)
	if err != nil {
		return err
	}
	if !mine {
		return api.Fail(http.StatusForbidden, api.AuthForbidden, "This session cannot change what opens the account.")
	}
	factor, err := factors.Of(r, user.ID)
	if err != nil {
		return err
	}
	if factor != nil {
		_, err := prove(r, user)

		return err
	}
	data, err := input.Read(r)
	if err != nil {
		return err
	}
	data, err = data.Validate(r, passwordOf(user))
	if err != nil {
		return err
	}

	return again(r, user, data.String("currentPassword"))
}

func StorePasskey(r *web.Request) *web.Response {
	user := r.User[models.User]()
	mine, err := DecidesDoors(r, user)
	if err != nil {
		return web.Fail(err)
	}
	if !mine {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "This session cannot change what opens the account."))
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("name", "required|string|max:80"),
		input.F("question", "required|string|max:4096"), input.F("credential", "required|string|max:65536"))
	if err != nil {
		return web.Fail(err)
	}
	key, err := passkeys.Add(r, user, strings.TrimSpace(data.String("name")), data.String("question"), data.String("credential"))
	if err != nil {
		return web.Fail(passkeyFailure(err))
	}
	if err := passkeyChanged(r, user, models.PasskeyAdded, key.Name); err != nil {
		return web.Fail(err)
	}

	return api.Created(shown(key))
}

// RemovePasskey asks for nothing: it only takes a way in away, and a lost phone is urgent.
func RemovePasskey(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if err := OwnFactor(user); err != nil {
		return web.Fail(err)
	}
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(api.NotFound())
	}
	keys, err := passkeys.Of(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	for i := range keys {
		if keys[i].ID != id {
			continue
		}
		if err := model.Delete(r, &keys[i]); err != nil {
			return web.Fail(err)
		}
		if err := passkeyChanged(r, user, models.PasskeyRemoved, keys[i].Name); err != nil {
			return web.Fail(err)
		}

		return web.NoContent()
	}

	return web.Fail(api.NotFound())
}

func passkeyChanged(r *web.Request, user *models.User, what models.Outcome, name string) error {
	if err := signins.Record(r, &user.ID, user.Method, what, nil); err != nil {
		return err
	}
	if settings := services.From(r).Settings; settings.SendsEmail {
		from, err := appearance.DoorstepMail(r)
		if err != nil {
			return err
		}

		return mails.Passkey(r, from, user, what == models.PasskeyAdded, name, date.Now(r), settings.StudioURL)
	}

	return nil
}
