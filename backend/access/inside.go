package access

import (
	"context"
	"slices"

	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/customers"
	"app/models"
	"app/tenant"
	"app/tokens"
)

// ForPages are the only routes for a session in the page of another system, by what it was given.
// The ones of "" are of every such session. A new route is in none until somebody writes it here.
var ForPages = map[string][]string{
	"": {
		"v1.auth.me",
		"v1.auth.logout",
		"v1.organizations.current",
		"v1.dashboards.show",
		"v1.dashboards.pictures.show",
		"v1.dashboards.filters.options",
		"v1.dashboards.chosen-filters.update",
		"v1.dashboards.chosen-filters.destroy",
		"v1.widgets.render",
		"v1.widgets.summary",
	},
	models.CanBrowse: {
		"v1.dashboards.index",
		"v1.collections.index",
		"v1.collections.show",
		"v1.search",
		"v1.governance.home",
		"v1.governance.recents.index",
		"v1.governance.favorites.index",
		"v1.governance.favorites.store",
		"v1.governance.favorites.destroy",
		"v1.governance.pins.index",
	},
	models.CanDownload: {
		"v1.dashboards.exports.store",
		"v1.widgets.exports.store",
		"v1.downloads.store",
		"v1.exports.index",
		"v1.exports.show",
		"v1.exports.file",
		"v1.exports.destroy",
	},
	models.CanFollow: {
		"v1.dashboards.notices.index",
		"v1.dashboards.notices.metrics",
		"v1.dashboards.notices.subscription.update",
		"v1.dashboards.notices.subscription.destroy",
		"v1.dashboards.notices.alerts.store",
		"v1.dashboards.notices.alerts.update",
		"v1.dashboards.notices.alerts.destroy",
	},
}

// User is who sent the request. A session in the page of another system is nobody in the routes
// that it was not given, as if they did not exist.
func User(r *web.Request) (*models.User, error) {
	user, err := tokens.User(r)
	if err != nil || user == nil || user.Inside == nil {
		return user, err
	}
	name := r.Route().Name
	if slices.Contains(ForPages[""], name) ||
		slices.ContainsFunc(user.Inside.Can, func(one string) bool { return slices.Contains(ForPages[one], name) }) {
		return user, nil
	}

	return nil, api.NotFound()
}

// inside leaves the one customer that the session is of, in every route and whatever the request says.
func inside(r *web.Request, ctx context.Context) (context.Context, error) {
	ctx = audit.From(ctx, models.EmbedChannel, r.IP())
	if tenant.External(ctx) && !slices.Contains(ForCustomers, r.Route().Name) {
		return nil, api.NotFound()
	}
	customer := r.User[models.User]().Inside.Customer
	if customer == 0 {
		if tenant.External(ctx) {
			return nil, api.NotFound() // they became of a customer after the session began
		}

		return ctx, nil
	}
	if !tenant.External(ctx) {
		return nil, api.NotFound()
	}
	ctx = tenant.WithCustomer(ctx, customer)
	open, err := customers.Visible(ctx).Exists(ctx)
	if err != nil {
		return nil, err
	}
	if !open {
		return nil, api.NotFound()
	}

	return tenant.WithDatabaseOf(ctx, customer), nil
}
