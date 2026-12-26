// Package outside answers people without an account, who see one published dashboard.
package outside

import (
	"errors"
	"net/http"
	"slices"

	"go.laravel.com/web"

	"app/api"
	"app/appearance"
	"app/audit"
	"app/boards"
	"app/dictionary"
	"app/engine/dashboard"
	"app/engine/locale"
	"app/engine/look"
	pictures "app/handlers/appearance"
	"app/handlers/dashboards"
	"app/handlers/downloads"
	"app/handlers/widgets"
	"app/input"
	"app/models"
	"app/outside"
	"app/permissions"
	"app/services"
	"app/tenant"
	"app/usage"
)

type shown struct {
	ULID        string                   `json:"ulid,omitzero"` // not to who has a link
	Name        string                   `json:"name"`
	Description *string                  `json:"description"`
	Version     int64                    `json:"version"`
	Single      bool                     `json:"single,omitzero"` // only one card, and not a dashboard
	Layout      dashboard.Layout         `json:"layout"`
	Filters     any                      `json:"filters"`
	Widgets     []boards.PublishedWidget `json:"widgets"`
	// These two are the ones of now.
	RefreshIntervalS *int64 `json:"refreshIntervalS"`
	// Locale is the language of the organization, or null for the one of the visitor.
	Locale *string `json:"locale"`
	// Timezone is where the days of the periods in the filters begin, or null for UTC.
	Timezone *string `json:"timezone"`
	// Palette has the colors of the charts, and is left out for the ones of the product.
	Palette []string `json:"palette,omitzero"`
	// Formats is how the organization writes dates and numbers, and is left out for the ways of
	// the language.
	Formats locale.Formats `json:"formats,omitzero"`
	// Brand and Look are left out when the organization chose nothing.
	Brand *models.BrandSummary `json:"brand,omitzero"`
	Look  *look.Look           `json:"look,omitzero"`
	// Assistant is who answers the questions, where they can be asked and it has a face.
	Assistant models.AssistantFace `json:"assistant,omitzero"`
}

// Dashboard is what the page needs before it asks for each card.
func Dashboard(r *web.Request) *web.Response {
	visit := outside.Of(r)
	document, err := open(r, visit)
	if err != nil {
		return web.Fail(err)
	}
	if err := mustWelcome(r, visit); err != nil {
		return web.Fail(err)
	}
	published := document.Published()
	answer := shown{
		Name: published.Name, Description: published.Description, Version: published.Number, Single: document.Single() != "",
		Layout: document.Layout.Calculated(false), Filters: document.Filters, Widgets: published.Widgets,
		RefreshIntervalS: visit.Dashboard.RefreshIntervalS, Locale: tenant.Organization(r).Locale(),
		Timezone: tenant.Organization(r).Timezone, Palette: tenant.Organization(r).Palette(), Formats: tenant.Organization(r).Formats(),
	}
	answer.Layout.Items = slices.DeleteFunc(answer.Layout.Items, func(item dashboard.Item) bool { return item.Note != nil && item.Closed })
	customer, err := visit.Customer(r)
	if err != nil {
		return web.Fail(err)
	}
	if answer.Look, err = appearance.Look(r, customer, visit.ThemeID, visit.Dashboard.ThemeID); err != nil {
		return web.Fail(err)
	}
	answer.Brand = brandFor(r, visit, customer)
	access := visit.Access(document)
	meta := struct {
		Allow *[]string `json:"allow,omitzero"`
		AI    bool      `json:"ai"`
		// Downloads is false when the page may not make files.
		Downloads bool `json:"downloads"`
		// Can has what else the token was given.
		Can []string `json:"can,omitzero"`
	}{AI: visit.AI && services.From(r).Settings.Embed.AI, Downloads: visit.Downloads, Can: visit.Can}
	if visit.Channel == models.EmbedChannel {
		answer.ULID, meta.Allow = visit.Dashboard.ULID, &access.Allowed
		reached, err := document.Reached()
		if err != nil {
			return web.Fail(err)
		}
		if answer.Filters, err = document.Shown(reached, access); err != nil {
			return web.Fail(err)
		}
	}
	answer.Layout.Tell(func(key string) bool { return document.MayChange(key, access) })
	if meta.AI {
		of := tenant.Organization(r).Assistant()
		answer.Assistant = of.Face()
	}
	usage.Viewed(r, visit.Dashboard, visit.Reader)
	audit.Viewed(r, audit.OfDashboard(visit.Dashboard), visit.Credential(), nil)

	return said(r, api.WithMeta(answer, meta))
}

