// Package connectors shows and changes the accounts of other services that are read here.
package connectors

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/web"

	"app/api"
	"app/connectors"
	"app/engine/connector"
	"app/input"
	"app/models"
	"app/ready"
)

type offered struct {
	Name     string             `json:"name"`
	Title    string             `json:"title"`
	Category connector.Category `json:"category"`
	Docs     string             `json:"docs"`
	Ends     *string            `json:"ends"` // the day when the API of the service stops
	// App is what has to be registered at the service, or null for a service with a key.
	App *string `json:"app"`
	// Ready is whether somebody can connect now.
	Ready bool `json:"ready"`
	// Board is whether there is a dashboard to make for its accounts.
	Board   bool              `json:"board"`
	Fields  []connector.Field `json:"fields"`
	Options []connector.Field `json:"options"`
	// Explores is whether the person says what the tables are.
	Explores bool     `json:"explores"`
	Samples  []sample `json:"samples"`
	// Takes is whether it takes the rows of a card, and gives none.
	Takes bool `json:"takes"`
	// WritesToo is whether its permission also lets somebody change things there.
	WritesToo bool  `json:"writesToo"`
	Rhythms   []int `json:"rhythms"`
}

// sample is where one of the lists of a service is, to begin from.
type sample struct {
	Name    string         `json:"name"`
	Title   string         `json:"title"`
	Options map[string]any `json:"options"`
}

// Index lists what can be connected.
func Index(r *web.Request) *web.Response {
	shown, err := offer(r, connector.Every())
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shown)
}

func offer(ctx context.Context, services []connector.Connector) ([]offered, error) {
	language, err := connectors.Language(ctx)
	if err != nil {
		return nil, err
	}
	shown := make([]offered, len(services))
	for i, service := range services {
		spec := service.Spec()
		one := offered{
			Name: spec.Name, Title: spec.Title, Category: spec.Category, Docs: spec.Docs, Ready: true, Board: ready.Has(spec.Name), Fields: fields(spec.Auth.Fields), Options: fields(spec.Options),
			Rhythms: slices.DeleteFunc(slices.Clone(connectors.Rhythms), func(hours int) bool { return hours < spec.Hours }),
		}
		_, one.Explores = service.(connector.Explorer)
		_, one.Takes = service.(connector.Destination)
		one.Samples = make([]sample, len(spec.Samples))
		for i, given := range spec.Samples {
			one.Samples[i] = sample{given.Name, connector.Title(given.Name, language), given.Options}
		}
		if spec.Ends != "" {
			one.Ends = &spec.Ends
		}
		if login := spec.Auth.OAuth; login != nil {
			state, err := connectors.StateOf(ctx, login)
			if err != nil {
				return nil, err
			}
			one.App, one.Ready, one.WritesToo = &login.App, state.From != "", login.WritesToo
		}
		shown[i] = one
	}

	return shown, nil
}

func fields(list []connector.Field) []connector.Field {
	shown := make([]connector.Field, len(list))
	for i, field := range list {
		if shown[i] = field; field.Choices == nil {
			shown[i].Choices = []string{}
		}
	}

	return shown
}

// IndexApps lists what the organization can register at the services.
func IndexApps(r *web.Request) *web.Response {
	shown := []*connectors.AppState{}
	for _, service := range connector.Every() {
		login := service.Spec().Auth.OAuth
		if login == nil || slices.ContainsFunc(shown, func(s *connectors.AppState) bool { return s.App == login.App }) {
			continue
		}
		state, err := connectors.StateOf(r, login)
		if err != nil {
			return web.Fail(err)
		}
		shown = append(shown, state)
	}

	return api.OK(shown)
}

