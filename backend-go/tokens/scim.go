package tokens

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/tenant"
)

// scimPrefix makes a leaked token easy to recognize.
const scimPrefix = "mdscim_"

// IssueSCIM returns a token for the directory of the current organization, and the secret
// to hand over, which cannot be read again. Without days it does not expire.
func IssueSCIM(ctx context.Context, name string, days *int64) (*models.ScimToken, string, error) {
	var random [32]byte
	rand.Read(random[:])
	secret := scimPrefix + hex.EncodeToString(random[:])

	creator := tenant.UserID(ctx)
	token := &models.ScimToken{CreatedBy: &creator, Name: name, TokenPrefix: secret[:18], TokenHash: digest(secret)}
	if days != nil {
		expires := date.Now(ctx).AddDate(0, 0, int(*days))
		token.ExpiresAt = &expires
	}

	return token, secret, tenant.Create(ctx, token)
}

// SCIM returns the token a directory presented, with its organization, or nil when it
// does not work, whatever the reason.
func SCIM(r *web.Request) (*models.ScimToken, error) {
	secret := r.BearerToken()
	if !strings.HasPrefix(secret, scimPrefix) {
		return nil, nil
	}
	now := date.Now(r)
	token, err := tenant.Unscoped[models.ScimToken]("the token is what tells the organization").
		WhereEq("token_hash", digest(secret)).
		WhereNull("revoked_at").
		WhereRaw("(expires_at IS NULL OR expires_at > ?)", now).
		With("organization").
		First(r)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if token.Organization == nil || token.Organization.DeletedAt != nil {
		return nil, nil
	}

	return &token, model.Update(r, &token, db.Values{"last_used_at": now})
}
