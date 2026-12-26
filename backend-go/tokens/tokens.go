// Package tokens reads and issues the access tokens of the PHP backend, so that nobody
// has to sign in again after the switch: "<id>|<secret>", with the sha256 of the secret
// in personal_access_tokens.
package tokens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

// owner is how PHP names the user model in the table.
const owner = `App\Models\User`

// User returns who sent the request, or nil for a token that does not exist, expired
// or belongs to someone who is gone.
func User(r *web.Request) (*models.User, error) {
	token, err := find(r)
	if token == nil || err != nil {
		return nil, err
	}
	if token.TokenableType != owner || token.ExpiresAt != nil && !token.ExpiresAt.After(date.Now(r)) {
		return nil, nil
	}
	user, err := model.Find[models.User](r, token.TokenableID)
	if err != nil {
		return auth.Found(&user, err)
	}

	if token.Abilities != everything {
		if _, err := fmt.Sscanf(token.Abilities, onlyIn, &user.OnlyIn); err != nil || user.OnlyIn == 0 {
			return nil, nil
		}
	}

	return &user, model.Update(r, token, db.Values{"last_used_at": date.Now(r)})
}

// What a session may do, as it is stored.
const (
	everything = `["*"]`
	onlyIn     = `["organization:%d"]`
)

// Issue returns the token to hand over. It cannot be read again later.
func Issue(ctx context.Context, user *models.User, name string) (string, error) {
	return issue(ctx, user, name, everything, nil)
}

// IssueUntil is Issue for a session that ends by itself.
func IssueUntil(ctx context.Context, user *models.User, name string, end time.Time) (string, error) {
	return issue(ctx, user, name, everything, &end)
}

// IssueIn is Issue for a session that only works in one organization.
func IssueIn(ctx context.Context, user *models.User, name string, organization int64) (string, error) {
	return issue(ctx, user, name, fmt.Sprintf(onlyIn, organization), nil)
}

func issue(ctx context.Context, user *models.User, name, abilities string, end *time.Time) (string, error) {
	secret := rand.Text() + rand.Text()
	secret = secret[:40]
	secret += fmt.Sprintf("%08x", crc32.ChecksumIEEE([]byte(secret)))

	token := models.AccessToken{
		TokenableType: owner,
		TokenableID:   user.ID,
		Name:          name,
		Token:         digest(secret),
		Abilities:     abilities,
		ExpiresAt:     end,
	}
	if err := model.Create(ctx, &token); err != nil {
		return "", err
	}

	return strconv.FormatInt(token.ID, 10) + "|" + secret, nil
}

// Revoke ends the session the request came with.
func Revoke(r *web.Request) error {
	token, err := find(r)
	if token == nil || err != nil {
		return err
	}

	return model.Delete(r, token)
}

// RevokeAll ends every session of a person.
func RevokeAll(ctx context.Context, user int64) error {
	_, err := model.Query[models.AccessToken]().WhereEq("tokenable_id", user).Delete(ctx)

	return err
}

// RevokeIn ends the sessions of a person that only work in one organization.
func RevokeIn(ctx context.Context, user, organization int64) error {
	_, err := model.Query[models.AccessToken]().WhereEq("tokenable_id", user).WhereEq("abilities", fmt.Sprintf(onlyIn, organization)).Delete(ctx)

	return err
}

func find(r *web.Request) (*models.AccessToken, error) {
	id, secret, numbered := strings.Cut(r.BearerToken(), "|")
	query := model.Query[models.AccessToken]()
	if numbered {
		key, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, nil
		}
		query = query.WhereEq("id", key)
	} else {
		if id == "" {
			return nil, nil
		}
		secret = id
		query = query.WhereEq("token", digest(secret))
	}

	token, err := query.First(r)
	if err != nil {
		return auth.Found(&token, err)
	}
	if subtle.ConstantTimeCompare([]byte(token.Token), []byte(digest(secret))) != 1 {
		return nil, nil
	}

	return &token, nil
}

func digest(secret string) string {
	sum := sha256.Sum256([]byte(secret))

	return hex.EncodeToString(sum[:])
}
