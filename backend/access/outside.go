package access

import (
	"context"
	"net/http"

	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"app/api"
	"app/connectors"
	"app/models"
	"app/outside"
	"app/posting"
	"app/services"
)

// Embed lets in who has a token for one dashboard, and tells the browser which sites may
// read the answer. The token is the only credential there: whoever is signed in is
// nobody.
type Embed struct{}

func (Embed) Handle(r *web.Request, next web.Next) *web.Response {
	return embedded(r, next, func(visit *outside.Visit) bool {
		// A dashboard in the address has to be the one of the token.
		named := r.PathValue("dashboard")

		return visit.Dashboard != nil && (named == "" || named == visit.Dashboard.ULID)
	})
}

// EmbedTimeline is Embed for a token of a timeline. Neither opens what the other is for.
type EmbedTimeline struct{}

func (EmbedTimeline) Handle(r *web.Request, next web.Next) *web.Response {
	return embedded(r, next, func(visit *outside.Visit) bool {
		return visit.Timeline != nil && visit.Timeline.ULID == r.PathValue("timeline")
	})
}

func embedded(r *web.Request, next web.Next, opens func(*outside.Visit) bool) *web.Response {
	origin := outside.Origin(r.Header.Get("Origin"))
	visit, response := enterWithToken(r, next, opens)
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

func enterWithToken(r *web.Request, next web.Next, opens func(*outside.Visit) bool) (context.Context, *web.Response) {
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
	if !opens(outside.Of(visit)) {
		return nil, web.Fail(outside.InvalidToken())
	}

	return visit, next(r.WithContext(visit))
}

// LinkKey is the header with what outside.Unlock gave for the password of a link.
const LinkKey = "X-Link-Key"

// PublicLink lets in who has the address of a link, and its password when it has one. The page
// is ours, so no other site reads the answers.
type PublicLink struct{}

func (PublicLink) Handle(r *web.Request, next web.Next) *web.Response {
	return follow(r, next, outside.EnterWithLink)
}

// TimelineLink is PublicLink for the address of a timeline.
type TimelineLink struct{}

func (TimelineLink) Handle(r *web.Request, next web.Next) *web.Response {
	return follow(r, next, outside.EnterTimeline)
}

func follow(r *web.Request, next web.Next, enter func(ctx context.Context, token, key string) (context.Context, error)) *web.Response {
	if services.From(r).Settings.Demo {
		return closed()
	}
	visit, err := enter(r.Context(), r.PathValue("token"), r.Header.Get(LinkKey))
	if err != nil {
		return web.Fail(err)
	}

	return next(r.WithContext(visit))
}

// ThrottleUnlocks slows down whoever tries passwords in many links. Each link has its own count
// too: see outside.Unlock.
type ThrottleUnlocks struct{}

func (ThrottleUnlocks) Handle(r *web.Request, next web.Next) *web.Response {
	if services.From(r).Settings.Demo {
		return closed()
	}

	return middleware.ThrottlePerMinute(30).WithBucket("md-unlock").WithKey(r.IPNetwork()).Handle(r, next)
}

// PostLink lets in who has the address of a link to posts, and its password when it has one.
type PostLink struct{}

func (PostLink) Handle(r *web.Request, next web.Next) *web.Response {
	if services.From(r).Settings.Demo {
		return closed()
	}
	visit, err := posting.EnterWithLink(r.Context(), r.PathValue("token"), r.Header.Get(LinkKey))
	if err != nil {
		return web.Fail(err)
	}

	return next(r.WithContext(visit))
}

// ThrottleReviews and ThrottleAnswers go before the link is looked for, so they also slow down whoever
// guesses addresses.
type ThrottleReviews struct{}

func (ThrottleReviews) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(60).WithBucket("md-post-links").WithKey(r.IPNetwork()).Handle(r, next)
}

type ThrottleAnswers struct{}

func (ThrottleAnswers) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(30).WithBucket("md-post-answers").WithKey(r.IPNetwork()).Handle(r, next)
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

// ConnectLink lets in who has the address where somebody connects their accounts of other services.
type ConnectLink struct{}

func (ConnectLink) Handle(r *web.Request, next web.Next) *web.Response {
	ctx, link, err := connectors.EnterLink(r.Context(), r.PathValue("token"))
	if err != nil {
		return web.Fail(err)
	}

	return next(r.WithContext(connectors.WithLink(ctx, link)))
}

// ThrottleConnects is for who tries addresses, and for the services that are called for who has one.
type ThrottleConnects struct{}

func (ThrottleConnects) Handle(r *web.Request, next web.Next) *web.Response {
	if services.From(r).Settings.Demo {
		return closed()
	}

	return middleware.ThrottlePerMinute(30).WithBucket("md-connect").WithKey(r.IPNetwork()).Handle(r, next)
}