// mustWelcome refuses the site that shows an embed, when it is not one of the allowed.
func mustWelcome(r *web.Request, visit *outside.Visit) error {
	// The page of the embed tells who shows it, which its requests do not.
	host := r.URL.Query().Get("host")
	if host == "" || visit.Channel != models.EmbedChannel {
		return nil
	}
	if welcome, err := visit.Welcomes(r, outside.Origin(host)); err != nil || welcome {
		return err
	}

	return api.Fail(http.StatusForbidden, api.EmbedSiteNotAllowed, "This site may not show it.")
}

func brandFor(r *web.Request, visit *outside.Visit, customer *models.Customer) *models.BrandSummary {
	brand := appearance.Brand(r, customer)
	if visit.Channel == models.EmbedChannel {
		// Inside of the page of somebody else, only the font matters.
		brand = models.Brand{Font: brand.Font}
	}

	return brand.Summary()
}

// Picture gives one of the pictures that the visitor sees.
func Picture(r *web.Request) *web.Response {
	document, err := open(r, outside.Of(r))
	if err != nil {
		return web.Fail(err)
	}
	layout := document.Layout

	return pictures.Picture(r, &layout, r.PathValue("picture"))
}

// Live gives the quotes or the weather of a card of the dashboard, and of no other.
func Live(r *web.Request) *web.Response {
	document, err := open(r, outside.Of(r))
	if err != nil {
		return web.Fail(err)
	}
	card := dashboards.LiveIn(&document.Layout, r.PathValue("item"))
	if card == nil {
		return web.Fail(api.NotFound())
	}

	return dashboards.ShowLive(r, card)
}

// Render draws one card.
func Render(r *web.Request) *web.Response {
	card, request, err := asked(r)
	if err != nil {
		return web.Fail(err)
	}

	return said(r, widgets.AnswerOutside(r, card, request, outside.Of(r).Reader))
}

// Summary sums up one column of a table, over all the rows that the visitor may see.
func Summary(r *web.Request) *web.Response {
	card, request, err := asked(r)
	if err != nil {
		return web.Fail(err)
	}

	return widgets.Summarize(r, card, request)
}

// Download tells whether the page may make a file of a card, or of all of them, and writes
// down that it did.
func Download(r *web.Request) *web.Response {
	visit := outside.Of(r)
	document, err := open(r, visit)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, downloads.Fields()...); err != nil {
		return web.Fail(err)
	}
	subject := audit.OfDashboard(visit.Dashboard)
	if ulid := data.String("widget"); ulid != "" {
		card, err := placed(r, visit, document, ulid)
		if err != nil {
			return web.Fail(err)
		}
		subject = audit.Subject{Kind: audit.Widget, Ref: ulid, Name: card.Name}
	}
	if !visit.Downloads {
		return web.Fail(permissions.NoDownloads())
	}
	if err := audit.Record(r, models.DownloadedAction, subject, audit.Details{"format": data.String("format"), "dashboard": visit.Dashboard.Name}); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Unlock gives the key of a link for its password. The page sends it in access.LinkKey.
func Unlock(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	key, err := outside.Unlock(r, r.PathValue("token"), data.String("password"), r.IPNetwork())
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]string{"key": key})
}

