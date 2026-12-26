package monitoring

import (
	"context"
	"slices"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/services"
	"app/sources"
	"app/tenant"
)

// Risk is how much a check asks for somebody.
type Risk string

const (
	Open    Risk = "open"    // more people or programs get in than needed
	Off     Risk = "off"     // a protection that is not turned on
	Guarded Risk = "guarded" // nothing to do
)

// Check is one question about who gets in. The studio has a text for each Code.
type Check struct {
	Code  string `json:"code"`
	Risk  Risk   `json:"risk"`
	Count int    `json:"count"`
	// Subjects are the first ones that it is about, when they have a name.
	Subjects []Subject `json:"subjects"`
}

const (
	named = 10                  // of a check
	idle  = 90 * 24 * time.Hour // until something that nobody uses is worth a look
)

type checks struct {
	ctx context.Context
	all []Check
	err error
}

// add is for the things that are open: with none, there is nothing to do.
func (c *checks) add(code string, found []Subject) {
	risk := Guarded
	if len(found) > 0 {
		risk = Open
	}
	c.all = append(c.all, Check{code, risk, len(found), append([]Subject{}, found[:min(len(found), named)]...)})
}

func (c *checks) turned(code string, on bool) {
	risk := Off
	if on {
		risk = Guarded
	}
	c.all = append(c.all, Check{Code: code, Risk: risk, Subjects: []Subject{}})
}

// Security is what is open in the current organization, and what protects it that is off.
func Security(ctx context.Context) ([]Check, error) {
	c := &checks{ctx: ctx}
	for _, look := range []func(){c.people, c.outside, c.programs, c.connections, c.rules} {
		if look(); c.err != nil {
			return nil, c.err
		}
	}

	return c.all, nil
}

const memberKind models.Kind = "member"

func (c *checks) people() {
	members, err := tenant.People(c.ctx).WhereNull("deactivated_at").With("user").OrderBy("id").Get(c.ctx)
	if err != nil {
		c.err = err

		return
	}
	ids := make([]int64, len(members))
	for i := range members {
		ids[i] = members[i].UserID
	}
	strong, err := db.Table("second_factors").WhereIn("user_id", ids).WhereNotNull("confirmed_at").Pluck[int64](c.ctx, "user_id")
	if err != nil {
		c.err = err

		return
	}
	keys, err := db.Table("passkeys").WhereIn("user_id", ids).Pluck[int64](c.ctx, "user_id")
	if err != nil {
		c.err = err

		return
	}
	entries, err := db.Table("sign_ins").WhereIn("user_id", ids).Where("created_at", ">=", date.Now(c.ctx).Add(-idle)).
		Distinct().Pluck[int64](c.ctx, "user_id")
	if err != nil {
		c.err = err

		return
	}
	has := func(ids []int64) map[int64]bool {
		all := map[int64]bool{}
		for _, id := range ids {
			all[id] = true
		}

		return all
	}
	second, came := has(append(strong, keys...)), has(entries)
	var weak, idlers, owners []Subject
	for i := range members {
		m := &members[i]
		if m.User == nil {
			continue
		}
		person := Subject{Kind: memberKind, ULID: m.User.ULID, Name: m.User.Name}
		if m.Role.Includes(models.Admin) && !second[m.UserID] {
			weak = append(weak, person)
		}
		if !came[m.UserID] && m.CreatedAt.Before(date.Now(c.ctx).Add(-idle)) {
			idlers = append(idlers, person)
		}
		if m.Role == models.Owner {
			owners = append(owners, person)
		}
	}
	c.add("admins_without_second_factor", weak)
	c.add("idle_members", idlers)
	// With one owner, losing that account loses the organization.
	c.turned("second_owner", len(owners) > 1)
}

func opens(link *models.PublicLink) (models.Kind, int64) {
	if link.TimelineID != nil {
		return models.TimelineKind, *link.TimelineID
	}

	return models.DashboardKind, *link.DashboardID
}

