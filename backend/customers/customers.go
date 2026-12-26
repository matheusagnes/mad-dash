// Package customers has what belongs to each client of an organization, who works for it, and
// who its own people are. Who sees what is decided in package permissions, as for the rest.
package customers

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/audit"
	"app/input"
	"app/models"
	"app/tenant"
)

// Of is whose a collection is, or nil. A collection in the trash still belongs to its customer.
func Of(ctx context.Context, collection *int64) (*models.Customer, error) {
	if collection == nil {
		return nil, nil
	}
	found, err := tenant.Query[models.Customer](ctx).
		WhereIn("id", db.Table("collections").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("id", *collection).
			WhereNotNull("customer_id").Select("customer_id")).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &found, err
}

// Awake leaves the data sources of the archived customers out: nothing is read from them by itself.
func Awake(ctx context.Context, sources *model.Builder[models.DataSource]) *model.Builder[models.DataSource] {
	archived := db.Table("customers").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereNotNull("archived_at").Select("id")

	return sources.WhereGroup(func(q *model.Builder[models.DataSource]) *model.Builder[models.DataSource] {
		return q.WhereNull("customer_id").OrWhereGroup(func(q *model.Builder[models.DataSource]) *model.Builder[models.DataSource] {
			return q.WhereNotIn("customer_id", archived)
		})
	})
}

// Visible are the ones that the member works for or is of. Administrators see all.
func Visible(ctx context.Context) *model.Builder[models.Customer] {
	query := tenant.Query[models.Customer](ctx)
	if one := tenant.Customer(ctx); one != 0 {
		query = query.WhereEq("id", one)
	}
	if tenant.Role(ctx).Includes(models.Admin) {
		return query
	}

	return query.WhereNull("archived_at").WhereIn("id", with(ctx, tenant.UserID(ctx)))
}

// with are the ids of the customers whose groups have somebody.
func with(ctx context.Context, user int64) *db.Query {
	organization := tenant.Organization(ctx).ID

	return db.Table("access_groups").WhereEq("organization_id", organization).WhereNotNull("customer_id").
		WhereIn("id", db.Table("access_group_members").WhereEq("organization_id", organization).WhereEq("user_id", user).Select("access_group_id")).
		Select("customer_id")
}

// Has tells whether somebody is of the customer, or works for it.
func Has(ctx context.Context, customer, user int64) (bool, error) {
	return with(ctx, user).WhereEq("customer_id", customer).Exists(ctx)
}

// OpenTo are the organizations where somebody is of a customer that is not archived.
func OpenTo(user int64) *db.Query {
	return db.Table("access_groups").WhereEq("customer_part", models.People).
		WhereIn("customer_id", db.Table("customers").WhereNull("archived_at").Select("id")).
		WhereIn("id", db.Table("access_group_members").WhereEq("user_id", user).Select("access_group_id")).
		Select("organization_id")
}

// Create makes a customer with its two groups.
func Create(ctx context.Context, c *models.Customer) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if c.BrandText == "" {
			c.BrandText = "{}"
		}
		c.CreatedBy, c.Paused.V = tenant.Author(ctx), []models.Pause{}
		if err := tenant.Create(ctx, c); err != nil {
			return err
		}
		for _, part := range []string{models.Team, models.People} {
			name, err := groupName(ctx, c, part)
			if err != nil {
				return err
			}
			if err := tenant.Create(ctx, &models.AccessGroup{Name: name, CustomerID: &c.ID, Part: &part}); err != nil {
				return err
			}
		}

		return audit.Record(ctx, models.CustomerCreated, audit.OfCustomer(c), nil)
	})
}

// groupName is what the group is called in the data access rules. The studio says it in the
// language of the reader, by the part.
func groupName(ctx context.Context, c *models.Customer, part string) (string, error) {
	name := c.Name + " · " + part
	taken, err := tenant.Query[models.AccessGroup](ctx).WhereEq("name", name).
		WhereGroup(func(q *model.Builder[models.AccessGroup]) *model.Builder[models.AccessGroup] {
			return q.WhereNull("customer_id").OrWhereGroup(func(q *model.Builder[models.AccessGroup]) *model.Builder[models.AccessGroup] {
				return q.Where("customer_id", "<>", c.ID)
			})
		}).Exists(ctx)
	if err == nil && taken {
		err = refuse("name", "unique", "A group has this name.")
	}

	return name, err
}

