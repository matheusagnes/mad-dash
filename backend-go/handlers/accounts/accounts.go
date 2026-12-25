// Package accounts signs people up, in and out.
package accounts

import (
	"context"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/input"
	"app/models"
	"app/services"
	"app/tokens"
)

type session struct {
	Token     string       `json:"token"`
	TokenType string       `json:"tokenType"`
	User      *models.User `json:"user"`
}

func Register(r *web.Request) *web.Response {
	if !services.From(r).Settings.RegistrationEnabled {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthRegistrationClosed,
			"New workspaces are disabled. Ask an administrator for an invitation."))
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:255"),
		input.F("email", "required|email|max:255", input.Unique("users", "email", nil, nil)),
		input.F("password", "required|string|min:8"),
		input.F("organizationName", "required|string|max:255"),
		input.F("locale", "sometimes|string|max:8"),
	)
	if err != nil {
		return web.Fail(err)
	}

	created, err := db.TransactionValue(r, func(ctx context.Context) (session, error) {
		name := data.String("organizationName")
		slug, err := models.OrganizationSlug(ctx, name)
		if err != nil {
			return session{}, err
		}
		organization := models.Organization{Name: name, Slug: slug}
		if err := model.Create(ctx, &organization); err != nil {
			return session{}, err
		}
		user := models.User{
			Name:                  data.String("name"),
			Email:                 data.String("email"),
			Locale:                "en",
			CurrentOrganizationID: &organization.ID,
		}
		if locale := data.StringOrNil("locale"); locale != nil {
			user.Locale = *locale
		}
		if user.Password, err = hash.Make(ctx, truncated(data.String("password"))); err != nil {
			return session{}, err
		}
		if err := model.Create(ctx, &user); err != nil {
			return session{}, err
		}
		now := date.Now(ctx)
		membership := models.Membership{OrganizationID: organization.ID, UserID: user.ID, Role: models.Owner, JoinedAt: &now}
		if err := model.Create(ctx, &membership); err != nil {
			return session{}, err
		}

		return start(ctx, &user)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(created)
}

func Login(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("email", "required|email"), input.F("password", "required|string"))
	if err != nil {
		return web.Fail(err)
	}

	user, err := model.Query[models.User]().WhereEq("email", data.String("email")).First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	// Takes the same time with and without an account, and answers the same.
	if !hash.From(r).CheckLogin(data.String("password"), user.Password) || user.DeactivatedAt != nil {
		return web.Fail(api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "Invalid credentials."))
	}
	started, err := start(r, &user)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(started)
}

func Logout(r *web.Request) *web.Response {
	if err := tokens.Revoke(r); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func Me(r *web.Request) *web.Response {
	user := r.User[models.User]()
	memberships, err := access.Memberships(user).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	selected := r.Header.Get("X-Organization")
	current := access.Current(user, memberships, selected)
	if current == nil && r.Header.Values("X-Organization") != nil {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "Organization not found."))
	}

	type organization struct {
		models.OrganizationSummary
		Role    models.Role `json:"role"`
		Current bool        `json:"current"`
	}
	organizations := make([]organization, len(memberships))
	for i, m := range memberships {
		organizations[i] = organization{m.Organization.Summary(), m.Role, current != nil && m.ID == current.ID}
	}

	type demonstration struct {
		ExpiresAt     *string `json:"expiresAt"`
		DashboardULID string  `json:"dashboardUlid"`
	}
	type account struct {
		*models.User
		Demo *demonstration `json:"demo,omitzero"`
	}
	me := account{User: user}
	if demo := access.DemoSession(r); demo != nil {
		me.Demo = &demonstration{api.Time(&demo.ExpiresAt), demo.DashboardULID}
	}

	return api.OK(struct {
		User          account        `json:"user"`
		Organizations []organization `json:"organizations"`
	}{me, organizations})
}

func start(ctx context.Context, user *models.User) (session, error) {
	token, err := tokens.Issue(ctx, user, "studio")

	return session{token, "Bearer", user}, err
}

// truncated keeps what bcrypt looks at. PHP accepts longer passwords, and the framework
// refuses them.
func truncated(password string) string { return password[:min(len(password), hash.MaxBytes)] }