func (c *checks) outside() {
	// The last day counts in the time zone of the organization, and one day more does not matter here.
	yesterday := date.Now(c.ctx).AddDate(0, 0, -1).UTC().Format(time.DateOnly)
	links, err := tenant.Query[models.PublicLink](c.ctx).WhereEq("enabled", true).WhereNull("revoked_at").OrderBy("id").Get(c.ctx)
	if err != nil {
		c.err = err

		return
	}
	names := Names{}
	for i := range links {
		kind, id := opens(&links[i])
		names.Want(kind, id)
	}
	if c.err = names.Find(c.ctx); c.err != nil {
		return
	}
	var bare, endless, unvisited []Subject
	for i := range links {
		link := &links[i]
		board := names.Of(opens(link))
		if board == nil || board.Deleted || link.LastDay != nil && *link.LastDay < yesterday {
			continue
		}
		if link.Password == nil {
			bare = append(bare, *board)
		}
		if link.LastDay == nil {
			endless = append(endless, *board)
		}
		if limit := date.Now(c.ctx).Add(-idle); link.CreatedAt.Before(limit) && (link.LastVisitedAt == nil || link.LastVisitedAt.Before(limit)) {
			unvisited = append(unvisited, *board)
		}
	}
	c.add("links_without_password", bare)
	c.add("links_without_end", endless)
	c.add("links_without_visits", unvisited)

	strangers, err := c.strangers()
	if err != nil {
		c.err = err

		return
	}
	c.add("reports_to_strangers", strangers)
}

