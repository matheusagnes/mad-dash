package members

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/signins"
	"app/tenant"
	"app/tokens"
)

// sessions reads the ones of the member in the route that open this organization. Only an
// owner looks at the ones of an owner.
func sessions(r *web.Request) (models.Membership, []models.AccessToken, error) {
	member, err := byRoute(r)
	if err != nil {
		return member, nil, err
	}
	if member.Role == models.Owner && tenant.Role(r) != models.Owner {
		return member, nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "Only an owner manages the sessions of an owner.")
	}
	open, err := tokens.In(r, member.UserID)

	return member, open, err
}

func IndexSessions(r *web.Request) *web.Response {
	_, open, err := sessions(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(signins.Sessions(open, r.User[models.User]().SessionID))
}

func DestroySession(r *web.Request) *web.Response {
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(api.NotFound())
	}
	member, open, err := sessions(r)
	if err != nil {
		return web.Fail(err)
	}
	at := slices.IndexFunc(open, func(session models.AccessToken) bool { return session.ID == id })
	if at < 0 {
		return web.Fail(api.NotFound())
	}
	err = audit.Change(r, models.SessionsEnded, audit.OfUser(member.User), audit.Details{"sessions": 1}, func(ctx context.Context) error {
		return tokens.EndIn(ctx, member.UserID, open[at:at+1])
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func DestroySessions(r *web.Request) *web.Response {
	member, open, err := sessions(r)
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.SessionsEnded, audit.OfUser(member.User), audit.Details{"sessions": len(open)}, func(ctx context.Context) error {
		return tokens.EndIn(ctx, member.UserID, open)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// IndexSignIns is who entered the organization, or tried to.
func IndexSignIns(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("member", "sometimes|string|max:26"), input.F("outcome", "sometimes", input.In("ok", "refused")))
	if err != nil {
		return web.Fail(err)
	}
	query := signins.Here(r).With("user", "by")
	if ulid := data.String("member"); ulid != "" {
		query = query.WhereIn("user_id", db.Table("users").WhereEq("ulid", ulid).Select("id"))
	}
	switch data.String("outcome") {
	case "ok":
		query = query.WhereEq("outcome", models.SignedIn)
	case "refused":
		query = query.WhereIn("outcome", models.Refused)
	}
	page, err := query.Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}

	return api.Page(page, signins.Shown(page.Items()))
}
