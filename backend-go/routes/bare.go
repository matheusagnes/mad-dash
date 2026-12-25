package routes

import (
	"net/url"

	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/access"
	"app/handlers/provisioning"
	"app/legacy"
)

// Bare returns the routes that run outside the API: the channel of the directories, and
// the way to PHP when LEGACY_URL names it.
func Bare(target *url.URL) func(*routing.Router, *config.Config) {
	return func(route *routing.Router, _ *config.Config) {
		directories(route)
		if target != nil {
			legacy.Register(route, target)
		}
	}
}

// directories holds SCIM. Identity providers call it, and they expect the shapes of the
// protocol instead of the ones of the API.
func directories(route *routing.Router) {
	// A group comes with all its members, which are far more fields than a form has.
	route.Prefix("/scim/v2").Name("scim.").Limits(web.Limits{Fields: web.NoLimit}).
		Middleware(access.Private{}, middleware.SecurityHeaders{}, access.ThrottleDirectories{}, access.Directory{}).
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
