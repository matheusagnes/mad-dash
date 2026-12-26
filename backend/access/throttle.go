package access

import (
	"go.laravel.com/middleware"
	"go.laravel.com/web"
	"strconv"

	"app/models"
	"app/services"
	"app/tenant"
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

// ThrottleSignOn is for signing in at a provider, where nobody guesses anything here. Each
// sign-in takes two requests, and a whole office comes from one network.
type ThrottleSignOn struct{}

func (ThrottleSignOn) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(120).WithBucket("md-sso").WithKey(r.IPNetwork()).Handle(r, next)
}

// ThrottleBrand is for the files of a brand, which are read from the database for anybody. A
// browser asks for each one once.
type ThrottleBrand struct{}

func (ThrottleBrand) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(600).WithBucket("md-brand").WithKey(r.IPNetwork()).Handle(r, next)
}

// ThrottleTold is for a service that tells what happened, which it does many times at once. It tells again
// what was refused.
type ThrottleTold struct{}

func (ThrottleTold) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(3000).WithBucket("md-told").WithKey(r.IPNetwork()).Handle(r, next)
}

// ThrottleInvitations is for the routes where someone from outside chooses who gets an
// email from this server.
type ThrottleInvitations struct{}

func (ThrottleInvitations) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(10).WithBucket("md-invite").Handle(r, next)
}

// ThrottleDemo is for starting a demonstration, which makes a whole organization.
type ThrottleDemo struct{}

func (ThrottleDemo) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(services.From(r).Settings.DemoStartsPerMinute).
		WithBucket("md-demo").
		WithKey(r.IPNetwork()).
		Handle(r, next)
}

// ThrottleConnectionTests counts by person: a test tries a host and a password.
type ThrottleConnectionTests struct{}

func (ThrottleConnectionTests) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(10).WithBucket("md-connection-test").Handle(r, next)
}

// ThrottleAds is for what asks a network of ads while somebody chooses and confirms a change.
type ThrottleAds struct{}

func (ThrottleAds) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(30).WithBucket("md-ads").Handle(r, next)
}

// ThrottleSchemas counts by data source, whoever asks: reading a schema weighs on it.
type ThrottleSchemas struct{}

func (ThrottleSchemas) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(10).WithBucket("md-introspect").
		WithKey(tenant.Organization(r).ULID+"/"+r.PathValue("ulid")).
		Handle(r, next)
}

// ThrottlePolicies also reads the schema, and has room for an administrator who tries the
// rules as one person after another, or for somebody who chooses many tables for the lake.
type ThrottlePolicies struct{}

func (ThrottlePolicies) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(60).WithBucket("md-policies").
		WithKey(tenant.Organization(r).ULID+"/"+r.PathValue("ulid")).
		Handle(r, next)
}

// ThrottleSearches has room for somebody typing.
type ThrottleSearches struct{}

func (ThrottleSearches) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(30).WithBucket("md-search").Handle(r, next)
}

// ThrottleFormulas has room for somebody typing, and nothing there reads a database.
type ThrottleFormulas struct{}

func (ThrottleFormulas) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(120).WithBucket("md-formula").Handle(r, next)
}

// ThrottleComments has room for a conversation, and not for filling the mailboxes of the others.
type ThrottleComments struct{}

func (ThrottleComments) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(20).WithBucket("md-comment").Handle(r, next)
}

// ThrottleQueries is for what somebody runs by hand.
type ThrottleQueries struct{}

func (ThrottleQueries) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(60).WithBucket("md-query").Handle(r, next)
}

// ThrottleEmbeds has room for the server of a customer, which asks for a token each time
// that somebody opens a page.
type ThrottleEmbeds struct{}

func (ThrottleEmbeds) Handle(r *web.Request, next web.Next) *web.Response {
	if !r.User[models.User]().Service {
		return ThrottleQueries{}.Handle(r, next)
	}

	return middleware.ThrottlePerMinute(1200).WithBucket("md-embed").Handle(r, next)
}

// ThrottleRenders has room for opening many dashboards: each card is one request, and most
// answers were kept.
type ThrottleRenders struct{}

func (ThrottleRenders) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(300).WithBucket("md-render").Handle(r, next)
}

// ThrottleDirectories has room for a whole directory in a few minutes. It counts before
// the token is read, so that nobody guesses one.
type ThrottleDirectories struct{}

func (ThrottleDirectories) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(600).WithBucket("md-scim").WithKey(r.IPNetwork()).Handle(r, next)
}

// ThrottleAgents counts by token. It stops a program that goes round in circles; what
// weighs on a database has its own limit.
type ThrottleAgents struct{}

func (ThrottleAgents) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(300).WithBucket("md-mcp").WithKey(strconv.FormatInt(AgentToken(r).ID, 10)).Handle(r, next)
}

// ThrottleConnections is for the programs that register and that ask for a token, which come
// without an account.
type ThrottleConnections struct{}

func (ThrottleConnections) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(60).WithBucket("md-oauth").WithKey(r.IPNetwork()).Handle(r, next)
}

// ThrottleAssistant counts by person: each message may be many requests to a model and to
// the databases.
type ThrottleAssistant struct{}

func (ThrottleAssistant) Handle(r *web.Request, next web.Next) *web.Response {
	return middleware.ThrottlePerMinute(20).WithBucket("md-ai").Handle(r, next)
}
