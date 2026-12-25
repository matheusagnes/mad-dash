// Package demo lets a visitor try the studio without an account.
package demo

import (
	"time"

	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/demos"
	"app/input"
	"app/models"
	"app/services"
)

func Config(r *web.Request) *web.Response {
	settings := services.From(r).Settings

	return api.OK(map[string]any{"enabled": settings.Demo, "minutes": int(settings.DemoLasts / time.Minute)})
}

func Start(r *web.Request) *web.Response {
	if !services.From(r).Settings.Demo {
		return web.Fail(api.NotFound())
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("locale", "required", input.In(models.Locales...)))
	if err != nil {
		return web.Fail(err)
	}

	return started(r, data.String("locale"), nil)
}

// Reset gives the visitor another demonstration, and ends the one they have.
func Reset(r *web.Request) *web.Response {
	session := access.DemoSession(r)
	if session == nil {
		return web.Fail(api.NotFound())
	}

	return started(r, r.User[models.User]().Locale, session)
}

func started(r *web.Request, locale string, previous *models.DemoSession) *web.Response {
	visit, err := demos.Start(r, locale, previous)
	if err != nil {
		return web.Fail(err)
	}
	type visitor struct {
		*models.User
		Demo *models.DemoSummary `json:"demo"`
	}
	demo := visit.Session.Summary()

	return api.Created(map[string]any{"token": visit.Token, "user": visitor{visit.User, demo}, "demo": demo})
}
