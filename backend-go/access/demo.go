package access

import (
	"context"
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
	"app/tokens"
)

// Demo keeps the visitors of a demonstration inside what it offers. It goes on every
// route, after the user is known: one it does not name is closed to a visitor.
type Demo struct {
	// Guests is for the routes that do not ask who the user is.
	Guests bool
}

// Open to anyone, even without a demonstration session.
var demoPublic = []string{"v1.health"}

// Open to a visitor. Before a route that stores something enters, the limits of
// DemoSessionGuard in PHP have to come with it: body size and rows of each table.
var demoRoutes = []string{
	"v1.auth.me", "v1.auth.logout",
	"v1.organizations.current", "v1.organizations.timezones",
}

type demoKey struct{}

// DemoSession is the demonstration the request belongs to, or nil.
func DemoSession(ctx context.Context) *models.DemoSession {
	session, _ := ctx.Value(demoKey{}).(*models.DemoSession)

	return session
}

func (m Demo) Handle(r *web.Request, next web.Next) *web.Response {
	enabled := services.From(r).Settings.Demo
	var user *models.User
	if !m.Guests {
		user = r.User[models.User]()
	} else if enabled {
		// A visitor who tries to sign in learns that it is not possible, not that the
		// demonstration is over.
		var err error
		if user, err = tokens.User(r); err != nil {
			return web.Fail(err)
		}
	}
	if !enabled && (user == nil || user.DemoExpiresAt == nil) {
		return next(r)
	}
	route := r.Route().Name
	if slices.Contains(demoPublic, route) {
		return next(r)
	}

	over := func(moment time.Time) bool { return moment.Before(date.Now(r)) }
	expired := refuseDemo(http.StatusUnauthorized, api.AuthUnauthenticated, "Start a new demonstration session.", "demo_expired")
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
	if !slices.Contains(demoRoutes, route) {
		return refuseDemo(http.StatusForbidden, api.AuthForbidden,
			"This action is available in your own installation. The demo uses sample data only.", "demo_action_unavailable")
	}

	return next(r.WithContext(context.WithValue(r.Context(), demoKey{}, &session)))
}

func demoSessions() *model.Builder[models.DemoSession] {
	return tenant.Unscoped[models.DemoSession]("looked up by the visitor, before their organization is known")
}

func refuseDemo(status int, code, message, reason string) *web.Response {
	return web.Fail(api.Fail(status, code, message, map[string]string{"reason": reason}))
}
