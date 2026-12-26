package tokens

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/tenant"
)

const agentPrefix = "mdmcp_"

// IssueAgent returns a token for a program to act as the person who asks, and the secret,
// which cannot be read again. Without tools it allows the ones that take nothing away, and
// without days it does not expire.
func IssueAgent(ctx context.Context, name string, tools *db.JSON[[]string], days *int64) (*models.AgentToken, string, error) {
	secret := Secret(agentPrefix)
	token := &models.AgentToken{
		CreatedBy: new(tenant.UserID(ctx)), Name: name, TokenPrefix: secret[:14], TokenHash: Digest(secret), AllowedTools: tools,
	}
	if days != nil {
		token.ExpiresAt = new(date.Now(ctx).AddDate(0, 0, int(*days)))
	}

	return token, secret, tenant.Create(ctx, token)
}

// IssueConnection is IssueAgent for a program that a person connected, which may do what the
// scopes say.
func IssueConnection(ctx context.Context, user int64, name string, scopes db.JSON[[]string], until time.Time) (*models.AgentToken, string, error) {
	secret := Secret(agentPrefix)
	token := &models.AgentToken{
		CreatedBy: &user, Name: name, TokenPrefix: secret[:14], TokenHash: Digest(secret), Scopes: &scopes, ExpiresAt: &until,
	}

	return token, secret, tenant.Create(ctx, token)
}

// Renew changes the secret of a connection. The one before stops working.
func Renew(ctx context.Context, token *models.AgentToken, until time.Time) (string, error) {
	secret := Secret(agentPrefix)

	return secret, model.Update(ctx, token, db.Values{"token_prefix": secret[:14], "token_hash": Digest(secret), "expires_at": until})
}

// Secret is a new one, which says what it is for.
func Secret(prefix string) string {
	var random [32]byte
	rand.Read(random[:])

	return prefix + hex.EncodeToString(random[:])
}

// Agent returns the token a program presented, with who made it, or nil when it does not
// work, whatever the reason.
func Agent(r *web.Request) (*models.AgentToken, error) {
	secret := r.BearerToken()
	if !strings.HasPrefix(secret, agentPrefix) {
		return nil, nil
	}
	token, err := tenant.Unscoped[models.AgentToken]("the token is what tells the organization").
		WhereEq("token_hash", Digest(secret)).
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
