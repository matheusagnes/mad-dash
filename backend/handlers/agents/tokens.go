// Package agents is where the programs of a customer come in, through MCP, and the screen
// where an administrator gives them a token.
package agents

import (
	"context"
	"net/http"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/access"
	"app/api"
	"app/appearance"
	"app/audit"
	"app/input"
	"app/models"
	"app/services"
	"app/tenant"
	"app/tokens"
	"app/tools"
)

// ShowConfig has what a client needs to connect, but for the secret.
func ShowConfig(r *web.Request) *web.Response { return api.OK(configOf(r, tenant.Organization(r))) }

type config struct {
	URL          string       `json:"url"`
	Organization organization `json:"organization"`
	Transport    string       `json:"transport"`
	// Everyone tells whether who is not an administrator may connect programs too.
	Everyone bool `json:"everyone"`
}

type organization struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

func configOf(ctx context.Context, home *models.Organization) config {
	return config{services.From(ctx).Settings.AgentsURL + access.AgentsPath, organization{home.ULID, home.Name}, "http", home.Programs().Everyone}
}

// UpdateConfig chooses who may connect a program with their account.
func UpdateConfig(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r, input.F("everyone", "required|boolean"))
	if err != nil {
		return web.Fail(err)
	}
	everyone := data.Bool("everyone")
	home := tenant.Organization(r)
	err = audit.Change(r, models.KeyChanged, audit.Subject{Kind: audit.Key}, audit.Details{"type": "mcp", "everyone": everyone}, func(ctx context.Context) error {
		home, err = appearance.Change(ctx, func(_ context.Context, organization *models.Organization) error {
			return organization.ConnectPrograms(models.Programs{Everyone: everyone})
		})

		return err
	})
	if err != nil {
		return web.Fail(err)
	}

	return api.OK(configOf(r, home))
}

// IndexTools lists what a token may allow.
func IndexTools(*web.Request) *web.Response {
	type tool struct {
		Name        string      `json:"name"`
		Description string      `json:"description"`
		Minimum     models.Role `json:"minimumRole"`
		Destructive bool        `json:"destructive"`
		Scope       tools.Scope `json:"scope"`
	}
	all := make([]tool, len(tools.All))
	for i, t := range tools.All {
		all[i] = tool{t.Name, t.Description, t.Minimum, t.Destructive, t.Scope()}
	}

	return api.OK(struct {
		Tools    []tool   `json:"tools"`
		Defaults []string `json:"defaultAllowed"`
	}{all, tools.Defaults()})
}

func IndexTokens(r *web.Request) *web.Response {
	found, err := tenant.Readable(r, tenant.Query[models.AgentToken](r).WhereNull("revoked_at").With("creator").OrderByDesc("id"))
	if err != nil {
		return web.Fail(err)
	}
	shown := make([]models.AgentTokenSummary, len(found))
	for i := range found {
		shown[i] = found[i].Summary(tenant.UserID(r))
	}

	return api.OK(shown)
}

func named(token string) audit.Subject { return audit.Subject{Kind: audit.Key, Name: token} }

// allowed is nil for the default ones.
func allowed(data input.Data) *db.JSON[[]string] {
	if value, _ := data.Get("allowedTools"); value == nil {
		return nil
	}
	chosen := []string{}
	for _, name := range data.Strings("allowedTools") {
		if !slices.Contains(chosen, name) {
			chosen = append(chosen, name)
		}
	}

	return new(db.NewJSON(chosen))
}

