package tokens

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/models"
	"app/tenant"
)

const agentPrefix = "mdmcp_"

// IssueAgent returns a token for a program to act as the person who asks, and the secret,
// which cannot be read again. Without tools it allows the ones that take nothing away, and
// without days it does not expire.
func IssueAgent(ctx context.Context, name string, tools *db.JSON[[]string], days *int64) (*models.AgentToken, string, error) {
	var random [32]byte
	rand.Read(random[:])
	secret := agentPrefix + hex.EncodeToString(random[:])

	token := &models.AgentToken{
		CreatedBy: new(tenant.UserID(ctx)), Name: name, TokenPrefix: secret[:14], TokenHash: digest(secret), AllowedTools: tools,
	}
	if days != nil {
		token.ExpiresAt = new(date.Now(ctx).AddDate(0, 0, int(*days)))
	}

	return token, secret, tenant.Create(ctx, token)
}

// Agent returns the token a program presented, with who made it, or nil when it does not
// work, whatever the reason.
func Agent(r *web.Request) (*models.AgentToken, error) {
	secret := r.BearerToken()
	if !strings.HasPrefix(secret, agentPrefix) {
		return nil, nil
	}
	token, err := tenant.Unscoped[models.AgentToken]("the token is what tells the organization").
		WhereEq("token_hash", digest(secret)).
		WhereNull("revoked_at").
		WhereRaw("(expires_at IS NULL OR expires_at > ?)", date.Now(r)).
		With("creator").
		First(r)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if token.Creator == nil {
		return nil, nil
	}

	return &token, nil
}
