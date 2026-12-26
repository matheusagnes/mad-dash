package access

import (
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/web"

	"app/api"
	"app/models"
)

// resources are the parts of the API that a key may be limited to, by the names of their
// routes. The longest name that begins the one of a route is the one that counts, and a route
// without any is closed to every key with limits.
var resources = map[string]string{
	"dashboards":                            models.DashboardsResource,
	"timelines":                             models.DashboardsResource,
	"sheets":                                models.DashboardsResource,
	"live":                                  models.DashboardsResource,
	"widgets":                               models.WidgetsResource,
	"regions":                               models.WidgetsResource, // the maps that they show
	"datasets":                              models.ModelsResource,
	"semantic-code":                         models.ModelsResource,
	"glossary":                              models.ModelsResource,
	"snippets":                              models.ModelsResource,
	"goals":                                 models.ModelsResource,
	"questions":                             models.ModelsResource,
	"formulas":                              models.ModelsResource,
	"lineage":                               models.ModelsResource,
	"datasources":                           models.SourcesResource,
	"uploads":                               models.SourcesResource,
	"connectors":                            models.SourcesResource,
	"connectors.accounts.dashboard":         models.DashboardsResource,
	"browse":                                models.SourcesResource,
	"metadata":                              models.SourcesResource,
	"collections":                           models.ContentResource,
	"search":                                models.ContentResource,
	"governance":                            models.ContentResource,
	"trash":                                 models.ContentResource,
	"solution-packages":                     models.ContentResource,
	"templates":                             models.ContentResource,
	"spaces":                                models.CodeResource,
	"content-code":                          models.CodeResource,
	"dashboards.share":                      models.SharingResource,
	"dashboards.public-link":                models.SharingResource,
	"timelines.public-link":                 models.SharingResource,
	"timelines.embed-sites":                 models.SharingResource,
	"timelines.embed-token":                 models.SharingResource,
	"dashboards.integration":                models.SharingResource,
	"dashboards.integration-preview":        models.SharingResource,
	"dashboards.embed-token":                models.SharingResource,
	"embed-tokens":                          models.SharingResource,
	"exports":                               models.FilesResource,
	"downloads":                             models.FilesResource,
	"letterheads":                           models.FilesResource,
	"widgets.exports":                       models.FilesResource,
	"widgets.closed-reports":                models.FilesResource,
	"widgets.documents":                     models.FilesResource,
	"dashboards.exports":                    models.FilesResource,
	"notification-channels":                 models.DeliveriesResource,
	"recipient-groups":                      models.DeliveriesResource,
	"widgets.alerts":                        models.DeliveriesResource,
	"widgets.outlets":                       models.DeliveriesResource,
	"dashboards.subscriptions":              models.DeliveriesResource,
	"webhooks":                              models.WebhooksResource,
	"organizations":                         models.OrganizationResource,
	"customers":                             models.OrganizationResource,
	"referrals":                             models.OrganizationResource,
	"onboarding":                            models.OrganizationResource,
	"mcp":                                   models.OrganizationResource,
	"ai":                                    models.AssistantResource,
	"ai.settings":                           models.OrganizationResource,
	"ai.usage":                              models.OrganizationResource,
	"ai.reviews":                            models.OrganizationResource,
	"ai.org-keys":                           models.OrganizationResource,
	"ai.slack":                              models.OrganizationResource,
	"lake":                                  models.OrganizationResource, // it copies whole tables
	"transform-plans":                       models.OrganizationResource,
	"transform-schedules":                   models.OrganizationResource,
	"transforms":                            models.OrganizationResource,
	"cache":                                 models.OperationResource,
	"query-runs":                            models.OperationResource,
	"usage":                                 models.OperationResource,
	"operations":                            models.OperationResource,
	"organizations.audit":                   models.OperationResource,
	"posts":                                 models.PostsResource,
	"campaigns":                             models.CampaignsResource,
	"organizations.operational-diagnostics": models.OperationResource,
}

// asks are the routes that change nothing although their method says so: what they need does
// not fit in an address. A key that only reads may call them, if its role may.
var asks = []string{
	"widgets.preview", "widgets.alerts.preview", "dashboards.subscriptions.summary", "datasets.preview", "datasets.probe", "datasources.query", "datasources.replacement.plan",
	"downloads.store", "widgets.exports.store", "dashboards.exports.store",
	"browse.business-kits.preview", "semantic-code.plan", "goals.spreadsheet", "formulas.check", "sheets.calculate", "content-code.plan", "content-code.repository.plan", "templates.plan", "widgets.sql", "snippets.write", "solution-packages.inspect", "solution-packages.plan", "posts.caption", "campaigns.changes.refresh",
	"transforms.flow", "transforms.flow.sql", "transforms.flow.preview", "transforms.flow.counts",
}

// ScopeOf is what a key needs to have for a route, by the name and the method of it, or "" when
// no key with limits may call it.
func ScopeOf(route, method string) string {
	name := strings.TrimPrefix(route, "v1.")
	for part := name; ; {
		if resource, known := resources[part]; known {
			if onlyReads(name, method) {
				return resource + models.ReadsScope
			}

			return resource + models.WritesScope
		}
		dot := strings.LastIndex(part, ".")
		if dot < 0 {
			return ""
		}
		part = part[:dot]
	}
}

func onlyReads(name, method string) bool {
	return method == http.MethodGet || method == http.MethodHead || slices.Contains(asks, name)
}

// inScope refuses what the key of a request was not given for. The question of who it is has
// no resource, and any key may ask it.
func inScope(r *web.Request, user *models.User) error {
	if user.Scopes == nil {
		return nil
	}
	needed := ScopeOf(r.Route().Name, r.Method)
	if needed != "" && user.MayUse(needed) {
		return nil
	}

	return outOfScope(needed)
}

func outOfScope(needed string) error {
	details := map[string]string{"reason": "scope"}
	if needed != "" {
		details["scope"] = needed
	}

	return api.Fail(http.StatusForbidden, api.AuthForbidden, "This API key was not given for that.", details)
}

// MustRead refuses a key that was not given for the numbers of the cards, in a route of another
// part that shows one.
func MustRead(r *web.Request) error {
	if needed := models.WidgetsResource + models.ReadsScope; !r.User[models.User]().MayUse(needed) {
		return outOfScope(needed)
	}

	return nil
}

var changes = map[models.Kind]string{
	models.DashboardKind: models.DashboardsResource + models.WritesScope, models.WidgetKind: models.WidgetsResource + models.WritesScope,
	models.DatasetKind: models.ModelsResource + models.WritesScope, models.CollectionKind: models.ContentResource + models.WritesScope,
}

// MustChange refuses a key that was not given for a kind of content, in the routes that change
// several of them together.
func MustChange(r *web.Request, kind models.Kind) error {
	if needed := changes[kind]; !r.User[models.User]().MayUse(needed) {
		return outOfScope(needed)
	}

	return nil
}
