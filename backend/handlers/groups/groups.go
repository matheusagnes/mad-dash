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

// Index lists to administrators every group, and to the others the ones they take care of.
func Index(r *web.Request) *web.Response {
	query := tenant.Query[models.AccessGroup](r).WhereNull("customer_id").With("members").OrderBy("name")
	if !tenant.Role(r).Includes(models.Admin) {
		query = query.WhereIn("id", managedBy(r, tenant.UserID(r)))
	}
	groups, err := query.Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := findManagers(r, groups); err != nil {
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
		hides, err := hidesColumns(ctx, &g)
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

// UpdateMembers is for whoever takes care of a group: they choose who else is in it. They are
// in it themselves, so nobody gets from them what they do not have. The managers are chosen by
// administrators, and stay.
func UpdateMembers(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("userIds", "present|array|max:1000"), input.F("userIds.*", "required|string|size:26|distinct"))
	if err != nil {
		return web.Fail(err)
	}
	var g models.AccessGroup
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		query := tenant.Query[models.AccessGroup](ctx).WhereNull("customer_id").WhereEq("ulid", r.PathValue("ulid"))
		admin := tenant.Role(ctx).Includes(models.Admin)
		if !admin {
			query = query.WhereIn("id", managedBy(ctx, tenant.UserID(ctx)))
		}
		if g, err = query.With("members").First(ctx); err != nil {
			return err
		}
		known := []models.AccessGroup{g}
		if err := findManagers(ctx, known); err != nil {
			return err
		}
		g = known[0]
		chosen, err := permissions.Members(ctx, data.Strings("userIds"))
		if err != nil {
			return err
		}
		stays := func(id int64) bool {
			return slices.ContainsFunc(chosen, func(user *models.User) bool { return user.ID == id })
		}
		gone := slices.DeleteFunc(slices.Clone(g.Members), func(user models.User) bool { return stays(user.ID) })
		if !admin && len(gone) > 0 {
			if slices.ContainsFunc(gone, func(user models.User) bool { return slices.Contains(g.Managers, user.ID) }) {
				return refuse("group_managers_stay", "Only administrators take out who manages the group.")
			}
			// Out of a group that takes something away, a person has more than before.
			hides, err := hidesColumns(ctx, &g)
			if err != nil {
				return err
			}
			if hides || g.BlocksDownloads || g.AgentTools != nil || g.AssistantMonthly != nil {
				return refuse("group_restricts", "This group keeps something from its people, so only administrators take them out of it.")
			}
		}
		if err := sync(ctx, &g, chosen, g.Managers); err != nil {
			return err
		}

		return audit.Record(ctx, models.GroupChanged, audit.OfGroup(&g), audit.Details{"members": len(chosen), "downloads": !g.BlocksDownloads})
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(g.Summary())
}

func refuse(reason, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string]string{"reason": reason})
}

func managedBy(ctx context.Context, user int64) *db.Query {
	return db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(ctx).ID).
		WhereEq("user_id", user).WhereEq("manages", true).Select("access_group_id")
}

func findManagers(ctx context.Context, groups []models.AccessGroup) error {
	rows, err := db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("manages", true).
		Get[struct{ AccessGroupID, UserID int64 }](ctx)
	for i := range groups {
		groups[i].Managers = nil
		for _, row := range rows {
			if row.AccessGroupID == groups[i].ID {
				groups[i].Managers = append(groups[i].Managers, row.UserID)
			}
		}
	}

	return err
}

func hidesColumns(ctx context.Context, g *models.AccessGroup) (bool, error) {
	return tenant.Query[models.DataSourceHiddenColumn](ctx).WhereEq("everyone", false).
		WhereIn("id", db.Table("data_source_hidden_column_groups").WhereEq("organization_id", g.OrganizationID).WhereEq("access_group_id", g.ID).Select("hidden_column_id")).Exists(ctx)
}

