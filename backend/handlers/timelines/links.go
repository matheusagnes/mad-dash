package timelines

import (
	"go.laravel.com/web"

	"app/api"
	"app/customers"
	"app/handlers/dashboards"
	"app/input"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/timelines"
)

// IndexLinks has the public links of a timeline, one for each customer and one for anybody.
func IndexLinks(r *web.Request) *web.Response {
	_, _, t, err := shared(r)
	if err != nil {
		return web.Fail(err)
	}
	links, err := outside.TimelineLinks(r, t)
	if err != nil {
		return web.Fail(err)
	}
	shown, err := dashboards.ListedLinks(r, links, func(link *models.PublicLink) (outside.Standing, error) {
		return outside.TimelineStands(r, t, link)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

// StoreLink makes the public link of a timeline, or changes the one there is.
func StoreLink(r *web.Request) *web.Response {
	data, may, t, err := shared(r, append(dashboards.LinkFields(), input.F("numbers", "sometimes|boolean"))...)
	if err != nil {
		return web.Fail(err)
	}
	terms, err := dashboards.TermsOf(r, data, timelines.Place(t))
	if err != nil {
		return web.Fail(err)
	}
	if data.Has("numbers") {
		terms.Numbers = new(data.Bool("numbers"))
	}
	link, created, err := outside.PublicizeTimeline(r, may, t, terms)

	return dashboards.SavedLink(r, link, created, err)
}

// DestroyLink ends the one for the customer in the query, or for anybody.
func DestroyLink(r *web.Request) *web.Response {
	_, _, t, err := shared(r)
	if err != nil {
		return web.Fail(err)
	}
	to, err := outside.AudienceOf(r, timelines.Place(t), r.URL.Query().Get(customers.Field))
	if err != nil {
		return web.Fail(err)
	}
	if err := outside.WithdrawTimeline(r, t, to); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// shared is the timeline of a request, for who may write on it.
func shared(r *web.Request, fields ...input.Field) (input.Data, *permissions.Permissions, *models.Timeline, error) {
	data, may, err := read(r, fields...)
	if err != nil {
		return data, nil, nil, err
	}
	t, err := findToEdit(r, may, r.PathValue("ulid"))

	return data, may, t, err
}