// Change gives it another name or another look, or tells whether its people may take files out.
func Change(ctx context.Context, c *models.Customer, name string, code *string, brand models.Brand, downloads bool) error {
	text, err := brand.Text()
	if err != nil {
		return err
	}
	before, err := c.Brand().Text()
	if err != nil {
		return err
	}
	groups, err := groupsOf(ctx, c)
	if err != nil {
		return err
	}
	var changed []string
	for part, differs := range map[string]bool{
		"name": c.Name != name, "code": codeOf(c.Code) != codeOf(code), "look": before != text, "downloads": groups[models.People].BlocksDownloads == downloads,
	} {
		if differs {
			changed = append(changed, part)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	slices.Sort(changed)

	return audit.Change(ctx, models.CustomerChanged, audit.OfCustomer(c), audit.Details{"changed": changed}, func(ctx context.Context) error {
		if err := model.Update(ctx, c, db.Values{"name": name, "code": code, "brand_json": text}); err != nil {
			return err
		}
		for part, group := range groups {
			name, err := groupName(ctx, c, part)
			if err != nil {
				return err
			}
			blocks := part == models.People && !downloads
			if err := model.Update(ctx, group, db.Values{"name": name, "blocks_downloads": blocks}); err != nil {
				return err
			}
		}

		return nil
	})
}

func codeOf(code *string) string {
	if code == nil {
		return ""
	}

	return *code
}

func groupsOf(ctx context.Context, c *models.Customer) (map[string]*models.AccessGroup, error) {
	found, err := tenant.Query[models.AccessGroup](ctx).WhereEq("customer_id", c.ID).Get(ctx)
	groups := map[string]*models.AccessGroup{}
	for i := range found {
		groups[*found[i].Part] = &found[i]
	}

	return groups, err
}

// Groups are the two of each customer, with who is in them, by customer and part.
func Groups(ctx context.Context, customers []int64) (map[int64]map[string]*models.AccessGroup, error) {
	found, err := tenant.Query[models.AccessGroup](ctx).WhereIn("customer_id", customers).With("members").Get(ctx)
	groups := map[int64]map[string]*models.AccessGroup{}
	for i := range found {
		group := &found[i]
		if groups[*group.CustomerID] == nil {
			groups[*group.CustomerID] = map[string]*models.AccessGroup{}
		}
		slices.SortFunc(group.Members, func(a, b models.User) int { return strings.Compare(a.Name+a.ULID, b.Name+b.ULID) })
		groups[*group.CustomerID][*group.Part] = group
	}

	return groups, err
}

// Staff puts exactly these people to work for the customer. Nobody is of a customer and of the
// organization.
func Staff(ctx context.Context, c *models.Customer, people []*models.User) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		ids := make([]int64, len(people))
		for i, user := range people {
			ids[i] = user.ID
		}
		if err := MustBeStaff(ctx, ids); err != nil {
			return err
		}
		groups, err := groupsOf(ctx, c)
		if err != nil {
			return err
		}
		links := map[int64]db.Values{}
		for _, id := range ids {
			links[id] = db.Values{"organization_id": c.OrganizationID}
		}
		if _, err := model.SyncWith(ctx, groups[models.Team], "members", links); err != nil {
			return err
		}

		return audit.Record(ctx, models.CustomerTeamChanged, audit.OfCustomer(c), audit.Details{"members": len(ids)})
	})
}

// MustBeStaff refuses the people of the customers where only somebody of the organization may be.
func MustBeStaff(ctx context.Context, users []int64) error {
	if len(users) == 0 {
		return nil
	}
	external, err := tenant.Query[models.Membership](ctx).WhereIn("user_id", users).WhereEq("external", true).Exists(ctx)
	if err == nil && external {
		err = refuse("userIds", "external", "Somebody here is of a customer.")
	}

	return err
}

// Admit lets somebody of the customer in. They are already a member, and only of customers.
func Admit(ctx context.Context, customer int64, user *models.User) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		c, err := tenant.Query[models.Customer](ctx).WhereEq("id", customer).First(ctx)
		if err != nil {
			return err
		}
		external, err := tenant.Query[models.Membership](ctx).WhereEq("user_id", user.ID).WhereEq("external", true).Exists(ctx)
		if err != nil {
			return err
		}
		if !external {
			return refuse("email", "staff", "This person is of the organization.")
		}
		groups, err := groupsOf(ctx, &c)
		if err != nil {
			return err
		}
		if _, err := model.AttachMissingWith(ctx, groups[models.People], map[int64]db.Values{user.ID: {"organization_id": c.OrganizationID}}, "members"); err != nil {
			return err
		}

		return audit.Record(ctx, models.CustomerPersonAdded, audit.OfUser(user), audit.Details{"customer": c.Name})
	})
}

