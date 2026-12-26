package outside

import (
	"cmp"

	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/engine/locale"
	"app/engine/look"
	"app/handlers/timelines"
	"app/models"
	"app/outside"
	"app/tenant"
)

type timeline struct {
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Icon        string  `json:"icon"`
	Color       string  `json:"color"`
	// Events go from the last one. More tells that there are older ones, which are not here.
	Events []happened `json:"events"`
	More   bool       `json:"more"`
	// These are the ones of a dashboard for visitors.
	Locale   *string              `json:"locale"`
	Timezone *string              `json:"timezone"`
	Formats  locale.Formats       `json:"formats,omitzero"`
	Brand    *models.BrandSummary `json:"brand,omitzero"`
	Look     *look.Look           `json:"look,omitzero"`
}

type happened struct {
	Title       string            `json:"title"`
	Description *string           `json:"description"`
	Icon        string            `json:"icon"`
	Color       string            `json:"color"`
	At          string            `json:"at"` // on the clock of the organization
	AllDay      bool              `json:"allDay"`
	Number      *timelines.Number `json:"number,omitzero"`
}

// Timeline is all that the page of a link to one shows, or its embed.
func Timeline(r *web.Request) *web.Response {
	visit := outside.Of(r)
	events, err := visit.Events(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := mustWelcome(r, visit); err != nil {
		return web.Fail(err)
	}
	organization := tenant.Organization(r)
	zone, err := organization.Clock()
	if err != nil {
		return web.Fail(err)
	}
	customer, err := visit.Customer(r)
	if err != nil {
		return web.Fail(err)
	}
	t := visit.Timeline
	answer := timeline{
		Name: t.Name, Description: t.Description, Icon: t.Icon, Color: t.Color, Events: make([]happened, len(events)),
		More:   len(events) == outside.MostEvents,
		Locale: organization.Locale(), Timezone: organization.Timezone, Formats: organization.Formats(),
	}
	for i := range events {
		e := &events[i]
		answer.Events[i] = happened{
			Title: e.Title, Description: e.Description, Icon: *cmp.Or(e.Icon, &t.Icon), Color: *cmp.Or(e.Color, &t.Color),
			At: timelines.At(e, zone), AllDay: e.AllDay, Number: timelines.NumberOf(e),
		}
	}
	if answer.Look, err = appearance.Look(r, customer, visit.ThemeID); err != nil {
		return web.Fail(err)
	}
	answer.Brand = brandFor(r, visit, customer)
	audit.Viewed(r, audit.OfTimeline(t), visit.Credential(), nil)

	return api.OK(answer)
}
