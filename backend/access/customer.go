package access

import (
	"context"
	"slices"

	"go.laravel.com/web"

	"app/api"
	"app/customers"
	"app/models"
	"app/tenant"
)

// ForCustomers are the only routes of an organization for the people of its customers. The rest
// does not exist for them, and neither does a new route until somebody writes it here, after
// looking at every name that it answers with.
var ForCustomers = []string{
	"v1.organizations.current",
	"v1.organizations.switch",
	"v1.dashboards.index",
	"v1.dashboards.show",
	"v1.dashboards.pictures.show",
	"v1.dashboards.filters.options", "v1.dashboards.figures.index", "v1.dashboards.live.show",
	"v1.dashboards.exports.store",
	"v1.dashboards.chosen-filters.update",
	"v1.dashboards.chosen-filters.destroy",
	"v1.dashboards.comments.index", "v1.dashboards.comments.store", "v1.dashboards.comments.update", "v1.dashboards.comments.destroy",
	"v1.dashboards.notices.index",
	"v1.dashboards.notices.metrics",
	"v1.dashboards.notices.subscription.update",
	"v1.dashboards.notices.subscription.destroy",
	"v1.dashboards.notices.alerts.store",
	"v1.dashboards.notices.alerts.update",
	"v1.dashboards.notices.alerts.destroy",
	"v1.widgets.render",
	"v1.widgets.summary",
	"v1.widgets.exports.store",
	"v1.downloads.store",
	"v1.exports.index",
	"v1.exports.show",
	"v1.exports.file",
	"v1.exports.destroy",
	"v1.collections.index",
	"v1.collections.show",
	"v1.search",
	"v1.governance.home",
	"v1.governance.recents.index",
	"v1.governance.favorites.index",
	"v1.governance.favorites.store",
	"v1.governance.favorites.destroy",
	"v1.governance.pins.index",
	// Each of them takes a grant of its own.
	"v1.writes.show",
	"v1.writes.records",
	"v1.writes.calls.store",
	"v1.writes.changes.store",
	"v1.writes.changes.index",
	"v1.writes.changes.undo",
}

// oneCustomer are the lists that X-Customer narrows to one of the customers of the person. A
// page that a link leads to opens with any of them.
var oneCustomer = []string{
	"v1.dashboards.index", "v1.collections.index", "v1.search",
	"v1.governance.home", "v1.governance.recents.index", "v1.governance.favorites.index", "v1.governance.pins.index",
}

func asCustomer(r *web.Request, ctx context.Context) (context.Context, error) {
	if !slices.Contains(ForCustomers, r.Route().Name) {
		return nil, api.NotFound()
	}
	theirs, err := customers.Visible(ctx).Get(ctx)
	if err != nil {
		return nil, err
	}
	ulid := r.Header.Get(Customer)
	open := slices.IndexFunc(theirs, func(c models.Customer) bool { return c.ULID == ulid })
	narrows := ulid != "" && slices.Contains(oneCustomer, r.Route().Name)
	switch {
	case open < 0 && narrows:
		return nil, api.NotFound()
	case open < 0 && len(theirs) == 1:
		open = 0
	case open < 0:
		return ctx, nil // whoever is of two has to say which one
	}
	ctx = tenant.WithDatabaseOf(ctx, theirs[open].ID)
	if narrows {
		ctx = tenant.WithCustomer(ctx, theirs[open].ID)
	}

	return ctx, nil
}

// Customer is the header with the customer that is open, for the people of one. Somebody of the
// organization sends it to see the databases that this customer sees.
const Customer = "X-Customer"

// seenAs is for somebody of the organization.
func seenAs(r *web.Request, ctx context.Context) (context.Context, error) {
	ulid := r.Header.Get(Customer)
	if ulid == "" {
		return ctx, nil
	}
	customer, err := customers.Reader(ctx, ulid, nil)
	if err != nil {
		return nil, err
	}

	return tenant.WithDatabaseOf(ctx, customer.ID), nil
}
