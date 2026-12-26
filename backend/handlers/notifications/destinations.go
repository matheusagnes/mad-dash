package notifications

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/deliveries"
	"app/input"
	"app/mailroom"
	"app/models"
	"app/services"
	"app/tenant"
)

// destinations are where something is sent: addresses, groups, channels or all of them.
type destinations struct {
	recipients []string
	channels   []models.NotificationChannel
	groups     []models.AccessGroup
}

func destinationFields(r *web.Request) []input.Field {
	settings := &services.From(r).Settings

	return []input.Field{
		input.F("recipients", "sometimes|array|max:"+strconv.Itoa(settings.Notify.Recipients)),
		input.F("recipients.*", "required|email:rfc|max:255"),
		input.F("groups", "sometimes|array|max:20"),
		input.F("groups.*", "required|string|size:26"),
		input.F("channels", "sometimes|array|max:"+strconv.Itoa(settings.Channels)),
		input.F("channels.*", "required|string|size:26"),
	}
}

// IndexGroups lists the groups that something may be sent to, with how many people each one has.
func IndexGroups(r *web.Request) *web.Response {
	groups, err := deliveries.PresentGroups(r)
	if err != nil {
		return web.Fail(err)
	}
	counts, err := db.Table("access_group_members").WhereEq("organization_id", tenant.Organization(r).ID).
		Select("access_group_id AS id").SelectRaw("COUNT(*) AS people").GroupBy("access_group_id").Get[struct{ ID, People int64 }](r)
	if err != nil {
		return web.Fail(err)
	}
	type group struct {
		ULID   string `json:"ulid"`
		Name   string `json:"name"`
		People int64  `json:"people"`
	}
	shown := make([]group, len(groups))
	for i, one := range groups {
		shown[i] = group{ULID: one.ULID, Name: one.Name}
		for _, count := range counts {
			if count.ID == one.ID {
				shown[i].People = count.People
			}
		}
	}

	return api.OK(shown)
}

// change takes what was sent, and keeps the rest as it was.
func (d *destinations) change(ctx context.Context, data input.Data, what string) error {
	if data.Has("recipients") {
		// The ones that were there already stay: who changes the hour of an old delivery is not
		// stopped by a rule that came later. They do not get it any more.
		before := d.recipients
		d.recipients = distinct(data.Strings("recipients"))
		added := slices.DeleteFunc(slices.Clone(d.recipients), func(one string) bool { return slices.Contains(before, one) })
		if err := mailroom.MustApprove(ctx, added); err != nil {
			return err
		}
	}
	left := len(d.recipients)
	for name, count := range map[string]int{"channels": len(d.channels), "groups": len(d.groups)} {
		if data.Has(name) {
			count = len(data.Strings(name))
		}
		left += count
	}
	if left == 0 {
		return api.Fail(http.StatusUnprocessableEntity, api.NotificationNoDestination,
			what+" needs at least one email recipient, one group or one notification channel.", map[string]string{"field": "recipients"})
	}
	if data.Has("channels") {
		ulids := distinct(data.Strings("channels"))
		var err error
		if d.channels, err = tenant.Query[models.NotificationChannel](ctx).WhereIn("ulid", ulids).OrderBy("id").Get(ctx); err != nil {
			return err
		}
		if err := known("channels", ulids, d.channelULIDs()); err != nil {
			return err
		}
	}
	if data.Has("groups") {
		ulids := distinct(data.Strings("groups"))
		present, err := deliveries.PresentGroups(ctx)
		if err != nil {
			return err
		}
		d.groups = slices.DeleteFunc(present, func(g models.AccessGroup) bool { return !slices.Contains(ulids, g.ULID) })
		if err := known("groups", ulids, d.groupULIDs()); err != nil {
			return err
		}
	}

	return nil
}

