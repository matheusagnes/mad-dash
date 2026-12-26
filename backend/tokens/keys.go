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

const keyPrefix = "mdkey_"

// IssueKey makes a key and its account, and returns the secret, which cannot be read
// again. Without scopes it may do all that the role does, and without days it does not expire.
func IssueKey(ctx context.Context, name string, role models.Role, scopes []string, days *int64) (*models.APIKey, string, error) {
	var random [32]byte
	rand.Read(random[:])
	secret := keyPrefix + hex.EncodeToString(random[:])
	now, home := date.Now(ctx), tenant.Organization(ctx)

	// The address only has to be of nobody: that domain cannot exist.
	account := &models.User{
		Name: name, Email: "key-" + strings.ToLower(rand.Text()) + "@keys.invalid", Service: true, CurrentOrganizationID: &home.ID, Locale: "en",
	}
	key := &models.APIKey{CreatedBy: tenant.Author(ctx), Prefix: secret[:14], Hash: digest(secret)}
	if scopes != nil {
		key.Scopes = new(db.NewJSON(scopes))
	}
	if days != nil {
		key.ExpiresAt = new(now.AddDate(0, 0, int(*days)))
	}
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, account); err != nil {
			return err
		}
		key.UserID = account.ID
		if err := tenant.Create(ctx, &models.Membership{UserID: account.ID, Role: role, JoinedAt: &now}); err != nil {
			return err
		}

		return tenant.Create(ctx, key)
	})
	key.User = account

	return key, secret, err
}

// RevokeKey ends a key. Its account stays turned off, for what it made to have an author.
func RevokeKey(ctx context.Context, key *models.APIKey) error {
	now := date.Now(ctx)

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Update(ctx, key, db.Values{"revoked_at": now}); err != nil {
			return err
		}
		// Its groups and rows go with the membership.
		if _, err := tenant.Query[models.AccessGrant](ctx).WhereEq("user_id", key.UserID).Delete(ctx); err != nil {
			return err
		}
		if _, err := tenant.Query[models.Membership](ctx).WhereEq("user_id", key.UserID).Delete(ctx); err != nil {
			return err
		}
		// They would go on telling somebody what happens here.
		if _, err := tenant.Query[models.Webhook](ctx).WhereEq("created_by", key.UserID).Delete(ctx); err != nil {
			return err
		}
		_, err := model.Query[models.User]().WhereEq("id", key.UserID).Update(ctx, db.Values{"deactivated_at": now})

		return err
	})
}

// byKey returns the account of the key a request came with, or nil when it does not work,
// whatever the reason.
func byKey(r *web.Request, secret string) (*models.User, error) {
	now := date.Now(r)
	key, err := tenant.Unscoped[models.APIKey]("the key is what tells the organization").
		WhereEq("hash", digest(secret)).
		WhereNull("revoked_at").
		WhereRaw("(expires_at IS NULL OR expires_at > ?)", now).
		With("user").
		First(r)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	key.User.OnlyIn, key.User.KeyID = key.OrganizationID, key.ID
	if key.Scopes != nil {
		key.User.Scopes = key.Scopes.V
	}
	if key.LastUsedAt == nil || now.Sub(*key.LastUsedAt) >= touchEvery {
		err = model.Update(r, &key, db.Values{"last_used_at": now})
	}

	return key.User, err
}
