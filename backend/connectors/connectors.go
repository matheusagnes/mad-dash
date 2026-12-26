// Package connectors keeps the accounts that people connect in other services, and brings
// their rows to a data source of the organization. engine/connector knows the services.
//
// A credential leaves the database only inside of a session, to go to its service. It is in no
// answer, log, run or tool.
package connectors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/rate"

	"app/api"
	"app/engine/connector"
	"app/engine/failure"
	"app/models"
	"app/services"
	"app/tenant"
)

// secret is what a connection keeps encrypted.
type secret struct {
	Fields  map[string]string `json:"fields,omitzero"`
	Access  string            `json:"access,omitzero"`
	Refresh string            `json:"refresh,omitzero"`
	// Client is the secret of an app, and the id of the one that a handshake began with.
	Client string `json:"client,omitzero"`
	// Name is what somebody wants to call the connection that they are making.
	Name string `json:"name,omitzero"`
}

func (s *secret) seal(ctx context.Context) (string, error) {
	written, err := json.Marshal(s)
	if err != nil {
		return "", err
	}

	return crypt.EncryptString(ctx, string(written))
}

func unseal(ctx context.Context, sealed string) (*secret, error) {
	opened, err := crypt.DecryptString(ctx, sealed)
	if err != nil {
		// APP_KEY changed. It has to be typed again, as one that was never there.
		return nil, errors.Join(&connector.Failure{Code: connector.Unauthorized, Reason: "unreadable"}, err)
	}
	found := &secret{}

	return found, json.Unmarshal([]byte(opened), found)
}

// Of gives the connector of a name, or refuses it.
func Of(name string) (connector.Connector, error) {
	if found := connector.Find(name); found != nil {
		return found, nil
	}

	return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorUnknown, "There is no connector with this name.")
}

// session is a way into a service with what somebody typed.
func session(ctx context.Context, spec *connector.Spec, fields map[string]string) *connector.Session {
	in := services.From(ctx)

	s := &connector.Session{
		HTTP: in.Accounts.HTTP, Secrets: in.Accounts.Secrets, Guard: in.Accounts.Guard, Fields: fields, Bases: in.Accounts.Bases, Sleep: in.Accounts.Sleep, Site: in.Settings.StudioURL,
		FileBytes: int64(in.Settings.UploadKB) << 10, Limits: in.Settings.Upload,
	}
	s.Lock(spec)

	return s
}

// open gives the way into the service of a connection. The account is who the limits of the
// service count, or empty for the connection itself.
func open(ctx context.Context, connection *models.ConnectorConnection, account string) (connector.Connector, *connector.Session, error) {
	service, err := Of(connection.Connector)
	if err != nil {
		return nil, nil, err
	}
	kept, err := unseal(ctx, connection.Secret)
	if err != nil {
		return nil, nil, err
	}
	fields := map[string]string{}
	for name, value := range connection.Fields.V {
		fields[name] = value
	}
	for name, value := range kept.Fields {
		fields[name] = value
	}
	spec := service.Spec()
	s := session(ctx, spec, fields)
	who := connection.ULID
	if login := spec.Auth.OAuth; login != nil {
		app, _, err := AppOf(ctx, login.App)
		if err != nil {
			return nil, nil, err
		}
		s.App, s.Prove, who = app.Fields, app.Prove, app.ClientID
	}
	if spec.Auth.OAuth != nil || spec.Auth.Enter != nil {
		s.Token = kept.Access
		s.Renew = func(ctx context.Context) (string, error) { return renew(ctx, connection, s.Token) }
		if connection.AccessUntil != nil && connection.AccessUntil.Before(date.Now(ctx).Add(2*time.Minute)) {
			if s.Token, err = renew(ctx, connection, s.Token); err != nil {
				return nil, nil, err
			}
		}
	}
	s.Wait = func(ctx context.Context) error { return Wait(ctx, s, spec.Limits, spec.Name+":"+who+":"+account) }

	return service, s, nil
}

// Wait holds a request until the limits of the service let it go. A long wait ends the
// reading instead, which goes on when the time comes.
func Wait(ctx context.Context, s *connector.Session, allowed []connector.Limit, who string) error {
	const patience = 20 * time.Second

	if len(allowed) == 0 {
		return nil
	}
	limits := make([]rate.Limit, len(allowed))
	for i, limit := range allowed {
		limits[i] = rate.Per(limit.Requests, limit.Per)
	}
	for {
		_, err := rate.Attempt(ctx, "connectors:"+who, limits[0], limits[1:]...)
		full, ok := errors.AsType[*rate.TooManyAttemptsError](err)
		if !ok {
			return err
		}
		if full.RetryAfter > patience {
			return &connector.Failure{Code: connector.Limited, After: full.RetryAfter}
		}
		sleep := s.Sleep
		if sleep == nil {
			sleep = pause
		}
		if err := sleep(ctx, max(full.RetryAfter, 100*time.Millisecond)); err != nil {
			return err
		}
	}
}

