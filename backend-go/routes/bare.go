package routes

import (
	"net/url"
	"path/filepath"

	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/access"
	"app/handlers/agents"
	"app/handlers/outside"
	"app/handlers/provisioning"
	"app/legacy"
	"app/studio"
)

// Bare returns the routes that run outside the API: the channels of the directories and of
// the visitors, the way to PHP when LEGACY_URL names it, and the compiled frontend.
func Bare(target *url.URL) func(*routing.Router, *config.Config) {
	return func(route *routing.Router, cfg *config.Config) {
		directories(route)
		visitors(route)
		programs(route)
		if target != nil {
			legacy.Register(route, target)
		}
		// Beside the binary in the image. In development Vite has it.
		if files := filepath.Join(cfg.App.BasePath, "frontend"); studio.Present(files) {
			route.Fallback(studio.Handler(files)).Name("studio")
		}
	}
}

// visitors holds the two channels of people without an account. They are not part of the
// API: nobody signs in there, and each credential opens one published dashboard.
func visitors(route *routing.Router) {
	channel := route.Middleware(access.Counted{}, access.Compressed{}, access.Private{}, middleware.SecurityHeaders{})
	channel.Prefix("/api/embed/v1").Name("embed.").Group(func(route *routing.Router) {
		route.Options("/{path...}", outside.Preflight).Name("preflight")
		visitor := route.Middleware(access.Embed{}, access.ThrottleVisitors{})
		visitor.Get("/dashboards/{dashboard}", outside.Dashboard).Name("dashboards.show")
		visitor.Get("/dashboards/{dashboard}/assistant", outside.Ask).Name("assistant.ask")
		visitor.Get("/widgets/{ulid}/render", outside.Render).Name("widgets.render")
	})
	channel.Prefix("/api/public/v1").Name("public.").Middleware(access.PublicLink{}, access.ThrottleVisitors{}).
		Group(func(route *routing.Router) {
			route.Get("/dashboards/{token}", outside.Dashboard).Name("dashboards.show")
			route.Get("/dashboards/{token}/assistant", outside.Ask).Name("assistant.ask")
			route.Get("/dashboards/{token}/widgets/{ulid}/render", outside.Render).Name("widgets.render")
		})
}

// programs come in through MCP.
func programs(route *routing.Router) {
	route.Middleware(access.Counted{}, access.Compressed{}, access.Private{}, middleware.SecurityHeaders{}, access.Agent{}, access.ThrottleAgents{}).
		Match(nil, agents.Path, agents.Serve).Name("mcp")
}

// directories holds SCIM. Identity providers call it, and they expect the shapes of the
// protocol instead of the ones of the API.
func directories(route *routing.Router) {
	// A group comes with all its members, which are far more fields than a form has.
	route.Prefix("/scim/v2").Name("scim.").Limits(web.Limits{Fields: web.NoLimit}).
		Middleware(access.Counted{}, access.Compressed{}, access.Private{}, middleware.SecurityHeaders{}, access.ThrottleDirectories{}, access.Directory{}).
		Group(func(route *routing.Router) {
			route.Get("/Users", provisioning.IndexUsers).Name("users.index")
			route.Post("/Users", provisioning.StoreUser).Name("users.store")
			route.Get("/Users/{id}", provisioning.ShowUser).Name("users.show")
			route.Put("/Users/{id}", provisioning.UpdateUser).Name("users.update")
			route.Patch("/Users/{id}", provisioning.PatchUser).Name("users.patch")
			route.Delete("/Users/{id}", provisioning.DestroyUser).Name("users.destroy")

			route.Get("/Groups", provisioning.IndexGroups).Name("groups.index")
			route.Post("/Groups", provisioning.StoreGroup).Name("groups.store")
			route.Get("/Groups/{id}", provisioning.ShowGroup).Name("groups.show")
			route.Put("/Groups/{id}", provisioning.UpdateGroup).Name("groups.update")
			route.Patch("/Groups/{id}", provisioning.PatchGroup).Name("groups.patch")
			route.Delete("/Groups/{id}", provisioning.DestroyGroup).Name("groups.destroy")

			route.Get("/ServiceProviderConfig", provisioning.Configuration).Name("service-provider-config")
			route.Get("/ResourceTypes", provisioning.ResourceTypes).Name("resource-types")
			route.Get("/ResourceTypes/{id}", provisioning.ResourceType).Name("resource-type")
			route.Get("/Schemas", provisioning.Schemas).Name("schemas")
			route.Get("/Schemas/{id}", provisioning.Schema).Name("schema")
		})
}
