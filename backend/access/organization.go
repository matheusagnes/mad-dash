// Package access holds the middleware that decides who enters a route.
package access

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/customers"
	"app/models"
	"app/tenant"
	"app/usage"
)

// Organization finds the organization a request works in: the one in X-Organization,
// or else the last one the user chose, or else any of theirs. It runs after the user is
// known.
type Organization struct{}

func (o Organization) Handle(r *web.Request, next web.Next) *web.Response {
	response := o.enter(r, next)
	if user := r.User[models.User](); user.KeyID != 0 {
		usage.CountKey(r, user, ScopeOf(r.Route().Name, r.Method), r.Header.Get(usage.CommandHeader), response.Status)
	}

	return response
}

func (Organization) enter(r *web.Request, next web.Next) *web.Response {
	user := r.User[models.User]()
	if user.DeactivatedAt != nil {
		return deactivated()
	}

	memberships, err := Memberships(user).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	chosen := Current(user, memberships, r.Header.Get("X-Organization"))
	if chosen == nil && len(user.EndedIn) > 0 {
		return web.Fail(api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "This session was ended by an administrator."))
	}
	if chosen == nil {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "Organization not found."))
	}

	if err := enters(r, user, chosen); err != nil {
		return web.Fail(err)
	}
	if user.Inside != nil {
		if chosen, err = inPage(r, user, chosen); err != nil {
			return web.Fail(err)
		}
	}
	ctx := tenant.WithMembership(r.Context(), chosen)
	as := seenAs
	switch {
	case user.Inside != nil:
		as = inside
	case chosen.External:
		as = asCustomer
	}
	if ctx, err = as(r, ctx); err != nil {
		return web.Fail(err)
	}

	if err := inScope(r, user); err != nil {
		return web.Fail(err)
	}

	if user.Inside == nil {
		if err := Lend(r, chosen); err != nil {
			return web.Fail(err)
		}
	}

	// A person who only reads still has stars and first steps of their own. A key has not.
	if user.Service && chosen.Role == models.Viewer && !reads(r) {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "This API key only reads."))
	}

	return next(r.WithContext(ctx))
}

// Active refuses an account that was turned off, where there is no organization to find.
type Active struct{}

func (Active) Handle(r *web.Request, next web.Next) *web.Response {
	user := r.User[models.User]()
	if user.DeactivatedAt != nil {
		return deactivated()
	}
	if err := inScope(r, user); err != nil {
		return web.Fail(err)
	}

	return next(r)
}

func deactivated() *web.Response {
	return web.Fail(api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "This account is deactivated."))
}

// Memberships reads the organizations a user may enter in this session, each with its role.
func Memberships(user *models.User) *model.Builder[models.Membership] {
	memberships := tenant.Unscoped[models.Membership]("a user sees every organization of theirs").WhereEq("user_id", user.ID)
	if user.OnlyIn != 0 {
		here := db.Table("organizations").WhereEq("id", user.OnlyIn)
		if user.Method == models.BySAML {
			here = here.OrWhereEq("space_of", user.OnlyIn) // the same people work there
		}
		memberships = memberships.WhereIn("organization_id", here.Select("id"))
	}
	if len(user.EndedIn) > 0 {
		memberships = memberships.WhereNotIn("organization_id", user.EndedIn).
			WhereNotIn("organization_id", db.Table("organizations").WhereIn("space_of", user.EndedIn).Select("id"))
	}

	return memberships.
		WhereNull("deactivated_at").
		WhereIn("organization_id", db.Table("organizations").WhereNull("deleted_at").Select("id")).
		// A space has every secret of the organization that it is of.
		WhereNotIn("organization_id", db.Table("organizations").WhereNotNull("space_of").
			WhereNotIn("space_of", db.Table("organization_user").WhereEq("user_id", user.ID).WhereNull("deactivated_at").
				WhereIn("role", []models.Role{models.Admin, models.Owner}).
				WhereIn("organization_id", db.Table("organizations").WhereNull("deleted_at").Select("id")).Select("organization_id")).
			Select("id")).
		// Whoever is only of archived customers does not enter, nor do their keys.
		WhereGroup(func(q *model.Builder[models.Membership]) *model.Builder[models.Membership] {
			return q.WhereEq("external", false).OrWhereGroup(func(q *model.Builder[models.Membership]) *model.Builder[models.Membership] {
				return q.WhereIn("organization_id", customers.OpenTo(user.ID))
			})
		}).
		With("organization").
		OrderBy("organization_id")
}

// Current picks the organization by its public id, or by the user's last choice when
// there is none. It returns nil when the user is not a member.
func Current(user *models.User, memberships []models.Membership, ulid string) *models.Membership {
	for i, m := range memberships {
		if ulid != "" && m.Organization.ULID == ulid ||
			ulid == "" && user.CurrentOrganizationID != nil && m.OrganizationID == *user.CurrentOrganizationID {
			return &memberships[i]
		}
	}
	if ulid == "" && len(memberships) > 0 {
		return &memberships[0]
	}

	return nil
}

// Role lets in whoever has at least the minimum role in the current organization.
type Role struct{ Minimum models.Role }

func (m Role) Handle(r *web.Request, next web.Next) *web.Response {
	if !tenant.Role(r).Includes(m.Minimum) {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.",
			map[string]models.Role{"requiredRole": m.Minimum}))
	}

	return next(r)
}