func known(field string, asked, found []string) error {
	unknown := slices.DeleteFunc(slices.Clone(asked), func(ulid string) bool { return slices.Contains(found, ulid) })
	if len(unknown) == 0 {
		return nil
	}

	return api.Fail(http.StatusNotFound, api.ResourceNotFound, "Unknown notification "+strings.TrimSuffix(field, "s")+".", map[string][]string{field: unknown})
}

func (d *destinations) channelULIDs() []string {
	ulids := make([]string, len(d.channels))
	for i := range d.channels {
		ulids[i] = d.channels[i].ULID
	}

	return ulids
}

func (d *destinations) groupULIDs() []string {
	ulids := make([]string, len(d.groups))
	for i := range d.groups {
		ulids[i] = d.groups[i].ULID
	}

	return ulids
}

// ways are the tables of one kind of delivery.
type ways struct{ channels, groups deliveries.Used }

var (
	ofAlerts        = ways{deliveries.AlertChannels, deliveries.AlertGroups}
	ofSubscriptions = ways{deliveries.SubscriptionChannels, deliveries.SubscriptionGroups}
)

// store makes the tables say what the destinations say.
func (w ways) store(ctx context.Context, id int64, to destinations) error {
	var channels, groups []int64
	for _, c := range to.channels {
		channels = append(channels, c.ID)
	}
	for _, g := range to.groups {
		groups = append(groups, g.ID)
	}
	if err := link(ctx, w.channels, id, channels); err != nil {
		return err
	}

	return link(ctx, w.groups, id, groups)
}

func link(ctx context.Context, table deliveries.Used, id int64, after []int64) error {
	before, err := db.Table(table.Table).WhereEq(table.Owner, id).Pluck[int64](ctx, table.What)
	if err != nil {
		return err
	}
	for _, one := range after {
		if slices.Contains(before, one) {
			continue
		}
		if err := db.Table(table.Table).Insert(ctx, db.Values{table.Owner: id, table.What: one}); err != nil {
			return err
		}
	}
	gone := slices.DeleteFunc(before, func(id int64) bool { return slices.Contains(after, id) })
	if len(gone) == 0 {
		return nil
	}
	_, err = db.Table(table.Table).WhereEq(table.Owner, id).WhereIn(table.What, gone).Delete(ctx)

	return err
}

// of reads the channels and the groups that each one uses.
func (w ways) of(ctx context.Context, ids ...int64) (map[int64]destinations, error) {
	found := map[int64]destinations{}
	pairs, wanted, err := linked(ctx, w.channels, ids)
	if err != nil {
		return nil, err
	}
	channels, err := tenant.Query[models.NotificationChannel](ctx).WhereIn("id", wanted).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range channels {
		for _, owner := range pairs[c.ID] {
			to := found[owner]
			to.channels = append(to.channels, c)
			found[owner] = to
		}
	}
	if pairs, wanted, err = linked(ctx, w.groups, ids); err != nil {
		return nil, err
	}
	groups, err := tenant.Query[models.AccessGroup](ctx).WhereIn("id", wanted).OrderBy("name").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		for _, owner := range pairs[g.ID] {
			to := found[owner]
			to.groups = append(to.groups, g)
			found[owner] = to
		}
	}

	return found, nil
}

// linked gives who uses each thing, and the things.
func linked(ctx context.Context, table deliveries.Used, ids []int64) (map[int64][]int64, []int64, error) {
	pairs, err := db.Table(table.Table).WhereIn(table.Owner, ids).
		Select(table.Owner+" AS owner", table.What+" AS thing").Get[struct{ Owner, Thing int64 }](ctx)
	if err != nil {
		return nil, nil, err
	}
	owners, things := map[int64][]int64{}, []int64{}
	for _, p := range pairs {
		if owners[p.Thing] == nil {
			things = append(things, p.Thing)
		}
		owners[p.Thing] = append(owners[p.Thing], p.Owner)
	}

	return owners, things, nil
}

// distinct keeps the first of each, and is never nil.
func distinct(values []string) []string {
	kept := []string{}
	for _, value := range values {
		if !slices.Contains(kept, value) {
			kept = append(kept, value)
		}
	}

	return kept
}
