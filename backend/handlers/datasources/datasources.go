// Package datasources manages the connections to the databases of the customers.
package datasources

import (
	"context"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/engine/transport"
	"app/input"
	"app/models"
	"app/permissions"
	"app/rowaccess"
	"app/semantic"
	"app/services"
	"app/sources"
	"app/tenant"
)

func Index(r *web.Request) *web.Response {
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	found, err := visible(r, may).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.DataSourceSummary, len(found))
	for i := range found {
		shown[i] = summary(&found[i], may)
	}

	return api.OK(shown)
}

func Show(r *web.Request) *web.Response {
	source, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(summary(source, may))
}

func Store(r *web.Request) *web.Response {
	data, err := read(r, "required")
	if err != nil {
		return web.Fail(err)
	}
	if err := rowaccess.MustManageSources(r); err != nil {
		return web.Fail(err)
	}
	may, err := permissions.Of(r)
	if err != nil {
		return web.Fail(err)
	}
	source := models.DataSource{Mode: "direct", ReadOnly: true, Status: "unknown", CreatedBy: new(tenant.UserID(r))}
	if err := sources.Fill(r, &source, data); err != nil {
		return web.Fail(err)
	}
	if err := services.From(r).Databases.Check(r, &source); err != nil {
		return web.Fail(err)
	}
	if err := tenant.Create(r, &source); err != nil {
		return web.Fail(err)
	}

	return api.Created(summary(&source, may))
}

func Update(r *web.Request) *web.Response {
	source, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err := read(r, "sometimes")
	if err != nil {
		return web.Fail(err)
	}
	if err := rowaccess.MustManageSources(r); err != nil {
		return web.Fail(err)
	}
	if err := may.MustEdit(models.DataSourceSubject, source.ID); err != nil {
		return web.Fail(err)
	}
	edited := *source
	if err := sources.Fill(r, &edited, data); err != nil {
		return web.Fail(err)
	}
	if databases := services.From(r).Databases; databases.HoldsAccounts(r, source) && !databases.HoldsAccounts(r, &edited) {
		return web.Fail(api.Fail(http.StatusUnprocessableEntity, api.DatasourceInvalid, "The product keeps what comes from the accounts here, so the database of this connection does not change."))
	}
	if err := askAgain(source, &edited, data); err != nil {
		return web.Fail(err)
	}
	if err := services.From(r).Databases.Check(r, &edited); err != nil {
		return web.Fail(err)
	}
	before, err := rowaccess.Fingerprint(source)
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := save(ctx, source, &edited); err != nil {
			return err
		}
		// Other settings are another database, with other rows.
		if now, err := rowaccess.Fingerprint(source); err != nil || now == before {
			return err
		}

		return semantic.ForgetCopies(ctx, source)
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(summary(source, may))
}

func save(ctx context.Context, source, edited *models.DataSource) error {
	return model.Update(ctx, source, db.Values{
		"name": edited.Name, "engine": edited.Engine, "mode": edited.Mode,
		"host": edited.Host, "port": edited.Port, "database": edited.Database,
		"username": edited.Username, "password": edited.Password, "credentials": edited.Credentials,
		"ssh_host": edited.SSHHost, "ssh_port": edited.SSHPort, "ssh_user": edited.SSHUser,
		"ssh_password": edited.SSHPassword, "ssh_private_key": edited.SSHPrivateKey, "ssh_use_key": edited.SSHUseKey,
		"read_only": edited.ReadOnly, "options": edited.Options,
	})
}

// askAgain wants the secrets typed again when they would go to another server: whoever may
// edit a source may not know its password, and would only have to point it at a server of
// their own to read it. What the new server has no use for is forgotten.
func askAgain(source, edited *models.DataSource, data input.Data) error {
	server, tunnel := sources.Moved(source, edited)
	missing := map[string][]string{}
	ask := func(field string, used bool, stored **string) {
		switch {
		case data.Has(field) || *stored == nil || **stored == "":
		case used:
			missing[field] = []string{"required"}
		default:
			*stored = nil
		}
	}
	if server {
		warehouse := edited.Engine == transport.BigQuery || edited.Engine == transport.Snowflake
		ask("password", edited.Engine != transport.SQLite && edited.Engine != transport.BigQuery, &edited.Password)
		ask("credentials", warehouse || edited.Option("ssl_cert") != nil, &edited.Credentials)
	}
	if tunnel {
		used := edited.SSHHost != nil && *edited.SSHHost != ""
		ask("sshPassword", used && !edited.SSHUseKey, &edited.SSHPassword)
		ask("sshPrivateKey", used && edited.SSHUseKey, &edited.SSHPrivateKey)
	}
	if len(missing) > 0 {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The connection goes to another server. Type its secrets again.", missing)
	}

	return nil
}

// Destroy moves a source to the trash. Who had access does not get it back with the source.
func Destroy(r *web.Request) *web.Response {
	source, _, err := find(r)
	if err != nil {
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := permissions.Forget(ctx, models.DataSourceSubject, source.ID); err != nil {
			return err
		}
		if err := semantic.ForgetCopies(ctx, source); err != nil {
			return err
		}

		return model.Update(ctx, source, db.Values{"deleted_at": date.Now(ctx), "deleted_by": tenant.UserID(ctx)})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func summary(source *models.DataSource, may *permissions.Permissions) models.DataSourceSummary {
	return source.Summary(may.Abilities(models.DataSourceSubject, source.ID))
}

// visible leaves out the sources that the member may not know of.
func visible(ctx context.Context, may *permissions.Permissions) *model.Builder[models.DataSource] {
	query := tenant.Query[models.DataSource](ctx)
	if hidden := may.Hidden(models.DataSourceSubject); len(hidden) > 0 {
		query = query.WhereNotIn("id", hidden)
	}

	return query
}

func find(r *web.Request) (*models.DataSource, *permissions.Permissions, error) {
	may, err := permissions.Of(r)
	if err != nil {
		return nil, nil, err
	}
	source, err := visible(r, may).WhereEq("ulid", r.PathValue("ulid")).First(r)

	return &source, may, err
}

// read validates the fields. Need is for the ones a new source cannot go without.
func read(r *web.Request, need string) (input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return data, err
	}

	return data.Validate(r, sources.Fields(need)...)
}
