// Package apikeys is the screen where an administrator gives a key to a server.
package apikeys

import (
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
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
	key, secret, err := tokens.IssueKey(r, data.String("name"), role, data.IntOrNil("ttlDays"))
	if err != nil {
		return web.Fail(err)
	}
	key.Creator = r.User[models.User]()

	return api.Created(struct {
		models.APIKeySummary
		Key string `json:"key"`
	}{key.Summary(role), secret})
}

func Destroy(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(api.NotFound())
	}
	key, err := working(r).WhereEq("id", id).First(r)
	if db.IsNotFound(err) {
		return web.Fail(api.NotFound())
	}
	if err != nil {
		return web.Fail(err)
	}
	if err := tokens.RevokeKey(r, &key); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}
