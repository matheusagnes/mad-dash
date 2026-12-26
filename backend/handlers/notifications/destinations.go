package notifications

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/api"
	"app/input"
	"app/mailroom"
	"app/models"
	"app/services"
	"app/tenant"
)

// used is the table that says which channels something uses.
type used struct{ table, column string }

var (
	alertChannels        = used{"widget_alert_channels", "widget_alert_id"}
	subscriptionChannels = used{"dashboard_subscription_channels", "dashboard_subscription_id"}
)

// destinations are where something is sent: addresses, channels or both.
type destinations struct {
	recipients []string
	channels   []models.NotificationChannel
}

func destinationFields(r *web.Request) []input.Field {
	settings := &services.From(r).Settings

	return []input.Field{
		input.F("recipients", "sometimes|array|max:"+strconv.Itoa(settings.Notify.Recipients)),
		input.F("recipients.*", "required|email:rfc|max:255"),
		input.F("channels", "sometimes|array|max:"+strconv.Itoa(settings.Channels)),
		input.F("channels.*", "required|string|size:26"),
	}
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
	ulids := distinct(data.Strings("channels"))
	left := len(ulids)
	if !data.Has("channels") {
		left = len(d.channels)
	}
	if len(d.recipients)+left == 0 {
		return api.Fail(http.StatusUnprocessableEntity, api.NotificationNoDestination,
			what+" needs at least one email recipient or one notification channel.", map[string]string{"field": "recipients"})
	}
	if !data.Has("channels") {
		return nil
	}
	var err error
	if d.channels, err = tenant.Query[models.NotificationChannel](ctx).WhereIn("ulid", ulids).OrderBy("id").Get(ctx); err != nil {
		return err
	}
	unknown := slices.DeleteFunc(ulids, func(ulid string) bool {
		return slices.ContainsFunc(d.channels, func(c models.NotificationChannel) bool { return c.ULID == ulid })
	})
	if len(unknown) > 0 {
		return api.Fail(http.StatusNotFound, api.ResourceNotFound, "Unknown notification channel.", map[string][]string{"channels": unknown})
	}

	return nil
}

func (d *destinations) ulids() []string {
	ulids := make([]string, len(d.channels))
	for i := range d.channels {
		ulids[i] = d.channels[i].ULID
	}

	return ulids
}

// store makes the table say what the destinations say.
func (u used) store(ctx context.Context, id int64, channels []models.NotificationChannel) error {
	before, err := db.Table(u.table).WhereEq(u.column, id).Pluck[int64](ctx, "notification_channel_id")
	if err != nil {
		return err
	}
	var after []int64
	for _, c := range channels {
		after = append(after, c.ID)
		if slices.Contains(before, c.ID) {
			continue
		}
		if err := db.Table(u.table).Insert(ctx, db.Values{u.column: id, "notification_channel_id": c.ID}); err != nil {
			return err
		}
	}
	gone := slices.DeleteFunc(before, func(id int64) bool { return slices.Contains(after, id) })
	if len(gone) == 0 {
		return nil
	}
	_, err = db.Table(u.table).WhereEq(u.column, id).WhereIn("notification_channel_id", gone).Delete(ctx)

	return err
}

// of reads the channels that each one uses.
func (u used) of(ctx context.Context, ids ...int64) (map[int64][]models.NotificationChannel, error) {
	type pair struct{ Owner, Channel int64 }
	pairs, err := db.Table(u.table).WhereIn(u.column, ids).
		Select(u.column+" AS owner", "notification_channel_id AS channel").Get[pair](ctx)
	if err != nil {
		return nil, err
	}
	var wanted []int64
	for _, p := range pairs {
		wanted = append(wanted, p.Channel)
	}
	channels, err := tenant.Query[models.NotificationChannel](ctx).WhereIn("id", wanted).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	found := map[int64][]models.NotificationChannel{}
	for _, c := range channels {
		for _, p := range pairs {
			if p.Channel == c.ID {
				found[p.Owner] = append(found[p.Owner], c)
			}
		}
	}

	return found, nil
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
