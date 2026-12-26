package connectors

import (
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"net/http"
	"slices"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/connector"
	"app/models"
	"app/permissions"
	"app/services"
	"app/tenant"
)

// LongestLink is for how long a link may work, and mostPerLink how many ways in it may make.
const (
	LongestLink = 7 * 24 * time.Hour
	mostPerLink = 20
)

// MakeLink gives a link and its address, which cannot be read again.
func MakeLink(ctx context.Context, link *models.ConnectorLink) (address string, err error) {
	for _, name := range link.Connectors.V {
		service, err := Of(name)
		if err != nil {
			return "", err
		}
		// Somebody of the organization decides what the tables of these are.
		if isExplorer(service) {
			return "", api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "This service is only connected in the studio.", map[string][]string{"connectors": {name}})
		}
	}
	token := rand.Text() + rand.Text()
	link.TokenHash = hashed(token)

	return services.From(ctx).Settings.StudioURL + "/connect-account/" + token, tenant.Create(ctx, link)
}

// EnterLink gives the context of who made a link: it opens nothing that they lost, and stops with
// their account or their key.
func EnterLink(ctx context.Context, token string) (context.Context, *models.ConnectorLink, error) {
	gone := api.Fail(http.StatusNotFound, api.ConnectorLinkOver, "This link does not work any more.")
	now := date.Now(ctx)
	link, err := tenant.Unscoped[models.ConnectorLink]("the token is what tells the organization").
		WhereEq("token_hash", hashed(token)).Where("expires_at", ">", now).First(ctx)
	if err != nil {
		return nil, nil, over(err, gone)
	}
	membership, err := tenant.Unscoped[models.Membership]("the link says the organization and the person").
		WhereEq("organization_id", link.OrganizationID).WhereEq("user_id", link.CreatedBy).WhereNull("deactivated_at").
		With("user", "organization").First(ctx)
	if err != nil {
		return nil, nil, over(err, gone)
	}
	if membership.User.DeactivatedAt != nil || membership.Organization.DeletedAt != nil || !membership.Role.Includes(models.Admin) {
		return nil, nil, gone
	}
	if link.CustomerID != nil {
		open, err := tenant.Unscoped[models.Customer]("it is the one of the link").WhereEq("id", *link.CustomerID).
			WhereEq("organization_id", link.OrganizationID).WhereNull("archived_at").Exists(ctx)
		if err != nil {
			return nil, nil, err
		}
		if !open {
			return nil, nil, gone
		}
	}
	if membership.User.Service {
		works, err := tenant.Unscoped[models.APIKey]("it is the key of the member").WhereEq("user_id", link.CreatedBy).
			WhereNull("revoked_at").WhereRaw("(expires_at IS NULL OR expires_at > ?)", now).Exists(ctx)
		if err != nil {
			return nil, nil, err
		}
		if !works {
			return nil, nil, gone
		}
	}

	return tenant.WithMembership(ctx, &membership), &link, nil
}

func over(err, gone error) error {
	if db.IsNotFound(err) {
		return gone
	}

	return err
}

// ServiceOf gives one of the services of a link.
func ServiceOf(link *models.ConnectorLink, name string) (connector.Connector, error) {
	if !slices.Contains(link.Connectors.V, name) {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorUnknown, "This link is not for this service.")
	}

	return Of(name)
}

// ThroughLink are the connections that were made with a link, and the only ones that who has it may use.
func ThroughLink(ctx context.Context, link *models.ConnectorLink) *model.Builder[models.ConnectorConnection] {
	return tenant.Query[models.ConnectorConnection](ctx).WhereEq("connector_link_id", link.ID)
}

// HasRoom refuses a link that made too many connections.
func HasRoom(ctx context.Context, link *models.ConnectorLink) error {
	count, err := ThroughLink(ctx, link).Count(ctx)
	if err == nil && count >= mostPerLink {
		err = api.Fail(http.StatusConflict, api.ConnectorLinkFull, "Too many accounts were connected with this link. Ask for another one.")
	}

	return err
}

