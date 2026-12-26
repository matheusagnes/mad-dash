// Package apikeys is the screen where an administrator gives a key to a server.
package apikeys

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/outside"
	"app/tenant"
	"app/tokens"
)

func Index(r *web.Request) *web.Response {
	keys, err := working(r).With("user", "creator").OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	accounts := make([]int64, len(keys))
	for i, key := range keys {
		accounts[i] = key.UserID
	}
	memberships, err := tenant.Query[models.Membership](r).WhereIn("user_id", accounts).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	roles := map[int64]models.Role{}
	for _, m := range memberships {
		roles[m.UserID] = m.Role
	}
	shown := make([]models.APIKeySummary, len(keys))
	for i := range keys {
		shown[i] = keys[i].Summary(roles[keys[i].UserID])
	}

	return api.OK(shown)
}

func working(r *web.Request) *model.Builder[models.APIKey] {
	return tenant.Query[models.APIKey](r).WhereNull("revoked_at")
}

// Store is the only answer with the secret.
func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:80"),
		input.F("role", "required", input.In("admin", "editor", "viewer")),
		input.F("ttlDays", "sometimes|nullable|integer|min:1|max:3650"),
	)
	if err != nil {
		return web.Fail(err)
	}
	role := models.Role(data.String("role"))
	var key *models.APIKey
	var secret string
	details := audit.Details{"type": "api", "role": role}
	err = audit.Change(r, models.KeyCreated, audit.Subject{Kind: audit.Key, Name: data.String("name")}, details, func(ctx context.Context) error {
		key, secret, err = tokens.IssueKey(ctx, data.String("name"), role, data.IntOrNil("ttlDays"))

		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	key.Creator = r.User[models.User]()

	return api.Created(struct {
		models.APIKeySummary
		Key string `json:"key"`
	}{key.Summary(role), secret})
}

// byRoute is the working key in the route.
func byRoute(r *web.Request) (models.APIKey, error) {
	id, err := r.PathInt("id")
	if err != nil {
		return models.APIKey{}, api.NotFound()
	}
	key, err := working(r).WhereEq("id", id).With("user").First(r)
	if db.IsNotFound(err) {
		err = api.NotFound()
	}

	return key, err
}

// Opened is what a key opened to people outside, which goes on without it.
func Opened(r *web.Request) *web.Response {
	key, err := byRoute(r)
	if err != nil {
		return web.Fail(err)
	}
	made, err := outside.MadeBy(r, key.UserID)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(made)
}

// Destroy ends what the key opened too when it is asked to.
func Destroy(r *web.Request) *web.Response {
	key, err := byRoute(r)
	if err != nil {
		return web.Fail(err)
	}
	withdraw := r.URL.Query().Get("withdraw") == "1"
	details := audit.Details{"type": "api", "withdraw": withdraw}
	err = audit.Change(r, models.KeyRevoked, audit.Subject{Kind: audit.Key, Name: key.User.Name}, details, func(ctx context.Context) error {
		if err := tokens.RevokeKey(ctx, &key); err != nil || !withdraw {
			return err
		}

		return outside.WithdrawBy(ctx, key.UserID)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
