// Package sso is the screen where an administrator connects an identity provider.
package sso

import (
	"context"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/tenant"
	"app/tokens"
)

func IndexTokens(r *web.Request) *web.Response {
	found, err := tenant.Query[models.ScimToken](r).With("creator").OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.ScimTokenSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary()
	}

	return api.OK(shown)
}

// StoreToken is the only answer with the secret.
func StoreToken(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:80"),
		input.F("ttlDays", "sometimes|nullable|integer|min:1|max:3650"),
	)
	if err != nil {
		return web.Fail(err)
	}
	var token *models.ScimToken
	var secret string
	subject := audit.Subject{Kind: audit.Key, Name: data.String("name")}
	err = audit.Change(r, models.KeyCreated, subject, audit.Details{"type": "scim"}, func(ctx context.Context) error {
		token, secret, err = tokens.IssueSCIM(ctx, data.String("name"), data.IntOrNil("ttlDays"))

		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	token.Creator = r.User[models.User]()

	return api.Created(struct {
		models.ScimTokenSummary
		Token string `json:"token"`
	}{token.Summary(), secret})
}

func DestroyToken(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(api.NotFound())
	}
	token, err := tenant.Query[models.ScimToken](r).WhereEq("id", id).WhereNull("revoked_at").First(r)
	if db.IsNotFound(err) {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "Not found."))
	}
	if err != nil {
		return web.Fail(err)
	}
	subject := audit.Subject{Kind: audit.Key, Name: token.Name}
	err = audit.Change(r, models.KeyRevoked, subject, audit.Details{"type": "scim"}, func(ctx context.Context) error {
		return model.Update(ctx, &token, db.Values{"revoked_at": date.Now(ctx)})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
