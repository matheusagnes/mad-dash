package access

import (
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/services"
)

// ThrottleSignIn slows down whoever guesses passwords or invitations. Sign-up, sign-in
// and invitations share one count for each network.
type ThrottleSignIn struct{}

func (ThrottleSignIn) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(services.From(r).Settings.AuthPerMinute).
		WithBucket("md-auth").
		WithKey(r.IPNetwork()).
		Handle(r, next)
}
