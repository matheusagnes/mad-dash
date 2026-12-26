// Package referrals shows an organization its link and what came of it.
package referrals

import (
	"net/http"

	"go.laravel.com/web"

	"app/api"
	"app/models"
	"app/referrals"
	"app/services"
	"app/tenant"
)

// brought has no name: who came may not want whoever invited them to know what they opened.
type brought struct {
	CreatedAt *string `json:"createdAt"`
	Active    bool    `json:"active"`
}

func Show(r *web.Request) *web.Response {
	if !services.From(r).Settings.Referrals {
		return web.Fail(api.Fail(http.StatusNotFound, api.ResourceNotFound, "This installation has no referrals."))
	}
	found, err := tenant.Query[models.Referral](r).With("brought").OrderByDesc("id").Limit(1000).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := struct {
		URL     *string   `json:"url"`
		Brought []brought `json:"brought"`
	}{Brought: make([]brought, len(found))}
	if code := tenant.Organization(r).ReferralCode; code != nil {
		shown.URL = new(referrals.Address(r, *code))
	}
	for i, one := range found {
		shown.Brought[i] = brought{api.Time(&one.CreatedAt), one.Brought != nil && one.Brought.DeletedAt == nil}
	}

	return api.OK(shown)
}

func Join(r *web.Request) *web.Response {
	if services.From(r).Settings.Referrals {
		if err := referrals.Join(r, tenant.Organization(r)); err != nil {
			return web.Fail(err)
		}
	}

	return Show(r)
}
