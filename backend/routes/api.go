package routes

import (
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/access"
	"app/handlers/accounts"
	"app/handlers/ads"
	"app/handlers/agents"
	"app/handlers/apikeys"
	"app/handlers/appearance"
	"app/handlers/assistant"
	"app/handlers/audit"
	"app/handlers/browse"
	"app/handlers/caching"
	"app/handlers/collections"
	"app/handlers/comments"
	"app/handlers/connectors"
	"app/handlers/contentcode"
	"app/handlers/customers"
	"app/handlers/dashboards"
	"app/handlers/datasets"
	"app/handlers/datasources"
	"app/handlers/datatests"
	"app/handlers/demo"
	"app/handlers/dictionary"
	"app/handlers/downloads"
	"app/handlers/exports"
	"app/handlers/formulas"
	"app/handlers/glossary"
	"app/handlers/goals"
	"app/handlers/governance"
	"app/handlers/grants"
	"app/handlers/groups"
	"app/handlers/health"
	"app/handlers/history"
	"app/handlers/invitations"
	"app/handlers/lakes"
	"app/handlers/letterheads"
	"app/handlers/lineage"
	"app/handlers/members"
	"app/handlers/metadata"
	"app/handlers/metrics"
	"app/handlers/monitoring"
	"app/handlers/notifications"
	"app/handlers/oauth"
	"app/handlers/onboarding"
	"app/handlers/organizations"
	"app/handlers/owncode"
	"app/handlers/posts"
	"app/handlers/questions"
	"app/handlers/reference"
	"app/handlers/referrals"
	"app/handlers/regions"
	"app/handlers/rowpolicies"
	"app/handlers/search"
	"app/handlers/semanticcode"
	"app/handlers/signon"
	"app/handlers/snippets"
	"app/handlers/solutions"
	"app/handlers/spaces"
	"app/handlers/sso"
	"app/handlers/studies"
	"app/handlers/templates"
	"app/handlers/timelines"
	"app/handlers/transforms"
	"app/handlers/trash"
	"app/handlers/uploads"
	"app/handlers/versions"
	"app/handlers/webhooks"
	"app/handlers/widgets"
	"app/handlers/writes"
	"app/models"
)

// API holds the routes of the studio and of the integrations.
func API(route *routing.Router, cfg *config.Config) {
	route.Middleware(access.Channel{Name: models.StudioChannel}).Prefix("/v1").Name("v1.").Group(func(route *routing.Router) {
		route.Get("/health", health.Show).Name("health")
		route.Get("/ready", health.Ready).Name("health.ready")
		route.Get("/openapi.json", reference.Show).Name("openapi")
		watched := route.Middleware(health.Watched{})
		watched.Get("/metrics", health.Metrics).Name("health.metrics")
		watched.Get("/metrics/processes", health.Processes).Name("health.processes")

		token := auth.Via(access.User)
		route.Get("/demo/config", demo.Config).Name("demo.config")
		route.Middleware(access.ThrottleDemo{}).Post("/demo/sessions", demo.Start).Name("demo.start")
		route.Middleware(token, access.ThrottleDemo{}, access.Demo{}).Post("/demo/reset", demo.Reset).Name("demo.reset")
		public(route.Middleware(access.ThrottleSignIn{}, token.Optional(), access.Demo{}, access.Person{}))
		route.Get("/auth/sso-config", signon.Options).Name("auth.sso-config")
		route.Get("/auth/saml/{connection}/metadata", signon.Metadata).Name("auth.saml.metadata")
		signOn(route.Middleware(access.ThrottleSignOn{}))
		// Nobody guesses a passkey either.
		device := route.Middleware(access.ThrottleSignOn{}, token.Optional(), access.Demo{}, access.Person{})
		device.Post("/auth/passkey/question", accounts.PasskeyQuestion).Name("auth.passkey.question")
		device.Post("/auth/passkey", accounts.LoginPasskey).Name("auth.passkey")

		signedIn := route.Middleware(token, access.Demo{})
		signedIn.Middleware(access.Person{}).Post("/auth/logout", accounts.Logout).Name("auth.logout")
		signedIn.Get("/auth/me", accounts.Me).Name("auth.me")
		signedIn.Middleware(access.Active{}).Get("/operations/organizations", monitoring.Index).Name("operations.organizations")
		member := signedIn.Middleware(access.Organization{})
		member.Middleware(access.Ability{Of: models.MonitoringAbility}).Prefix("/operations").Name("operations.").Group(func(route *routing.Router) {
			route.Get("/runs", monitoring.IndexRuns).Name("runs")
			route.Get("/scheduled", monitoring.IndexScheduled).Name("scheduled")
			route.Get("/content", monitoring.ShowContent).Name("content")
			route.Get("/deliveries", monitoring.IndexDeliveries).Name("deliveries")
			// It says who may enter and how, which nobody lends.
			route.Middleware(access.Role{Minimum: models.Admin}).Get("/security", monitoring.ShowSecurity).Name("security")
		})
		inside(member)
		own(signedIn.Middleware(access.Active{}, access.Person{}).Prefix("/me").Name("me."))
		connections(member)
		boards(member)
		notices(member)
		networks(member.Prefix("/posts").Name("posts."))
		advertising(member.Prefix("/campaigns").Name("campaigns."))
		tokensOfAgents(member)
		clients(member)
		invitesOthers(member)
		talks(signedIn, member)
		identity(member.Middleware(access.Person{}, access.Role{Minimum: models.Admin}))

		// Attempts count even when they are refused.
		invite := route.Middleware(token, access.ThrottleInvitations{}, access.Demo{}, access.Organization{}, access.Person{}, access.Role{Minimum: models.Admin})
		invite.Post("/organizations/current/invitations", invitations.Store).Name("organizations.invitations.store")
		invite.Post("/organizations/current/invitations/{ulid}/resend", invitations.Resend).Name("organizations.invitations.resend")
		invite.Post("/customers/{ulid}/people", invitations.StorePerson).Name("customers.people.store")
	})
}

// invitesOthers holds the link that an organization shares.
func invitesOthers(member *routing.Router) {
	member.Prefix("/referrals").Name("referrals.").Middleware(access.Role{Minimum: models.Admin}).Group(func(route *routing.Router) {
		route.Get("/", referrals.Show).Name("show")
		route.Post("/", referrals.Join).Name("join")
	})
}

// clients holds the routes about the customers of the organization. Whoever works for one sees it,
// and administrators change them.
func clients(member *routing.Router) {
	member.Prefix("/customers").Name("customers.").Group(func(route *routing.Router) {
		admin := route.Middleware(access.Person{}, access.Role{Minimum: models.Admin})
		route.Get("/", customers.Index).Name("index")
		route.Middleware(access.ThrottleRenders{}).Get("/overview", customers.Overview).Name("overview")
		route.Middleware(access.ThrottleRenders{}).Get("/overview/totals", customers.Totals).Name("overview.totals")
		admin.Get("/overview/indicators", customers.Indicators).Name("overview.indicators")
		admin.Put("/overview/indicators", customers.UpdateIndicators).Name("overview.indicators.update")
		route.Get("/{ulid}", customers.Show).Name("show")
		admin.Post("/", customers.Store).Name("store")
		admin.Patch("/{ulid}", customers.Update).Name("update")
		admin.Delete("/{ulid}", customers.Destroy).Name("destroy")
		admin.Post("/{ulid}/archive", customers.Archive).Name("archive")
		admin.Post("/{ulid}/reopen", customers.Reopen).Name("reopen")
		admin.Post("/{ulid}/resume", customers.Resume).Name("resume")
		admin.Put("/{ulid}/team", customers.UpdateTeam).Name("team")
		admin.Delete("/{ulid}/people/{userUlid}", customers.DestroyPerson).Name("people.destroy")
	})
}

