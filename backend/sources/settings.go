package sources

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/engine/failure"
	"app/engine/lake"
	"app/engine/ordered"
	"app/engine/schedule"
	"app/engine/transport"
	"app/input"
	"app/models"
)

// Fields are the settings of a connection. Need is for the ones a new one cannot go without.
func Fields(need string) []input.Field {
	return []input.Field{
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
		input.F("sync", "sometimes|array"),
		input.F("tables", "sometimes|array"),
		input.F("tables.only", "sometimes|array|list|max:200"),
		input.F("tables.only.*", "required|string|max:191"),
		input.F("tables.except", "sometimes|array|list|max:200"),
		input.F("tables.except.*", "required|string|max:191"),
	}
}

// Fill changes only what was sent. A secret that was not sent stays, and null erases it.
func Fill(ctx context.Context, source *models.DataSource, data input.Data) error {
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
			sealed, err := Seal(ctx, data.StringOrNil(field), *into)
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
	if data.Has("tables") {
		source.TableFilter = new(db.NewJSON(models.TableFilter{Only: data.Strings("tables.only"), Except: data.Strings("tables.except")}))
	}
	if chosen, ok := data.Get("sync"); ok {
		rhythm, next, err := readRhythm(chosen, date.Now(ctx))
		if err != nil {
			return err
		}
		source.SyncRhythm, source.SyncAt = new(db.NewJSON(rhythm)), next
	}
	if source.Option(identityOption) != nil {
		source.Password = nil
		if source.Engine == transport.BigQuery {
			source.Credentials = nil
		}
	}
	if HasSSLModes(source) && source.Option("ssl_cert") == nil {
		source.Credentials = nil // the key of a certificate that is gone
	}

	return nil
}

// readRhythm gives when the tables are read again, and the first time of it.
func readRhythm(value any, now time.Time) (lake.Rhythm, *time.Time, error) {
	if object, _ := value.(*ordered.Map); object != nil {
		if kind, _ := object.Get("kind"); kind == string(models.Manual) {
			return lake.Rhythm{Schedule: schedule.Schedule{Kind: models.Manual, Timezone: "UTC"}}, nil, nil
		}
	}
	rhythm, err := lake.ParseRhythm(value)
	if err == nil {
		var next time.Time
		if next, err = rhythm.Next(now); err == nil {
			return rhythm, &next, nil
		}
	}
	if wrong, ok := errors.AsType[*schedule.Invalid](err); ok {
		err = failure.New(failure.InvalidDatasource, wrong.Message, failure.Details("field", wrong.In("sync")))
	}

	return rhythm, nil, err
}