// Dismiss takes somebody of the customer out. Whoever is of no other leaves the organization.
func Dismiss(ctx context.Context, c *models.Customer, user string) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		groups, err := groupsOf(ctx, c)
		if err != nil {
			return err
		}
		member, err := tenant.Query[models.Membership](ctx).WhereEq("external", true).
			WhereIn("user_id", db.Table("users").WhereEq("ulid", user).Select("id")).With("user").First(ctx)
		if err != nil {
			return err
		}
		gone, err := model.DetachFrom(ctx, groups[models.People], "members", member.UserID)
		if err != nil {
			return err
		}
		if gone == 0 {
			return api.NotFound()
		}
		// An old link would let them in again.
		_, err = tenant.Query[models.OrganizationInvitation](ctx).WhereEq("customer_id", c.ID).
			WhereRaw("LOWER(email) = ?", strings.ToLower(member.User.Email)).Delete(ctx)
		if err != nil {
			return err
		}
		// What they asked to be told of would start again if they came back.
		if _, err := tenant.Query[models.WidgetAlert](ctx).WhereEq("personal", true).WhereEq("run_as_user_id", member.UserID).WhereEq("customer_id", c.ID).Delete(ctx); err != nil {
			return err
		}
		if _, err := tenant.Query[models.DashboardSubscription](ctx).WhereEq("personal", true).WhereEq("run_as_user_id", member.UserID).WhereEq("customer_id", c.ID).Delete(ctx); err != nil {
			return err
		}
		if err := audit.Record(ctx, models.CustomerPersonRemoved, audit.OfUser(member.User), audit.Details{"customer": c.Name}); err != nil {
			return err
		}
		others, err := with(ctx, member.UserID).Exists(ctx)
		if err != nil || others {
			return err
		}

		if _, err := tenant.Query[models.AccessGrant](ctx).WhereEq("user_id", member.UserID).Delete(ctx); err != nil {
			return err
		}

		return model.Delete(ctx, &member)
	})
}

// Leave takes somebody who is of the organization now out of every customer that they were of.
func Leave(ctx context.Context, user *models.User) error {
	groups, err := tenant.Query[models.AccessGroup](ctx).WhereEq("customer_part", models.People).
		WhereIn("id", db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("user_id", user.ID).Select("access_group_id")).Get(ctx)
	if err != nil {
		return err
	}
	for i := range groups {
		if _, err := model.DetachFrom(ctx, &groups[i], "members", user.ID); err != nil {
			return err
		}
		c, err := tenant.Query[models.Customer](ctx).WhereEq("id", *groups[i].CustomerID).First(ctx)
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, models.CustomerPersonRemoved, audit.OfUser(user), audit.Details{"customer": c.Name}); err != nil {
			return err
		}
	}

	return nil
}

