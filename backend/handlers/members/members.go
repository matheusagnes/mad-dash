// Package members manages who is in the current organization.
package members

import (
	"context"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/customers"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/tenant"
)

// assignable are the roles an administrator can give. Nobody becomes an owner here.
var assignable = input.In("admin", "editor", "viewer")

type member struct {
	*models.User
	Role models.Role `json:"role"`
}

func Index(r *web.Request) *web.Response {
	people := tenant.People(r)
	if !tenant.Role(r).Includes(models.Admin) {
		// The people of a customer are for administrators, and in the page of the customer for its team.
		people = people.WhereEq("external", false)
	}
	memberships, err := people.
		WhereNull("deactivated_at").
		With("user").
		OrderBy("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	type listed struct {
		member
		// External is for the people of the customers.
		External              bool    `json:"external,omitzero"`
		JoinedAt              *string `json:"joinedAt"`
		OperationalMonitoring bool    `json:"operationalMonitoring"`
	}
	members := make([]listed, len(memberships))
	for i, m := range memberships {
		members[i] = listed{member{m.User, m.Role}, m.External, nil, m.OperationalMonitoring}
		if m.JoinedAt != nil {
			// The only moment the API writes as the database does.
			joined := m.JoinedAt.UTC().Format("2006-01-02 15:04:05")
			members[i].JoinedAt = &joined
		}
	}

	return api.OK(members)
}

func Store(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("email", "required|email"), input.F("role", "required", assignable))
	if err != nil {
		return web.Fail(err)
	}

	user, err := model.Query[models.User]().WhereEq("email", data.String("email")).WhereEq("service", false).First(r)
	if db.IsNotFound(err) {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "User not found."))
	}
	if err != nil {
		return web.Fail(err)
	}
	role := models.Role(data.String("role"))
	added := func(change func(ctx context.Context) error) error {
		return audit.Change(r, models.MemberAdded, audit.OfUser(&user), audit.Details{"role": role}, change)
	}
	existing, err := tenant.Query[models.Membership](r).WhereEq("user_id", user.ID).First(r)
	switch {
	case db.IsNotFound(err):
		now := date.Now(r)
		err = added(func(ctx context.Context) error {
			return tenant.Create(ctx, &models.Membership{UserID: user.ID, Role: role, JoinedAt: &now})
		})
	case err != nil:
	case existing.DeactivatedAt == nil:
		failure := &ordered.Map{}
		failure.Set("email", []any{"already_member"})
		err = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Already a member.", failure)
	default:
		err = added(func(ctx context.Context) error {
			if err := model.Update(ctx, &existing, db.Values{"deactivated_at": nil, "awaits_directory": false, "role": role, "external": false}); err != nil {
				return err
			}
			if err := customers.Leave(ctx, &user); err != nil {
				return err
			}

			return model.Update(ctx, &user, db.Values{"deactivated_at": nil})
		})
	}
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(member{&user, role})
}

func Update(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("role", "required", assignable))
	if err != nil {
		return web.Fail(err)
	}
	membership, err := find(r, "The owner role cannot be changed.")
	if err != nil {
		return web.Fail(err)
	}
	if membership.External {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The people of a customer only read.",
			map[string][]string{"role": {"external"}}))
	}
	details := audit.Details{"from": membership.Role, "role": data.String("role")}
	err = audit.Change(r, models.MemberRole, audit.OfUser(membership.User), details, func(ctx context.Context) error {
		return model.Update(ctx, &membership, db.Values{"role": data.String("role")})
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(member{membership.User, membership.Role})
}

func Destroy(r *web.Request) *web.Response {
	membership, err := find(r, "The owner cannot be removed.")
	if err != nil {
		return web.Fail(err)
	}
	err = audit.Change(r, models.MemberRemoved, audit.OfUser(membership.User), nil, func(ctx context.Context) error {
		_, err := db.Table("access_grants").
			WhereEq("organization_id", membership.OrganizationID).
			WhereEq("user_id", membership.UserID).
			Delete(ctx)
		if err != nil {
			return err
		}

		return model.Delete(ctx, &membership)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// find returns the member in the route. Nobody touches an owner, and refusal says why.
func find(r *web.Request, refusal string) (models.Membership, error) {
	membership, err := byRoute(r)
	if err == nil && membership.Role == models.Owner {
		err = api.Fail(http.StatusForbidden, api.AuthForbidden, refusal)
	}

	return membership, err
}

func byRoute(r *web.Request) (models.Membership, error) {
	membership, err := tenant.People(r).
		WhereIn("user_id", db.Table("users").WhereEq("ulid", r.PathValue("userUlid")).Select("id")).
		With("user").
		First(r)
	if db.IsNotFound(err) {
		err = api.Fail(http.StatusNotFound, api.ResourceNotFound, "Member not found.")
	}

	return membership, err
}