func pause(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// renew gets another access for a connection. Only one does it at a time: some services give
// a new way to renew each time, and two at once would leave the connection with the one that
// does not work any more. Refused is the access that is not good, for who comes after to find
// the one that somebody else just got.
func renew(ctx context.Context, connection *models.ConnectorConnection, refused string) (string, error) {
	access := ""
	lock := cache.Lock("connectors.renew."+connection.ULID, 2*time.Minute)
	err := lock.BlockRun(ctx, time.Minute, func(ctx context.Context) error {
		now, err := tenant.Query[models.ConnectorConnection](ctx).WhereEq("id", connection.ID).First(ctx)
		if err != nil {
			return err
		}
		kept, err := unseal(ctx, now.Secret)
		if err != nil {
			return err
		}
		if kept.Access != refused && kept.Access != "" {
			access = kept.Access
			*connection = now

			return nil
		}
		if err := renewNow(ctx, &now, kept); err != nil {
			return err
		}
		access = kept.Access
		*connection = now

		return nil
	})

	return access, err
}

func renewNow(ctx context.Context, connection *models.ConnectorConnection, kept *secret) error {
	service, err := Of(connection.Connector)
	if err != nil {
		return err
	}
	fields := map[string]string{}
	for name, value := range connection.Fields.V {
		fields[name] = value
	}
	var tokens *connector.Tokens
	if auth := service.Spec().Auth; auth.Enter != nil {
		for name, value := range kept.Fields {
			fields[name] = value
		}
		tokens, err = auth.Enter(ctx, session(ctx, service.Spec(), fields), date.Now(ctx))
	} else {
		tokens, err = again(ctx, service.Spec(), connection, kept, fields)
	}
	if err != nil {
		return err
	}
	if service.Spec().Auth.Enter != nil {
		maps.Copy(kept.Fields, tokens.Kept)
	}
	kept.Access, kept.Refresh = tokens.Access, tokens.Refresh
	sealed, err := kept.seal(ctx)
	if err != nil {
		return err
	}

	// The one from before may not work any more, so nothing stops this.
	values := db.Values{"secret": sealed, "access_until": known(tokens.Until), "renewed_at": date.Now(ctx)}
	if service.Spec().Auth.OAuth != nil {
		values["renew_until"] = lasting(tokens)
	}

	return model.Update(context.WithoutCancel(ctx), connection, values)
}

// again renews a permission that a person gave by signing in.
func again(ctx context.Context, spec *connector.Spec, connection *models.ConnectorConnection, kept *secret, fields map[string]string) (*connector.Tokens, error) {
	login := spec.Auth.OAuth
	app, _, err := AppOf(ctx, login.App)
	if err != nil {
		return nil, err
	}
	if connection.ClientID != nil && *connection.ClientID != app.ClientID {
		// The permission was given to another app.
		return nil, &connector.Failure{Code: connector.Unauthorized, Reason: "app_changed"}
	}
	had := &connector.Tokens{Access: kept.Access, Refresh: kept.Refresh}
	if connection.RenewUntil != nil {
		had.RefreshUntil = *connection.RenewUntil
	}

	return login.Renew(ctx, session(ctx, spec, fields), app, had, date.Now(ctx))
}

// enters checks what somebody typed, and gives the token that it was traded for, if there is one. A field that
// the service changes with each token is changed here too, and so is the key that a server shows the first time.
func enters(ctx context.Context, service connector.Connector, fields map[string]string) (*connector.Identity, *connector.Tokens, error) {
	s, tokens := session(ctx, service.Spec(), fields), &connector.Tokens{}
	if enter := service.Spec().Auth.Enter; enter != nil {
		var err error
		if tokens, err = enter(ctx, s, date.Now(ctx)); err != nil {
			return nil, nil, Explain(err)
		}
		s.Token = tokens.Access
		maps.Copy(fields, tokens.Kept)
	}
	identity, err := service.Check(ctx, s)
	if err != nil {
		return nil, nil, Explain(err)
	}

	return identity, tokens, nil
}

func known(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}

	return &at
}

