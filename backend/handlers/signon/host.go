package signon

import (
	"errors"
	"log/slog"
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/hostlogins"
	"app/input"
	"app/outside"
	"app/services"
)

// EnterStudio signs in to the studio on the word of an own system of the organization. It comes in
// a form, so that the signature is in no address and in no log.
func EnterStudio(r *web.Request) *web.Response {
	session, err := enterFrom(r, hostlogins.Studio)
	if err != nil {
		return failed(r, err)
	}

	return back(r, "token", session.Token)
}

// EnterPage opens a session in the page of that system.
func EnterPage(r *web.Request) *web.Response {
	if services.From(r).Settings.Demo {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "This channel is unavailable in the demonstration."))
	}
	session, err := enterFrom(r, hostlogins.Embed)
	if refusal, ok := errors.AsType[hostlogins.Refusal](err); ok {
		slog.WarnContext(r, "Somebody did not come in from the page of another system.", "reason", string(refusal))

		return web.Fail(outside.InvalidToken())
	}
	if err != nil {
		return web.Fail(err)
	}

	return api.Created(struct {
		Token     string   `json:"token"`
		ExpiresAt *string  `json:"expiresAt"`
		Can       []string `json:"can"`
	}{session.Token, api.Time(session.Until), session.Can})
}

func enterFrom(r *web.Request, into hostlogins.Audience) (*hostlogins.Session, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, err
	}

	return hostlogins.Enter(r, data.String("jwt"), into)
}
