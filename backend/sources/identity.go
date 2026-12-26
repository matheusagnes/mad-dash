package sources

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.laravel.com/model"

	"app/engine/cloud"
	"app/engine/failure"
	"app/engine/transport"
	"app/models"
	"app/tenant"
)

// identityOption is the cloud that vouches for this server, in the options of a source.
const identityOption = "cloud_identity"

// bigQueryHost is what stands for BigQuery in the list of the installation.
const bigQueryHost = "bigquery.googleapis.com"

// IdentityHosts are the servers that the sources of the organization may enter as the machine of
// the product. The setting says of which organization each one is, and one that is of nobody only
// counts while there is no other organization to take it for its own.
func (d *Databases) IdentityHosts(ctx context.Context) ([]string, error) {
	hosts, shared := []string{}, []string{}
	for _, one := range d.settings.IdentityHosts {
		owner, host, isOwned := strings.Cut(one, "/")
		switch {
		case !isOwned:
			shared = append(shared, one)
		case strings.EqualFold(owner, tenant.Organization(ctx).ULID):
			hosts = append(hosts, host)
		}
	}
	if len(shared) == 0 {
		return hosts, nil
	}
	count, err := model.Query[models.Organization]().WhereNull("deleted_at").Count(ctx)
	if err != nil {
		return nil, err
	}
	if count == 1 {
		hosts = append(hosts, shared...)
	}

	return hosts, nil
}

// mayIdentify refuses to vouch for this server to whom the installation did not choose. A token
// opens what the machine may, so it only goes to a server that proved who it is.
func (d *Databases) mayIdentify(ctx context.Context, source transport.Source) error {
	if source.Identity == "" {
		return nil
	}
	refuse := func(reason, message string) error {
		return failure.New(failure.InvalidDatasource, message, failure.Details("reason", reason))
	}
	hosts, err := d.IdentityHosts(ctx)
	if err != nil {
		return err
	}
	host := strings.ToLower(source.Host)
	if source.Engine == transport.BigQuery {
		host = bigQueryHost
	}
	switch {
	case !cloud.Enters(source.Identity, source.Engine):
		return refuse("identity_engine", "This database does not take the identity of that cloud.")
	case !slices.ContainsFunc(hosts, func(one string) bool { return covers(one, host) }):
		return refuse("identity_closed", "This organization does not enter that server with the identity of the installation. MD_CLOUD_IDENTITY_HOSTS says who enters which one.")
	case source.SSH != nil:
		return refuse("identity_tunnel", "The identity of this server does not go through a tunnel.")
	}
	sure := true
	switch source.Engine {
	case transport.Postgres, transport.MySQL:
		sure = source.TLS.Verifies() && (source.TLS.Mode == transport.VerifyFull || source.TLS.Authority != "")
	case transport.SQLServer:
		sure = !source.PlainText && !source.AnyCertificate
	}
	if !sure {
		return refuse("identity_tls", "The connection has to check the certificate of the server before it gets the identity of this one.")
	}

	return nil
}

// covers tells whether a name is a host, or one under it when it begins with "*.".
func covers(one, host string) bool {
	if under, ok := strings.CutPrefix(one, "*."); ok {
		return strings.HasSuffix(host, "."+under)
	}

	return one == host
}

// EntersAs tells whether an edit makes a source enter somewhere as this server, or as somebody
// else than before. Before is nil for a new one.
func EntersAs(before, after *models.DataSource) bool {
	to := address(after)

	return to.Identity != "" && (before == nil || !reflect.DeepEqual(address(before), to))
}

func enter(identity *cloud.Identity) func(context.Context, transport.Source) (string, time.Duration, error) {
	return func(ctx context.Context, source transport.Source) (string, time.Duration, error) {
		return identity.Token(ctx, source.Identity, cloud.Database{Engine: source.Engine, Host: source.Host, Port: source.Port, User: source.Username})
	}
}