func sync(ctx context.Context, g *models.AccessGroup, members []*models.User, managers []int64) error {
	links, ids := map[int64]db.Values{}, make([]int64, len(members))
	for i, member := range members {
		ids[i] = member.ID
		links[member.ID] = db.Values{"organization_id": g.OrganizationID, "manages": slices.Contains(managers, member.ID)}
	}
	if err := customers.MustBeStaff(ctx, ids); err != nil {
		return err
	}
	if _, err := model.SyncWith(ctx, g, "members", links); err != nil {
		return err
	}
	g.Managers = managers

	return model.Load(ctx, g, "members")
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
		input.F("managerIds", "sometimes|array|max:100"),
		input.F("managerIds.*", "required|string|size:26|distinct"),
		input.F("abilities", "sometimes|array|max:10"),
		input.F("abilities.*", "required", input.In(abilityNames()...)),
	)
	if err != nil {
		return err
	}
	name, description, blocks := data.String("name"), data.StringOrNil("description"), g.BlocksDownloads
	if data.Has("downloads") {
		blocks = !data.Bool("downloads")
	}
	abilities := g.Abilities
	if data.Has("abilities") {
		abilities = nil
		if given := data.Strings("abilities"); len(given) > 0 {
			abilities = &db.JSON[[]models.Ability]{}
			for _, ability := range models.LentAbilities {
				if slices.Contains(given, string(ability)) {
					abilities.V = append(abilities.V, ability)
				}
			}
		}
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
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		members, err := permissions.Members(ctx, data.Strings("userIds"))
		if err != nil {
			return err
		}
		one := []models.AccessGroup{*g}
		if err := findManagers(ctx, one); err != nil {
			return err
		}
		managers := one[0].Managers
		if data.Has("managerIds") {
			if managers, err = chooseManagers(ctx, members, data.Strings("managerIds")); err != nil {
				return err
			}
		}
		action := models.GroupChanged
		if g.ID == 0 {
			action = models.GroupCreated
			g.Name, g.Description, g.BlocksDownloads, g.AssistantMonthly, g.AgentTools = name, description, blocks, questions, agentTools
			g.Abilities = abilities
			err = tenant.Create(ctx, g)
		} else if g.Name != name || !same(g.Description, description) || g.BlocksDownloads != blocks || !same(g.AssistantMonthly, questions) || !sameList(g.AgentTools, agentTools) || !sameList(g.Abilities, abilities) {
			err = model.Update(ctx, g, db.Values{"name": name, "description": description, "blocks_downloads": blocks, "assistant_monthly": questions, "agent_tools": agentTools, "abilities": abilities})
		}
		if err != nil {
			return err
		}
		if err := sync(ctx, g, members, managers); err != nil {
			return err
		}

		if err := model.Load(ctx, g, "members"); err != nil {
			return err
		}

		details := audit.Details{"members": len(members), "downloads": !blocks, "abilities": g.Gives(), "managers": len(managers)}
		if questions != nil {
			details["questions"] = *questions
		}
		if agentTools != nil {
			details["agentTools"] = len(agentTools.V)
		}

		return audit.Record(ctx, action, audit.OfGroup(g), details)
	})
}

func abilityNames() []string {
	names := make([]string, len(models.LentAbilities))
	for i, ability := range models.LentAbilities {
		names[i] = string(ability)
	}

	return names
}

// chooseManagers refuses who is not in the group, or only reads: the role is the ceiling.
func chooseManagers(ctx context.Context, members []*models.User, ulids []string) ([]int64, error) {
	var ids []int64
	for _, member := range members {
		if slices.Contains(ulids, member.ULID) {
			ids = append(ids, member.ID)
		}
	}
	if len(ids) != len(ulids) {
		return nil, refuse("group_manager_not_member", "Whoever manages a group is in it.")
	}
	if len(ids) == 0 {
		return nil, nil
	}
	reading, err := tenant.Query[models.Membership](ctx).WhereIn("user_id", ids).WhereEq("role", models.Viewer).Exists(ctx)
	if err == nil && reading {
		err = refuse("group_manager_only_reads", "Whoever manages a group has to be an editor at least.")
	}

	return ids, err
}

func same[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

func sameList[T comparable](a, b *db.JSON[[]T]) bool {
	return a == b || a != nil && b != nil && slices.Equal(a.V, b.V)
}