// Archive closes everything of the customer at once. What was sent by itself stops, and is
// remembered for whoever opens it again.
func Archive(ctx context.Context, c *models.Customer) error {
	return audit.Change(ctx, models.CustomerArchived, audit.OfCustomer(c), nil, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		collections, sources := owned(ctx, "collections", c.ID), owned(ctx, "data_sources", c.ID)
		alerts := tenant.Query[models.WidgetAlert](ctx).WhereEq("enabled", true).
			WhereGroup(func(alerts *model.Builder[models.WidgetAlert]) *model.Builder[models.WidgetAlert] {
				return alerts.WhereEq("customer_id", c.ID).OrWhereGroup(func(alerts *model.Builder[models.WidgetAlert]) *model.Builder[models.WidgetAlert] {
					return alerts.WhereIn("widget_id", db.Table("widgets").WhereEq("organization_id", c.OrganizationID).WhereGroup(func(q *db.Query) *db.Query {
						return q.WhereIn("collection_id", collections).OrWhereGroup(func(q *db.Query) *db.Query { return q.WhereIn("data_source_id", sources) })
					}).Select("id"))
				})
			})
		subscriptions := tenant.Query[models.DashboardSubscription](ctx).WhereEq("enabled", true).
			WhereGroup(func(sent *model.Builder[models.DashboardSubscription]) *model.Builder[models.DashboardSubscription] {
				return sent.WhereEq("customer_id", c.ID).OrWhereGroup(func(sent *model.Builder[models.DashboardSubscription]) *model.Builder[models.DashboardSubscription] {
					return sent.WhereIn("dashboard_id", db.Table("dashboards").WhereEq("organization_id", c.OrganizationID).WhereIn("collection_id", collections).Select("id"))
				})
			})
		paused := append([]models.Pause{}, c.Paused.V...)
		stopped, err := alerts.Pluck[string](ctx, "ulid")
		if err != nil {
			return err
		}
		for _, ulid := range stopped {
			paused = append(paused, models.Pause{Kind: Alert, ULID: ulid})
		}
		if stopped, err = subscriptions.Pluck[string](ctx, "ulid"); err != nil {
			return err
		}
		for _, ulid := range stopped {
			paused = append(paused, models.Pause{Kind: Subscription, ULID: ulid})
		}
		if _, err := alerts.Update(ctx, db.Values{"enabled": false}); err != nil {
			return err
		}
		if _, err := subscriptions.Update(ctx, db.Values{"enabled": false}); err != nil {
			return err
		}
		// The sessions in the page of another system are of one customer.
		if _, err := model.Query[models.AccessToken]().WhereEq("customer_id", c.ID).Delete(ctx); err != nil {
			return err
		}
		c.ArchivedAt, c.Paused.V = new(date.Now(ctx)), paused

		return model.Save(ctx, c)
	})
}

// The kinds of a pause.
const (
	Alert        = "alert"
	Subscription = "subscription"
)

func owned(ctx context.Context, table string, customer int64) *db.Query {
	return db.Table(table).WhereEq("organization_id", tenant.Organization(ctx).ID).WhereEq("customer_id", customer).Select("id")
}

// Delete is for a customer that has nothing, not even in the trash. Its people leave with it.
func Delete(ctx context.Context, c *models.Customer) error {
	return audit.Change(ctx, models.CustomerDeleted, audit.OfCustomer(c), nil, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		if used, err := used(ctx, c); err != nil {
			return err
		} else if used {
			return api.Fail(http.StatusConflict, api.CustomerNotEmpty, "The customer still has collections or connections.")
		}
		groups, err := Groups(ctx, []int64{c.ID})
		if err != nil {
			return err
		}
		for _, person := range groups[c.ID][models.People].Members {
			if err := Dismiss(ctx, c, person.ULID); err != nil {
				return err
			}
		}

		return model.Delete(ctx, c)
	})
}

func used(ctx context.Context, c *models.Customer) (bool, error) {
	for _, table := range []string{"collections", "data_sources"} {
		used, err := db.Table(table).WhereEq("organization_id", c.OrganizationID).WhereEq("customer_id", c.ID).Exists(ctx)
		if err != nil || used {
			return used, err
		}
	}

	return false, nil
}

// Reopen gives the customer back. Nothing is sent again until somebody chooses it.
func Reopen(ctx context.Context, c *models.Customer) error {
	return audit.Change(ctx, models.CustomerReopened, audit.OfCustomer(c), nil, func(ctx context.Context) error {
		c.ArchivedAt = nil

		return model.Save(ctx, c)
	})
}

// Resume sends the chosen ones again, and forgets the rest.
func Resume(ctx context.Context, c *models.Customer, chosen []string) error {
	return audit.Change(ctx, models.CustomerResumed, audit.OfCustomer(c), audit.Details{"count": len(chosen)}, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		var alerts, subscriptions []string
		for _, ulid := range chosen {
			i := slices.IndexFunc(c.Paused.V, func(p models.Pause) bool { return p.ULID == ulid })
			switch {
			case i < 0:
				return refuse("chosen", "exists", "This is not waiting.")
			case c.Paused.V[i].Kind == Alert:
				alerts = append(alerts, ulid)
			default:
				subscriptions = append(subscriptions, ulid)
			}
		}
		if len(alerts) > 0 {
			if _, err := tenant.Query[models.WidgetAlert](ctx).WhereIn("ulid", alerts).Update(ctx, db.Values{"enabled": true}); err != nil {
				return err
			}
		}
		if len(subscriptions) > 0 {
			if _, err := tenant.Query[models.DashboardSubscription](ctx).WhereIn("ulid", subscriptions).Update(ctx, db.Values{"enabled": true}); err != nil {
				return err
			}
		}
		c.Paused.V = []models.Pause{}

		return model.Save(ctx, c)
	})
}

