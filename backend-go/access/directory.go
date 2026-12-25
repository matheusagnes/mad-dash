package access

import (
	"net/http"

	"go.laravel.com/web"

	"app/scim"
	"app/services"
	"app/tenant"
	"app/tokens"
)

// Directory lets in an identity provider with the token of an organization, which is the
// only one it can reach. There is no user: it is not the person who made the token who
// takes the access of somebody.
type Directory struct{}

func (Directory) Handle(r *web.Request, next web.Next) *web.Response {
	if services.From(r).Settings.Demo {
		return web.Fail(&scim.Error{Status: http.StatusForbidden, Detail: "This channel is unavailable in the demonstration."})
	}
	token, err := tokens.SCIM(r)
	if err != nil {
		return web.Fail(err)
	}
	if token == nil {
		return web.Fail(scim.Unauthorized())
	}

	return next(r.WithContext(tenant.WithOrganization(r.Context(), token.Organization)))
}
