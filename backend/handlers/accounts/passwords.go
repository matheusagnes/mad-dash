package accounts

import (
	"net/http"

	"go.laravel.com/hash"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/engine/ordered"
	"app/input"
	"app/mails"
	"app/models"
	"app/passwords"
	"app/services"
	"app/signins"
)

// ForgotPassword answers the same whether the address has an account or not.
func ForgotPassword(r *web.Request) *web.Response {
	if !services.From(r).Settings.SendsEmail {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthResetUnavailable,
			"This installation sends no email. Ask an administrator for a new password."))
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("email", "required|email|max:255"), captchaField)
	if err != nil {
		return web.Fail(err)
	}
	if err := person(r, data); err != nil {
		return web.Fail(err)
	}
	if _, err := queue.Dispatch(r, passwords.SendLink{Email: data.String("email")}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// ResetPassword takes the secret of a link that was sent.
func ResetPassword(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("token", "required|string|max:100"), input.F("password", passwords.Rules(r)...))
	if err != nil {
		return web.Fail(err)
	}
	user, err := passwords.UseLink(r, data.String("token"), data.String("password"))
	if err != nil {
		return web.Fail(err)
	}
	if err := signins.NewGuard(r, user.Email).Forget(); err != nil {
		return web.Fail(err)
	}

	return changed(r, user)
}

// UpdatePassword ends the other sessions, and not the one it is asked in.
func UpdatePassword(r *web.Request) *web.Response {
	user := r.User[models.User]()
	if !mayDecide(user) {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "This session cannot change a password."))
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("currentPassword", "required|string"), input.F("password", passwords.Rules(r)...))
	if err != nil {
		return web.Fail(err)
	}
	if err := confirm(r, user, "currentPassword", data.String("currentPassword")); err != nil {
		return web.Fail(err)
	}
	if err := passwords.Set(r, user, data.String("password"), user.SessionID); err != nil {
		return web.Fail(err)
	}

	return changed(r, user)
}

// confirm asks a person who is in for the password again. Whoever finds a session open
// does not get to guess it.
func confirm(r *web.Request, user *models.User, field, password string) error {
	guard := signins.NewGuard(r, user.Email)
	if err := guard.Attempt(); err != nil {
		return err
	}
	if !hash.From(r).CheckLogin(password, user.Password) {
		wrong := &ordered.Map{}
		wrong.Set(field, []any{"current_password"})

		return api.Invalid(wrong)
	}

	return guard.Forget()
}

func changed(r *web.Request, user *models.User) *web.Response {
	if settings := services.From(r).Settings; settings.SendsEmail {
		from, err := appearance.DoorstepMail(r)
		if err == nil {
			err = mails.PasswordChanged(r, from, user, settings.StudioURL)
		}
		if err != nil {
			return web.Fail(err)
		}
	}

	return web.NoContent()
}