// talks holds the routes of the assistant. The keys of a person go with them to any
// organization.
func talks(signedIn, member *routing.Router) {
	own := signedIn.Middleware(access.Person{}).Prefix("/me/llm-keys").Name("me.llm-keys.")
	own.Get("/", assistant.IndexPersonalKeys).Name("index")
	own.Put("/{provider}", assistant.UpdatePersonalKey).Name("update")
	own.Delete("/{provider}", assistant.DestroyPersonalKey).Name("destroy")
	own.Get("/{provider}/models", assistant.IndexModels).Name("models")
	own.Middleware(access.ThrottleConnectionTests{}).Post("/{provider}/test", assistant.TestPersonalKey).Name("test")

	member.Middleware(access.ThrottleAssistant{}, access.Role{Minimum: models.Editor}).Post("/ai/chat", assistant.Chat).Name("ai.chat")
	member.Middleware(access.ThrottleAssistant{}, access.Role{Minimum: models.Editor}).Post("/ai/ask", assistant.Ask).Name("ai.ask")
	member.Prefix("/ai/conversations").Name("ai.conversations.").Middleware(access.Role{Minimum: models.Editor}).Group(func(route *routing.Router) {
		route.Get("/", assistant.IndexConversations).Name("index")
		route.Get("/{conversation}", assistant.ShowConversation).Name("show")
		route.Put("/{conversation}/messages/{message}/rating", assistant.Rate).Name("rate")
	})
	member.Prefix("/ai/studies").Name("ai.studies.").Middleware(access.Role{Minimum: models.Editor}).Group(func(route *routing.Router) {
		route.Get("/", studies.Index).Name("index")
		route.Middleware(access.ThrottleAssistant{}).Post("/", studies.Store).Name("store")
		route.Get("/{ulid}", studies.Show).Name("show")
		route.Middleware(access.ThrottleAssistant{}).Post("/{ulid}/start", studies.Start).Name("start")
		route.Post("/{ulid}/stop", studies.Stop).Name("stop")
		route.Middleware(access.ThrottleRenders{}).Get("/{ulid}/file", studies.File).Name("file")
		route.Delete("/{ulid}", studies.Destroy).Name("destroy")
	})
	member.Middleware(access.Role{Minimum: models.Editor}).Get("/ai/assistant", assistant.Show).Name("ai.assistant")
	member.Prefix("/ai").Name("ai.").Middleware(access.Person{}, access.Role{Minimum: models.Admin}).Group(func(route *routing.Router) {
		route.Get("/settings", assistant.ShowSettings).Name("settings.show")
		route.Put("/settings", assistant.UpdateSettings).Name("settings.update")
		route.Get("/usage", assistant.Usage).Name("usage")
		route.Get("/reviews", assistant.IndexReviews).Name("reviews.index")
		route.Get("/reviews/{conversation}", assistant.ShowReview).Name("reviews.show")
		route.Get("/slack", assistant.ShowSlack).Name("slack.show")
		route.Put("/slack", assistant.UpdateSlack).Name("slack.update")
		route.Delete("/slack", assistant.DestroySlack).Name("slack.destroy")
	})
	member.Prefix("/ai/slack/me").Name("ai.slack.me.").Middleware(access.Person{}, access.Role{Minimum: models.Editor}).Group(func(route *routing.Router) {
		route.Get("/", assistant.ShowSlackPerson).Name("show")
		route.Post("/code", assistant.StoreSlackCode).Name("code")
		route.Delete("/", assistant.DestroySlackPerson).Name("destroy")
	})
	member.Prefix("/ai/org-keys").Name("ai.org-keys.").Middleware(access.Person{}, access.Role{Minimum: models.Admin}).Group(func(route *routing.Router) {
		route.Get("/", assistant.IndexKeys).Name("index")
		route.Put("/{provider}", assistant.UpdateKey).Name("update")
		route.Delete("/{provider}", assistant.DestroyKey).Name("destroy")
		route.Middleware(access.ThrottleConnectionTests{}).Post("/{provider}/test", assistant.TestKey).Name("test")
	})
}

// pastOf holds the versions of a model or of a widget. They have its SQL, so they are for editors.
func pastOf(editor *routing.Router, kind models.Kind) {
	editor.Get("/{ulid}/versions", versions.Index(kind)).Name("versions.index")
	editor.Get("/{ulid}/versions/{version}", versions.Show(kind)).Name("versions.show")
	editor.Post("/{ulid}/versions/{version}/restore", versions.Restore(kind)).Name("versions.restore")
}

// accountsOfOthers holds the routes about what is read from other services. A connection has a
// credential of somebody, so only a person makes one.
func accountsOfOthers(route *routing.Router) {
	editor := route.Middleware(access.Role{Minimum: models.Editor})
	// These call the service while the person waits.
	calling := route.Middleware(access.ThrottleConnectionTests{}, access.Person{}, access.Role{Minimum: models.Editor})
	apps := route.Middleware(access.Person{}, access.Role{Minimum: models.Admin}).Prefix("/apps").Name("apps.")
	apps.Get("/", connectors.IndexApps).Name("index")
	apps.Put("/{app}", connectors.UpdateApp).Name("update")
	apps.Delete("/{app}", connectors.DestroyApp).Name("destroy")

	editor.Get("/", connectors.Index).Name("index")
	editor.Get("/connections", connectors.IndexConnections).Name("connections.index")
	calling.Post("/connections", connectors.StoreConnection).Name("connections.store")
	calling.Patch("/connections/{connection}", connectors.UpdateConnection).Name("connections.update")
	calling.Delete("/connections/{connection}", connectors.DestroyConnection).Name("connections.destroy")
	calling.Post("/connections/{connection}/check", connectors.CheckConnection).Name("connections.check")
	calling.Get("/connections/{connection}/accounts", connectors.Available).Name("connections.accounts")
	calling.Post("/connections/{connection}/explore", connectors.Explore).Name("connections.explore")
	calling.Post("/logins", connectors.StartLogin).Name("logins.store")
	calling.Post("/logins/finish", connectors.FinishLogin).Name("logins.finish")

	admin := route.Middleware(access.Role{Minimum: models.Admin}).Prefix("/links").Name("links.")
	admin.Get("/", connectors.IndexLinks).Name("index")
	admin.Post("/", connectors.StoreLink).Name("store")
	admin.Delete("/{link}", connectors.DestroyLink).Name("destroy")

	route.Get("/accounts", connectors.IndexAccounts).Name("accounts.index")
	route.Middleware(access.ThrottleQueries{}).Get("/accounts/{account}/tables/{table}/rows", connectors.Rows).Name("accounts.rows")
	route.Get("/accounts/{account}", connectors.ShowAccount).Name("accounts.show")
	calling.Post("/accounts", connectors.StoreAccounts).Name("accounts.store")
	editor.Patch("/accounts/{account}", connectors.UpdateAccount).Name("accounts.update")
	editor.Delete("/accounts/{account}", connectors.DestroyAccount).Name("accounts.destroy")
	editor.Post("/accounts/{account}/dashboard", connectors.StoreDashboard).Name("accounts.dashboard")
	editor.Post("/accounts/{account}/sync", connectors.Sync).Name("accounts.sync")
	editor.Post("/accounts/{account}/redo", connectors.Redo).Name("accounts.redo")
	editor.Post("/accounts/{account}/cancel", connectors.Cancel).Name("accounts.cancel")
	editor.Get("/accounts/{account}/runs", connectors.IndexRuns).Name("accounts.runs")
	editor.Get("/accounts/{account}/health", connectors.ShowHealth).Name("accounts.health")
}

// networks holds the routes about the posts of the social networks. What publishes is only for a person,
// and package posting says so too.
func networks(route *routing.Router) {
	editor := route.Middleware(access.Role{Minimum: models.Editor})
	person := route.Middleware(access.Person{}, access.Role{Minimum: models.Editor})
	calling := route.Middleware(access.ThrottleConnectionTests{}, access.Person{}, access.Role{Minimum: models.Editor})
	admin := route.Middleware(access.Person{}, access.Role{Minimum: models.Admin})

	editor.Get("/", posts.Index).Name("index")
	editor.Post("/", posts.Store).Name("store")
	editor.Get("/networks", posts.Networks).Name("networks")
	route.Middleware(access.ThrottleAssistant{}, access.Role{Minimum: models.Editor}).Post("/caption", posts.Caption).Name("caption")

	editor.Get("/snippets", posts.IndexSnippets).Name("snippets.index")
	editor.Post("/snippets", posts.StoreSnippet).Name("snippets.store")
	editor.Patch("/snippets/{snippet}", posts.UpdateSnippet).Name("snippets.update")
	editor.Delete("/snippets/{snippet}", posts.DestroySnippet).Name("snippets.destroy")

	person.Get("/links", posts.IndexLinks).Name("links.index")
	person.Post("/links", posts.StoreLink).Name("links.store")
	person.Patch("/links/{link}", posts.UpdateLink).Name("links.update")
	person.Delete("/links/{link}", posts.DestroyLink).Name("links.destroy")

	editor.Get("/files", posts.IndexFiles).Name("files.index")
	route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor}, access.PostFiles{}).Post("/files", posts.StoreFile).Name("files.store")
	editor.Get("/files/{file}/content", posts.File).Name("files.content")
	editor.Delete("/files/{file}", posts.DestroyFile).Name("files.destroy")

	admin.Get("/apps", posts.IndexApps).Name("apps.index")
	admin.Put("/apps/{app}", posts.UpdateApp).Name("apps.update")
	admin.Delete("/apps/{app}", posts.DestroyApp).Name("apps.destroy")
	person.Get("/logins", posts.IndexLogins).Name("logins.index")
	calling.Post("/logins", posts.StartLogin).Name("logins.store")
	calling.Post("/logins/finish", posts.FinishLogin).Name("logins.finish")
	calling.Delete("/logins/{login}", posts.DestroyLogin).Name("logins.destroy")
	calling.Get("/logins/{login}/profiles", posts.Available).Name("logins.profiles")
	calling.Get("/logins/{login}/files", posts.Shelf).Name("logins.files.index")
	calling.Post("/logins/{login}/files", posts.Bring).Name("logins.files.store")
	editor.Get("/profiles", posts.IndexProfiles).Name("profiles.index")
	calling.Get("/profiles/{profile}/choices", posts.Choices).Name("profiles.choices")
	admin.Middleware(access.ThrottleConnectionTests{}).Post("/profiles", posts.StoreProfile).Name("profiles.store")
	admin.Patch("/profiles/{profile}", posts.UpdateProfile).Name("profiles.update")
	admin.Delete("/profiles/{profile}", posts.DestroyProfile).Name("profiles.destroy")

	editor.Get("/{post}", posts.Show).Name("show")
	editor.Patch("/{post}", posts.Update).Name("update")
	editor.Delete("/{post}", posts.Destroy).Name("destroy")
	editor.Post("/{post}/cancel", posts.Cancel).Name("cancel")
	editor.Post("/{post}/notes", posts.StoreNote).Name("notes.store")
	person.Post("/{post}/confirm", posts.Confirm).Name("confirm")
	person.Post("/{post}/places/{place}/look", posts.Look).Name("places.look")
	person.Post("/{post}/places/{place}/resolve", posts.Resolve).Name("places.resolve")
}

// connections holds the routes about data sources, and about who has access to what.
func connections(route *routing.Router) {
	route.Prefix("/uploads").Name("uploads.").Group(func(route *routing.Router) {
		sending := route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor}, access.Uploads{})
		route.Middleware(access.Role{Minimum: models.Editor}).Get("/history", uploads.History).Name("history")
		route.Middleware(access.Role{Minimum: models.Editor}).Get("/tables", uploads.IndexTables).Name("tables")
		route.Middleware(access.Role{Minimum: models.Editor}).Delete("/tables/{table}", uploads.DestroyTable).Name("tables.destroy")
		sending.Post("/preview", uploads.Preview).Name("preview")
		sending.Post("/spreadsheet", uploads.Store).Name("spreadsheet")
		sending.Post("/csv", uploads.StoreCSV).Name("csv")
	})
	route.Prefix("/datasources").Name("datasources.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", datasources.Index).Name("index")
		route.Middleware(access.Role{Minimum: models.Admin}).Get("/identity", datasources.ShowIdentity).Name("identity")
		route.Get("/{ulid}", datasources.Show).Name("show")
		editor.Post("/", datasources.Store).Name("store")
		editor.Patch("/{ulid}", datasources.Update).Name("update")
		route.Middleware(access.Role{Minimum: models.Admin}).Delete("/{ulid}", datasources.Destroy).Name("destroy")
		route.Middleware(access.ThrottleSchemas{}, access.Role{Minimum: models.Admin}).Post("/{ulid}/replacement/plan", datasources.PlanReplacement).Name("replacement.plan")
		route.Middleware(access.ThrottleSchemas{}, access.Role{Minimum: models.Admin}).Post("/{ulid}/replacement", datasources.Replace).Name("replacement.store")

		route.Middleware(access.ThrottleConnectionTests{}, access.Role{Minimum: models.Editor}).Post("/test", datasources.Try).Name("try")
		route.Middleware(access.ThrottleConnectionTests{}, access.Role{Minimum: models.Editor}).Post("/{ulid}/test", datasources.Test).Name("test")
		route.Middleware(access.ThrottleSchemas{}).Get("/{ulid}/schema", datasources.Schema).Name("schema")
		route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor}).Post("/{ulid}/query", datasources.Query).Name("query")
		route.Middleware(access.ThrottleAssistant{}, access.Role{Minimum: models.Editor}).Post("/{ulid}/draft", datasources.Draft).Name("draft")

		people := route.Middleware(access.Person{}, access.Role{Minimum: models.Admin})
		people.Get("/{ulid}/databases", datasources.Databases).Name("databases.show")
		people.Put("/{ulid}/databases", datasources.UpdateDatabases).Name("databases.update")
		people.Get("/{ulid}/writing", writes.ShowLogin).Name("writing.show")
		people.Put("/{ulid}/writing", writes.UpdateLogin).Name("writing.update")
		people.Middleware(access.ThrottleConnectionTests{}).Post("/{ulid}/writing/test", writes.TestLogin).Name("writing.test")

		rows := route.Middleware(access.ThrottlePolicies{}, access.Role{Minimum: models.Admin}).Prefix("/{ulid}/row-policy").Name("row-policy.")
		rows.Get("/", rowpolicies.Show).Name("show")
		rows.Post("/review", rowpolicies.Review).Name("review")
		rows.Post("/preview", rowpolicies.Preview).Name("preview")
		rows.Put("/", rowpolicies.Update).Name("update")
		rows.Middleware(access.Person{}).Put("/protection", rowpolicies.Protect).Name("protection")

		editor.Get("/{ulid}/access", grants.ShowDataSource).Name("access.show")
		editor.Put("/{ulid}/access", grants.UpdateDataSource).Name("access.update")
	})
	// Only a person writes, whatever their role: neither the account of a key nor an agent.
	route.Prefix("/writes").Name("writes.").Middleware(access.Person{}).Group(func(route *routing.Router) {
		admin := route.Middleware(access.ThrottleSchemas{}, access.Role{Minimum: models.Admin})
		asking := route.Middleware(access.ThrottleQueries{})
		route.Get("/", writes.Index).Name("index")
		admin.Post("/", writes.Store).Name("store")
		admin.Put("/{ulid}", writes.Update).Name("update")
		admin.Delete("/{ulid}", writes.Destroy).Name("destroy")
		route.Get("/{ulid}", writes.Show).Name("show")
		asking.Get("/{ulid}/records", writes.Records).Name("records")
		asking.Post("/{ulid}/calls", writes.Call).Name("calls.store")
		asking.Post("/{ulid}/changes", writes.Change).Name("changes.store")
		route.Get("/{ulid}/changes", writes.IndexChanges).Name("changes.index")
		asking.Post("/{ulid}/changes/{change}/undo", writes.Undo).Name("changes.undo")
	})
	accountsOfOthers(route.Prefix("/connectors").Name("connectors."))
	route.Prefix("/lake").Name("lake.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		asking := route.Middleware(access.ThrottlePolicies{}, access.Role{Minimum: models.Editor})
		editor.Get("/", lakes.Show).Name("show")
		asking.Get("/datasources/{ulid}/table", lakes.Look).Name("datasources.table")
		editor.Get("/datasources/{ulid}/pace", lakes.ShowPace).Name("datasources.pace.show")
		editor.Put("/datasources/{ulid}/pace", lakes.UpdatePace).Name("datasources.pace.update")
		editor.Get("/tables", lakes.Index).Name("tables.index")
		asking.Post("/tables", lakes.Store).Name("tables.store")
		editor.Get("/tables/{ulid}", lakes.ShowTable).Name("tables.show")
		asking.Put("/tables/{ulid}", lakes.Update).Name("tables.update")
		route.Middleware(access.Role{Minimum: models.Admin}).Delete("/tables/{ulid}", lakes.Destroy).Name("tables.destroy")
		asking.Post("/tables/{ulid}/changes", lakes.Settle).Name("tables.changes")
		editor.Get("/tables/{ulid}/runs", lakes.Runs).Name("tables.runs.index")
		editor.Post("/tables/{ulid}/runs", lakes.Start).Name("tables.runs.store")
		asking.Get("/tables/{ulid}/period", lakes.ShowPeriod).Name("tables.period")
		editor.Post("/tables/{ulid}/runs/{run}/back", lakes.GoBack).Name("tables.runs.back")
		editor.Post("/tables/{ulid}/runs/{run}/cancel", lakes.Cancel).Name("tables.runs.cancel")
		editor.Post("/tables/{ulid}/runs/{run}/publish", lakes.Publish).Name("tables.runs.publish")
		editor.Post("/tables/{ulid}/runs/{run}/discard", lakes.Discard).Name("tables.runs.discard")
		editor.Get("/plans", lakes.Plans).Name("plans.index")
		asking.Post("/plans", lakes.Propose).Name("plans.store")
		editor.Get("/plans/{ulid}", lakes.ShowPlan).Name("plans.show")
		editor.Post("/plans/{ulid}/refuse", lakes.Refuse).Name("plans.refuse")
		asking.Middleware(access.Person{}).Post("/plans/{ulid}/approve", lakes.Approve).Name("plans.approve")

		people := route.Middleware(access.ThrottlePolicies{}, access.Person{}, access.Role{Minimum: models.Admin})
		people.Post("/people/search", lakes.Search).Name("people.search")
		people.Get("/erasures", lakes.Erasures).Name("erasures.index")
		people.Post("/erasures", lakes.Erase).Name("erasures.store")
		people.Post("/erasures/{ulid}/again", lakes.EraseAgain).Name("erasures.again")
	})
	route.Middleware(access.Ability{Of: models.TransformsAbility}).Prefix("/transform-schedules").Name("transforms.schedules.").Group(func(route *routing.Router) {
		route.Get("/", transforms.Schedules).Name("index")
		route.Post("/", transforms.StoreSchedule).Name("store")
		route.Put("/{ulid}", transforms.UpdateSchedule).Name("update")
		route.Delete("/{ulid}", transforms.DestroySchedule).Name("destroy")
		route.Post("/{ulid}/runs", transforms.StartSchedule).Name("runs.store")
	})
	route.Middleware(access.Ability{Of: models.TransformsAbility}).Prefix("/transform-plans").Name("transform-plans.").Group(func(route *routing.Router) {
		asking := route.Middleware(access.ThrottleQueries{})
		route.Get("/", transforms.Plans).Name("index")
		asking.Post("/", transforms.Propose).Name("store")
		route.Get("/{ulid}", transforms.ShowPlan).Name("show")
		route.Post("/{ulid}/refuse", transforms.Refuse).Name("refuse")
		asking.Middleware(access.Person{}).Post("/{ulid}/approve", transforms.Approve).Name("approve")
	})
	route.Middleware(access.Ability{Of: models.TransformsAbility}).Prefix("/transforms").Name("transforms.").Group(func(route *routing.Router) {
		asking := route.Middleware(access.ThrottleQueries{})
		route.Get("/", transforms.Index).Name("index")
		route.Get("/limits", transforms.Limits).Name("limits")
		asking.Post("/", transforms.Store).Name("store")
		asking.Middleware(access.Person{}).Post("/try", transforms.Try).Name("try")
		asking.Post("/from-model", transforms.Convert).Name("convert")
		route.Post("/flow", transforms.Flow).Name("flow")
		route.Post("/flow/sql", transforms.Written).Name("flow.sql")
		asking.Post("/flow/preview", transforms.Preview).Name("flow.preview")
		asking.Post("/flow/counts", transforms.Counts).Name("flow.counts")
		route.Get("/{ulid}", transforms.Show).Name("show")
		asking.Put("/{ulid}", transforms.Update).Name("update")
		route.Delete("/{ulid}", transforms.Destroy).Name("destroy")
		route.Get("/{ulid}/runs", transforms.Runs).Name("runs.index")
		route.Post("/{ulid}/runs", transforms.Start).Name("runs.store")
		route.Post("/{ulid}/runs/{run}/cancel", transforms.Cancel).Name("runs.cancel")
		asking.Get("/{ulid}/inspection", transforms.Inspect).Name("inspect")
		route.Get("/{ulid}/versions", transforms.Versions).Name("versions.index")
		asking.Post("/{ulid}/versions/{version}/restore", transforms.Restore).Name("versions.restore")
		route.Middleware(access.Person{}, access.Role{Minimum: models.Admin}).Put("/{ulid}/opening", transforms.Opening).Name("opening")
		asking.Post("/{ulid}/model", transforms.UseInModel).Name("model")
	})
	route.Prefix("/datasets").Name("datasets.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		asking := route.Middleware(access.ThrottleQueries{})
		askingEditor := route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor})
		route.Get("/", datasets.Index).Name("index")
		editor.Post("/", datasets.Store).Name("store")
		askingEditor.Post("/probe", datasets.Probe).Name("probe")
		route.Get("/{ulid}", datasets.Show).Name("show")
		editor.Patch("/{ulid}", datasets.Update).Name("update")
		route.Middleware(access.Role{Minimum: models.Admin}).Delete("/{ulid}", datasets.Destroy).Name("destroy")
		// Whoever only reads asks a model too. They save nothing, and write no SQL.
		asking.Post("/{ulid}/preview", datasets.Preview).Name("preview")
		asking.Get("/{ulid}/field-values", datasets.FieldValues).Name("field-values")
		pastOf(editor, models.DatasetKind)
		editor.Get("/{ulid}/tests", datatests.Index).Name("tests.index")
		editor.Post("/{ulid}/tests", datatests.Store).Name("tests.store")
		editor.Put("/{ulid}/tests/{test}", datatests.Update).Name("tests.update")
		editor.Delete("/{ulid}/tests/{test}", datatests.Destroy).Name("tests.destroy")
		askingEditor.Post("/{ulid}/tests/{test}/runs", datatests.Start).Name("tests.runs.store")

		analyst := route.Middleware(access.Ability{Of: models.DataAbility})
		route.Get("/metrics", metrics.Index).Name("metrics.index")
		route.Get("/{ulid}/metrics/{metric}", metrics.Show).Name("metrics.show")
		editor.Patch("/{ulid}/metrics/{metric}", metrics.Update).Name("metrics.update")
		analyst.Put("/{ulid}/metrics/{metric}/verification", metrics.Verify).Name("metrics.verification.store")
		analyst.Delete("/{ulid}/metrics/{metric}/verification", metrics.Unverify).Name("metrics.verification.destroy")

		route.Get("/{ulid}/materialization", caching.ShowCopy).Name("materialization.show")
		editor.Put("/{ulid}/materialization", caching.UpdateCopy).Name("materialization.update")
		askingEditor.Post("/{ulid}/materialize", caching.MakeCopy).Name("materialize")
		route.Get("/{ulid}/rollups", caching.Rollups).Name("rollups.index")
		editor.Post("/{ulid}/rollups", caching.StoreRollup).Name("rollups.store")
		editor.Put("/{ulid}/rollups/{rollup}", caching.UpdateRollup).Name("rollups.update")
		editor.Delete("/{ulid}/rollups/{rollup}", caching.DestroyRollup).Name("rollups.destroy")
		askingEditor.Post("/{ulid}/rollups/{rollup}/refresh", caching.MakeRollup).Name("rollups.refresh")
	})
	route.Prefix("/cache").Name("cache.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/organization", caching.ShowOrganization).Name("organization.show")
		settings := route.Middleware(access.Ability{Of: models.SettingsAbility})
		settings.Put("/organization", caching.UpdateOrganization).Name("organization.update")
		settings.Post("/organization/clear", caching.ClearOrganization).Name("organization.clear")
		editor.Post("/datasources/{ulid}/clear", caching.ClearDataSource).Name("datasources.clear")
		editor.Post("/dashboards/{ulid}/clear", caching.ClearDashboard).Name("dashboards.clear")
		route.Get("/datasources/{ulid}", caching.ShowDataSource).Name("datasources.show")
		editor.Put("/datasources/{ulid}", caching.UpdateDataSource).Name("datasources.update")
		route.Get("/dashboards/{ulid}", caching.ShowDashboard).Name("dashboards.show")
		editor.Put("/dashboards/{ulid}", caching.UpdateDashboard).Name("dashboards.update")
		route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor}).
			Post("/dashboards/{ulid}/warm", caching.WarmDashboard).Name("dashboards.warm")
	})
	route.Prefix("/browse").Name("browse.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		queries := route.Middleware(access.ThrottleQueries{})
		route.Get("/datasources", browse.Sources).Name("datasources")
		route.Middleware(access.ThrottleSchemas{}).Post("/datasources/{ulid}/sync", browse.Sync).Name("datasources.sync")
		queries.Get("/tables/preview", browse.Preview).Name("tables.preview")
		queries.Get("/tables/profile", browse.Profile).Name("tables.profile")
		route.Get("/tables/dictionary", browse.Dictionary).Name("tables.dictionary")
		route.Middleware(access.ThrottleSearches{}).Get("/tables", browse.Tables).Name("tables")
		editor.Post("/models", datasets.StoreFromTable).Name("models.store")
		editor.Get("/business-kits/fields", dashboards.KitFields).Name("business-kits.fields")
		editor.Post("/business-kits/preview", dashboards.PreviewKit).Name("business-kits.preview")
		builder := route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor})
		builder.Post("/business-kits", dashboards.StoreKit).Name("business-kits.store")
		builder.Post("/business-kits/example", dashboards.StoreKitExample).Name("business-kits.example")
		builder.Post("/xray", dashboards.StoreXray).Name("xray.store")
		route.Get("/xray/{ulid}", dashboards.ShowXray).Name("xray.show")
		editor.Delete("/xray/{ulid}", dashboards.DestroyXray).Name("xray.destroy")
	})
	route.Prefix("/metadata/datasources/{ulid}").Name("metadata.").Group(func(route *routing.Router) {
		// Which source each one takes care of is asked when it is found.
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", metadata.Show).Name("show")
		editor.Get("/tables", metadata.Tables).Name("tables")
		editor.Get("/columns", metadata.Columns).Name("columns")
		editor.Get("/orphans", metadata.Orphans).Name("orphans")
		editor.Put("/", metadata.Update).Name("update")
		editor.Delete("/", metadata.Destroy).Name("destroy")
		editor.Delete("/orphans", metadata.Prune).Name("orphans.prune")
	})
	route.Prefix("/semantic-code").Name("semantic-code.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		editor.Get("/archive", semanticcode.Archive).Name("archive")
		editor.Post("/plan", semanticcode.Plan).Name("plan")
		route.Middleware(access.Role{Minimum: models.Admin}).Post("/import", semanticcode.Import).Name("import")
	})
	// The files have everything, so only who sees everything takes them out or applies them.
	route.Prefix("/content-code").Name("content-code.").Middleware(access.Role{Minimum: models.Admin}).Group(func(route *routing.Router) {
		route.Get("/archive", contentcode.Archive).Name("archive")
		route.Get("/files", contentcode.Files).Name("files")
		route.Post("/plan", contentcode.Plan).Name("plan")
		route.Post("/import", contentcode.Import).Name("import")
		route.Get("/repository", contentcode.ShowRepository).Name("repository.show")
		route.Delete("/repository", contentcode.DestroyRepository).Name("repository.destroy")
		reads := route.Middleware(access.ThrottleConnectionTests{})
		reads.Put("/repository", contentcode.SaveRepository).Name("repository.update")
		reads.Post("/repository/plan", contentcode.PlanRepository).Name("repository.plan")
		reads.Post("/repository/import", contentcode.ImportRepository).Name("repository.import")
		reads.Post("/repository/propose", contentcode.Propose).Name("repository.propose")
	})
	route.Prefix("/onboarding").Name("onboarding.").Group(func(route *routing.Router) {
		route.Get("/", onboarding.Show).Name("show")
		route.Post("/start", onboarding.Start).Name("start")
		route.Post("/intent", onboarding.Intend).Name("intent")
		route.Post("/steps/{step}", onboarding.Finish).Name("step")
		route.Post("/skip", onboarding.Skip).Name("skip")
		route.Post("/reset", onboarding.Reset).Name("reset")
		route.Middleware(access.ThrottleSchemas{}, access.Role{Minimum: models.Editor}).
			Post("/sample-data", onboarding.LoadSample).Name("sample-data")
	})
	route.Prefix("/solution-packages").Name("solution-packages.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		editor.Get("/export", solutions.Export).Name("export")
		editor.Post("/inspect", solutions.Inspect).Name("inspect")
		editor.Post("/plan", solutions.Plan).Name("plan")
		route.Middleware(access.Role{Minimum: models.Admin}).Post("/apply", solutions.Apply).Name("apply")
	})
	route.Prefix("/glossary").Name("glossary.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", glossary.Index).Name("index")
		editor.Post("/", glossary.Store).Name("store")
		editor.Patch("/{ulid}", glossary.Update).Name("update")
		editor.Delete("/{ulid}", glossary.Destroy).Name("destroy")
	})
	route.Prefix("/spaces").Name("spaces.").Middleware(access.Role{Minimum: models.Admin}, access.Person{}).Group(func(route *routing.Router) {
		reads := route.Middleware(access.ThrottleQueries{})
		route.Get("/", spaces.Index).Name("index")
		reads.Post("/", spaces.Store).Name("store")
		route.Delete("/{ulid}", spaces.Destroy).Name("destroy")
		route.Post("/{ulid}/enter", spaces.Enter).Name("enter")
		reads.Post("/{ulid}/plan", spaces.Plan).Name("plan")
		reads.Post("/{ulid}/bring", spaces.Bring).Name("bring")
	})
	route.Prefix("/letterheads").Name("letterheads.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		editor.Get("/", letterheads.Index).Name("index")
		editor.Post("/", letterheads.Store).Name("store")
		editor.Patch("/{ulid}", letterheads.Update).Name("update")
		editor.Delete("/{ulid}", letterheads.Destroy).Name("destroy")
	})
	route.Prefix("/regions").Name("regions.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		editor.Get("/", regions.Index).Name("index")
		editor.Post("/", regions.Store).Name("store")
		editor.Patch("/{ulid}", regions.Update).Name("update")
		editor.Delete("/{ulid}", regions.Destroy).Name("destroy")
	})
	route.Prefix("/goals").Name("goals.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", goals.Index).Name("index")
		editor.Post("/", goals.Store).Name("store")
		editor.Post("/spreadsheet", goals.Read).Name("spreadsheet")
		route.Get("/{goal}", goals.Show).Name("show")
		route.Middleware(access.ThrottleRenders{}).Get("/{goal}/now", goals.Now).Name("now")
		editor.Patch("/{goal}", goals.Update).Name("update")
		editor.Delete("/{goal}", goals.Destroy).Name("destroy")
		editor.Put("/{goal}/values", goals.UpdateValues).Name("values.update")
	})
	route.Prefix("/snippets").Name("snippets.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", snippets.Index).Name("index")
		route.Get("/{ulid}", snippets.Show).Name("show")
		editor.Post("/", snippets.Store).Name("store")
		editor.Post("/{ulid}/write", snippets.Write).Name("write")
		editor.Patch("/{ulid}", snippets.Update).Name("update")
		editor.Delete("/{ulid}", snippets.Destroy).Name("destroy")
	})
}

