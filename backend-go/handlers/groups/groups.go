// Package groups manages the access groups of the current organization.
package groups

import (
	"cmp"
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
	"app/tenant"
)

type person struct {
	ULID  string `json:"ulid"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type group struct {
	ULID        string   `json:"ulid"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Members     []person `json:"members"`
}

func show(g *models.AccessGroup) group {
	members := make([]person, len(g.Members))
	for i, user := range g.Members {
		members[i] = person{user.ULID, user.Name, user.Email}
	}
	slices.SortStableFunc(members, func(a, b person) int { return cmp.Compare(a.Name, b.Name) })

	return group{g.ULID, g.Name, g.Description, members}
}

func Index(r *web.Request) *web.Response {
	groups, err := tenant.Query[models.AccessGroup](r).With("members").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]group, len(groups))
	for i := range groups {
		shown[i] = show(&groups[i])
	}

	return api.OK(shown)
}

func Store(r *web.Request) *web.Response {
	g := models.AccessGroup{}
	if err := save(r, &g); err != nil {
		return web.Fail(err)
	}

	return api.Created(show(&g))
}

func Update(r *web.Request) *web.Response {
	g, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := save(r, &g); err != nil {
		return web.Fail(err)
	}

	return api.OK(show(&g))
}

func Destroy(r *web.Request) *web.Response {
	g, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &g); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func find(r *web.Request) (models.AccessGroup, error) {
	return tenant.Query[models.AccessGroup](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
}

func save(r *web.Request, g *models.AccessGroup) error {
	data, err := input.Read(r)
	if err != nil {
		return err
	}
	organization := tenant.Organization(r).ID
	var except *int64
	if g.ID != 0 {
		except = &g.ID
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:160", input.Unique("access_groups", "name", &organization, except)),
		input.F("description", "nullable|string|max:1000"),
		input.F("userIds", "present|array|max:1000"),
		input.F("userIds.*", "required|string|size:26|distinct"),
	)
	if err != nil {
		return err
	}
	name, description := data.String("name"), data.StringOrNil("description")

	return db.Transaction(r, func(ctx context.Context) error {
		members, err := resolve(ctx, data.Strings("userIds"))
		if err != nil {
			return err
		}
		if g.ID == 0 {
			g.Name, g.Description = name, description
			err = tenant.Create(ctx, g)
		} else if g.Name != name || !same(g.Description, description) {
			err = model.Update(ctx, g, db.Values{"name": name, "description": description})
		}
		if err != nil {
			return err
		}

		links := map[int64]db.Values{}
		for _, id := range members {
			links[id] = db.Values{"organization_id": organization}
		}
		if _, err := model.SyncWith(ctx, g, "members", links); err != nil {
			return err
		}

		return model.Load(ctx, g, "members")
	})
}

func same(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }

// resolve turns the public ids of active members into ids, and refuses the others.
func resolve(ctx context.Context, ulids []string) ([]int64, error) {
	memberships, err := tenant.Query[models.Membership](ctx).
		WhereNull("deactivated_at").
		WhereIn("user_id", db.Table("users").WhereIn("ulid", ulids).Select("id")).
		With("user").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	ids := map[string]int64{}
	for _, m := range memberships {
		ids[m.User.ULID] = m.UserID
	}

	var found []int64
	var unknown []string
	for _, ulid := range ulids {
		if id, ok := ids[ulid]; ok {
			found = append(found, id)
		} else {
			unknown = append(unknown, ulid)
		}
	}
	if len(unknown) > 0 {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"Every userId must be a member of this organization.", struct {
				UserIDs []string `json:"userIds"`
				Unknown []string `json:"unknown"`
			}{[]string{"not_a_member"}, unknown})
	}

	return found, nil
}
