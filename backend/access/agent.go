package access

import (
	"context"
	"fmt"
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/api"
	"app/models"
	"app/services"
	"app/tenant"
	"app/tokens"
)

// Agent lets in a program, as the person who made its token and only in the organization
// of the token. It has the access that the person has now, and none when they left.
type Agent struct{}

type agentKey struct{}

// FirstScopes are what a program asks for when nobody tells it more. The person can add the
// others when they connect it.
const FirstScopes = "read write"

// AgentsPath is where MCP answers.
const AgentsPath = "/mcp/v1"

// AgentsMetadata is where a program finds who gives it a token.
const AgentsMetadata = "/.well-known/oauth-protected-resource"

// Challenge tells a program how to get a token that works.
func Challenge(ctx context.Context, problem, scopes string) string {
	return fmt.Sprintf(`Bearer realm="mcp", error=%q, scope=%q, resource_metadata=%q`,
		problem, scopes, services.From(ctx).Settings.AgentsURL+AgentsMetadata+AgentsPath)
}

// AgentToken is the one a program presented.
func AgentToken(ctx context.Context) *models.AgentToken {
	return ctx.Value(agentKey{}).(*models.AgentToken)
}

func (Agent) Handle(r *web.Request, next web.Next) *web.Response {
	if services.From(r).Settings.Demo {
		return web.Fail(api.Fail(http.StatusForbidden, api.AuthForbidden, "This channel is unavailable in the demonstration."))
	}
	token, err := tokens.Agent(r)
	if err != nil {
		return web.Fail(err)
	}
	// Why it does not work is not said: it would help who is guessing.
	unknown := web.Fail(api.Fail(http.StatusUnauthorized, api.AuthUnauthenticated, "Invalid or expired MCP token.")).
		WithHeader("WWW-Authenticate", Challenge(r, "invalid_token", FirstScopes))
	if token == nil || token.Creator.DeactivatedAt != nil {
		return unknown
	}
	token.Creator.OnlyIn = token.OrganizationID
	membership, err := Memberships(token.Creator).First(r)
	if db.IsNotFound(err) {
		return unknown
	}
	if err != nil {
		return web.Fail(err)
	}
	if membership.External || token.Scopes != nil && !membership.ConnectsPrograms() {
		return unknown
	}
	if err := enters(r, token.Creator, &membership); err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, token, db.Values{"last_used_at": date.Now(r)}); err != nil {
		return web.Fail(err)
	}

	ctx := tenant.WithMembership(context.WithValue(r.Context(), agentKey{}, token), &membership)
	person := auth.Via(func(*web.Request) (*models.User, error) { return token.Creator, nil })

	return person.Handle(r.WithContext(ctx), next)
}
