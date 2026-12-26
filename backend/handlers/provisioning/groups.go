package provisioning

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/directory"
	"app/models"
	"app/scim"
	"app/tenant"
)

// maxMembers keeps a group inside what one statement can carry.
const maxMembers = 10_000

func IndexGroups(r *web.Request) *web.Response {
	filter, err := scim.ReadFilter(r.URL.Query().Get("filter"), "displayname", "externalid", "id")
	if err != nil {
		return web.Fail(err)
	}
	query := tenant.Query[models.ScimGroup](r)
	if filter != nil {
		columns := map[string]string{"displayname": "display_name", "externalid": "external_id", "id": "ulid"}
		condition, values := filter.Where(columns[filter.Attribute])
		query = query.WhereRaw(condition, values...)
	}
	total, err := query.Count(r)
	if err != nil {
		return web.Fail(err)
	}
	page := page(r)
	var shown []*scim.GroupResource
	if page.Count > 0 {
		found, err := query.OrderBy("id").Offset(page.Start - 1).Limit(page.Count).Get(r)
		if err != nil {
			return web.Fail(err)
		}
		members, err := membersOf(r, found)
		if err != nil {
			return web.Fail(err)
		}
		for i := range found {
			shown = append(shown, group(base(r), &found[i], members[found[i].ID]))
		}
	}

	return scim.Answer(page.List(shown, total))
}

func ShowGroup(r *web.Request) *web.Response {
	found, members, err := findGroup(r, r.PathValue("id"))
	if err != nil {
		return web.Fail(err)
	}

	return scim.Show(r, group(base(r), found, members))
}

func StoreGroup(r *web.Request) *web.Response {
	resource, err := saveGroup(r, (*scim.Group).Replace)
	if err != nil {
		return fail(err)
	}

	return scim.Created(resource)
}

func UpdateGroup(r *web.Request) *web.Response { return changeGroup(r, (*scim.Group).Replace) }

func PatchGroup(r *web.Request) *web.Response { return changeGroup(r, (*scim.Group).Patch) }

func changeGroup(r *web.Request, change func(*scim.Group, scim.Object) error) *web.Response {
	resource, err := saveGroup(r, change)
	if err != nil {
		return fail(err)
	}

	return scim.Answer(resource).WithHeader("ETag", resource.Meta.Version)
}

func DestroyGroup(r *web.Request) *web.Response {
	_, err := directory.Change(r, func(ctx context.Context) (any, error) {
		found, members, err := findGroup(ctx, r.PathValue("id"))
		if err != nil {
			return nil, err
		}
		if err := scim.CheckVersion(r, group(base(r), found, members)); err != nil {
			return nil, err
		}
		if err := model.Delete(ctx, found); err != nil {
			return nil, err
		}

		return nil, directory.ApplyRoles(ctx, ids(members))
	})
	if err != nil {
		return fail(err)
	}

	return web.NoContent()
}

// saveGroup changes the group in the route, or creates one, and gives everybody who was or
// is in it the role that follows.
func saveGroup(r *web.Request, change func(*scim.Group, scim.Object) error) (*scim.GroupResource, error) {
	body, err := body(r)
	if err != nil {
		return nil, err
	}

	return directory.Change(r, func(ctx context.Context) (*scim.GroupResource, error) {
		found, before := &models.ScimGroup{}, []models.User(nil)
		wanted := scim.Group{}
		if id := r.PathValue("id"); id != "" {
			if found, before, err = findGroup(ctx, id); err != nil {
				return nil, err
			}
			if err := scim.CheckVersion(r, group(base(r), found, before)); err != nil {
				return nil, err
			}
			wanted.Name, wanted.ExternalID = found.DisplayName, found.ExternalID
			for _, user := range before {
				wanted.Members = append(wanted.Members, user.ULID)
			}
		}
		if err := change(&wanted, body); err != nil {
			return nil, err
		}
		after, err := people(ctx, wanted.Members)
		if err != nil {
			return nil, err
		}

		taken, err := tenant.Query[models.ScimGroup](ctx).
			WhereRaw("LOWER(display_name) = ?", strings.ToLower(wanted.Name)).WhereNe("id", found.ID).Exists(ctx)
		if err != nil {
			return nil, err
		}
		if taken {
			return nil, scim.Uniqueness("A group with that displayName already exists.")
		}
		if found.ID == 0 {
			found.DisplayName, found.ExternalID = wanted.Name, wanted.ExternalID
			err = tenant.Create(ctx, found)
		} else {
			err = model.Update(ctx, found, db.Values{"display_name": wanted.Name, "external_id": wanted.ExternalID})
		}
		if err != nil {
			return nil, err
		}
		if err := putMembers(ctx, found.ID, ids(before), ids(after)); err != nil {
			return nil, err
		}
		if err := directory.ApplyRoles(ctx, append(ids(before), ids(after)...)); err != nil {
			return nil, err
		}

		return group(base(r), found, after), nil
	})
}

