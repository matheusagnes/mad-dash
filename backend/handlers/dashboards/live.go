package dashboards

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/api"
	"app/engine/dashboard"
	engine "app/engine/live"
	"app/live"
	"app/tenant"
)

// Live gives a card that somebody is choosing or looks at in the studio. The numbers are public and
// the same for everybody, so it does not ask in which dashboard they are.
func Live(r *web.Request) *web.Response {
	var quotes []string
	if chosen := r.URL.Query().Get("quotes"); chosen != "" {
		quotes = strings.Split(chosen, ",")
	}
	card, err := engine.New(quotes, r.URL.Query().Get("city"))
	if err != nil {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, err.Error()))
	}

	return ShowLive(r, card)
}

// ShowLive answers with a card in the language that the reader asks for.
func ShowLive(r *web.Request, card *engine.Card) *web.Response {
	language := r.URL.Query().Get("locale")
	if chosen := tenant.Organization(r).Locale(); language == "" && chosen != nil {
		language = *chosen
	}
	shown, err := live.Show(r, card, language)
	if err != nil {
		return web.Fail(LiveFailure(err))
	}

	return api.OK(shown)
}

// LiveFailure says why there is nothing to show.
func LiveFailure(err error) error {
	if errors.Is(err, live.ErrOff) {
		return api.Fail(http.StatusNotFound, api.LiveOff, "This installation does not bring quotes nor the weather.")
	}

	return api.Fail(http.StatusBadGateway, api.LiveUnavailable, "The source of these numbers does not answer.")
}

// LiveIn finds a live card of a layout, which is all that a visitor may ask for.
func LiveIn(layout *dashboard.Layout, id string) *engine.Card {
	for _, item := range layout.Items {
		if item.Note != nil && item.ID == id {
			return item.Live
		}
	}

	return nil
}