// boards holds the routes about what people look at.
func boards(route *routing.Router) {
	route.Middleware(access.ThrottleSearches{}).Get("/search", search.Index).Name("search")
	route.Middleware(access.ThrottleQueries{}).Get("/search/records", datasets.Records).Name("search.records")
	route.Prefix("/lineage").Name("lineage.").Group(func(route *routing.Router) {
		route.Get("/graph", lineage.Show).Name("graph")
		route.Get("/impact", lineage.Impact).Name("impact")
		route.Get("/counts", lineage.Counts).Name("counts")
		route.Get("/overview", lineage.Overview).Name("overview")
		route.Get("/datasets/{ulid}/usage", lineage.Usage).Name("datasets.usage")
	})
	route.Prefix("/collections").Name("collections.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", collections.Index).Name("index")
		editor.Post("/", collections.Store).Name("store")
		editor.Post("/mine", collections.StoreMine).Name("mine")
		editor.Get("/unused", collections.Unused).Name("unused")
		editor.Post("/move", collections.MoveMany).Name("move")
		editor.Post("/trash", collections.TrashMany).Name("trash")
		route.Get("/{ulid}", collections.Show).Name("show")
		editor.Patch("/{ulid}", collections.Update).Name("update")
		route.Middleware(access.Role{Minimum: models.Admin}).Delete("/{ulid}", collections.Destroy).Name("destroy")
		editor.Get("/{ulid}/access", grants.ShowCollection).Name("access.show")
		editor.Put("/{ulid}/access", grants.UpdateCollection).Name("access.update")
	})
	route.Middleware(access.ThrottleRenders{}).Post("/downloads", downloads.Store).Name("downloads.store")
	route.Prefix("/exports").Name("exports.").Group(func(route *routing.Router) {
		route.Get("/", exports.Index).Name("index")
		route.Get("/{ulid}", exports.Show).Name("show")
		route.Get("/{ulid}/file", exports.File).Name("file")
		route.Delete("/{ulid}", exports.Destroy).Name("destroy")
		route.Middleware(access.Role{Minimum: models.Editor}).Post("/{ulid}/close", exports.Close).Name("close")
	})
	route.Prefix("/formulas").Name("formulas.").Group(func(route *routing.Router) {
		route.Get("/functions", formulas.Index).Name("functions")
		route.Middleware(access.ThrottleFormulas{}).Post("/check", formulas.Check).Name("check")
		route.Middleware(access.ThrottleAssistant{}, access.Role{Minimum: models.Editor}).Post("/draft", formulas.Draft).Name("draft")
	})
	route.Prefix("/questions").Name("questions.").Group(func(route *routing.Router) {
		route.Get("/source", questions.Source).Name("source")
		route.Get("/joins", questions.Joins).Name("joins")
	})
	route.Prefix("/widgets").Name("widgets.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", widgets.Index).Name("index")
		editor.Post("/", widgets.Store).Name("store")
		editor.Post("/copies", widgets.Duplicate).Name("copies")
		route.Middleware(access.ThrottleQueries{}).Post("/preview", widgets.Preview).Name("preview")
		route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor}).Post("/sql", widgets.Written).Name("sql")
		route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor}).Post("/preview/report", widgets.PreviewReport).Name("preview.report")
		route.Get("/{ulid}", widgets.Show).Name("show")
		editor.Patch("/{ulid}", widgets.Update).Name("update")
		editor.Delete("/{ulid}", widgets.Destroy).Name("destroy")
		pastOf(editor, models.WidgetKind)
		route.Middleware(access.ThrottleRenders{}).Get("/{ulid}/render", widgets.Render).Name("render")
		route.Middleware(access.ThrottleRenders{}).Get("/{ulid}/summary", widgets.Summary).Name("summary")
		route.Middleware(access.ThrottleRenders{}).Get("/{ulid}/figures", widgets.Figures).Name("figures.index")
		route.Middleware(access.ThrottleRenders{}).Get("/{ulid}/question", widgets.Question).Name("question")
		route.Middleware(access.ThrottleQueries{}).Post("/{ulid}/exports", exports.Store).Name("exports.store")
		route.Get("/{widget}/closed-reports", exports.IndexClosed).Name("closed-reports.index")
		route.Get("/{widget}/closed-reports/{report}/file", exports.FileClosed).Name("closed-reports.file")
		editor.Delete("/{widget}/closed-reports/{report}", exports.DestroyClosed).Name("closed-reports.destroy")
		route.Get("/{widget}/documents", exports.IndexDocuments).Name("documents.index")
		editor.Middleware(access.ThrottleQueries{}).Get("/{widget}/documents/fields", exports.DocumentFields).Name("documents.fields")
		editor.Middleware(access.ThrottleQueries{}).Get("/{widget}/documents/starter", exports.StarterDocument).Name("documents.starter")
		editor.Middleware(access.Uploads{}, access.ThrottleQueries{}).Post("/{widget}/documents", exports.StoreDocument).Name("documents.store")
		editor.Middleware(access.Uploads{}, access.ThrottleQueries{}).Patch("/{widget}/documents/{document}", exports.UpdateDocument).Name("documents.update")
		editor.Get("/{widget}/documents/{document}/file", exports.FileDocument).Name("documents.file")
		editor.Delete("/{widget}/documents/{document}", exports.DestroyDocument).Name("documents.destroy")
	})
	route.Middleware(access.Role{Minimum: models.Editor}).Post("/sheets/calculate", dashboards.Calculate).Name("sheets.calculate")
	route.Get("/live", dashboards.Live).Name("live.show")
	route.Prefix("/dashboards").Name("dashboards.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", dashboards.Index).Name("index")
		editor.Post("/", dashboards.Store).Name("store")
		route.Get("/{ulid}", dashboards.Show).Name("show")
		route.Get("/{ulid}/pictures/{picture}", dashboards.Picture).Name("pictures.show")
		route.Middleware(access.ThrottleRenders{}).Get("/{ulid}/filters/{key}/options", dashboards.Options).Name("filters.options")
		route.Middleware(access.ThrottleRenders{}).Get("/{ulid}/figures", dashboards.Figures).Name("figures.index")
		route.Get("/{ulid}/live/{item}", dashboards.LiveCard).Name("live.show")
		route.Middleware(access.ThrottleQueries{}).Post("/{ulid}/exports", exports.StoreBoard).Name("exports.store")
		route.Put("/{ulid}/chosen-filters", dashboards.KeepChosen).Name("chosen-filters.update")
		route.Delete("/{ulid}/chosen-filters", dashboards.ForgetChosen).Name("chosen-filters.destroy")
		route.Get("/{ulid}/comments", comments.Index).Name("comments.index")
		route.Middleware(access.ThrottleSearches{}).Get("/{ulid}/comments/people", comments.People).Name("comments.people")
		route.Middleware(access.ThrottleComments{}).Post("/{ulid}/comments", comments.Store).Name("comments.store")
		route.Middleware(access.ThrottleComments{}).Patch("/{ulid}/comments/{comment}", comments.Update).Name("comments.update")
		route.Delete("/{ulid}/comments/{comment}", comments.Destroy).Name("comments.destroy")
		editor.Patch("/{ulid}", dashboards.Update).Name("update")
		route.Middleware(access.Role{Minimum: models.Admin}).Delete("/{ulid}", dashboards.Destroy).Name("destroy")
		editor.Post("/{ulid}/copies", dashboards.Duplicate).Name("copies")
		editor.Post("/{ulid}/publish", dashboards.Publish).Name("publish")
		route.Get("/{ulid}/versions", dashboards.IndexVersions).Name("versions.index")
		route.Get("/{ulid}/versions/{version}", dashboards.ShowVersion).Name("versions.show")
		editor.Post("/{ulid}/versions/{version}/rollback", dashboards.Rollback).Name("versions.rollback")
		route.Get("/{ulid}/share", dashboards.ShowShare).Name("share.show")
		editor.Put("/{ulid}/share", dashboards.UpdateShare).Name("share.update")
		editor.Get("/{ulid}/public-links", dashboards.IndexLinks).Name("public-link.index")
		route.Get("/{ulid}/public-link", dashboards.ShowLink).Name("public-link.show")
		editor.Post("/{ulid}/public-link", dashboards.StoreLink).Name("public-link.store")
		editor.Delete("/{ulid}/public-link", dashboards.DestroyLink).Name("public-link.destroy")
		editor.Get("/{ulid}/integration", dashboards.ShowIntegration).Name("integration")
		route.Middleware(access.ThrottleEmbeds{}, access.Role{Minimum: models.Editor}).Post("/{ulid}/embed-token", dashboards.StoreToken).Name("embed-token")
		route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor}).Post("/{ulid}/integration-preview", dashboards.StorePreview).Name("integration-preview")
	})
	route.Prefix("/templates").Name("templates.").Middleware(access.Role{Minimum: models.Editor}).Group(func(route *routing.Router) {
		route.Get("/", templates.Index).Name("index")
		route.Get("/{ulid}", templates.Show).Name("show")
		route.Put("/{ulid}", templates.Update).Name("update")
		route.Post("/{ulid}/plan", templates.Plan).Name("plan")
		route.Post("/{ulid}/copies", templates.Apply).Name("copies.store")
	})
	route.Prefix("/embed-tokens").Name("embed-tokens.").Middleware(access.Role{Minimum: models.Editor}).Group(func(route *routing.Router) {
		route.Get("/", dashboards.IndexTokens).Name("index")
		route.Delete("/{jti}", dashboards.DestroyToken).Name("destroy")
	})
	route.Prefix("/timelines").Name("timelines.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		route.Get("/", timelines.Index).Name("index")
		editor.Post("/", timelines.Store).Name("store")
		route.Get("/events", timelines.IndexEvents).Name("events.index")
		editor.Patch("/events/{ulid}", timelines.UpdateEvent).Name("events.update")
		editor.Delete("/events/{ulid}", timelines.DestroyEvent).Name("events.destroy")
		route.Get("/{ulid}", timelines.Show).Name("show")
		editor.Patch("/{ulid}", timelines.Update).Name("update")
		editor.Delete("/{ulid}", timelines.Destroy).Name("destroy")
		route.Middleware(access.ThrottleRenders{}, access.Role{Minimum: models.Editor}).Post("/{ulid}/events", timelines.StoreEvent).Name("events.store")
		// Not public-link, as for a dashboard: it would also match an event with that name.
		editor.Get("/{ulid}/links", timelines.IndexLinks).Name("public-link.index")
		editor.Post("/{ulid}/links/public", timelines.StoreLink).Name("public-link.store")
		editor.Delete("/{ulid}/links/public", timelines.DestroyLink).Name("public-link.destroy")
		editor.Get("/{ulid}/embed/sites", timelines.ShowSites).Name("embed-sites.show")
		editor.Put("/{ulid}/embed/sites", timelines.UpdateSites).Name("embed-sites.update")
		route.Middleware(access.ThrottleEmbeds{}, access.Role{Minimum: models.Editor}).Post("/{ulid}/embed/token", timelines.StoreToken).Name("embed-token")
		route.Middleware(access.ThrottleQueries{}, access.Role{Minimum: models.Editor}).Post("/{ulid}/import", timelines.Import).Name("events.import")
	})
	route.Prefix("/trash").Name("trash.").Group(func(route *routing.Router) {
		route.Get("/", trash.Index).Name("index")
		// Each kind takes the role that deleting it does.
		route.Post("/{type}/{ulid}/restore", trash.Restore).Name("restore")
		route.Middleware(access.Role{Minimum: models.Admin}).Delete("/{type}/{ulid}", trash.Destroy).Name("destroy")
	})
	route.Prefix("/query-runs").Name("query-runs.").Group(func(route *routing.Router) {
		route.Get("/", history.IndexQueries).Name("index")
		route.Middleware(access.Ability{Of: models.MonitoringAbility}).Get("/stats", history.ShowPerformance).Name("stats")
		route.Get("/{queryRun}", history.ShowQuery).Name("show")
	})
	route.Middleware(access.Ability{Of: models.MonitoringAbility}).Get("/usage/summary", history.ShowUsage).Name("usage.summary")
	route.Middleware(access.Ability{Of: models.MonitoringAbility}, access.ThrottleQueries{}).Get("/usage/file", history.UsageFile).Name("usage.file")

	route.Prefix("/governance").Name("governance.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		analyst := route.Middleware(access.Ability{Of: models.DataAbility})
		route.Get("/home", governance.Home).Name("home")
		route.Get("/recents", governance.IndexRecents).Name("recents.index")
		route.Get("/favorites", governance.IndexFavorites).Name("favorites.index")
		route.Put("/favorites/{type}/{ulid}", governance.Star).Name("favorites.store")
		route.Delete("/favorites/{type}/{ulid}", governance.Unstar).Name("favorites.destroy")
		route.Get("/pins", governance.IndexPins).Name("pins.index")
		editor.Post("/pins/order", governance.Order).Name("pins.reorder")
		editor.Put("/pins/{type}/{ulid}", governance.Pin).Name("pins.store")
		editor.Delete("/pins/{type}/{ulid}", governance.Unpin).Name("pins.destroy")
		route.Get("/verifications/{type}/{ulid}", governance.ShowVerification).Name("verifications.show")
		analyst.Put("/verifications/{type}/{ulid}", governance.Verify).Name("verifications.store")
		analyst.Delete("/verifications/{type}/{ulid}", governance.Unverify).Name("verifications.destroy")
	})
}

