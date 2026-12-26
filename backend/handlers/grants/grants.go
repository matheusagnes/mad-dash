// Package grants decides who has access to a data source or a collection.
package grants

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/customers"
	"app/engine/ordered"
	"app/input"
	"app/models"
	"app/permissions"
	"app/tenant"
)

// resource is what is being given access to.
type resource struct {
	kind       models.Subject
	id         int64
	named      audit.Subject
	restricted bool
	customer   *int64
	restrict   func(ctx context.Context, restricted bool) error
}

func ShowDataSource(r *web.Request) *web.Response   { return show(r, dataSource) }
func UpdateDataSource(r *web.Request) *web.Response { return update(r, dataSource) }
func ShowCollection(r *web.Request) *web.Response   { return show(r, collection) }
func UpdateCollection(r *web.Request) *web.Response { return update(r, collection) }

func dataSource(r *web.Request) (*resource, error) {
	source, err := tenant.Query[models.DataSource](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return nil, err
	}

	return managed(r, &resource{models.DataSourceSubject, source.ID, audit.OfDataSource(&source), source.Restricted, source.CustomerID, func(ctx context.Context, restricted bool) error {
		return model.Update(ctx, &source, db.Values{"restricted": restricted})
	}})
}

func collection(r *web.Request) (*resource, error) {
	collection, err := tenant.Query[models.Collection](r).WhereEq("ulid", r.PathValue("ulid")).First(r)
	if err != nil {
		return nil, err
	}

	if collection.PersonID != nil {
		return nil, api.Fail(http.StatusConflict, api.VersionConflict, "The folder of a person is only theirs.",
			map[string]string{"reason": "personal_folder"})
	}

	return managed(r, &resource{models.CollectionSubject, collection.ID, audit.OfCollection(&collection), collection.Restricted, collection.CustomerID, func(ctx context.Context, restricted bool) error {
		return model.Update(ctx, &collection, db.Values{"restricted": restricted})
	}})
}

func managed(ctx context.Context, of *resource) (*resource, error) {
	may, err := permissions.Of(ctx)
	if err != nil {
		return nil, err
	}

	return of, may.MustManage(of.kind, of.id)
}

