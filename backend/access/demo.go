package access

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/models"
	"app/services"
	"app/tenant"
)

// Demo keeps the visitors of a demonstration inside what it offers. It goes on every
// route but the probes, after the user is known: one it does not name is closed to a
// visitor.
type Demo struct{}

const resetDemo = "v1.demo.reset"

// Open to a visitor. A new route does not enter by itself.
var demoRoutes = []string{
	"v1.auth.me", "v1.auth.logout", resetDemo,
	"v1.organizations.current", "v1.organizations.timezones", "v1.organizations.themes.index",
	"v1.onboarding.show", "v1.onboarding.start", "v1.onboarding.skip", "v1.onboarding.step",
	"v1.widgets.index", "v1.widgets.store", "v1.widgets.show", "v1.widgets.update", "v1.widgets.destroy",
	"v1.widgets.preview", "v1.widgets.copies", "v1.widgets.render", "v1.widgets.summary", "v1.widgets.question", "v1.widgets.figures.index", "v1.regions.index", "v1.questions.source", "v1.questions.joins",
	"v1.formulas.functions", "v1.formulas.check",
	"v1.datasets.index", "v1.datasets.store", "v1.datasets.show", "v1.datasets.update",
	"v1.datasets.preview", "v1.datasets.probe", "v1.datasets.field-values", "v1.datasets.metrics.index", "v1.datasets.metrics.show",
	"v1.datasets.versions.index", "v1.datasets.versions.show", "v1.datasets.versions.restore",
	"v1.widgets.versions.index", "v1.widgets.versions.show", "v1.widgets.versions.restore",
	"v1.datasets.materialization.show", "v1.datasets.rollups.index",
	"v1.dashboards.index", "v1.dashboards.store", "v1.dashboards.show", "v1.dashboards.pictures.show", "v1.dashboards.update", "v1.dashboards.publish", "v1.dashboards.copies",
	"v1.dashboards.filters.options", "v1.dashboards.figures.index", "v1.dashboards.chosen-filters.update", "v1.dashboards.chosen-filters.destroy",
	"v1.dashboards.comments.index", "v1.dashboards.comments.store", "v1.dashboards.comments.update", "v1.dashboards.comments.destroy", "v1.dashboards.comments.people",
	"v1.dashboards.versions.index", "v1.dashboards.versions.show", "v1.dashboards.versions.rollback",
	"v1.datasources.index", "v1.datasources.show", "v1.datasources.schema", "v1.datasources.query",
	"v1.collections.index", "v1.collections.show", "v1.collections.store", "v1.collections.update",
	"v1.collections.mine", "v1.collections.move", "v1.collections.unused",
	"v1.search", "v1.search.records", "v1.governance.home", "v1.governance.favorites.index", "v1.governance.favorites.store", "v1.governance.favorites.destroy",
	"v1.governance.recents.index", "v1.governance.pins.index", "v1.governance.verifications.show",
	"v1.snippets.index", "v1.snippets.show", "v1.glossary.index", "v1.goals.index",
	"v1.timelines.index", "v1.timelines.events.index", "v1.timelines.show",
	"v1.lineage.graph", "v1.lineage.impact", "v1.lineage.counts", "v1.lineage.overview", "v1.lineage.datasets.usage",
	"v1.cache.organization.show", "v1.cache.datasources.show", "v1.cache.dashboards.show",
	"v1.metadata.show", "v1.metadata.tables", "v1.metadata.columns",
	"v1.browse.datasources", "v1.browse.tables", "v1.browse.tables.preview", "v1.browse.tables.profile", "v1.browse.tables.dictionary",
	"v1.browse.models.store", "v1.browse.xray.store", "v1.browse.xray.show", "v1.browse.xray.destroy",
	"v1.browse.business-kits.fields", "v1.browse.business-kits.preview", "v1.browse.business-kits.store", "v1.browse.business-kits.example",
}

// What a visitor may leave behind.
const maxDemoBody = 256 << 10