// Parts are what something is made of, by their ULIDs: also what its questions and its filters read.
type Parts struct{ Cards, Models, Sources []string }

// Closed tells whether something in a collection may not go to who has no account: it is of an
// archived customer, or it is of one and has something of another.
func Closed(ctx context.Context, collection *int64, parts Parts) (bool, error) {
	organization := tenant.Organization(ctx).ID
	owner, err := Of(ctx, collection)
	if err != nil || owner != nil && owner.ArchivedAt != nil {
		return true, err
	}
	refused := db.Table("customers").WhereEq("organization_id", organization).Select("id")
	if owner == nil {
		refused = refused.WhereNotNull("archived_at")
	} else {
		refused = refused.Where("id", "<>", owner.ID)
	}
	of := func(table string) *db.Query {
		return db.Table(table).WhereEq("organization_id", organization).WhereIn("customer_id", refused)
	}
	if len(parts.Sources) > 0 {
		if closed, err := of("data_sources").WhereIn("ulid", parts.Sources).Exists(ctx); err != nil || closed {
			return closed, err
		}
	}
	for table, ulids := range map[string][]string{"widgets": parts.Cards, "datasets": parts.Models} {
		if len(ulids) == 0 {
			continue
		}
		closed, err := db.Table(table).WhereEq("organization_id", organization).WhereIn("ulid", ulids).WhereGroup(func(q *db.Query) *db.Query {
			return q.WhereIn("collection_id", of("collections").Select("id")).
				OrWhereGroup(func(q *db.Query) *db.Query { return q.WhereIn("data_source_id", of("data_sources").Select("id")) })
		}).Exists(ctx)
		if err != nil || closed {
			return closed, err
		}
	}

	return false, nil
}

// Whose are the customers that something in a collection has anything of, in order.
func Whose(ctx context.Context, collection *int64, parts Parts) ([]int64, error) {
	of := func(table string) *db.Query {
		return db.Table(table).WhereEq("organization_id", tenant.Organization(ctx).ID)
	}
	collections := []int64{}
	if collection != nil {
		collections = append(collections, *collection)
	}
	sources, err := of("data_sources").WhereIn("ulid", parts.Sources).Pluck[int64](ctx, "id")
	if err != nil {
		return nil, err
	}
	for table, ulids := range map[string][]string{"widgets": parts.Cards, "datasets": parts.Models} {
		for column, ids := range map[string]*[]int64{"collection_id": &collections, "data_source_id": &sources} {
			found, err := of(table).WhereIn("ulid", ulids).WhereNotNull(column).Pluck[int64](ctx, column)
			if err != nil {
				return nil, err
			}
			*ids = append(*ids, found...)
		}
	}
	whose := []int64{}
	for table, ids := range map[string][]int64{"collections": collections, "data_sources": sources} {
		found, err := of(table).WhereIn("id", ids).WhereNotNull("customer_id").Pluck[int64](ctx, "customer_id")
		if err != nil {
			return nil, err
		}
		whose = append(whose, found...)
	}
	slices.Sort(whose)

	return slices.Compact(whose), nil
}

// Joined tells whether something has a part of a customer that is not in the ones that somebody
// agreed with, when they chose who sees it.
func Joined(ctx context.Context, collection *int64, parts Parts, agreed []int64) (bool, error) {
	whose, err := Whose(ctx, collection, parts)

	return slices.ContainsFunc(whose, func(id int64) bool { return !slices.Contains(agreed, id) }), err
}

// Chosen is whose something is after a request that may say it. Whoever makes something says it
// for a customer that they work for; only administrators change it later.
func Chosen(ctx context.Context, data input.Data, from *int64, isNew bool) (*int64, error) {
	if !data.Has(Field) {
		return from, nil
	}
	if !isNew && !tenant.Role(ctx).Includes(models.Admin) {
		return nil, api.Fail(http.StatusForbidden, api.AuthForbidden, "Insufficient role.", map[string]models.Role{"requiredRole": models.Admin})
	}
	ulid := data.String(Field)
	if ulid == "" {
		return nil, nil
	}
	c, err := Visible(ctx).WhereEq("ulid", ulid).First(ctx)
	if db.IsNotFound(err) {
		return nil, refuse(Field, "exists", "There is no such customer.")
	}
	if err != nil {
		return nil, err
	}
	if c.ArchivedAt != nil && (from == nil || *from != c.ID) {
		return nil, refuse(Field, "archived", "This customer is archived.")
	}

	return &c.ID, nil
}

