package deliveries

import (
	"context"
	"slices"
	"strings"

	"go.laravel.com/db"

	"app/models"
	"app/tenant"
)

// Used is the table that says which channels or groups something is sent to.
type Used struct{ Table, Owner, What string }

var (
	AlertChannels        = Used{"widget_alert_channels", "widget_alert_id", "notification_channel_id"}
	AlertGroups          = Used{"widget_alert_groups", "widget_alert_id", "access_group_id"}
	SubscriptionChannels = Used{"dashboard_subscription_channels", "dashboard_subscription_id", "notification_channel_id"}
	SubscriptionGroups   = Used{"dashboard_subscription_groups", "dashboard_subscription_id", "access_group_id"}
)

// PresentGroups are the groups that something may be sent to. The ones of a customer are chosen
// with the customer.
func PresentGroups(ctx context.Context) ([]models.AccessGroup, error) {
	return tenant.Query[models.AccessGroup](ctx).WhereNull("customer_id").OrderBy("name").OrderBy("id").Get(ctx)
}

// audience is who gets a delivery by email. Bare are the ones who may not take results out in a
// file, and get it without them.
type audience struct{ whole, bare []string }

func (a audience) count() int { return len(a.whole) + len(a.bare) }

// audienceOf adds the people that are in the groups now to the addresses that somebody typed.
func audienceOf(ctx context.Context, addresses []string, groups []int64) (audience, error) {
	to := audience{whole: addresses}
	if len(groups) == 0 {
		return to, nil
	}
	organization := tenant.Organization(ctx).ID
	in := func() *db.Query { return db.Table("access_group_members").WhereEq("organization_id", organization) }
	people, err := tenant.People(ctx).WhereNull("deactivated_at").
		WhereIn("user_id", in().WhereIn("access_group_id", groups).Select("user_id")).With("user").OrderBy("user_id").Get(ctx)
	if err != nil {
		return audience{}, err
	}
	blocked, err := in().WhereIn("access_group_id", db.Table("access_groups").WhereEq("organization_id", organization).WhereEq("blocks_downloads", true).Select("id")).
		Pluck[int64](ctx, "user_id")
	if err != nil {
		return audience{}, err
	}
	to.whole = slices.Clone(addresses)
	for _, person := range people {
		if person.User == nil || person.User.DeactivatedAt != nil {
			continue
		}
		address := person.User.Email
		if slices.ContainsFunc(to.whole, func(one string) bool { return strings.EqualFold(one, address) }) {
			continue
		}
		if slices.Contains(blocked, person.UserID) && !person.Role.Includes(models.Admin) {
			to.bare = append(to.bare, address)
		} else {
			to.whole = append(to.whole, address)
		}
	}

	return to, nil
}
