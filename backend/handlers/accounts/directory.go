package accounts

import (
	"context"
	"log/slog"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/attributes"
	"app/directory"
	"app/input"
	"app/models"
	"app/services"
	"app/tenant"
)

var captchaField = input.F("captcha", "sometimes|nullable|string|max:8192")

// person asks the service, if there is one, whether it is a person who filled in the form.
func person(r *web.Request, data input.Data) error {
	captcha := services.From(r).Settings.Captcha
	if !captcha.Enabled() {
		return nil
	}
	ok, err := captcha.Check(r, data.String("captcha"))
	if err != nil {
		slog.ErrorContext(r, "The captcha could not be checked.", "error", err)

		return api.Fail(http.StatusServiceUnavailable, api.AuthCaptchaUnavailable, "The captcha could not be checked. Try again later.")
	}
	if !ok {
		return api.Fail(http.StatusUnprocessableEntity, api.AuthCaptchaRefused, "Confirm that you are not a robot.")
	}

	return nil
}

// inDirectory finds the member whose password in the LDAP directory this is, or nil. It is
// asked about every login that did not work here, or the time would tell who has a password.
func inDirectory(r *web.Request, login, password string) (*models.User, error) {
	client := services.From(r).LDAP
	if !client.Enabled() {
		return nil, nil
	}
	known, err := client.Check(login, password)
	if err != nil {
		slog.ErrorContext(r, "The LDAP directory could not be asked.", "error", err)

		return nil, api.Fail(http.StatusServiceUnavailable, api.AuthDirectoryUnavailable, "The directory of the company does not answer. Try again later.")
	}
	if known == nil {
		return nil, nil
	}
	refused := func(why any) (*models.User, error) {
		slog.WarnContext(r, "Somebody of the LDAP directory was refused.", "error", why)

		return nil, nil
	}
	if known.Email == "" {
		return refused("the entry has no email address")
	}
	organization, err := model.Query[models.Organization]().WhereNull("deleted_at").WhereEq("slug", client.Organization()).First(r)
	if db.IsNotFound(err) {
		return refused("MD_LDAP_ORGANIZATION is no organization")
	}
	if err != nil {
		return nil, err
	}

	user, err := directory.Change(tenant.WithOrganization(r, &organization), func(ctx context.Context) (*models.User, error) {
		user, err := directory.SignIn(ctx, directory.Provider{Source: models.LDAP, Adds: true, Role: client.Role},
			directory.Person{Email: known.Email, Name: known.Name}, known.Groups)
		if err != nil {
			return nil, err
		}

		return user, attributes.Set(ctx, user.ID, models.LDAP, known.Attributes)
	})
	if directory.IsRefusal(err) {
		return refused(err)
	}

	return user, err
}
