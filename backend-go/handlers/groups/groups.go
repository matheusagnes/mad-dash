// Package groups manages the access groups of the current organization.
package groups

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

func Index(r *web.Request) *web.Response {
	groups, err := tenant.Query[models.AccessGroup](r).With("members").OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.AccessGroupSummary, len(groups))
	for i := range groups {
		shown[i] = groups[i].Summary()
	}

	return api.OK(shown)
}

func Store(r *web.Request) *web.Response {
	g := models.AccessGroup{}
	if err := save(r, &g); err != nil {
		return web.Fail(err)
	}

	return api.Created(g.Summary())
}

func Update(r *web.Request) *web.Response {
	g, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := save(r, &g); err != nil {
		return web.Fail(err)
	}

	return api.OK(g.Summary())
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
		members, err := permissions.Members(ctx, data.Strings("userIds"))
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
		for _, member := range members {
			links[member.ID] = db.Values{"organization_id": organization}
		}
		if _, err := model.SyncWith(ctx, g, "members", links); err != nil {
			return err
		}

		return model.Load(ctx, g, "members")
	})
}

func same(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }
