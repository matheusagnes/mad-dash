package connectors

import (
	"context"
	"net/http"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/connector"
	"app/models"
	"app/services"
	"app/tenant"
)

// AppOf is the app that people of the organization connect through: its own, or the one of
// the installation.
func AppOf(ctx context.Context, name string) (app *connector.App, own bool, err error) {
	stored, err := tenant.Query[models.ConnectorApp](ctx).WhereEq("app", name).First(ctx)
	if err == nil {
		kept, err := unseal(ctx, stored.Secret)
		if err != nil {
			return nil, true, err
		}

		return &connector.App{ClientID: stored.ClientID, ClientSecret: kept.Client, Fields: kept.Fields}, true, nil
	}
	if !db.IsNotFound(err) {
		return nil, false, err
	}
	if app := services.From(ctx).Settings.Connectors.Apps[name]; app != nil && app.ClientID != "" {
		return app, false, nil
	}

	return nil, false, api.Fail(http.StatusUnprocessableEntity, api.ConnectorNoApp, "Nobody registered an app at this service yet.", map[string]string{"app": name})
}

// AppState is what the studio knows of an app. It never has the secret.
type AppState struct {
	App string `json:"app"`
	// From is organization, installation or empty for none.
	From     string   `json:"from"`
	ClientID string   `json:"clientId"`
	Fields   []string `json:"fields"` // besides the client
	Callback string   `json:"callback"`
	// Public is whether the apps of the service have no secret.
	Public bool `json:"public"`
	// Connections are how many stop working when the app changes.
	Connections int `json:"connections"`
}

// Callback is where every service sends the browser back to. The page has the session of the
// person, and the address does not.
func Callback(ctx context.Context) string {
	return services.From(ctx).Settings.StudioURL + "/connectors/callback"
}

func StateOf(ctx context.Context, login *connector.OAuth) (*AppState, error) {
	state := &AppState{App: login.App, Fields: []string{}, Callback: Callback(ctx), Public: login.Public}
	for _, field := range login.AppFields {
		state.Fields = append(state.Fields, field.Name)
	}
	stored, err := tenant.Query[models.ConnectorApp](ctx).WhereEq("app", login.App).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return nil, err
	}
	if err == nil {
		state.From, state.ClientID = "organization", stored.ClientID
	} else if app := services.From(ctx).Settings.Connectors.Apps[login.App]; app != nil && app.ClientID != "" {
		state.From = "installation"
	}
	count, err := tenant.Query[models.ConnectorConnection](ctx).WhereIn("connector", connectorsOf(login.App)).Count(ctx)
	state.Connections = int(count)

	return state, err
}

func connectorsOf(app string) []string {
	var names []string
	for _, service := range connector.Every() {
		if spec := service.Spec(); spec.Auth.OAuth != nil && spec.Auth.OAuth.App == app {
			names = append(names, spec.Name)
		}
	}

	return names
}

// SaveApp registers the app of the organization. Without a secret, the one from before stays,
// but only for the same client: another one would get it.
func SaveApp(ctx context.Context, login *connector.OAuth, clientID, clientSecret string, fields map[string]string) error {
	clientID, clientSecret = strings.TrimSpace(clientID), strings.TrimSpace(clientSecret)
	stored, err := tenant.Query[models.ConnectorApp](ctx).WhereEq("app", login.App).First(ctx)
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	kept := &secret{Client: clientSecret, Fields: fields}
	if stored.ID != 0 && stored.ClientID == clientID {
		had, err := unseal(ctx, stored.Secret)
		if err == nil {
			if kept.Client == "" {
				kept.Client = had.Client
			}
			for name, value := range had.Fields {
				if kept.Fields[name] == "" {
					kept.Fields[name] = value
				}
			}
		}
	}
	failed := map[string][]string{}
	if clientID == "" {
		failed["clientId"] = []string{"required"}
	}
	if kept.Client == "" && !login.Public {
		failed["clientSecret"] = []string{"required"}
	}
	for _, field := range login.AppFields {
		if field.Required && kept.Fields[field.Name] == "" {
			failed["fields."+field.Name] = []string{"required"}
		}
	}
	if len(failed) > 0 {
		return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "The app needs its client and its secret.", failed)
	}
	sealed, err := kept.seal(ctx)
	if err != nil {
		return err
	}
	if stored.ID == 0 {
		return tenant.Create(ctx, &models.ConnectorApp{App: login.App, ClientID: clientID, Secret: sealed, CreatedBy: tenant.Author(ctx)})
	}

	return model.Update(ctx, &stored, db.Values{"client_id": clientID, "secret": sealed, "updated_at": date.Now(ctx)})
}

func ForgetApp(ctx context.Context, login *connector.OAuth) error {
	_, err := tenant.Query[models.ConnectorApp](ctx).WhereEq("app", login.App).Delete(ctx)

	return err
}