// lasting is when a connection ends if nobody renews it.
func lasting(tokens *connector.Tokens) *time.Time {
	if tokens.Refresh == "" {
		return known(tokens.Until)
	}

	return known(tokens.RefreshUntil)
}

// problem writes on a connection what the service said of it. Only what a person has to do
// something about changes its state.
func problem(ctx context.Context, connection *models.ConnectorConnection, err error) error {
	said, ok := errors.AsType[*connector.Failure](err)
	if !ok || said.Code != connector.Unauthorized {
		return nil
	}
	return needsPerson(ctx, connection, models.ConnectionReconnect, said.Reason)
}

// needsPerson changes the state of a connection, and says it once to who can do something.
func needsPerson(ctx context.Context, connection *models.ConnectorConnection, status, reason string) error {
	values := db.Values{"status": status}
	if status == models.ConnectionReconnect {
		values["error"], values["error_reason"] = api.ConnectorUnauthorized, nullable(reason)
	}
	count, err := tenant.Query[models.ConnectorConnection](ctx).WhereEq("id", connection.ID).Where("status", "<>", status).Update(ctx, values)
	if err != nil || count == 0 {
		return err
	}
	connection.Status = status
	slog.WarnContext(ctx, "A connection to a service needs somebody.", "connection", connection.ULID, "connector", connection.Connector, "status", status, "reason", reason)

	return tell(ctx, connection)
}

// works says that a connection is fine again.
func works(ctx context.Context, connection *models.ConnectorConnection) error {
	if connection.Status != models.ConnectionReconnect && connection.Error == nil {
		return nil
	}

	return store(ctx, connection, db.Values{"status": models.ConnectionActive, "error": nil, "error_reason": nil})
}

// store changes a connection. When it works again, what stopped with it is read now: the next time of
// its schedule may be a day away.
func store(ctx context.Context, connection *models.ConnectorConnection, values db.Values) error {
	stopped := connection.Status == models.ConnectionReconnect
	if err := model.Update(ctx, connection, values); err != nil || !stopped || values["status"] != models.ConnectionActive {
		return err
	}
	accounts, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("connector_connection_id", connection.ID).WhereEq("enabled", true).Get(ctx)
	if err != nil {
		return err
	}
	for i := range accounts {
		if _, err := AskAll(ctx, &accounts[i]); err != nil {
			return err
		}
	}

	return nil
}

func nullable(text string) *string {
	if text == "" {
		return nil
	}

	return &text
}

// codes are the ones of the API for what services say.
var codes = map[string]string{
	connector.Unauthorized: api.ConnectorUnauthorized, connector.Forbidden: api.ConnectorForbidden, connector.Limited: api.ConnectorLimited,
	connector.Unavailable: api.ConnectorUnavailable, connector.Refused: api.ConnectorAddress, connector.Rejected: api.ConnectorRejected,
	connector.Missing: api.ConnectorMissing, connector.Unexpected: api.ConnectorUnexpected, connector.TooLarge: api.ConnectorTooLarge, connector.Values: api.ConnectorValues, connector.Columns: api.ConnectorColumns,
}

// Explain turns what a service said into an answer for the studio.
func Explain(err error) error {
	said, ok := errors.AsType[*connector.Failure](err)
	if !ok {
		return err
	}

	return api.Fail(http.StatusUnprocessableEntity, codes[said.Code], messages[said.Code], failure.Details("reason", said.Reason))
}

var messages = map[string]string{
	connector.Unauthorized: "The service refused the credential.",
	connector.Forbidden:    "The credential works, and may not read this.",
	connector.Limited:      "The service asked to wait before more requests.",
	connector.Unavailable:  "The service did not answer.",
	connector.Refused:      "This address cannot be called.",
	connector.Rejected:     "The service did not accept the request.",
	connector.Missing:      "The service does not have what was asked for.",
	connector.Unexpected:   "The answer of the service is not the one that was expected.",
	connector.TooLarge:     "The answer of the service is too large.",
	connector.Values:       "A value does not fit in the type of its column.",
	connector.Columns:      "The file does not have a column that is read from it.",
}

// codeOf is what a run keeps of an error, and the code of the service.
func codeOf(err error) (code, reason string) {
	if said, ok := errors.AsType[*connector.Failure](err); ok {
		return codes[said.Code], said.Reason
	}
	if refused, ok := errors.AsType[*api.Error](err); ok {
		return refused.Code, ""
	}

	return api.InternalUnexpected, ""
}

// home is the server of an address.
func home(address string) string {
	to, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}

	return to.Scheme + "://" + strings.ToLower(to.Host)
}
