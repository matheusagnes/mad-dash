package connectors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/connector"
	"app/models"
	"app/rowaccess"
	"app/tenant"
)

// Connections are the ones that the member may know of: theirs, or all for an administrator.
// A login of an agency opens the accounts of all of its customers.
func Connections(ctx context.Context) *model.Builder[models.ConnectorConnection] {
	query := tenant.Query[models.ConnectorConnection](ctx)
	if !tenant.Role(ctx).Includes(models.Admin) {
		query = query.WhereEq("created_by", tenant.UserID(ctx))
	}

	return query
}

func FindConnection(ctx context.Context, ulid string) (*models.ConnectorConnection, error) {
	found, err := Connections(ctx).WhereEq("ulid", ulid).First(ctx)

	return &found, err
}

// split puts the secrets apart.
func split(spec *connector.Spec, fields map[string]string) (shown, hidden map[string]string) {
	shown, hidden = map[string]string{}, map[string]string{}
	for _, field := range spec.Auth.Fields {
		value := strings.TrimSpace(fields[field.Name])
		if value == "" {
			value = field.Default
		}
		switch {
		case value == "":
		case field.Secret:
			hidden[field.Name] = value
		default:
			shown[field.Name] = value
		}
	}

	return shown, hidden
}

func invalid(field string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "Check what was typed.", map[string][]string{"fields." + field: {"invalid"}})
}

// Connect makes a connection with a key, after the service accepted it.
func Connect(ctx context.Context, link *models.ConnectorLink, service connector.Connector, name string, fields map[string]string) (*models.ConnectorConnection, error) {
	if err := rowaccess.MustManageSources(ctx); err != nil {
		return nil, err
	}
	spec := service.Spec()
	if spec.Auth.OAuth != nil {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorNeedsLogin, "This service is connected by signing in to it.")
	}
	shown, hidden := split(spec, fields)
	whole := maps.Clone(shown)
	maps.Copy(whole, hidden)
	if wrong := connector.Valid(spec, whole); wrong != "" {
		return nil, invalid(wrong)
	}
	identity, tokens, err := enters(ctx, service, whole)
	if err != nil {
		return nil, err
	}
	shown, hidden = split(spec, whole)
	sealed, err := (&secret{Fields: hidden, Access: tokens.Access}).seal(ctx)
	if err != nil {
		return nil, err
	}
	connection := &models.ConnectorConnection{
		Connector: spec.Name, Name: titled(name, identity, spec), Identity: nullable(short(identity.Name, 255)), IdentityRef: nullable(short(identity.ID, 255)),
		Fields: db.NewJSON(shown), Secret: sealed, Status: models.ConnectionActive, AccessUntil: known(tokens.Until), CreatedBy: tenant.Author(ctx),
	}

	if link != nil {
		connection.ConnectorLinkID = &link.ID
	}

	return connection, tenant.Create(ctx, connection)
}

func titled(name string, identity *connector.Identity, spec *connector.Spec) string {
	if name = strings.TrimSpace(name); name != "" {
		return short(name, 120)
	}
	if identity.Name != "" {
		return short(spec.Title+" · "+identity.Name, 120)
	}

	return spec.Title
}

func short(text string, most int) string {
	if letters := []rune(text); len(letters) > most {
		return string(letters[:most])
	}

	return text
}

// Edit changes the name and what was typed. The secrets have to be typed again when they
// would go to another address: whoever may edit a connection may not know its key, and would
// only have to point it at a server of their own to read it.
func Edit(ctx context.Context, connection *models.ConnectorConnection, name *string, fields map[string]string) error {
	if err := rowaccess.MustManageSources(ctx); err != nil {
		return err
	}
	values := db.Values{}
	if name != nil {
		values["name"] = short(strings.TrimSpace(*name), 120)
	}
	service, err := Of(connection.Connector)
	if err != nil {
		return err
	}
	spec := service.Spec()
	if fields != nil && spec.Auth.OAuth == nil {
		kept, err := unseal(ctx, connection.Secret)
		if err != nil {
			kept = &secret{}
		}
		whole := maps.Clone(connection.Fields.V)
		maps.Copy(whole, kept.Fields)
		moved := false
		for _, field := range spec.Auth.Fields {
			if value, sent := fields[field.Name]; sent && !field.Secret && strings.TrimSpace(value) != whole[field.Name] {
				moved = moved || field.Address && home(value) != home(whole[field.Name])
				whole[field.Name] = strings.TrimSpace(value)
			}
		}
		if moved && whole[connector.HostKey] == connection.Fields.V[connector.HostKey] {
			delete(whole, connector.HostKey) // the one of the server from before
		}
		for _, field := range spec.Auth.Fields {
			value := strings.TrimSpace(fields[field.Name])
			switch {
			case !field.Secret:
			case value != "":
				whole[field.Name] = value
			case moved && whole[field.Name] != "":
				return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The connection goes to another server. Type its secrets again.",
					map[string][]string{"fields." + field.Name: {"required"}})
			}
		}
		if wrong := connector.Valid(spec, whole); wrong != "" {
			return invalid(wrong)
		}
		identity, tokens, err := enters(ctx, service, whole)
		if err != nil {
			return err
		}
		shown, hidden := split(spec, whole)
		sealed, err := (&secret{Fields: hidden, Access: tokens.Access}).seal(ctx)
		if err != nil {
			return err
		}
		values["fields"], values["secret"], values["identity"] = db.NewJSON(shown), sealed, nullable(short(identity.Name, 255))
		values["status"], values["error"], values["error_reason"], values["access_until"] = models.ConnectionActive, nil, nil, known(tokens.Until)
	}
	if len(values) == 0 {
		return nil
	}

	return model.Update(ctx, connection, values)
}