// putMembers also drops who left the organization. Their place in the group would give
// them its role again if they came back.
func putMembers(ctx context.Context, group int64, before, after []int64) error {
	_, err := model.Query[models.ScimGroupMember]().WhereEq("scim_group_id", group).WhereNotIn("user_id", after).Delete(ctx)
	if err != nil {
		return err
	}
	present := map[int64]bool{}
	for _, id := range before {
		present[id] = true
	}
	var added []models.ScimGroupMember
	for _, id := range after {
		if !present[id] {
			added = append(added, models.ScimGroupMember{ScimGroupID: group, UserID: id})
		}
	}

	return model.InsertMany(ctx, added)
}

// people turns ids into members of the organization. One that is not would leave the two
// systems disagreeing about who is in the group.
func people(ctx context.Context, ulids []string) ([]models.User, error) {
	if len(ulids) > maxMembers {
		return nil, &scim.Error{Status: http.StatusRequestEntityTooLarge, Detail: "A group can have at most 10000 members."}
	}
	members, err := directory.Members(ctx).
		WhereIn("user_id", db.Table("users").WhereIn("ulid", ulids).Select("id")).OrderBy("user_id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(members) != len(ulids) {
		return nil, scim.InvalidValue("One or more members do not belong to this organization.")
	}
	users := make([]models.User, len(members))
	for i, m := range members {
		users[i] = *m.User
	}

	return users, nil
}

func findGroup(ctx context.Context, id string) (*models.ScimGroup, []models.User, error) {
	found, err := tenant.Query[models.ScimGroup](ctx).WhereEq("ulid", strings.ToLower(id)).First(ctx)
	if db.IsNotFound(err) {
		err = scim.NotFound("No such group in this organization.")
	}
	if err != nil {
		return nil, nil, err
	}
	members, err := membersOf(ctx, []models.ScimGroup{found})

	return &found, members[found.ID], err
}

// membersOf leaves out who is no longer in the organization.
func membersOf(ctx context.Context, groups []models.ScimGroup) (map[int64][]models.User, error) {
	ids := make([]int64, len(groups))
	for i, group := range groups {
		ids[i] = group.ID
	}
	rows, err := model.Query[models.ScimGroupMember]().WhereIn("scim_group_id", ids).
		WhereIn("user_id", db.Table("organization_user").WhereEq("organization_id", tenant.Organization(ctx).ID).Select("user_id")).
		With("user").OrderBy("user_id").Get(ctx)
	if err != nil {
		return nil, err
	}
	members := map[int64][]models.User{}
	for _, row := range rows {
		members[row.ScimGroupID] = append(members[row.ScimGroupID], *row.User)
	}

	return members, nil
}

func group(base scim.Base, g *models.ScimGroup, members []models.User) *scim.GroupResource {
	var references []scim.Reference
	for _, user := range members {
		references = append(references, base.Member(user.ULID, user.Name))
	}

	return base.Group(g.ULID, scim.Group{Name: g.DisplayName, ExternalID: g.ExternalID}, references, g.CreatedAt, g.UpdatedAt)
}

func ids(users []models.User) []int64 {
	ids := make([]int64, len(users))
	for i, user := range users {
		ids[i] = user.ID
	}

	return ids
}
