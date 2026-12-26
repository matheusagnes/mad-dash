package connectors

import (
	"context"
	"crypto/rand"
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
	if _, err := tenant.Query[models.ConnectorLink](ctx).Where("expires_at", "<=", date.Now(ctx)).Delete(ctx); err != nil {
		return "", err
	}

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
func AddThrough(ctx context.Context, link *models.ConnectorLink, connection *models.ConnectorConnection, chosen []Chosen) error {
	service, err := ServiceOf(link, connection.Connector)
	if err != nil {
		return err
	}
	may, err := permissions.Of(ctx)
	if err != nil {
		return err
	}
	theirs, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("external_id", link.ExternalID).WhereEq("connector", connection.Connector).Get(ctx)
	if err != nil {
		return err
	}
	opened, err := Available(ctx, connection)
	if err != nil {
		return err
	}
	var added []Chosen
	for _, one := range chosen {
		if !slices.ContainsFunc(opened, func(a connector.Account) bool { return a.ID == one.Reference }) {
			return api.Fail(http.StatusUnprocessableEntity, api.ConnectorMissing, "The connection does not open this account.")
		}
		at := slices.IndexFunc(theirs, func(a models.ConnectorAccount) bool { return a.Reference == one.Reference })
		if at < 0 {
			added = append(added, one)

			continue
		}
		if err := model.Update(ctx, &theirs[at], db.Values{"connector_connection_id": connection.ID, "enabled": true, "next_at": date.Now(ctx)}); err != nil {
			return err
		}
	}
	// Amounts of two currencies do not go to the same place.
	byCurrency := map[string][]Chosen{}
	for _, one := range added {
		at := slices.IndexFunc(opened, func(a connector.Account) bool { return a.ID == one.Reference })
		byCurrency[opened[at].Currency] = append(byCurrency[opened[at].Currency], one)
	}
	for _, accounts := range byCurrency {
		_, err := Add(ctx, may, connection, &Adding{
			SourceName: short(link.Name+" · "+service.Spec().Title, 255), Restricted: true, Customer: link.CustomerID, ExternalID: link.ExternalID,
			Hours: max(link.EveryHours, service.Spec().Hours), Accounts: accounts,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

type linkKey struct{}

// WithLink remembers the link that a request came with, and LinkOf gives it.
func WithLink(ctx context.Context, link *models.ConnectorLink) context.Context {
	return context.WithValue(ctx, linkKey{}, link)
}

func LinkOf(ctx context.Context) *models.ConnectorLink {
	return ctx.Value(linkKey{}).(*models.ConnectorLink)
}
