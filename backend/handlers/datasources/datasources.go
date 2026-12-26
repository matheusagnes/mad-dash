// Package datasources manages the connections to the databases of the customers.
package datasources

import (
	"context"
	"encoding/json/v2"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/audit"
	"app/customers"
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
	shown, err := summaries(r, may, found...)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func Show(r *web.Request) *web.Response {
	source, may, err := find(r)
	if err != nil {
		return web.Fail(err)
	}

	return show(r, may, source, api.OK)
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
	if err := fill(r, &source, data); err != nil {
		return web.Fail(err)
	}
	if err := services.From(r).Databases.Check(r, &source); err != nil {
		return web.Fail(err)
	}
	if source.CustomerID, err = customers.Chosen(r, data, nil, true); err != nil {
		return web.Fail(err)
	}
	source.Restricted = source.CustomerID != nil
	err = db.Transaction(r, func(ctx context.Context) error {
		if err := tenant.Create(ctx, &source); err != nil {
			return err
		}

		return customers.Moved(ctx, models.DataSourceSubject, source.ID, audit.OfDataSource(&source), nil, source.CustomerID, db.Values{})
	})
	if err != nil {
		return web.Fail(err)
	}
	if may, err = permissions.Of(r); err != nil {
		return web.Fail(err)
	}

	return show(r, may, &source, api.Created)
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
	if source.Engine == models.LakeEngine {
		// What it reads is not in its settings, and with others it would be another database.
		if !data.Has("name") {
			return web.Fail(ofLake("The lake has no connection to change, only its name."))
		}
		if err := model.Update(r, source, db.Values{"name": data.String("name")}); err != nil {
			return web.Fail(err)
		}

		return show(r, may, source, api.OK)
	}
	edited := *source
	if err := fill(r, &edited, data); err != nil {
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
	if edited.CustomerID, err = customers.Chosen(r, data, source.CustomerID, false); err != nil {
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

	return show(r, may, source, api.OK)
}

func ofLake(message string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.LakeInvalid, message, map[string]string{"field": "engine"})
}

func save(ctx context.Context, source, edited *models.DataSource) error {
	values := db.Values{
		"name": edited.Name, "engine": edited.Engine, "mode": edited.Mode,
		"host": edited.Host, "port": edited.Port, "database": edited.Database,
		"username": edited.Username, "password": edited.Password, "credentials": edited.Credentials,
		"ssh_host": edited.SSHHost, "ssh_port": edited.SSHPort, "ssh_user": edited.SSHUser,
		"ssh_password": edited.SSHPassword, "ssh_private_key": edited.SSHPrivateKey, "ssh_use_key": edited.SSHUseKey,
		"read_only": edited.ReadOnly, "options": edited.Options,
	}
	if err := customers.Moved(ctx, models.DataSourceSubject, source.ID, audit.OfDataSource(source), source.CustomerID, edited.CustomerID, values); err != nil {
		return err
	}

	return model.Update(ctx, source, values)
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
	if source.Engine == models.LakeEngine {
		full, err := tenant.Query[models.LakeTable](r).Exists(r)
		if err != nil {
			return web.Fail(err)
		}
		if full {
			return web.Fail(ofLake("The lake has tables. Stop copying them first."))
		}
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

type summary struct {
	models.DataSourceSummary
	Customer *customers.Name `json:"customer,omitzero"`
	// PerCustomer: each customer reads its own database in place of this one.
	PerCustomer bool `json:"perCustomer,omitzero"`
}

func summaries(ctx context.Context, may *permissions.Permissions, found ...models.DataSource) ([]summary, error) {
	of := make([]*int64, len(found))
	for i := range found {
		of[i] = found[i].CustomerID
	}
	names, err := customers.Names(ctx, of)
	if err != nil {
		return nil, err
	}
	shown := make([]summary, len(found))
	for i := range found {
		shown[i].DataSourceSummary = found[i].Summary(may.Abilities(models.DataSourceSubject, found[i].ID))
		shown[i].PerCustomer = found[i].PerCustomer
		if of[i] != nil {
			shown[i].Customer = names[*of[i]]
		}
	}

	return shown, nil
}

func show(ctx context.Context, may *permissions.Permissions, source *models.DataSource, answer func(any) *web.Response) *web.Response {
	shown, err := summaries(ctx, may, *source)
	if err != nil {
		return web.Fail(err)
	}

	return answer(shown[0])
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

	return data.Validate(r,
		input.F("name", need+"|string|max:255"),
		input.F("engine", need+"|string", input.In(models.Engines...)),
		input.F("mode", "sometimes|string", input.In("direct", "ssh")),
		input.F("host", "sometimes|nullable|string|max:255"),
		input.F("port", "sometimes|nullable|integer|between:1,65535"),
		input.F("database", need+"|string|max:255"),
		input.F("username", "sometimes|nullable|string|max:255"),
		input.F("password", "sometimes|nullable|string"),
		input.F("credentials", "sometimes|nullable|string|max:65535"),
		input.F("sshHost", "sometimes|nullable|string|max:255"),
		input.F("sshPort", "sometimes|nullable|integer|between:1,65535"),
		input.F("sshUser", "sometimes|nullable|string|max:255"),
		input.F("sshPassword", "sometimes|nullable|string"),
		input.F("sshPrivateKey", "sometimes|nullable|string"),
		input.F("sshUseKey", "sometimes|boolean"),
		input.F("readOnly", "sometimes|boolean"),
		input.F("options", "sometimes|nullable|array"),
		input.F(customers.Field, "sometimes|nullable|string|max:26"),
	)
}

// fill changes only what was sent. A secret that was not sent stays, and null erases it.
func fill(ctx context.Context, source *models.DataSource, data input.Data) error {
	for field, into := range map[string]*string{"name": &source.Name, "engine": &source.Engine, "mode": &source.Mode} {
		if data.Has(field) {
			*into = data.String(field)
		}
	}
	for field, into := range map[string]**string{
		"host": &source.Host, "database": &source.Database, "username": &source.Username,
		"sshHost": &source.SSHHost, "sshUser": &source.SSHUser,
	} {
		if data.Has(field) {
			*into = data.StringOrNil(field)
		}
	}
	for field, into := range map[string]**int64{"port": &source.Port, "sshPort": &source.SSHPort} {
		if data.Has(field) {
			*into = data.IntOrNil(field)
		}
	}
	for field, into := range map[string]*bool{"sshUseKey": &source.SSHUseKey, "readOnly": &source.ReadOnly} {
		if data.Has(field) {
			*into = data.Bool(field)
		}
	}
	for field, into := range map[string]**string{
		"password": &source.Password, "credentials": &source.Credentials,
		"sshPassword": &source.SSHPassword, "sshPrivateKey": &source.SSHPrivateKey,
	} {
		if data.Has(field) {
			sealed, err := sources.Seal(ctx, data.StringOrNil(field), *into)
			if err != nil {
				return err
			}
			*into = sealed
		}
	}
	if value, ok := data.Get("options"); ok {
		source.Options = nil
		if value != nil {
			options, err := json.Marshal(value)
			if err != nil {
				return err
			}
			source.Options = new(string(options))
		}
	}
	if sources.HasSSLModes(source) && source.Option("ssl_cert") == nil {
		source.Credentials = nil // the key of a certificate that is gone
	}

	return nil
}