// Check asks the service whether a connection still works.
func Check(ctx context.Context, connection *models.ConnectorConnection) error {
	service, s, err := open(ctx, connection, "")
	if err == nil {
		_, err = service.Check(ctx, s)
	}
	if err != nil {
		return errors.Join(Explain(err), problem(ctx, connection, err))
	}

	return works(ctx, connection)
}

// Disconnect tells the service, and forgets the credential. The accounts that are read
// through it have to go first, because somebody decides what becomes of their rows, and so do the
// cards that are sent through it.
func Disconnect(ctx context.Context, connection *models.ConnectorConnection) error {
	if err := rowaccess.MustManageSources(ctx); err != nil {
		return err
	}
	count, err := tenant.Query[models.ConnectorAccount](ctx).WhereEq("connector_connection_id", connection.ID).Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return api.Fail(http.StatusConflict, api.ConnectorInUse, "Take away the accounts of this connection first.", map[string]int{"accounts": count})
	}
	if count, err = tenant.Query[models.WidgetOutlet](ctx).WhereEq("connector_connection_id", connection.ID).Count(ctx); err != nil {
		return err
	}
	if count > 0 {
		return api.Fail(http.StatusConflict, api.ConnectorInUse, "Cards are still sent through this connection.", map[string]int{"outlets": count})
	}
	// It goes first here, so that of two at the same time one is the last.
	if _, err := tenant.Query[models.ConnectorConnection](ctx).WhereEq("id", connection.ID).Delete(ctx); err != nil {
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
	if service == nil || service.Spec().Auth.OAuth == nil || connection.IdentityRef == nil || connection.ClientID == nil {
		return false, nil
	}

	return tenant.Unscoped[models.ConnectorConnection]("organizations may use the same app of the installation").
		WhereIn("connector", connectorsOf(service.Spec().Auth.OAuth.App)).WhereEq("client_id", *connection.ClientID).WhereEq("identity_ref", *connection.IdentityRef).
		Where("id", "!=", connection.ID).Where("status", "!=", models.ConnectionReconnect).Exists(ctx)
}

// withdraw is a courtesy: the credential is forgotten here whatever the service says.
func withdraw(ctx context.Context, connection *models.ConnectorConnection) {
	service := connector.Find(connection.Connector)
	if service == nil || service.Spec().Auth.OAuth == nil {
		return
	}
	kept, err := unseal(ctx, connection.Secret)
	client := ""
	if connection.ClientID != nil {
		client = *connection.ClientID
	}
	if err == nil {
		err = service.Spec().Auth.OAuth.Withdraw(ctx, session(ctx, service.Spec(), connection.Fields.V), client, &connector.Tokens{Access: kept.Access, Refresh: kept.Refresh})
	}
	if err != nil {
		slog.InfoContext(ctx, "A service was not told that a connection is over.", "connection", connection.ULID, "reason", err.Error())
	}
}

// coming is how long a person has to come back from the service.
const coming = 15 * time.Minute

// Begin gives the address where the person signs in. With a connection, it is connected again. The
// link is the one that they came with, or nil for a member.
func Begin(ctx context.Context, link *models.ConnectorLink, service connector.Connector, connection *models.ConnectorConnection, name string, fields map[string]string) (string, error) {
	if err := rowaccess.MustManageSources(ctx); err != nil {
		return "", err
	}
	login := service.Spec().Auth.OAuth
	if login == nil {
		return "", api.Fail(http.StatusUnprocessableEntity, api.ConnectorNeedsKey, "This service is connected with a key.")
	}
	app, _, err := AppOf(ctx, login.App)
	if err != nil {
		return "", err
	}
	if connection != nil {
		fields = connection.Fields.V
	}
	shown, _ := split(service.Spec(), fields)
	if wrong := connector.Valid(service.Spec(), shown); wrong != "" {
		return "", invalid(wrong)
	}
	state, verifier := rand.Text()+rand.Text(), rand.Text()+rand.Text()
	kept := &secret{Fields: shown, Access: verifier, Client: app.ClientID, Name: name}
	sealed, err := kept.seal(ctx)
	if err != nil {
		return "", err
	}
	if _, err := tenant.Query[models.ConnectorHandshake](ctx).Where("expires_at", "<=", date.Now(ctx)).Delete(ctx); err != nil {
		return "", err
	}
	handshake := &models.ConnectorHandshake{
		UserID: tenant.UserID(ctx), StateHash: hashed(state), Connector: service.Spec().Name, Secret: sealed, ExpiresAt: date.Now(ctx).Add(coming),
	}
	if connection != nil {
		handshake.ConnectorConnectionID = &connection.ID
	}
	if link != nil {
		handshake.ConnectorLinkID = &link.ID
	}
	if err := tenant.Create(ctx, handshake); err != nil {
		return "", err
	}

	return login.Start(session(ctx, service.Spec(), shown), app, Callback(ctx), state, verifier), nil
}