// Field is where a request says whose something is.
const Field = "customerUlid"

// NewCollection makes a collection, of a customer or of none.
func NewCollection(ctx context.Context, collection *models.Collection, customer *int64) error {
	collection.CreatedBy = tenant.Author(ctx)

	return tenant.CreateWithSlug(ctx, "collections", collection.Name, "collection", func(ctx context.Context, slug string) error {
		collection.Slug, collection.ID = slug, 0
		collection.CustomerID, collection.Restricted = customer, customer != nil
		if err := tenant.Create(ctx, collection); err != nil {
			return err
		}

		return Moved(ctx, models.CollectionSubject, collection.ID, audit.OfCollection(collection), nil, customer, db.Values{})
	})
}

// Moved writes down that something is of another customer now, or of none. What was of one
// stays closed until somebody opens it, also to the customers that it was given to before.
func Moved(ctx context.Context, kind models.Subject, id int64, subject audit.Subject, from, to *int64, values db.Values) error {
	if from == nil && to == nil || from != nil && to != nil && *from == *to {
		return nil
	}
	name := ""
	if to != nil {
		c, err := tenant.Query[models.Customer](ctx).WhereEq("id", *to).First(ctx)
		if err != nil {
			return err
		}
		name = c.Name
	}
	values["customer_id"], values["restricted"] = to, true
	if kind == models.DataSourceSubject {
		// It answers for nobody else, and nobody else answers for it.
		values["per_customer"] = false
		_, err := tenant.Query[models.CustomerDatabase](ctx).WhereGroup(func(q *model.Builder[models.CustomerDatabase]) *model.Builder[models.CustomerDatabase] {
			return q.WhereEq("target_id", id).OrWhereGroup(func(q *model.Builder[models.CustomerDatabase]) *model.Builder[models.CustomerDatabase] {
				return q.WhereEq("data_source_id", id)
			})
		}).Delete(ctx)
		if err != nil {
			return err
		}
	}
	_, err := tenant.Query[models.GroupAccessGrant](ctx).WhereEq("subject_type", kind).WhereEq("subject_id", id).
		WhereIn("access_group_id", db.Table("access_groups").WhereEq("organization_id", tenant.Organization(ctx).ID).WhereNotNull("customer_id").Select("id")).
		Delete(ctx)
	if err != nil {
		return err
	}

	return audit.Record(ctx, models.CustomerContent, subject, audit.Details{"customer": name})
}

// Names are the customers that the member may know of, by their id. Somebody who was given one
// collection is not told whose it is.
func Names(ctx context.Context, ids []*int64) (map[int64]*Name, error) {
	var known []int64
	for _, id := range ids {
		if id != nil {
			known = append(known, *id)
		}
	}
	if known == nil {
		return nil, nil
	}
	found, err := Visible(ctx).WhereIn("id", known).Get(ctx)
	names := map[int64]*Name{}
	for _, c := range found {
		names[c.ID] = &Name{c.ULID, c.Name}
	}

	return names, err
}

type Name struct {
	ULID string `json:"ulid" db:"ulid"`
	Name string `json:"name"`
}

// Open is a customer for its own people, who may be of more than one.
type Open struct {
	Name
	// Brand is the one of the organization with what the customer has of its own.
	Brand *models.BrandSummary `json:"brand,omitzero"`
}

// Door is what a member is told about the organization. The people of a customer are not told
// its name, but the one that it chose to be known by, or else the one of their customer.
func Door(ctx context.Context, m *models.Membership) (models.OrganizationSummary, []Open, error) {
	shown := m.Organization.Summary()
	if !m.External {
		return shown, nil, nil
	}
	mine, err := Visible(tenant.WithMembership(ctx, m)).OrderBy("name").Get(ctx)
	if err != nil {
		return shown, nil, err
	}
	brand := m.Organization.Brand()
	open := make([]Open, len(mine))
	for i := range mine {
		open[i] = Open{Name{mine[i].ULID, mine[i].Name}, brand.Over(&mine[i]).Summary()}
	}
	shown.Slug, shown.PlanCode, shown.Name = "", "", brand.Name
	if shown.Name == "" && len(mine) > 0 {
		shown.Name = mine[0].Name
	}

	return shown, open, nil
}

func refuse(field, rule, message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, message, map[string][]string{field: {rule}})
}
