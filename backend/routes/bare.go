package routes

import (
	"path/filepath"

	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/access"
	"app/deliveries"
	"app/handlers/agents"
	"app/handlers/appearance"
	"app/handlers/assistant"
	"app/handlers/connectors"
	"app/handlers/oauth"
	"app/handlers/outside"
	"app/handlers/posts"
	"app/handlers/provisioning"
	"app/handlers/signon"
	"app/models"
	"app/phones"
	"app/posting"
	"app/studio"
)

// Bare returns the routes that run outside the API: the channels of the directories and of
// the visitors, and the compiled frontend.
func Bare(route *routing.Router, cfg *config.Config) {
	directories(route)
	visitors(route)
	programs(route)
	// Beside the binary in the image. In development Vite has it.
	if files := filepath.Join(cfg.App.BasePath, "frontend"); studio.Present(files) {
		route.Fallback(studio.Handler(files)).Name("studio")
	}
}

// visitors holds the two channels of people without an account. They are not part of the
// API: nobody signs in there, and each credential opens one published dashboard, or one timeline.
func visitors(route *routing.Router) {
	channel := route.Middleware(access.Counted{}, access.Compressed{}, access.Private{}, middleware.SecurityHeaders{})
	channel.Prefix("/api/embed/v1").Name("embed.").Group(func(route *routing.Router) {
		route.Options("/{path...}", outside.Preflight).Name("preflight")
		route.Middleware(access.Channel{Name: models.EmbedChannel}, access.ThrottleSignOn{}).Post("/session", signon.EnterPage).Name("session.store")
		route.Middleware(access.Channel{Name: models.EmbedChannel}, access.EmbedTimeline{}, access.ThrottleVisitors{}).
			Get("/timelines/{timeline}", outside.Timeline).Name("timelines.show")
		visitor := route.Middleware(access.Channel{Name: models.EmbedChannel}, access.Embed{}, access.ThrottleVisitors{})
		visitor.Get("/dashboards/{dashboard}", outside.Dashboard).Name("dashboards.show")
		visitor.Get("/dashboards/{dashboard}/assistant", outside.Ask).Name("assistant.ask")
		visitor.Get("/dashboards/{dashboard}/filters/{key}/options", outside.Options).Name("filters.options")
		visitor.Get("/dashboards/{dashboard}/figures", outside.Figures).Name("figures.index")
		visitor.Get("/widgets/{ulid}/render", outside.Render).Name("widgets.render")
		visitor.Get("/widgets/{ulid}/summary", outside.Summary).Name("widgets.summary")
		visitor.Get("/dashboards/{dashboard}/pictures/{picture}", outside.Picture).Name("pictures.show")
		visitor.Get("/writes/{ulid}", outside.ShowWriting).Name("writes.show")
		visitor.Get("/writes/{ulid}/records", outside.Records).Name("writes.records")
		visitor.Post("/writes/{ulid}/calls", outside.Call).Name("writes.calls.store")
		visitor.Post("/writes/{ulid}/changes", outside.Change).Name("writes.changes.store")
		visitor.Get("/writes/{ulid}/changes", outside.PastChanges).Name("writes.changes.index")
		visitor.Post("/writes/{ulid}/changes/{change}/undo", outside.Undo).Name("writes.changes.undo")
		visitor.Get("/dashboards/{dashboard}/live/{item}", outside.Live).Name("live.show")
		visitor.Post("/downloads", outside.Download).Name("downloads.store")
		visitor.Middleware(access.ThrottleFiles{}).Post("/exports", outside.StoreFile).Name("exports.store")
		visitor.Get("/exports/{ulid}", outside.ShowFile).Name("exports.show")
		visitor.Get("/exports/{ulid}/file", outside.File).Name("exports.file")
	})
	// These are for anybody: the page to sign in shows a brand.
	channel.Middleware(access.ThrottleBrand{}).Get(models.BrandFiles+"{ulid}", appearance.ShowBrandFile).Name("public.brand")
	channel.Middleware(access.ThrottleBrand{}).Get("/api/public/v1/places/{uf}", outside.Places).Name("public.places")
	// Slack signs what it sends, and says so in the body.
	channel.Middleware(access.Channel{Name: models.PublicChannel}, access.ThrottleDirectories{}).
		Post("/api/public/v1/slack/{organization}", assistant.SlackEvents).Name("public.slack")
	channel.Prefix("/api/public/v1/connect/{token}").Name("public.connect.").
		Middleware(access.Channel{Name: models.PublicChannel}, access.ThrottleConnects{}, access.ConnectLink{}).Group(func(route *routing.Router) {
		route.Get("/", connectors.ShowInvited).Name("show")
		route.Post("/connections", connectors.StoreInvited).Name("connections.store")
		route.Post("/logins", connectors.StartInvited).Name("logins.store")
		route.Post("/logins/finish", connectors.FinishInvited).Name("logins.finish")
		route.Get("/connections/{connection}/accounts", connectors.AvailableInvited).Name("connections.accounts")
		route.Post("/accounts", connectors.AddInvited).Name("accounts.store")
	})
	channel.Prefix("/api/public/v1").Name("public.").Middleware(access.Channel{Name: models.PublicChannel}, access.ThrottleUnlocks{}).
		Group(func(route *routing.Router) {
			route.Post("/dashboards/{token}/unlock", outside.Unlock).Name("unlock")
			route.Post("/timelines/{token}/unlock", outside.Unlock).Name("timelines.unlock")
		})
	channel.Prefix("/api/public/v1/timelines/{token}").Name("public.timelines.").
		Middleware(access.Channel{Name: models.PublicChannel}, access.TimelineLink{}, access.ThrottleVisitors{}).
		Group(func(route *routing.Router) {
			route.Get("/", outside.Timeline).Name("show")
			route.Post("/visits", outside.Visited).Name("visits.store")
		})
	channel.Prefix("/api/public/v1").Name("public.").Middleware(access.Channel{Name: models.PublicChannel}, access.PublicLink{}, access.ThrottleVisitors{}).
		Group(func(route *routing.Router) {
			route.Get("/dashboards/{token}", outside.Dashboard).Name("dashboards.show")
			route.Get("/dashboards/{token}/assistant", outside.Ask).Name("assistant.ask")
			route.Get("/dashboards/{token}/filters/{key}/options", outside.Options).Name("filters.options")
			route.Get("/dashboards/{token}/figures", outside.Figures).Name("figures.index")
			route.Get("/dashboards/{token}/widgets/{ulid}/render", outside.Render).Name("widgets.render")
			route.Get("/dashboards/{token}/widgets/{ulid}/summary", outside.Summary).Name("widgets.summary")
			route.Middleware(access.ThrottleFiles{}).Post("/dashboards/{token}/exports", outside.StoreFile).Name("exports.store")
			route.Get("/dashboards/{token}/exports/{ulid}", outside.ShowFile).Name("exports.show")
			route.Get("/dashboards/{token}/exports/{ulid}/file", outside.File).Name("exports.file")
			route.Get("/dashboards/{token}/pictures/{picture}", outside.Picture).Name("pictures.show")
			route.Get("/dashboards/{token}/live/{item}", outside.Live).Name("live.show")
			route.Post("/dashboards/{token}/visits", outside.Visited).Name("visits.store")
			route.Post("/dashboards/{token}/downloads", outside.Download).Name("downloads.store")
		})
	// Whoever a customer chose looks at the posts, and says what they think.
	review := channel.Prefix("/api/public/v1/post-links").Name("public.posts.").Middleware(access.Channel{Name: models.PublicChannel})
	review.Middleware(access.ThrottleUnlocks{}).Post("/{token}/unlock", posts.UnlockLink).Name("unlock")
	review.Middleware(access.ThrottleReviews{}, access.PostLink{}).Get("/{token}", posts.Review).Name("show")
	review.Middleware(access.ThrottleAnswers{}, access.PostLink{}).Post("/{token}/posts/{post}/notes", posts.Answer).Name("notes.store")
	// The networks come for the pictures and videos of a post, with an address that ends.
	channel.Get(posting.FilesPath+"{name}", posts.Fetch).Name("posts.files")
	told := channel.Middleware(access.ThrottleTold{})
	told.Get(phones.Path+"{channel}", outside.VerifyWhatsApp).Name("whatsapp.verify")
	told.Post(phones.Path+"{channel}", outside.HearWhatsApp).Name("whatsapp.hear")
	// Slack comes for the charts of a message, without an account or a link.
	channel.Get(deliveries.PicturesPath+"{token}", outside.Chart).Name("charts.show")
}

