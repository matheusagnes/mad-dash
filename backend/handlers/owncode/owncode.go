// Package owncode answers about the code that people write for the cards.
package owncode

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/engine/widget"
	"app/input"
	"app/models"
	"app/owncode"
	"app/tenant"
)

type setting struct {
	Enabled bool `json:"enabled"`
}

func Show(r *web.Request) *web.Response { return api.OK(setting{tenant.Organization(r).OwnCode}) }

// Update turns it on or off for the whole organization. Turned off, no page gets any code.
func Update(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	if data, err = data.Validate(r, input.F("enabled", "required|boolean")); err != nil {
		return web.Fail(err)
	}
	enabled := data.Bool("enabled")
	err = audit.Change(r, models.OwnCodeChanged, audit.OfOrganization(r), audit.Details{"on": enabled}, func(ctx context.Context) error {
		return model.Update(ctx, tenant.Organization(r), db.Values{"own_code": enabled})
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(setting{enabled})
}

type state struct {
	Enabled bool    `json:"enabled"`
	Allowed bool    `json:"allowed"`
	By      string  `json:"by,omitzero"`
	At      *string `json:"at,omitzero"`
}

// Ask tells whether a code already runs, and who let it.
func Ask(r *web.Request) *web.Response {
	code, err := read(r)
	if err != nil {
		return web.Fail(err)
	}

	return about(r, code)
}

func Allow(r *web.Request) *web.Response {
	code, err := read(r)
	if err != nil {
		return web.Fail(err)
	}
	if err := owncode.Allow(r, code, r.User[models.User]()); err != nil {
		return web.Fail(err)
	}

	return about(r, code)
}

func about(ctx context.Context, code string) *web.Response {
	allowed, err := owncode.Allowed(ctx, code)
	if err != nil {
		return web.Fail(err)
	}
	shown := state{Enabled: tenant.Organization(ctx).OwnCode}
	if one, isAllowed := allowed[code]; isAllowed {
		shown.Allowed, shown.By, shown.At = true, one.UserName, api.Time(&one.CreatedAt)
	}

	return api.OK(shown)
}

func read(r *web.Request) (string, error) {
	data, err := input.ReadExact(r) // each space counts for the hash
	if err != nil {
		return "", err
	}
	data, err = data.Validate(r, input.F("html", "required|string", input.Matching(func(text string) bool { return len(text) <= widget.MaxHTML })))

	return data.String("html"), err
}