var maxDemoRows = []struct {
	table string
	rows  int
}{{"widgets", 30}, {"datasets", 15}, {"dashboards", 10}, {"collections", 10}, {"dashboard_versions", 30}, {"content_versions", 200}}

type demoKey struct{}

// DemoSession is the demonstration the request belongs to, or nil.
func DemoSession(ctx context.Context) *models.DemoSession {
	session, _ := ctx.Value(demoKey{}).(*models.DemoSession)

	return session
}

func (Demo) Handle(r *web.Request, next web.Next) *web.Response {
	enabled := services.From(r).Settings.Demo
	user := r.User[models.User]()
	if !enabled && (user == nil || user.DemoExpiresAt == nil) {
		return next(r)
	}

	over := func(moment time.Time) bool { return moment.Before(date.Now(r)) }
	expired := web.Fail(demoExpired())
	if !enabled || user == nil || user.DemoExpiresAt == nil || over(*user.DemoExpiresAt) {
		return expired
	}
	session, err := demoSessions().WhereEq("user_id", user.ID).First(r)
	if err != nil && !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if err != nil || over(session.ExpiresAt) || user.CurrentOrganizationID == nil || session.OrganizationID != *user.CurrentOrganizationID {
		return expired
	}
	if !slices.Contains(demoRoutes, r.Route().Name) {
		return refuseDemo(http.StatusForbidden, api.AuthForbidden,
			"This action is available in your own installation. The demo uses sample data only.", "demo_action_unavailable")
	}

	r = r.WithContext(context.WithValue(r.Context(), demoKey{}, &session))
	if r.Method == http.MethodGet || r.Method == http.MethodHead ||
		r.Route().Name == "v1.auth.logout" || r.Route().Name == resetDemo {
		return next(r)
	}
	content, err := io.ReadAll(io.LimitReader(r.Body, maxDemoBody+1))
	if err != nil {
		return web.Fail(err)
	}
	if len(content) > maxDemoBody {
		return refuseDemo(http.StatusRequestEntityTooLarge, api.RequestMalformed, "This example is too large for the demonstration.", "demo_limit")
	}
	r.Body = io.NopCloser(bytes.NewReader(content))

	return withinDemo(r, &session, next)
}

// withinDemo undoes what would go over the limits. Two requests of the same visitor wait
// for each other, so that they cannot go over together.
func withinDemo(r *web.Request, session *models.DemoSession, next web.Next) *web.Response {
	var response *web.Response
	err := db.Transaction(r, func(ctx context.Context) error {
		now, err := demoSessions().WhereEq("id", session.ID).LockForUpdate().First(ctx)
		if err != nil {
			return err
		}
		if now.ExpiresAt.Before(date.Now(ctx)) { // it was started again meanwhile
			return demoExpired()
		}
		response = next(r.WithContext(ctx))
		for _, most := range maxDemoRows {
			query := db.Table(most.table)
			if most.table == "dashboard_versions" {
				query = query.WhereIn("dashboard_id", db.Table("dashboards").WhereEq("organization_id", session.OrganizationID).Select("id"))
			} else {
				query = query.WhereEq("organization_id", session.OrganizationID)
			}
			count, err := query.Count(ctx)
			if err != nil {
				return err
			}
			if count > most.rows {
				return demoError(http.StatusUnprocessableEntity, api.RequestMalformed,
					"This session reached its example limit. Restart the demonstration to continue.", "demo_limit")
			}
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}

	return response
}

func demoSessions() *model.Builder[models.DemoSession] {
	return tenant.Unscoped[models.DemoSession]("looked up by the visitor, before their organization is known")
}

func demoExpired() error {
	return demoError(http.StatusUnauthorized, api.AuthUnauthenticated, "Start a new demonstration session.", "demo_expired")
}

func refuseDemo(status int, code, message, reason string) *web.Response {
	return web.Fail(demoError(status, code, message, reason))
}

func demoError(status int, code, message, reason string) error {
	return api.Fail(status, code, message, map[string]string{"reason": reason})
}