// StoreToken is the only answer with the secret.
func StoreToken(r *web.Request) *web.Response {
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "required|string|max:80"),
		input.F("allowedTools", "sometimes|nullable|array"),
		input.F("allowedTools.*", "string", input.In(tools.Names()...)),
		input.F("ttlDays", "sometimes|nullable|integer|min:1|max:3650"),
	)
	if err != nil {
		return web.Fail(err)
	}
	var token *models.AgentToken
	var secret string
	err = audit.Change(r, models.KeyCreated, named(data.String("name")), audit.Details{"type": "mcp"}, func(ctx context.Context) error {
		token, secret, err = tokens.IssueAgent(ctx, data.String("name"), allowed(data), data.IntOrNil("ttlDays"))

		return err
	})
	if err != nil {
		return web.Fail(err)
	}
	token.Creator = r.User[models.User]()

	return api.Created(struct {
		models.AgentTokenSummary
		Token string `json:"token"`
	}{token.Summary(tenant.UserID(r)), secret})
}

func UpdateToken(r *web.Request) *web.Response {
	token, err := find(r, true)
	if err != nil {
		return web.Fail(err)
	}
	data, err := input.Read(r)
	if err != nil {
		return web.Fail(err)
	}
	data, err = data.Validate(r,
		input.F("name", "sometimes|string|max:80"),
		input.F("allowedTools", "sometimes|nullable|array"),
		input.F("allowedTools.*", "string", input.In(tools.Names()...)),
	)
	if err != nil {
		return web.Fail(err)
	}
	if token.Scopes != nil {
		return web.Fail(api.NotFound()) // the person chose what it may do
	}
	changes := db.Values{}
	if data.Has("name") {
		changes["name"] = data.String("name")
	}
	if data.Has("allowedTools") {
		changes["allowed_tools"] = allowed(data)
	}
	if len(changes) > 0 {
		err := audit.Change(r, models.KeyChanged, named(token.Name), audit.Details{"type": "mcp"}, func(ctx context.Context) error {
			return model.Update(ctx, token, changes)
		})
		if err != nil {
			return web.Fail(err)
		}
	}

	return api.OK(token.Summary(tenant.UserID(r)))
}

// DestroyToken is for administrators, and for who connected the program.
func DestroyToken(r *web.Request) *web.Response {
	token, err := find(r, true)
	if err != nil {
		return web.Fail(err)
	}
	mine := token.Scopes != nil && token.CreatedBy != nil && *token.CreatedBy == tenant.UserID(r)
	if !mine && !tenant.Role(r).Includes(models.Admin) {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "This action requires the admin role.",
			map[string]models.Role{"requiredRole": models.Admin, "role": tenant.Role(r)}))
	}
	err = audit.Change(r, models.KeyRevoked, named(token.Name), audit.Details{"type": "mcp"}, func(ctx context.Context) error {
		return model.Update(ctx, token, db.Values{"revoked_at": date.Now(ctx)})
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.NoContent()
}

// IndexCalls is what was done with a token, also after it was revoked. What the agent asked
// may name content that not everybody sees, so it is only for administrators and for who
// made the token.
func IndexCalls(r *web.Request) *web.Response {
	token, err := find(r, false)
	if err != nil {
		return web.Fail(err)
	}
	if mine := token.CreatedBy != nil && *token.CreatedBy == tenant.UserID(r); !mine && !tenant.Role(r).Includes(models.Admin) {
		return web.Fail(api.NotFound())
	}
	calls, err := tenant.Query[models.AgentCall](r).WhereEq("token_id", token.ID).OrderByDesc("id").Limit(50).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	type call struct {
		models.AgentCall
		CreatedAt *string `json:"createdAt"`
	}
	shown := make([]call, len(calls))
	for i := range calls {
		shown[i] = call{calls[i], api.Time(&calls[i].CreatedAt)}
	}

	return api.OK(shown)
}

func find(r *web.Request, working bool) (*models.AgentToken, error) {
	id, err := r.PathInt("id")
	if err != nil {
		return nil, api.NotFound()
	}
	query := tenant.Query[models.AgentToken](r).WhereEq("id", id)
	if working {
		query = query.WhereNull("revoked_at")
	}
	token, err := query.With("creator").First(r)
	if db.IsNotFound(err) {
		return nil, api.NotFound()
	}

	return &token, err
}