func UpdateApp(r *web.Request) *web.Response {
	login := connector.OAuthOf(r.PathValue("app"))
	if login == nil {
		return web.Fail(api.NotFound())
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("clientId", "required|string|max:255"),
		input.F("clientSecret", "sometimes|nullable|string|max:1000"),
		input.F("fields", "sometimes|nullable|array"),
		input.F("fields.*", "nullable|string|max:1000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	more := map[string]string{}
	for _, field := range login.AppFields {
		if value := data.String("fields." + field.Name); value != "" {
			more[field.Name] = value
		}
	}
	if err := connectors.SaveApp(r, login, data.String("clientId"), data.String("clientSecret"), more); err != nil {
		return web.Fail(err)
	}
	state, err := connectors.StateOf(r, login)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(state)
}

func DestroyApp(r *web.Request) *web.Response {
	login := connector.OAuthOf(r.PathValue("app"))
	if login == nil {
		return web.Fail(api.NotFound())
	}
	if err := connectors.ForgetApp(r, login); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func IndexConnections(r *web.Request) *web.Response {
	found, err := connectors.Connections(r).OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	counts, err := connectors.Counts(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.ConnectorConnectionSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary(counts[found[i].ID])
	}

	return api.OK(shown)
}

func one(r *web.Request, connection *models.ConnectorConnection, status int) *web.Response {
	counts, err := connectors.Counts(r)
	if err != nil {
		return web.Fail(err)
	}
	shown := connection.Summary(counts[connection.ID])
	if status == http.StatusCreated {
		return api.Created(shown)
	}

	return api.OK(shown)
}

// typed are the fields of a connection. Nil is for a request without them.
func typed(data input.Data, spec *connector.Spec) map[string]string {
	if !data.Has("fields") {
		return nil
	}
	values := map[string]string{}
	for _, field := range spec.Auth.Fields {
		if data.Has("fields." + field.Name) {
			values[field.Name] = data.String("fields." + field.Name)
		}
	}

	return values
}

// StoreConnection connects with a key.
func StoreConnection(r *web.Request) *web.Response {
	service, data, err := begin(r)
	if err != nil {
		return web.Fail(err)
	}
	connection, err := connectors.Connect(r, nil, service, data.String("name"), typed(data, service.Spec()))
	if err != nil {
		return web.Fail(err)
	}

	return one(r, connection, http.StatusCreated)
}

func begin(r *web.Request, more ...input.Field) (connector.Connector, input.Data, error) {
	data, err := input.Read(r)
	if err != nil {
		return nil, data, err
	}
	data, err = data.Validate(r, append([]input.Field{
		input.F("connector", "required|string|max:40"),
		input.F("name", "sometimes|nullable|string|max:120"),
		input.F("fields", "sometimes|nullable|array"),
		input.F("fields.*", "nullable|string|max:20000"),
	}, more...)...)
	if err != nil {
		return nil, data, err
	}
	service, err := connectors.Of(data.String("connector"))

	return service, data, err
}

// StartLogin gives the address where the person signs in to the service.
func StartLogin(r *web.Request) *web.Response {
	service, data, err := begin(r, input.F("connection", "sometimes|nullable|string|max:26"))
	if err != nil {
		return web.Fail(err)
	}
	var again *models.ConnectorConnection
	if ulid := data.String("connection"); ulid != "" {
		if again, err = connectors.FindConnection(r, ulid); err != nil {
			return web.Fail(err)
		}
		if again.Connector != service.Spec().Name {
			return web.Fail(api.NotFound())
		}
	}
	address, err := connectors.Begin(r, nil, service, again, data.String("name"), typed(data, service.Spec()))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(map[string]string{"url": address})
}

// FinishLogin is what the page that the service sends the browser back to calls, with the
// session of whoever is there.
func FinishLogin(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("state", "required|string|max:200"), input.F("code", "sometimes|nullable|string|max:4000"))
	if err != nil {
		return web.Fail(err)
	}
	connection, err := connectors.Finish(r, nil, data.String("state"), data.String("code"))
	if err != nil {
		return web.Fail(err)
	}

	return one(r, connection, http.StatusOK)
}

func UpdateConnection(r *web.Request) *web.Response {
	connection, err := connectors.FindConnection(r, r.PathValue("connection"))
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "sometimes|required|string|max:120"),
		input.F("fields", "sometimes|array"),
		input.F("fields.*", "nullable|string|max:20000"),
	)
	if err != nil {
		return web.Fail(err)
	}
	service, err := connectors.Of(connection.Connector)
	if err != nil {
		return web.Fail(err)
	}
	if err := connectors.Edit(r, connection, data.StringOrNil("name"), typed(data, service.Spec())); err != nil {
		return web.Fail(err)
	}

	return one(r, connection, http.StatusOK)
}

func DestroyConnection(r *web.Request) *web.Response {
	connection, err := connectors.FindConnection(r, r.PathValue("connection"))
	if err != nil {
		return web.Fail(err)
	}
	if err := connectors.Disconnect(r, connection); err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

func CheckConnection(r *web.Request) *web.Response {
	connection, err := connectors.FindConnection(r, r.PathValue("connection"))
	if err != nil {
		return web.Fail(err)
	}
	if err := connectors.Check(r, connection); err != nil {
		return web.Fail(err)
	}

	return one(r, connection, http.StatusOK)
}

type account struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Timezone string `json:"timezone"`
}

func shownAccounts(found []connector.Account) []account {
	shown := make([]account, len(found))
	for i, one := range found {
		shown[i] = account{one.ID, one.Name, one.Currency, one.Timezone}
	}

	return shown
}

// Available lists the accounts that a connection opens.
func Available(r *web.Request) *web.Response {
	connection, err := connectors.FindConnection(r, r.PathValue("connection"))
	if err != nil {
		return web.Fail(err)
	}
	found, err := connectors.Available(r, connection)
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(shownAccounts(found))
}

// Explore shows the beginning of what somebody points at, for them to choose the columns.
func Explore(r *web.Request) *web.Response {
	connection, err := connectors.FindConnection(r, r.PathValue("connection"))
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	preview, err := connectors.Explore(r, connection, options(data, "options"))
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(preview)
}
