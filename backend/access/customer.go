package access

import (
	"context"
	"slices"

	"go.laravel.com/web"

	"app/api"
	"app/customers"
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
	"v1.dashboards.filters.options",
	"v1.dashboards.exports.store",
	"v1.dashboards.chosen-filters.update",
	"v1.dashboards.chosen-filters.destroy",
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
	ulid := r.Header.Get("X-Customer")
	if ulid == "" || !slices.Contains(oneCustomer, r.Route().Name) {
		return ctx, nil
	}
	customer, err := customers.Visible(ctx).WhereEq("ulid", ulid).First(ctx)
	if err != nil {
		return nil, err
	}

	return tenant.WithCustomer(ctx, customer.ID), nil
}
