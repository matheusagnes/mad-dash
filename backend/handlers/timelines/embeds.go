package timelines

import (
	"context"
	"maps"
	"net/http"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/customers"
	"app/handlers/dashboards"
	"app/input"
	"app/models"
	"app/outside"
	"app/timelines"
)

// StoreToken is what the server of a customer calls before it shows a timeline to somebody.
func StoreToken(r *web.Request) *web.Response {
	data, may, t, err := shared(r,
		input.F("ttl", "sometimes|integer|min:60"),
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
		input.F("subject", "sometimes|nullable|string|max:255"),
		input.F("numbers", "sometimes|boolean"),
		// The name of one. Any other is the one of the organization.
		input.F("theme", "sometimes|nullable|string|max:60"),
		// The ones of a dashboard, only to refuse them.
		input.F("params", "sometimes|array|max:20"),
		input.F("allow", "sometimes|array|max:20"),
	)
	if err != nil {
		return web.Fail(err)
	}
	if locked := append(slices.Sorted(maps.Keys(data.Map("params"))), data.Strings("allow")...); len(locked) > 0 {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed,
			"A timeline has no filters, so locking them would protect nothing. For the events of one customer, send customerUlid.",
			map[string][]string{"params": locked}))
	}
	terms := outside.TimelineTerms{Subject: data.StringOrNil("subject"), Numbers: data.Bool("numbers"), TTL: dashboards.LifeOf(r, data)}
	if terms.Customer, err = customers.Reader(r, data.String(customers.Field), timelines.Place(t)); err != nil {
		return web.Fail(err)
	}
	theme, err := appearance.Named(r, data.String("theme"))
	if err != nil {
		return web.Fail(err)
	}
	if theme != nil {
		terms.ThemeID = &theme.ID
	}
	token, err := outside.IssueTimeline(r, may, t, terms)
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(token)
}

type sharing struct {
	// EmbedOrigins are the sites that may embed it. Without any, they are the ones of the installation.
	EmbedOrigins []string `json:"embedOrigins"`
}

func ShowShare(r *web.Request) *web.Response {
	_, _, t, err := shared(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(sharingOf(t))
}

func UpdateShare(r *web.Request) *web.Response {
	data, _, t, err := shared(r, dashboards.SiteFields("present")...)
	if err != nil {
		return web.Fail(err)
	}
	t.EmbedOrigins = nil
	if sites := dashboards.SitesOf(data); len(sites) > 0 {
		t.EmbedOrigins = &db.JSON[[]string]{V: sites}
	}
	shown := sharingOf(t)
	err = audit.Change(r, models.ShareChanged, audit.OfTimeline(t), audit.Details{"origins": shown.EmbedOrigins}, func(ctx context.Context) error {
		return model.Save(ctx, t)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func sharingOf(t *models.Timeline) sharing {
	if t.EmbedOrigins == nil {
		return sharing{EmbedOrigins: []string{}}
	}

	return sharing{EmbedOrigins: t.EmbedOrigins.V}
}