// notices holds who is told of what.
func notices(route *routing.Router) {
	route.Prefix("/notification-channels").Name("notification-channels.").Group(func(route *routing.Router) {
		keeper := route.Middleware(access.Ability{Of: models.DeliveriesAbility})
		route.Get("/", notifications.IndexChannels).Name("index")
		keeper.Post("/", notifications.StoreChannel).Name("store")
		keeper.Patch("/{channel}", notifications.UpdateChannel).Name("update")
		keeper.Delete("/{channel}", notifications.DestroyChannel).Name("destroy")
		route.Middleware(access.ThrottleConnectionTests{}, access.Ability{Of: models.DeliveriesAbility}).
			Post("/{channel}/test", notifications.TestChannel).Name("test")
		keeper.Get("/{channel}/whatsapp", notifications.ShowWhatsApp).Name("whatsapp")
		keeper.Middleware(access.ThrottleConnectionTests{}).
			Post("/whatsapp/templates", notifications.WhatsAppTemplates).Name("whatsapp.templates")
	})
	route.Middleware(access.Role{Minimum: models.Editor}).Get("/recipient-groups", notifications.IndexGroups).Name("recipient-groups.index")
	// Its messages say what everybody does, so only administrators have them. A key may be one:
	// the connectors of other products make a webhook by themselves.
	route.Prefix("/webhooks").Name("webhooks.").Middleware(access.Role{Minimum: models.Admin}).Group(func(route *routing.Router) {
		route.Get("/", webhooks.Index).Name("index")
		route.Post("/", webhooks.Store).Name("store")
		route.Get("/{ulid}", webhooks.Show).Name("show")
		route.Patch("/{ulid}", webhooks.Update).Name("update")
		route.Delete("/{ulid}", webhooks.Destroy).Name("destroy")
		route.Post("/{ulid}/secret", webhooks.Renew).Name("secret")
		route.Middleware(access.ThrottleConnectionTests{}).Post("/{ulid}/test", webhooks.Test).Name("test")
		route.Get("/{ulid}/deliveries", webhooks.IndexDeliveries).Name("deliveries.index")
		route.Middleware(access.ThrottleConnectionTests{}).Post("/{ulid}/deliveries/{delivery}/resend", webhooks.Resend).Name("deliveries.resend")
	})
	route.Prefix("/widgets/{widget}/alerts").Name("widgets.alerts.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Person{}, access.Role{Minimum: models.Editor})
		route.Get("/", notifications.IndexAlerts).Name("index")
		// What is sent goes on being drawn for who saved it, so that has to be somebody.
		editor.Post("/", notifications.StoreAlert).Name("store")
		route.Middleware(access.ThrottleRenders{}, access.Role{Minimum: models.Editor}).
			Post("/preview", notifications.PreviewAlert).Name("preview")
		editor.Patch("/{alert}", notifications.UpdateAlert).Name("update")
		editor.Delete("/{alert}", notifications.DestroyAlert).Name("destroy")
	})
	// A key may not send all the rows of a card somewhere else, and only who edits it sees where they go.
	route.Prefix("/widgets/{widget}/outlets").Name("widgets.outlets.").Middleware(access.Role{Minimum: models.Editor}).Group(func(route *routing.Router) {
		person := route.Middleware(access.Person{})
		route.Get("/", notifications.IndexOutlets).Name("index")
		person.Post("/", notifications.StoreOutlet).Name("store")
		person.Patch("/{outlet}", notifications.UpdateOutlet).Name("update")
		person.Delete("/{outlet}", notifications.DestroyOutlet).Name("destroy")
		person.Middleware(access.ThrottleQueries{}).Post("/{outlet}/send", notifications.SendOutlet).Name("send")
	})
	// What somebody asks for themselves, who may only read.
	route.Prefix("/dashboards/{dashboard}/notices").Name("dashboards.notices.").Middleware(access.Person{}).Group(func(route *routing.Router) {
		route.Get("/", notifications.IndexNotices).Name("index")
		route.Middleware(access.ThrottleRenders{}).Get("/cards/{widget}", notifications.ShowMetrics).Name("metrics")
		route.Put("/subscription", notifications.Follow).Name("subscription.update")
		route.Delete("/subscription", notifications.Unfollow).Name("subscription.destroy")
		route.Middleware(access.ThrottleRenders{}).Post("/alerts", notifications.StoreNotice).Name("alerts.store")
		route.Middleware(access.ThrottleRenders{}).Patch("/alerts/{alert}", notifications.UpdateNotice).Name("alerts.update")
		route.Delete("/alerts/{alert}", notifications.DestroyNotice).Name("alerts.destroy")
	})
	route.Prefix("/dashboards/{dashboard}/subscriptions").Name("dashboards.subscriptions.").Group(func(route *routing.Router) {
		editor := route.Middleware(access.Person{}, access.Role{Minimum: models.Editor})
		route.Get("/", notifications.IndexSubscriptions).Name("index")
		editor.Post("/", notifications.StoreSubscription).Name("store")
		editor.Patch("/{subscription}", notifications.UpdateSubscription).Name("update")
		editor.Delete("/{subscription}", notifications.DestroySubscription).Name("destroy")
		route.Middleware(access.ThrottleRenders{}, access.Role{Minimum: models.Editor}).
			Post("/summary", notifications.PreviewSummary).Name("summary")
		editor.Middleware(access.ThrottleQueries{}).Post("/{subscription}/send", notifications.SendSubscription).Name("send")
	})
}