// programs come in through MCP, with a token that the first addresses give.
func programs(route *routing.Router) {
	known := route.Middleware(access.Counted{}, access.Compressed{}, access.Private{}, middleware.SecurityHeaders{}, access.ThrottleConnections{})
	known.Get(access.AgentsMetadata, oauth.Resource).Name("oauth.resource")
	known.Get(access.AgentsMetadata+access.AgentsPath, oauth.Resource).Name("oauth.resource.mcp")
	known.Get(oauth.ServerMetadata, oauth.Server).Name("oauth.server")
	known.Post(oauth.RegisterPath, oauth.Register).Name("oauth.register")
	known.Post(oauth.TokenPath, oauth.Token).Name("oauth.token")
	known.Post(oauth.RevokePath, oauth.Revoke).Name("oauth.revoke")
	route.Middleware(access.Counted{}, access.Compressed{}, access.Private{}, middleware.SecurityHeaders{}, access.Channel{Name: models.AgentChannel}, access.Agent{}, access.ThrottleAgents{}).
		Match(nil, access.AgentsPath, agents.Serve).Name("mcp")
}

// directories holds SCIM. Identity providers call it, and they expect the shapes of the
// protocol instead of the ones of the API.
func directories(route *routing.Router) {
	// A group comes with all its members, which are far more fields than a form has.
	route.Prefix("/scim/v2").Name("scim.").Limits(web.Limits{Fields: web.NoLimit}).
		Middleware(access.Counted{}, access.Compressed{}, access.Private{}, middleware.SecurityHeaders{}, access.ThrottleDirectories{}, access.Channel{Name: models.DirectoryChannel}, access.Directory{}).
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
