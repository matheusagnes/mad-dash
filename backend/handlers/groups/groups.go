// Package groups manages the access groups of the current organization.
package groups

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/customers"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
	"app/tools"
)

func Index(r *web.Request) *web.Response {
	groups, err := tenant.Query[models.AccessGroup](r).WhereNull("customer_id").With("members").OrderBy("name").Get(r)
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
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// Without the group its people would see the columns that it keeps from them.
		hides, err := tenant.Query[models.DataSourceHiddenColumn](ctx).WhereEq("everyone", false).
			WhereIn("id", db.Table("data_source_hidden_column_groups").WhereEq("organization_id", g.OrganizationID).WhereEq("access_group_id", g.ID).Select("hidden_column_id")).Exists(ctx)
		if err != nil {
			return err
		}
		if hides {
			return api.Fail(http.StatusConflict, api.ValidationFailed, "This group keeps columns from its people. Take it out of the data access rules first.",
				map[string]string{"reason": "group_hides_columns"})
		}

		if err := model.Delete(ctx, &g); err != nil {
			return err
		}

		return audit.Record(ctx, models.GroupDeleted, audit.OfGroup(&g), audit.Details{"downloads": !g.BlocksDownloads})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// find leaves out the groups of the customers, which change with them.
func find(r *web.Request) (models.AccessGroup, error) {
	return tenant.Query[models.AccessGroup](r).WhereNull("customer_id").WhereEq("ulid", r.PathValue("ulid")).First(r)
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
		input.F("name", "required|string|max:160", tenant.Unique(r, "access_groups", "name", except)),
		input.F("description", "nullable|string|max:1000"),
		input.F("downloads", "sometimes|boolean"),
		input.F("assistantMonthly", "sometimes|nullable|integer|min:0|max:1000000"),
		input.F("agentTools", "sometimes|nullable|array"),
		input.F("agentTools.*", "string|distinct", input.In(tools.Names()...)),
		input.F("userIds", "present|array|max:1000"),
		input.F("userIds.*", "required|string|size:26|distinct"),
	)
	if err != nil {
		return err
	}
	name, description, blocks := data.String("name"), data.StringOrNil("description"), g.BlocksDownloads
	if data.Has("downloads") {
		blocks = !data.Bool("downloads")
	}
	questions := g.AssistantMonthly
	if data.Has("assistantMonthly") {
		questions = data.IntOrNil("assistantMonthly")
	}

	agentTools := g.AgentTools
	if data.Has("agentTools") {
		agentTools = nil
		if value, _ := data.Get("agentTools"); value != nil {
			agentTools = new(db.NewJSON(append([]string{}, data.Strings("agentTools")...)))
		}
	}

	return db.Transaction(r, func(ctx context.Context) error {
		members, err := permissions.Members(ctx, data.Strings("userIds"))
		if err != nil {
			return err
		}
		action := models.GroupChanged
		if g.ID == 0 {
			action = models.GroupCreated
			g.Name, g.Description, g.BlocksDownloads, g.AssistantMonthly, g.AgentTools = name, description, blocks, questions, agentTools
			err = tenant.Create(ctx, g)
		} else if g.Name != name || !same(g.Description, description) || g.BlocksDownloads != blocks || !same(g.AssistantMonthly, questions) || !sameTools(g.AgentTools, agentTools) {
			err = model.Update(ctx, g, db.Values{"name": name, "description": description, "blocks_downloads": blocks, "assistant_monthly": questions, "agent_tools": agentTools})
		}
		if err != nil {
			return err
		}

		links := map[int64]db.Values{}
		ids := make([]int64, len(members))
		for i, member := range members {
			ids[i] = member.ID
			links[member.ID] = db.Values{"organization_id": organization}
		}
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if err := customers.MustBeStaff(ctx, ids); err != nil {
			return err
		}
		if _, err := model.SyncWith(ctx, g, "members", links); err != nil {
			return err
		}

		if err := model.Load(ctx, g, "members"); err != nil {
			return err
		}

		details := audit.Details{"members": len(members), "downloads": !blocks}
		if questions != nil {
			details["questions"] = *questions
		}
		if agentTools != nil {
			details["agentTools"] = len(agentTools.V)
		}

		return audit.Record(ctx, action, audit.OfGroup(g), details)
	})
}

func same[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

func sameTools(a, b *db.JSON[[]string]) bool {
	return a == b || a != nil && b != nil && slices.Equal(a.V, b.V)
}