// strangers are the cards and dashboards that are sent to addresses that no member has, or that are
// of somebody of a customer that they do not belong to.
func (c *checks) strangers() ([]Subject, error) {
	members, err := tenant.People(c.ctx).WhereNull("deactivated_at").With("user").Get(c.ctx)
	if err != nil {
		return nil, err
	}
	inside, external := map[string]bool{}, map[string]int64{}
	for i := range members {
		user := members[i].User
		switch {
		case user == nil:
		case members[i].External:
			external[strings.ToLower(user.Email)] = user.ID
		default:
			inside[strings.ToLower(user.Email)] = true
		}
	}
	organization := tenant.Organization(c.ctx).ID
	belongs, err := db.Table("access_group_members").WhereEq("access_group_members.organization_id", organization).
		Join("access_groups", "access_groups.id", "=", "access_group_members.access_group_id").WhereEq("access_groups.customer_part", models.People).
		Select("access_group_members.user_id", "access_groups.customer_id").Get[belonging](c.ctx)
	if err != nil {
		return nil, err
	}
	shelves, err := db.Table("collections").WhereEq("organization_id", organization).WhereNotNull("customer_id").Select("id", "customer_id").Get[struct{ ID, CustomerID int64 }](c.ctx)
	if err != nil {
		return nil, err
	}
	customerOf := map[int64]int64{}
	for _, shelf := range shelves {
		customerOf[shelf.ID] = shelf.CustomerID
	}
	outside := func(addresses []string, collection *int64) bool {
		return slices.ContainsFunc(addresses, func(address string) bool {
			address = strings.ToLower(address)
			if inside[address] {
				return false
			}
			user, known := external[address]

			return !known || collection == nil || !slices.Contains(belongs, belonging{user, customerOf[*collection]})
		})
	}
	alerts, err := tenant.Readable(c.ctx, tenant.Query[models.WidgetAlert](c.ctx).WhereEq("enabled", true).WhereEq("personal", false).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	reports, err := tenant.Readable(c.ctx, tenant.Query[models.DashboardSubscription](c.ctx).WhereEq("enabled", true).WhereEq("personal", false).OrderBy("id"))
	if err != nil {
		return nil, err
	}
	names, sent := Names{}, []Subject{}
	for i := range alerts {
		names.Want(models.WidgetKind, alerts[i].WidgetID)
	}
	for i := range reports {
		names.Want(models.DashboardKind, reports[i].DashboardID)
	}
	if err := names.Find(c.ctx); err != nil {
		return nil, err
	}
	cards, err := placesOf(c.ctx, "widgets")
	if err != nil {
		return nil, err
	}
	places, err := placesOf(c.ctx, "dashboards")
	if err != nil {
		return nil, err
	}
	for i := range alerts {
		if card := names.Of(models.WidgetKind, alerts[i].WidgetID); card != nil && !card.Deleted && outside(alerts[i].Recipients.V, cards[alerts[i].WidgetID]) {
			sent = append(sent, *card)
		}
	}
	for i := range reports {
		if board := names.Of(models.DashboardKind, reports[i].DashboardID); board != nil && !board.Deleted && outside(reports[i].Recipients.V, places[reports[i].DashboardID]) {
			sent = append(sent, *board)
		}
	}

	return sent, nil
}

const (
	keyKind  models.Kind = "key"
	hostKind models.Kind = "host"
)

func (c *checks) programs() {
	now := date.Now(c.ctx)
	keys, err := tenant.Query[models.APIKey](c.ctx).WhereNull("revoked_at").With("user").OrderBy("id").Get(c.ctx)
	if err != nil {
		c.err = err

		return
	}
	var wide, endless, unused []Subject
	for i := range keys {
		key := &keys[i]
		if key.ExpiresAt != nil && !key.ExpiresAt.After(now) || key.User == nil {
			continue
		}
		this := Subject{Kind: keyKind, ULID: key.User.ULID, Name: key.User.Name}
		if key.Scopes == nil {
			wide = append(wide, this)
		}
		if key.ExpiresAt == nil {
			endless = append(endless, this)
		}
		if limit := now.Add(-idle); key.CreatedAt.Before(limit) && (key.LastUsedAt == nil || key.LastUsedAt.Before(limit)) {
			unused = append(unused, this)
		}
	}
	c.add("keys_without_limits", wide)
	c.add("keys_without_end", endless)
	c.add("keys_not_used", unused)

	// Whoever has the secret of one of these signs in as anybody but an owner.
	hosts, err := tenant.Query[models.HostLogin](c.ctx).WhereEq("enabled", true).WhereEq("opens_studio", true).OrderBy("name").OrderBy("id").Get(c.ctx)
	if err != nil {
		c.err = err

		return
	}
	var doors []Subject
	for i := range hosts {
		doors = append(doors, Subject{Kind: hostKind, ULID: hosts[i].ULID, Name: hosts[i].Name})
	}
	c.add("systems_open_studio", doors)
}

func (c *checks) connections() {
	found, err := tenant.Query[models.DataSource](c.ctx).OrderBy("name").OrderBy("id").Get(c.ctx)
	if err != nil {
		c.err = err

		return
	}
	var writable, plain []Subject
	for i := range found {
		this := Subject{Kind: models.SourceKind, ULID: found[i].ULID, Name: found[i].Name}
		if !found[i].ReadOnly {
			writable = append(writable, this)
		}
		if !sources.Encrypted(&found[i]) {
			plain = append(plain, this)
		}
	}
	c.add("writable_connections", writable)
	c.add("connections_not_encrypted", plain)
}

func (c *checks) rules() {
	organization, settings := tenant.Organization(c.ctx), &services.From(c.ctx).Settings
	c.turned("second_factor_required", organization.RequiresSecondFactor)
	c.turned("allowed_networks", organization.AllowedIPs != nil && len(organization.AllowedIPs.V) > 0)
	signOn, err := tenant.Query[models.SsoConnection](c.ctx).WhereEq("enabled", true).Exists(c.ctx)
	if err != nil {
		c.err = err

		return
	}
	if signOn {
		c.turned("passwords_refused", organization.RefusesPasswords)
	}
	c.turned("private_networks_blocked", services.From(c.ctx).Guard.BlockPrivate)
	c.turned("registration_closed", !settings.RegistrationEnabled)
	c.turned("encrypted_address", strings.HasPrefix(settings.URL, "https://"))
}

// belonging is somebody who is of a customer.
type belonging struct{ UserID, CustomerID int64 }

// placesOf are the collections of the content in a table, by its id.
func placesOf(ctx context.Context, table string) (map[int64]*int64, error) {
	found, err := db.Table(table).WhereEq("organization_id", tenant.Organization(ctx).ID).Select("id", "collection_id").Get[struct {
		ID           int64
		CollectionID *int64
	}](ctx)
	of := map[int64]*int64{}
	for _, one := range found {
		of[one.ID] = one.CollectionID
	}

	return of, err
}
