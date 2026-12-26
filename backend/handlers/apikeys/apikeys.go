// Package apikeys is the screen where an administrator gives a key to a server.
package apikeys

import (
	"context"
	"net/http"
	"time"

	"go.laravel.com/date"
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
	"app/usage"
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
	ids := make([]int64, len(keys))
	for i := range keys {
		ids[i] = keys[i].ID
	}
	requests, err := usage.RequestsOf(r, ids, usage.KeyDays)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.APIKeySummary, len(keys))
	for i := range keys {
		shown[i] = keys[i].Summary(roles[keys[i].UserID], date.Now(r))
		shown[i].Requests = requests[keys[i].ID]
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
		input.F("scopes", "sometimes|nullable|array|min:1"),
		input.F("scopes.*", "required|string|distinct", input.In(models.KeyScopes...)),
		input.F("ttlDays", "sometimes|nullable|integer|min:1|max:3650"),
	)
	if err != nil {
		return web.Fail(err)
	}
	role := models.Role(data.String("role"))
	var key *models.APIKey
	var secret string
	scopes := data.Strings("scopes")
	details := audit.Details{"type": "api", "role": role}
	if scopes != nil {
		details["scopes"] = scopes
	}
	err = audit.Change(r, models.KeyCreated, audit.Subject{Kind: audit.Key, Name: data.String("name")}, details, func(ctx context.Context) error {
		key, secret, err = tokens.IssueKey(ctx, data.String("name"), role, scopes, data.IntOrNil("ttlDays"))

		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	key.Creator = r.User[models.User]()

	return api.Created(struct {
		models.APIKeySummary
		Key string `json:"key"`
	}{key.Summary(role, date.Now(r)), secret})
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

// Renew gives a key another secret, for a server that has to change it without stopping. What the
// key may do, its groups and what it made stay. ttlDays is from now, and without it the end stays.
func Renew(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("keepHours", "sometimes|integer|min:0|max:24"),
		input.F("ttlDays", "sometimes|nullable|integer|min:1|max:3650"),
	)
	if err != nil {
		return web.Fail(err)
	}
	key, err := byRoute(r)
	if err != nil {
		return web.Fail(err)
	}
	now, expires := date.Now(r), key.ExpiresAt
	if data.Has("ttlDays") {
		expires = nil
		if days := data.IntOrNil("ttlDays"); days != nil {
			expires = new(now.AddDate(0, 0, int(*days)))
		}
	}
	if expires != nil && !expires.After(now) {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This key expired: say how long the new secret lasts.",
			map[string][]string{"ttlDays": {"expired"}}))
	}
	membership, err := tenant.Query[models.Membership](r).WhereEq("user_id", key.UserID).First(r)
	if err != nil {
		return web.Fail(err)
	}

	var keep int64
	if hours := data.IntOrNil("keepHours"); hours != nil {
		keep = *hours
	}
	var secret string
	details := audit.Details{"type": "api", "renewed": true, "keepHours": keep}
	err = audit.Change(r, models.KeyChanged, audit.Subject{Kind: audit.Key, Name: key.User.Name}, details, func(ctx context.Context) error {
		secret, err = tokens.RenewKey(ctx, &key, time.Duration(keep)*time.Hour, expires)

		return err
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(struct {
		models.APIKeySummary
		Key string `json:"key"`
	}{key.Summary(membership.Role, now), secret})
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

// Usage is what a key asked for lately, by day and by part of the API.
func Usage(r *web.Request) *web.Response {
	key, err := byRoute(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := usage.OfKey(r, key.ID, usage.KeyDays)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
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