// Visited is what the page of a link says when it shows something.
func Visited(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("organizations", "sometimes|array|max:50"), input.F("organizations.*", "string|size:26")); err != nil {
		return web.Fail(err)
	}
	if err := outside.Of(r).Visited(r, r.IPNetwork()+" "+r.UserAgent(), data.Strings("organizations")); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// Options lists what a filter may be set to.
func Options(r *web.Request) *web.Response {
	visit := outside.Of(r)
	document, err := open(r, visit)
	if err != nil {
		return web.Fail(err)
	}

	return said(r, dashboards.AnswerOptions(r, nil, document, &boards.Asking{
		Access: visit.Access(document), Origin: string(visit.Channel), EmbedJTI: visit.EmbedJTI,
	}))
}

// said is an answer in the language of the page, when the token was given that and the
// organization wrote it.
func said(r *web.Request, answer *web.Response) *web.Response {
	locale := r.URL.Query().Get("locale")
	if !slices.Contains(outside.Of(r).Can, outside.Translations) || !dictionary.IsLocale(locale) || answer.Status != http.StatusOK || answer.Body == nil {
		return answer
	}
	body, err := dictionary.Say(r, locale, answer.Body)
	if err != nil {
		return web.Fail(err)
	}
	answer.Body = body

	return answer
}

// Figures are the numbers in the texts.
func Figures(r *web.Request) *web.Response {
	visit := outside.Of(r)
	document, err := open(r, visit)
	if err != nil {
		return web.Fail(err)
	}

	return dashboards.AnswerFigures(r, nil, document, boards.Request{
		Access: visit.Access(document), Origin: string(visit.Channel), EmbedJTI: visit.EmbedJTI,
	})
}

// asked finds the widget of a request in the dashboard that the credential opens.
func asked(r *web.Request) (*boards.Card, *boards.Request, error) {
	visit := outside.Of(r)
	document, err := open(r, visit)
	if err != nil {
		return nil, nil, err
	}
	card, err := placed(r, visit, document, r.PathValue("ulid"))
	if err != nil {
		return nil, nil, err
	}
	request := &boards.Request{
		Board: document.Board, Dashboard: visit.Dashboard, Access: visit.Access(document), Origin: string(visit.Channel),
		EmbedJTI: visit.EmbedJTI,
	}

	return card, request, widgets.Sent(r, request)
}

// placed is a card of the dashboard that the visitor sees.
func placed(r *web.Request, visit *outside.Visit, document *boards.Document, ulid string) (*boards.Card, error) {
	if document.Has(ulid) {
		return document.Card(r, ulid)
	}
	if visit.Channel == models.EmbedChannel {
		return nil, api.Fail(http.StatusForbidden, api.EmbedWidgetOutOfScope, "The widget is not part of the embedded dashboard.")
	}

	return nil, api.NotFound()
}

// open hides from who has a link the reasons why there is nothing to see.
func open(r *web.Request, visit *outside.Visit) (*boards.Document, error) {
	document, err := visit.Open(r)
	if _, refused := errors.AsType[*api.Error](err); refused && visit.Channel == models.PublicChannel {
		return nil, api.NotFound()
	}

	return document, err
}

// Preflight is what a browser asks before it sends the token from the page of another
// site.
func Preflight(r *web.Request) *web.Response {
	response := web.NoContent().WithHeader("Vary", "Origin")
	origin := outside.Origin(r.Header.Get("Origin"))
	if origin == "" {
		return response
	}
	known, err := outside.Known(r, origin)
	if err != nil {
		return web.Fail(err)
	}
	if !known {
		return response
	}

	return response.WithHeader("Access-Control-Allow-Origin", origin).
		WithHeader("Access-Control-Allow-Methods", "GET, POST, OPTIONS").
		WithHeader("Access-Control-Allow-Headers", "Authorization, Content-Type").
		WithHeader("Access-Control-Max-Age", "600")
}