func show(r *web.Request, find func(*web.Request) (*resource, error)) *web.Response {
	of, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := state(r, of)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

type member struct {
	models.GroupMember
	Permission string `json:"permission"`
	Queries    string `json:"queries,omitzero"`
}

type group struct {
	ULID       string `json:"ulid"`
	Name       string `json:"name"`
	Permission string `json:"permission"`
	Queries    string `json:"queries,omitzero"` // of a connection: what they may ask it by themselves
}

type access struct {
	Restricted bool `json:"restricted"`
	// OfCustomer is for what cannot be open to everybody.
	OfCustomer      bool                        `json:"ofCustomer,omitzero"`
	AvailableGroups []models.AccessGroupSummary `json:"availableGroups"`
	Groups          []group                     `json:"groups"`
	Members         []member                    `json:"members"`
}

func state(ctx context.Context, of *resource) (*access, error) {
	groups := tenant.Query[models.AccessGroup](ctx)
	if !tenant.Role(ctx).Includes(models.Admin) {
		// The name of a customer is not for everybody who may open a connection.
		groups = groups.WhereNull("customer_id")
	}
	available, err := groups.With("members").OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	toGroups, err := granted[models.GroupAccessGrant](ctx, of).With("group").Get(ctx)
	if err != nil {
		return nil, err
	}
	toMembers, err := granted[models.AccessGrant](ctx, of).With("user").Get(ctx)
	if err != nil {
		return nil, err
	}

	shown := &access{of.restricted, of.customer != nil, make([]models.AccessGroupSummary, len(available)), []group{}, []member{}}
	for i := range available {
		shown.AvailableGroups[i] = available[i].Summary()
	}
	for _, grant := range toGroups {
		if grant.Group.CustomerID != nil && !tenant.Role(ctx).Includes(models.Admin) {
			continue
		}
		shown.Groups = append(shown.Groups, group{grant.Group.ULID, grant.Group.Name, grant.Permission, of.asks(grant.Queries)})
	}
	for _, grant := range toMembers {
		shown.Members = append(shown.Members, member{
			models.GroupMember{ULID: grant.User.ULID, Name: grant.User.Name, Email: grant.User.Email}, grant.Permission, of.asks(grant.Queries),
		})
	}
	slices.SortStableFunc(shown.Groups, func(a, b group) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortStableFunc(shown.Members, func(a, b member) int { return cmp.Compare(a.Name, b.Name) })

	return shown, nil
}

// asks is what a grant lets somebody ask. A collection is not asked anything.
func (r *resource) asks(queries string) string {
	if r.kind != models.DataSourceSubject {
		return ""
	}

	return cmp.Or(queries, "sql")
}

func granted[M any](ctx context.Context, of *resource) *model.Builder[M] {
	return tenant.Query[M](ctx).WhereEq("subject_type", of.kind).WhereEq("subject_id", of.id)
}

// update replaces who has access. The groups stay as they are when they are not sent, and
// so does what each one may do.
func update(r *web.Request, find func(*web.Request) (*resource, error)) *web.Response {
	of, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("restricted", "required|boolean"),
		input.F("userIds", "sometimes|array"),
		input.F("userIds.*", "string|max:26"),
		input.F("groupIds", "sometimes|array|max:1000"),
		input.F("groupIds.*", "required|string|size:26|distinct"),
		input.F("userPermissions", "sometimes|array|max:1000"),
		input.F("userPermissions.*", input.In(permissions.Levels...)),
		input.F("groupPermissions", "sometimes|array|max:1000"),
		input.F("groupPermissions.*", input.In(permissions.Levels...)),
		input.F("userQueries", "sometimes|array|max:1000"),
		input.F("userQueries.*", input.In(permissions.Queries...)),
		input.F("groupQueries", "sometimes|array|max:1000"),
		input.F("groupQueries.*", input.In(permissions.Queries...)),
		input.F(customers.ConfirmField, "sometimes|boolean"),
	)
	if err != nil {
		return web.Fail(err)
	}
	if err := save(r, of, data); err != nil {
		return web.Fail(err)
	}
	shown, err := state(r, of)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func save(ctx context.Context, of *resource, data input.Data) error {
	users := slices.DeleteFunc(unique(data.Strings("userIds")), func(ulid string) bool { return ulid == "" })
	if of.customer != nil && !data.Bool("restricted") {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "What is of a customer is never open to everybody.",
			map[string][]string{"restricted": {"customer"}})
	}
	members, err := permissions.Members(ctx, users)
	if err != nil {
		return err
	}
	ids := make([]int64, len(members))
	for i, user := range members {
		ids[i] = user.ID
	}
	// The people of a customer get in through its group.
	if err := customers.MustBeStaff(ctx, ids); err != nil {
		return err
	}
	toMembers, err := levels(data, "userPermissions", users)
	if err != nil {
		return err
	}
	usersAsk, err := levels(data, "userQueries", users)
	if err != nil {
		return err
	}
	groups, err := groupsOf(ctx, data.Strings("groupIds"))
	if err != nil {
		return err
	}
	toGroups, err := levels(data, "groupPermissions", data.Strings("groupIds"))
	if err != nil {
		return err
	}
	groupsAsk, err := levels(data, "groupQueries", data.Strings("groupIds"))
	if err != nil {
		return err
	}

	details := audit.Details{"restricted": data.Bool("restricted"), "members": len(members)}
	if data.Has("groupIds") {
		details["groups"] = len(groups)
		opened, err := opens(ctx, of, groups)
		if err != nil {
			return err
		}
		if err := customers.MustConfirm(opened, data.Bool(customers.ConfirmField)); err != nil {
			return err
		}
		if len(opened) > 0 {
			details["shared"] = len(opened)
		}
	}

	return audit.Change(ctx, models.AccessChanged, of.named, details, func(ctx context.Context) error {
		of.restricted = data.Bool("restricted")
		if err := of.restrict(ctx, of.restricted); err != nil {
			return err
		}
		byID := map[int64]grant{}
		for _, user := range members {
			byID[user.ID] = grant{toMembers[user.ULID], usersAsk[user.ULID]}
		}
		if err := replace[models.AccessGrant](ctx, of, "user_id", byID); err != nil {
			return err
		}
		if !data.Has("groupIds") {
			return nil
		}
		byID = map[int64]grant{}
		for _, group := range groups {
			byID[group.ID] = grant{toGroups[group.ULID], groupsAsk[group.ULID]}
		}
		if !tenant.Role(ctx).Includes(models.Admin) {
			// They were not shown the groups of the customers, so they did not take them out.
			unseen, err := granted[models.GroupAccessGrant](ctx, of).
				WhereIn("access_group_id", db.Table("access_groups").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereNotNull("customer_id").Select("id")).
				Pluck[int64](ctx, "access_group_id")
			if err != nil {
				return err
			}
			for _, group := range unseen {
				byID[group] = grant{}
			}
		}

		return replace[models.GroupAccessGrant](ctx, of, "access_group_id", byID)
	})
}

// opens is what the groups that did not have it yet would read whole.
func opens(ctx context.Context, of *resource, groups []models.AccessGroup) ([]customers.Whole, error) {
	had, err := granted[models.GroupAccessGrant](ctx, of).Pluck[int64](ctx, "access_group_id")
	if err != nil {
		return nil, err
	}
	var added []int64
	for _, group := range groups {
		if !slices.Contains(had, group.ID) {
			added = append(added, group.ID)
		}
	}

	return customers.Given(ctx, of.kind, of.id, of.customer, added)
}

// grant is what somebody may do. What is empty stays as it is.
type grant struct{ permission, queries string }

// replace leaves a grant for each id in chosen.
func replace[M any](ctx context.Context, of *resource, column string, chosen map[int64]grant) error {
	kept := []int64{}
	for _, id := range slices.Sorted(maps.Keys(chosen)) {
		kept = append(kept, id)
		key := db.Values{
			"organization_id": tenant.Organization(ctx).ID, "subject_type": of.kind, "subject_id": of.id, column: id,
		}
		to, changes := chosen[id], db.Values{}
		row, _, err := model.FirstOrCreate[M](ctx, key, db.Values{
			"created_by": tenant.UserID(ctx), "permission": cmp.Or(to.permission, "edit"), "queries": cmp.Or(to.queries, "sql"),
		})
		if to.permission != "" {
			changes["permission"] = to.permission
		}
		if to.queries != "" {
			changes["queries"] = to.queries
		}
		if err == nil && len(changes) > 0 {
			err = model.Update(ctx, &row, changes)
		}
		if err != nil {
			return err
		}
	}
	others := granted[M](ctx, of)
	if len(kept) > 0 {
		others = others.WhereNotIn(column, kept)
	}
	_, err := others.Delete(ctx)

	return err
}

func levels(data input.Data, field string, chosen []string) (map[string]string, error) {
	levels := map[string]string{}
	sent, _ := data.Get(field)
	for ulid, level := range ordered.Entries(sent) {
		if !slices.Contains(chosen, ulid) {
			return nil, api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
				"Permissions must refer to selected members or groups.")
		}
		levels[ulid], _ = level.(string)
	}

	return levels, nil
}

func groupsOf(ctx context.Context, ulids []string) ([]models.AccessGroup, error) {
	if len(ulids) == 0 {
		return nil, nil
	}
	query := tenant.Query[models.AccessGroup](ctx).WhereIn("ulid", ulids)
	if !tenant.Role(ctx).Includes(models.Admin) {
		query = query.WhereNull("customer_id")
	}
	groups, err := query.Get(ctx)
	if err == nil && len(groups) != len(ulids) {
		err = api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"Every groupId must belong to this organization.", map[string][]string{"groupIds": {"not_a_group"}})
	}

	return groups, err
}

func unique(values []string) []string {
	var out []string
	for _, value := range values {
		if !slices.Contains(out, value) {
			out = append(out, value)
		}
	}

	return out
}