func hashed(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}

// Finish makes the connection of who came back from the service. The state works once, and
// only for the person and the organization that began: otherwise somebody could send the
// address to another person, and read their account. The same goes for a link.
func Finish(ctx context.Context, link *models.ConnectorLink, state, code string) (*models.ConnectorConnection, error) {
	strange := api.Fail(http.StatusUnprocessableEntity, api.ConnectorLoginExpired, "Begin again: this sign-in is over, or was begun by somebody else.")
	mine := func() *model.Builder[models.ConnectorHandshake] {
		query := tenant.Query[models.ConnectorHandshake](ctx).WhereEq("state_hash", hashed(state)).WhereEq("user_id", tenant.UserID(ctx))
		if link == nil {
			return query.WhereNull("connector_link_id")
		}

		return query.WhereEq("connector_link_id", link.ID)
	}
	handshake, err := mine().Where("expires_at", ">", date.Now(ctx)).First(ctx)
	if db.IsNotFound(err) {
		return nil, strange
	}
	if err != nil {
		return nil, err
	}
	// Whoever deletes it is who uses it.
	if count, err := mine().Delete(ctx); err != nil || count == 0 {
		return nil, errors.Join(err, strange)
	}
	if err := rowaccess.MustManageSources(ctx); err != nil {
		return nil, err
	}
	if code == "" {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorLoginRefused, "The service did not give access.")
	}
	service, err := Of(handshake.Connector)
	if err != nil {
		return nil, err
	}
	begun, err := unseal(ctx, handshake.Secret)
	if err != nil {
		return nil, strange
	}
	login := service.Spec().Auth.OAuth
	app, own, err := AppOf(ctx, login.App)
	if err != nil {
		return nil, err
	}
	if app.ClientID != begun.Client {
		return nil, strange
	}
	if begun.Fields == nil {
		begun.Fields = map[string]string{}
	}
	s := session(ctx, service.Spec(), begun.Fields)
	s.App, s.Prove = app.Fields, app.Prove
	now := date.Now(ctx)
	tokens, err := login.Finish(ctx, s, app, Callback(ctx), code, begun.Access, now)
	if err != nil {
		return nil, Explain(err)
	}
	maps.Copy(begun.Fields, tokens.Kept)
	s.Token = tokens.Access
	identity, err := service.Check(ctx, s)
	if err != nil {
		return nil, Explain(err)
	}
	sealed, err := (&secret{Access: tokens.Access, Refresh: tokens.Refresh}).seal(ctx)
	if err != nil {
		return nil, err
	}
	if handshake.ConnectorConnectionID == nil {
		connection := &models.ConnectorConnection{
			Connector: handshake.Connector, Name: titled(begun.Name, identity, service.Spec()), Identity: nullable(short(identity.Name, 255)), IdentityRef: nullable(short(identity.ID, 255)),
			Fields: db.NewJSON(begun.Fields), Secret: sealed, OwnApp: own, ClientID: &app.ClientID, Status: models.ConnectionActive,
			AccessUntil: known(tokens.Until), RenewUntil: lasting(tokens), RenewedAt: &now, CreatedBy: tenant.Author(ctx), ConnectorLinkID: handshake.ConnectorLinkID,
		}

		return connection, tenant.Create(ctx, connection)
	}

	connection, err := Connections(ctx).WhereEq("id", *handshake.ConnectorConnectionID).First(ctx)
	if err != nil {
		return nil, err
	}
	// The accounts that are read through it are of whoever connected first.
	if connection.IdentityRef != nil && identity.ID != "" && *connection.IdentityRef != identity.ID {
		return nil, api.Fail(http.StatusUnprocessableEntity, api.ConnectorOtherPerson, "This is another account of the service. Sign in with the one of this connection.",
			map[string]string{"identity": *connection.Identity})
	}

	return &connection, model.Update(ctx, &connection, db.Values{
		"secret": sealed, "own_app": own, "client_id": app.ClientID, "status": models.ConnectionActive, "error": nil, "error_reason": nil,
		"access_until": known(tokens.Until), "renew_until": lasting(tokens), "renewed_at": now, "identity": nullable(short(identity.Name, 255)), "fields": db.NewJSON(begun.Fields),
	})
}
