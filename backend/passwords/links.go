package passwords

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/mails"
	"app/models"
	"app/services"
	"app/tokens"
)

const (
	linkLasts = time.Hour
	// mostLinks work at the same time. A new one does not end the ones before, or anybody
	// could spoil the link of somebody else by asking for another.
	mostLinks = 3
)

// SendLink sends a link to whoever has the address and a password to change. It runs in the
// queue, so that the answer takes the same time whether there is such an account or not.
type SendLink struct{ Email string }

func (j SendLink) Handle(ctx context.Context) error {
	// Two accounts whose addresses only differ in the case may be of two people: each one is
	// told in their own.
	found, err := model.Query[models.User]().WhereRaw("LOWER(email) = ?", strings.ToLower(j.Email)).Get(ctx)
	if err != nil {
		return err
	}
	for i := range found {
		if err := send(ctx, &found[i]); err != nil {
			return err
		}
	}

	return nil
}

func mayChoose(user *models.User) bool {
	return user.HasPassword() && !user.Service && user.DeactivatedAt == nil && user.DemoExpiresAt == nil
}

func send(ctx context.Context, user *models.User) error {
	if !mayChoose(user) {
		return nil
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx)
		working, err := model.Query[models.PasswordLink]().WhereEq("user_id", user.ID).Where("expires_at", ">", now).Count(ctx)
		if err != nil || working >= mostLinks {
			return err
		}
		secret := rand.Text() + rand.Text()
		if err := model.Create(ctx, &models.PasswordLink{UserID: user.ID, TokenHash: digest(secret), ExpiresAt: now.Add(linkLasts)}); err != nil {
			return err
		}

		// What is after # reaches no server, so the secret is in no log.
		return mails.ChoosePassword(ctx, user, services.From(ctx).Settings.StudioURL+"/redefinir-senha#token="+secret, linkLasts)
	})
}

// UseLink gives the person of a link a new password.
func UseLink(ctx context.Context, secret, password string) (*models.User, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) (*models.User, error) {
		invalid := api.Fail(http.StatusUnprocessableEntity, api.AuthResetInvalid, "This link was used or is too old.")
		link, err := model.Query[models.PasswordLink]().WhereEq("token_hash", digest(secret)).
			Where("expires_at", ">", date.Now(ctx)).With("user").LockForUpdate().First(ctx)
		if db.IsNotFound(err) {
			return nil, invalid
		}
		if err != nil {
			return nil, err
		}
		if link.User == nil || !mayChoose(link.User) {
			return nil, invalid
		}
		// Only one of two requests with the same link finds it to delete.
		gone, err := model.Query[models.PasswordLink]().WhereEq("id", link.ID).Delete(ctx)
		if err != nil {
			return nil, err
		}
		if gone == 0 {
			return nil, invalid
		}
		// Whoever has the link reads the emails of the address.
		now := date.Now(ctx)
		link.User.EmailVerifiedAt = &now

		return link.User, Set(ctx, link.User, password, 0)
	})
}

// Set stores a new password, and ends what the old one opened: every session but keep, and
// the links to choose another.
func Set(ctx context.Context, user *models.User, password string, keep int64) error {
	if err := user.SetPassword(ctx, password); err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := tokens.RevokeOthers(ctx, user.ID, keep); err != nil {
			return err
		}
		if _, err := model.Query[models.PasswordLink]().WhereEq("user_id", user.ID).Delete(ctx); err != nil {
			return err
		}

		return model.Save(ctx, user)
	})
}

// PruneLinks forgets the ones that do not work any more.
func PruneLinks(ctx context.Context) error {
	_, err := model.Query[models.PasswordLink]().Where("expires_at", "<=", date.Now(ctx)).Delete(ctx)

	return err
}

func digest(secret string) string {
	sum := sha256.Sum256([]byte(secret))

	return hex.EncodeToString(sum[:])
}
