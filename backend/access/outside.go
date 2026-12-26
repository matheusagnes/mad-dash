package access

import (
	"context"
	"net/http"

	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/api"
	"app/models"
	"app/outside"
	"app/services"
)

// Embed lets in who has a token for one dashboard, and tells the browser which sites may
// read the answer. The token is the only credential there: whoever is signed in is
// nobody.
type Embed struct{}

func (Embed) Handle(r *web.Request, next web.Next) *web.Response {
	origin := outside.Origin(r.Header.Get("Origin"))
	visit, response := enterWithToken(r, next)
	welcome := false
	if origin != "" {
		var err error
		if visit != nil {
			welcome, err = outside.Of(visit).Welcomes(visit, origin)
		} else { // so that the site can read why it was refused
			welcome, err = outside.Known(r, origin)
		}
		if err != nil {
			return web.Fail(err)
		}
	}
	response = response.WithHeader("Vary", "Origin")
	if welcome {
		response = response.WithHeader("Access-Control-Allow-Origin", origin)
	}

	return response
}

func enterWithToken(r *web.Request, next web.Next) (context.Context, *web.Response) {
	if services.From(r).Settings.Demo {
		return nil, closed()
	}
	token := r.BearerToken()
	if token == "" {
		return nil, web.Fail(outside.InvalidToken())
	}
	visit, err := outside.EnterWithToken(r.Context(), token)
	if err != nil {
		return nil, web.Fail(err)
	}
	// A dashboard in the address has to be the one of the token.
	if named := r.PathValue("dashboard"); named != "" && named != outside.Of(visit).Dashboard.ULID {
		return nil, web.Fail(outside.InvalidToken())
	}

	return visit, next(r.WithContext(visit))
}

// PublicLink lets in who has the address of a link. The page is ours, so no other site
// reads the answers.
type PublicLink struct{}

func (PublicLink) Handle(r *web.Request, next web.Next) *web.Response {
	if services.From(r).Settings.Demo {
		return closed()
	}
	visit, err := outside.EnterWithLink(r.Context(), r.PathValue("token"))
	if err != nil {
		return web.Fail(err)
	}

	return next(r.WithContext(visit))
}

func closed() *web.Response {
	return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "This channel is unavailable in the demonstration."))
}

// ThrottleVisitors has room for opening a dashboard with many cards. A token is one
// visitor. A link is for many, and some of them share a network.
type ThrottleVisitors struct{}

func (ThrottleVisitors) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(240).WithBucket("md-outside").WithKey(visitor(r)).Handle(r, next)
}

// ThrottleFiles is for the files that visitors ask for, each of them a lot of work.
type ThrottleFiles struct{}

func (ThrottleFiles) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(6).WithBucket("md-outside-files").WithKey(visitor(r)).Handle(r, next)
}

func visitor(r *web.Request) string {
	visit := outside.Of(r)
	if visit.Channel == models.PublicChannel {
		return visit.Credential() + " " + r.IPNetwork()
	}

	return visit.Credential()
}
