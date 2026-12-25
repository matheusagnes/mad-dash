package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/access"
	"app/handlers/accounts"
	"app/handlers/groups"
	"app/handlers/health"
	"app/handlers/members"
	"app/handlers/organizations"
	"app/models"
	"app/tokens"
)

// API holds the ported routes. Anything missing here is answered by PHP.
func API(route *routing.Router, cfg *config.Config) {
	route.Prefix("/v1").Name("v1.").Group(func(route *routing.Router) {
		public(route)

		signedIn := route.Middleware(auth.Via(tokens.User), access.Demo{})
		signedIn.Post("/auth/logout", accounts.Logout).Name("auth.logout")
		signedIn.Get("/auth/me", accounts.Me).Name("auth.me")

		inside(signedIn.Middleware(access.Organization{}))
	})
}

func public(route *routing.Router) {
	demo := access.Demo{Guests: true}
	route.Get("/health", health.Show).Middleware(demo).Name("health")

	guessable := route.Middleware(access.ThrottleSignIn{}, demo)
	guessable.Post("/auth/register", accounts.Register).Name("auth.register")
	guessable.Post("/auth/login", accounts.Login).Name("auth.login")
}

// inside holds the routes that work in one organization. PATCH organizations/current is
// still with PHP: a new time zone has to empty the query cache, which is there.
func inside(route *routing.Router) {
	route.Prefix("/organizations").Name("organizations.").Group(func(route *routing.Router) {
		route.Get("/current", organizations.Show).Name("current")
		route.Post("/switch", organizations.Switch).Name("switch")
		route.Get("/timezones", organizations.Timezones).Name("timezones")
		route.Get("/members", members.Index).Name("members.index")

		admin := route.Middleware(access.Role{Minimum: models.Admin})
		admin.Post("/members", members.Store).Name("members.store")
		admin.Patch("/members/{userUlid}", members.Update).Name("members.update")
		admin.Delete("/members/{userUlid}", members.Destroy).Name("members.destroy")

		admin.Get("/current/groups", groups.Index).Name("groups.index")
		admin.Post("/current/groups", groups.Store).Name("groups.store")
		admin.Put("/current/groups/{ulid}", groups.Update).Name("groups.update")
		admin.Delete("/current/groups/{ulid}", groups.Destroy).Name("groups.destroy")
	})
}
