package provisioning

import (
	"context"
	"errors"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/attributes"
	"app/directory"
	"app/models"
	"app/scim"
)

func IndexUsers(r *web.Request) *web.Response {
	filter, err := scim.ReadFilter(r.URL.Query().Get("filter"), "username", "emails.value", "externalid", "displayname", "id", "active")
	if err != nil {
		return web.Fail(err)
	}
	query := directory.Members(r)
	if filter != nil {
		columns := map[string]string{"username": "email", "emails.value": "email", "displayname": "name", "id": "ulid"}
		switch filter.Attribute {
		case "active":
			active, err := filter.Active()
			if err != nil {
				return web.Fail(err)
			}
			if active {
				query = query.WhereNull("deactivated_at")
			} else {
				query = query.WhereNotNull("deactivated_at")
			}
		case "externalid":
			condition, values := filter.Where("external_id")
			query = query.WhereRaw(condition, values...)
		default:
			condition, values := filter.Where(columns[filter.Attribute])
			query = query.WhereIn("user_id", db.Table("users").WhereRaw(condition, values...).Select("id"))
		}
	}

	total, err := query.Count(r)
	if err != nil {
		return web.Fail(err)
	}
	page := page(r)
	var shown []*scim.UserResource
	if page.Count > 0 {
		members, err := query.OrderBy("user_id").Offset(page.Start - 1).Limit(page.Count).Get(r)
		if err != nil {
			return web.Fail(err)
		}
		if shown, err = users(r, base(r), members); err != nil {
			return web.Fail(err)
		}
	}

	return scim.Answer(page.List(shown, total))
}

func ShowUser(r *web.Request) *web.Response {
	_, resource, err := findUser(r, base(r), r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}

	return scim.Show(r, resource)
}

func StoreUser(r *web.Request) *web.Response {
	body, err := body(r)
	if err != nil {
		return web.Fail(err)
	}
	wanted := scim.User{Active: true}
	if err := wanted.Replace(body); err != nil {
		return web.Fail(err)
	}

	resource, err := directory.Change(r, func(ctx context.Context) (*scim.UserResource, error) {
		present, err := directory.Members(ctx).
			WhereIn("user_id", db.Table("users").WhereRaw("LOWER(email) = ?", wanted.Email).Select("id")).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if present {
			return nil, scim.Uniqueness("A user with that userName already belongs to this organization.")
		}
		connection, err := directory.Connection(ctx)
		if err != nil {
			return nil, err
		}
		member, err := directory.Add(ctx, person(wanted), connection.Role(nil), models.SCIM)
		if err != nil {
			return nil, err
		}
		// An account taken back can still be in groups.
		if err := directory.ApplyRoles(ctx, []int64{member.UserID}); err != nil {
			return nil, err
		}
		if err := attributes.Set(ctx, member.UserID, models.SCIM, wanted.Attributes); err != nil {
			return nil, err
		}
		if !wanted.Active {
			if err := directory.Deactivate(ctx, member); err != nil {
				return nil, err
			}
		}
		_, resource, err := findUser(ctx, base(r), member.User.ULID)

		return resource, err
	})
	if err != nil {
		return fail(err)
	}

	return scim.Created(resource)
}

func UpdateUser(r *web.Request) *web.Response { return changeUser(r, (*scim.User).Replace) }

func PatchUser(r *web.Request) *web.Response { return changeUser(r, (*scim.User).Patch) }

func changeUser(r *web.Request, change func(*scim.User, scim.Object) error) *web.Response {
	body, err := body(r)
	if err != nil {
		return web.Fail(err)
	}
	resource, err := directory.Change(r, func(ctx context.Context) (*scim.UserResource, error) {
		member, resource, err := findUser(ctx, base(r), r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err := scim.CheckVersion(r, resource); err != nil {
			return nil, err
		}
		given, err := attributes.Given(ctx, member.UserID)
		if err != nil {
			return nil, err
		}
		wanted := described(member, given)
		if err := change(&wanted, body); err != nil {
			return nil, err
		}

		err = directory.Describe(ctx, member, person(wanted))
		if !wanted.Active && (errors.Is(err, directory.ErrNotManaged) || errors.Is(err, directory.ErrElsewhere)) {
			// Taking an access away matters more than the address it goes with.
			err = nil
		}
		if err != nil {
			return nil, err
		}
		if err := attributes.Set(ctx, member.UserID, models.SCIM, wanted.Attributes); err != nil {
			return nil, err
		}
		set := directory.Deactivate
		if wanted.Active {
			set = directory.Reactivate
		}
		if err := set(ctx, member); err != nil {
			return nil, err
		}
		_, resource, err = findUser(ctx, base(r), member.User.ULID)

		return resource, err
	})
	if err != nil {
		return fail(err)
	}

	return scim.Answer(resource).WithHeader("ETag", resource.Meta.Version)
}

// DestroyUser only takes the access away. The dashboards of the person need an author, and
// a mistake can be undone.
func DestroyUser(r *web.Request) *web.Response {
	_, err := directory.Change(r, func(ctx context.Context) (any, error) {
		member, resource, err := findUser(ctx, base(r), r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err := scim.CheckVersion(r, resource); err != nil {
			return nil, err
		}

		return nil, directory.Deactivate(ctx, member)
	})
	if err != nil {
		return fail(err)
	}

	return web.NoContent()
}

func findUser(ctx context.Context, base scim.Base, id string) (*models.Membership, *scim.UserResource, error) {
	member, err := directory.Members(ctx).
		WhereIn("user_id", db.Table("users").WhereEq("ulid", strings.ToLower(id)).Select("id")).First(ctx)
	if db.IsNotFound(err) {
		err = scim.NotFound("No such user in this organization.")
	}
	if err != nil {
		return nil, nil, err
	}
	shown, err := users(ctx, base, []models.Membership{member})
	if err != nil {
		return nil, nil, err
	}

	return &member, shown[0], nil
}

// users shows members, which come with their accounts.
func users(ctx context.Context, base scim.Base, members []models.Membership) ([]*scim.UserResource, error) {
	ids := make([]int64, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	groups, err := directory.GroupsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	given, err := attributes.Given(ctx, ids...)
	if err != nil {
		return nil, err
	}
	shown := make([]*scim.UserResource, len(members))
	for i := range members {
		m := &members[i]
		var in []scim.Reference
		for _, group := range groups[m.UserID] {
			in = append(in, base.GroupOf(group.ULID, group.DisplayName))
		}
		modified := m.UpdatedAt
		if m.User.UpdatedAt.After(modified) {
			modified = m.User.UpdatedAt
		}
		shown[i] = base.User(m.User.ULID, described(m, given), string(m.Role), in, m.CreatedAt, modified)
	}

	return shown, nil
}

func described(m *models.Membership, given map[int64]map[models.Source]attributes.Values) scim.User {
	return scim.User{
		Attributes: given[m.UserID][models.SCIM],
		Email:      m.User.Email, Name: m.User.Name, ExternalID: m.ExternalID, Active: m.DeactivatedAt == nil,
	}
}

func person(u scim.User) directory.Person {
	return directory.Person{Email: u.Email, Name: u.Name, ExternalID: u.ExternalID}
}
