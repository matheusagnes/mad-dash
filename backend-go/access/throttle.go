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

// ThrottleInvitations is for the routes where someone from outside chooses who gets an
// email from this server.
type ThrottleInvitations struct{}

func (ThrottleInvitations) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(10).WithBucket("md-invite").Handle(r, next)
}