// AddThrough begins to read what somebody chose with a link. An account that was there for them
// already goes on in its place, now through the new connection: connecting again is how it is mended.
// It is done whole, or not at all.
func AddThrough(ctx context.Context, link *models.ConnectorLink, connection *models.ConnectorConnection, chosen []Chosen) error {
	service, err := ServiceOf(link, connection.Connector)
	if err != nil {
		return err
	}
	adding := &Adding{
		SourceName: short(link.Name+" · "+service.Spec().Title, 255), Restricted: true, Customer: link.CustomerID, ExternalID: link.ExternalID,
		Hours: max(link.EveryHours, service.Spec().Hours),
	}
	if _, err := mayRead(ctx, connection.Connector, adding.Hours); err != nil {
		return err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	all, err := want(ctx, service, connection, chosen)
	if err != nil {
		return err
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		theirs, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("external_id", link.ExternalID).WhereEq("connector", connection.Connector).Get(ctx)
		if err != nil {
			return err
		}
		// Amounts of two currencies do not go to the same place.
		added := map[string][]wanted{}
		for _, one := range all {
			at := slices.IndexFunc(theirs, func(a models.ConnectorAccount) bool { return a.Reference == one.account.ID })
			if at < 0 {
				added[one.account.Currency] = append(added[one.account.Currency], one)

				continue
			}
			if err := model.Update(ctx, &theirs[at], db.Values{"connector_connection_id": connection.ID, "enabled": true, "next_at": date.Now(ctx)}); err != nil {
				return err
			}
		}
		for _, currency := range slices.Sorted(maps.Keys(added)) {
			if _, err := place(ctx, may, service, connection, adding, added[currency]); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return twice(err)
	}

	return StartWaiting(ctx)
}

// CloseLink ends a link. It is still there for its connections, until none is left: see releaseIdle.
func CloseLink(ctx context.Context, link *models.ConnectorLink) error {
	return model.Update(ctx, link, db.Values{"expires_at": date.Now(ctx)})
}

// Release forgets the credentials that came with a link and that no account uses. Whoever gave them
// left before choosing, or connected again since.
func Release(ctx context.Context, link *models.ConnectorLink) error {
	left, err := idle(ThroughLink(ctx, link)).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range left {
		failed = append(failed, release(ctx, &left[i]))
	}

	return errors.Join(failed...)
}

func idle(connections *model.Builder[models.ConnectorConnection]) *model.Builder[models.ConnectorConnection] {
	return connections.WhereNotIn("id", tenant.Unscoped[models.ConnectorAccount]("a connection is only of accounts of its organization").Select("connector_connection_id"))
}

// release deletes before it tells the service: somebody may have begun to use the connection, and then
// it stays.
func release(ctx context.Context, connection *models.ConnectorConnection) error {
	gone, err := idle(tenant.Query[models.ConnectorConnection](ctx).WhereEq("id", connection.ID)).Delete(ctx)
	if err != nil || gone == 0 {
		return err
	}
	shared, err := sharesGrant(ctx, connection)
	if err == nil && !shared {
		withdraw(ctx, connection)
	}

	return err
}

// sharesGrant tells whether the same person came in again through the same app. Many services take
// back all that a person gave to an app, and not one token: the other connections would stop too.
func sharesGrant(ctx context.Context, connection *models.ConnectorConnection) (bool, error) {
	service := connector.Find(connection.Connector)
	if service == nil || service.Spec().Auth.OAuth == nil || connection.IdentityRef == nil {
		return false, nil
	}
	var names []string
	for _, other := range connector.All {
		if login := other.Spec().Auth.OAuth; login != nil && login.App == service.Spec().Auth.OAuth.App {
			names = append(names, other.Spec().Name)
		}
	}

	return tenant.Unscoped[models.ConnectorConnection]("organizations may use the same app of the installation").
		WhereIn("connector", names).WhereEq("identity_ref", *connection.IdentityRef).Where("id", "!=", connection.ID).Exists(ctx)
}

// releaseIdle does it for every link that is over, and then forgets the ones without connections.
func releaseIdle(ctx context.Context, now time.Time) error {
	ended := func() *model.Builder[models.ConnectorLink] {
		return tenant.Unscoped[models.ConnectorLink]("only the ones that are over").Where("expires_at", "<=", now)
	}
	left, err := idle(tenant.Unscoped[models.ConnectorConnection]("only the ones of links that are over").
		WhereIn("connector_link_id", ended().Select("id"))).OrderBy("id").Limit(500).Get(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for i := range left {
		ctx, err := within(ctx, left[i].OrganizationID)
		if err == nil {
			err = release(ctx, &left[i])
		}
		failed = append(failed, ignoreMissing(err))
	}
	_, err = ended().WhereNotIn("id", tenant.Unscoped[models.ConnectorConnection]("a link is only of connections of its organization").
		WhereNotNull("connector_link_id").Select("connector_link_id")).Delete(ctx)

	return errors.Join(append(failed, err)...)
}

type linkKey struct{}

// WithLink remembers the link that a request came with, and LinkOf gives it.
func WithLink(ctx context.Context, link *models.ConnectorLink) context.Context {
	return context.WithValue(ctx, linkKey{}, link)
}

func LinkOf(ctx context.Context) *models.ConnectorLink {
	return ctx.Value(linkKey{}).(*models.ConnectorLink)
}