// tokensOfAgents holds the screen that connects a program through MCP.
func tokensOfAgents(route *routing.Router) {
	route.Prefix("/mcp").Name("mcp.").Group(func(route *routing.Router) {
		admin := route.Middleware(access.Person{}, access.Role{Minimum: models.Admin})
		route.Get("/config", agents.ShowConfig).Name("config")
		admin.Put("/config", agents.UpdateConfig).Name("config.update")
		route.Middleware(access.Person{}).Get("/authorization", oauth.ShowRequest).Name("authorization.show")
		route.Middleware(access.Person{}).Post("/authorization", oauth.Answer).Name("authorization.store")
		route.Get("/tool-catalog", agents.IndexTools).Name("tool-catalog")
		route.Get("/tokens", agents.IndexTokens).Name("tokens.index")
		admin.Post("/tokens", agents.StoreToken).Name("tokens.store")
		admin.Patch("/tokens/{id}", agents.UpdateToken).Name("tokens.update")
		route.Middleware(access.Person{}).Delete("/tokens/{id}", agents.DestroyToken).Name("tokens.destroy")
		route.Get("/tokens/{id}/logs", agents.IndexCalls).Name("tokens.logs")
	})
}

// identity holds the settings of who may enter at all, which only administrators see.
func identity(admin *routing.Router) {
	admin.Prefix("/sso").Name("sso.").Group(func(route *routing.Router) {
		route.Get("/connection", sso.ShowConnection).Name("connection.show")
		route.Put("/connection", sso.UpdateConnection).Name("connection.update")
		route.Post("/connection/metadata", sso.ReadMetadata).Name("connection.metadata")
		route.Post("/connection/keypair", sso.RenewKeys).Name("connection.keypair")
		route.Post("/connection/test", sso.TestConnection).Name("connection.test")

		route.Get("/host-logins", sso.IndexHosts).Name("host-logins.index")
		route.Post("/host-logins", sso.StoreHost).Name("host-logins.store")
		route.Put("/host-logins/{ulid}", sso.UpdateHost).Name("host-logins.update")
		route.Delete("/host-logins/{ulid}", sso.DestroyHost).Name("host-logins.destroy")

		route.Get("/scim/tokens", sso.IndexTokens).Name("scim.tokens.index")
		route.Post("/scim/tokens", sso.StoreToken).Name("scim.tokens.store")
		route.Delete("/scim/tokens/{id}", sso.DestroyToken).Name("scim.tokens.destroy")
		route.Get("/members", sso.IndexMembers).Name("members")
	})
}

// signOn has what a browser opens to sign in at an identity provider.
func signOn(route *routing.Router) {
	route.Get("/auth/oidc/redirect", signon.Redirect).Name("auth.oidc.redirect")
	route.Get("/auth/oidc/callback", signon.Callback).Name("auth.oidc.callback")
	// The only routes with a session of the browser, which lasts until it comes back.
	browser := route.Middleware(middleware.EncryptCookies{}, middleware.StartSession{})
	browser.Get("/auth/social/{provider}/redirect", signon.RedirectSocial).Name("auth.social.redirect")
	browser.Get("/auth/social/{provider}/callback", signon.CallbackSocial).Name("auth.social.callback")
	route.Post("/auth/host", signon.EnterStudio).Name("auth.host")
	route.Get("/auth/saml/{connection}/login", signon.Login).Name("auth.saml.login")
	route.Post("/auth/saml/{connection}/acs", signon.Consume).Name("auth.saml.acs")
	route.Get("/auth/saml/{connection}/logout", signon.Leave).Name("auth.saml.logout")
	route.Post("/auth/saml/{connection}/logout", signon.Leave).Name("auth.saml.logout.form")
}

// public holds the routes that work without an account, all of them open to guessing.
func public(route *routing.Router) {
	route.Post("/auth/register", accounts.Register).Name("auth.register")
	route.Post("/auth/login", accounts.Login).Name("auth.login")
	route.Post("/auth/login/code", accounts.LoginCode).Name("auth.login.code")
	route.Post("/auth/password/forgot", accounts.ForgotPassword).Name("auth.password.forgot")
	route.Post("/auth/password/reset", accounts.ResetPassword).Name("auth.password.reset")
	route.Get("/invitations/{token}", invitations.Show).Name("invitations.show")
	route.Post("/invitations/{token}/accept", invitations.Accept).Name("invitations.accept")
}

// own holds what a person decides about their account, whatever the organization.
func own(route *routing.Router) {
	route.Get("/account", accounts.ShowAccount).Name("account")
	route.Put("/password", accounts.UpdatePassword).Name("password")
	route.Put("/emails", accounts.UpdateEmails).Name("emails")
	route.Put("/language", accounts.UpdateLanguage).Name("language")
	route.Post("/second-factor", accounts.BeginFactor).Name("second-factor.begin")
	route.Post("/second-factor/confirm", accounts.ConfirmFactor).Name("second-factor.confirm")
	route.Post("/second-factor/recovery-codes", accounts.RenewRecoveryCodes).Name("second-factor.recovery-codes")
	route.Post("/second-factor/remove", accounts.RemoveFactor).Name("second-factor.remove")
	route.Get("/passkeys", accounts.IndexPasskeys).Name("passkeys.index")
	route.Post("/passkeys/question", accounts.BeginPasskey).Name("passkeys.begin")
	route.Post("/passkeys", accounts.StorePasskey).Name("passkeys.store")
	route.Delete("/passkeys/{id}", accounts.RemovePasskey).Name("passkeys.destroy")
	route.Get("/providers", signon.IndexProviders).Name("providers.index")
	route.Post("/providers/{provider}", signon.AllowProvider).Name("providers.allow")
	route.Delete("/providers/{provider}", signon.RefuseProvider).Name("providers.refuse")
	route.Get("/devices", accounts.IndexDevices).Name("devices.index")
	route.Post("/devices", accounts.StoreDevice).Name("devices.store")
	route.Put("/devices/{id}", accounts.RenewDevice).Name("devices.renew")
	route.Middleware(access.ThrottleConnectionTests{}).Post("/devices/{id}/test", accounts.TestDevice).Name("devices.test")
	route.Delete("/devices/{id}", accounts.DestroyDevice).Name("devices.destroy")
	route.Get("/sessions", accounts.IndexSessions).Name("sessions.index")
	route.Delete("/sessions", accounts.DestroyOtherSessions).Name("sessions.others")
	route.Delete("/sessions/{id}", accounts.DestroySession).Name("sessions.destroy")
	route.Get("/sign-ins", accounts.IndexSignIns).Name("sign-ins")
}

// inside holds the routes that work in one organization.
func inside(route *routing.Router) {
	route.Prefix("/organizations").Name("organizations.").Group(func(route *routing.Router) {
		route.Get("/current", organizations.Show).Name("current")
		route.Middleware(access.Person{}).Post("/switch", organizations.Switch).Name("switch")
		route.Get("/timezones", organizations.Timezones).Name("timezones")
		route.Get("/members", members.Index).Name("members.index")

		admin := route.Middleware(access.Role{Minimum: models.Admin})
		settings := route.Middleware(access.Ability{Of: models.SettingsAbility})
		settings.Patch("/current", organizations.Update).Name("update")
		admin.Get("/current/data-access-inventory", rowpolicies.Inventory).Name("data-access-inventory")
		route.Get("/current/operational-diagnostics", monitoring.Show).Name("operational-diagnostics")

		people := route.Middleware(access.Person{}, access.Role{Minimum: models.Admin})
		people.Post("/members", members.Store).Name("members.store")
		people.Patch("/members/{userUlid}", members.Update).Name("members.update")
		people.Delete("/members/{userUlid}", members.Destroy).Name("members.destroy")
		people.Get("/members/{userUlid}/sessions", members.IndexSessions).Name("members.sessions.index")
		people.Delete("/members/{userUlid}/sessions", members.DestroySessions).Name("members.sessions.all")
		people.Delete("/members/{userUlid}/sessions/{id}", members.DestroySession).Name("members.sessions.destroy")
		people.Get("/members/{userUlid}/second-factor", members.ShowFactor).Name("members.second-factor.show")
		people.Delete("/members/{userUlid}/second-factor", members.ResetFactor).Name("members.second-factor.reset")
		people.Get("/members/{userUlid}/attributes", members.ShowAttributes).Name("members.attributes.show")
		people.Put("/members/{userUlid}/attributes", members.UpdateAttributes).Name("members.attributes.update")
		people.Get("/current/attributes", members.IndexAttributes).Name("attributes")
		people.Delete("/current/row-security", rowpolicies.Unprotect).Name("row-security.destroy")
		people.Get("/current/sign-in-rules", organizations.ShowSignInRules).Name("sign-in-rules.show")
		admin.Get("/current/audit", audit.Index).Name("audit.index")
		admin.Middleware(access.ThrottleQueries{}).Get("/current/audit/file", audit.File).Name("audit.file")
		people.Put("/current/sign-in-rules", organizations.UpdateSignInRules).Name("sign-in-rules.update")
		editor := route.Middleware(access.Role{Minimum: models.Editor})
		editor.Middleware(access.ThrottleQueries{}).Post("/current/pictures", appearance.StorePicture).Name("pictures.store")
		settings.Get("/current/brand", appearance.ShowBrand).Name("brand.show")
		settings.Put("/current/brand", appearance.UpdateBrand).Name("brand.update")
		settings.Middleware(access.ThrottleQueries{}).Post("/current/brand/files", appearance.StoreBrandFile).Name("brand.files.store")
		people.Put("/current/own-code", owncode.Update).Name("own-code.update")
		people.Get("/current/python", transforms.ShowPython).Name("python.show")
		people.Put("/current/python", transforms.UpdatePython).Name("python.update")
		authors := editor.Middleware(access.Person{})
		authors.Get("/current/own-code", owncode.Show).Name("own-code.show")
		authors.Post("/current/own-code/asked", owncode.Ask).Name("own-code.ask")
		authors.Post("/current/own-code/allowed", owncode.Allow).Name("own-code.allow")
		editor.Get("/current/themes", appearance.IndexThemes).Name("themes.index")
		settings.Post("/current/themes", appearance.StoreTheme).Name("themes.store")
		settings.Post("/current/themes/check", appearance.CheckTheme).Name("themes.check")
		settings.Put("/current/themes/{theme}", appearance.UpdateTheme).Name("themes.update")
		settings.Delete("/current/themes/{theme}", appearance.DestroyTheme).Name("themes.destroy")
		// They have the words of every dashboard, and values of the data.
		admin.Get("/current/translations", dictionary.Index).Name("translations.index")
		admin.Get("/current/translations/{locale}", dictionary.Show).Name("translations.show")
		admin.Put("/current/translations/{locale}", dictionary.Update).Name("translations.update")
		people.Get("/current/sign-ins", members.IndexSignIns).Name("sign-ins")
		people.Get("/current/mail", notifications.ShowMail).Name("mail.show")
		people.Put("/current/mail", notifications.UpdateMail).Name("mail.update")
		people.Middleware(access.ThrottleQueries{}).Post("/current/mail/test", notifications.TestMail).Name("mail.test")
		people.Put("/members/{userUlid}/operational-monitoring", monitoring.Allow).Name("members.operational-monitoring")

		people.Get("/current/invitations", invitations.Index).Name("invitations.index")
		people.Delete("/current/invitations/{ulid}", invitations.Destroy).Name("invitations.destroy")

		people.Get("/current/api-keys", apikeys.Index).Name("api-keys.index")
		people.Post("/current/api-keys", apikeys.Store).Name("api-keys.store")
		people.Get("/current/api-keys/{id}/opened", apikeys.Opened).Name("api-keys.opened")
		people.Get("/current/api-keys/{id}/usage", apikeys.Usage).Name("api-keys.usage")
		people.Post("/current/api-keys/{id}/secret", apikeys.Renew).Name("api-keys.renew")
		people.Delete("/current/api-keys/{id}", apikeys.Destroy).Name("api-keys.destroy")

		// Who takes care of a group sees the ones that are theirs.
		managers := route.Middleware(access.Person{}, access.Role{Minimum: models.Editor})
		managers.Get("/current/groups", groups.Index).Name("groups.index")
		managers.Put("/current/groups/{ulid}/members", groups.UpdateMembers).Name("groups.members.update")
		people.Post("/current/groups", groups.Store).Name("groups.store")
		people.Put("/current/groups/{ulid}", groups.Update).Name("groups.update")
		people.Delete("/current/groups/{ulid}", groups.Destroy).Name("groups.destroy")
	})
}

// advertising holds the routes that change the ads of an account. Anybody who edits may propose a change,
// also through a key. Only a person confirms one, and package adchanges says so too. The addresses do not have
// the word ads: what blocks advertisements in a browser would take them for one.
func advertising(route *routing.Router) {
	editor := route.Middleware(access.Role{Minimum: models.Editor})
	asking := route.Middleware(access.ThrottleAds{}, access.Role{Minimum: models.Editor})
	person := route.Middleware(access.ThrottleAds{}, access.Person{}, access.Role{Minimum: models.Editor})
	admin := route.Middleware(access.Person{}, access.Role{Minimum: models.Admin})

	editor.Get("/accounts", ads.IndexAccounts).Name("accounts.index")
	asking.Get("/accounts/{account}/campaigns", ads.IndexCampaigns).Name("accounts.campaigns")
	asking.Get("/accounts/{account}/creatives", ads.IndexCreatives).Name("accounts.creatives")
	admin.Middleware(access.ThrottleAds{}).Get("/logins/{login}/accounts", ads.Available).Name("logins.accounts")
	admin.Middleware(access.ThrottleAds{}).Post("/accounts", ads.StoreAccount).Name("accounts.store")
	admin.Patch("/accounts/{account}", ads.UpdateAccount).Name("accounts.update")
	admin.Delete("/accounts/{account}", ads.DestroyAccount).Name("accounts.destroy")

	editor.Get("/changes", ads.Index).Name("changes.index")
	asking.Post("/changes", ads.Store).Name("changes.store")
	asking.Post("/boosts", ads.StoreBoost).Name("boosts.store")
	editor.Get("/changes/{change}", ads.Show).Name("changes.show")
	asking.Post("/changes/{change}/refresh", ads.Refresh).Name("changes.refresh")
	editor.Delete("/changes/{change}", ads.Destroy).Name("changes.destroy")
	person.Post("/changes/{change}/confirm", ads.Confirm).Name("changes.confirm")
	person.Post("/changes/{change}/look", ads.Look).Name("changes.look")
	person.Post("/changes/{change}/resolve", ads.Resolve).Name("changes.resolve")
}
