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
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"app/api"
	"app/appearance"
	"app/engine/ordered"
	"app/mails"
	"app/models"
	"app/passkeys"
	"app/services"
	"app/tokens"
)

const (
	linkLasts    = time.Hour
	renewalLasts = 10 * time.Minute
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
		if err := model.Create(ctx, &models.PasswordLink{UserID: user.ID, TokenHash: digest(secret), Emailed: true, ExpiresAt: now.Add(linkLasts)}); err != nil {
			return err
		}

		from, err := appearance.DoorstepMail(ctx)
		if err != nil {
			return err
		}

		// What is after # reaches no server, so the secret is in no log.
		return mails.ChoosePassword(ctx, from, user, services.From(ctx).Settings.StudioURL+"/redefinir-senha#token="+secret, linkLasts)
	})
}

// Expired tells whether the password of a person is too old to open anything but a new one.
func Expired(ctx context.Context, user *models.User) bool {
	limit := services.From(ctx).Settings.Passwords.MaxAge
	since := user.CreatedAt
	if user.PasswordChangedAt != nil {
		since = *user.PasswordChangedAt
	}

	return limit > 0 && date.Now(ctx).Sub(since) >= limit
}

// Renewal is the secret of a link for who just proved that they know the old password. It
// goes in the answer, and not in an email.
func Renewal(ctx context.Context, user *models.User) (string, error) {
	secret := rand.Text() + rand.Text()

	return secret, model.Create(ctx, &models.PasswordLink{UserID: user.ID, TokenHash: digest(secret), ExpiresAt: date.Now(ctx).Add(renewalLasts)})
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
		// Whoever has the link reads the emails of the address, unless it was a renewal.
		if link.Emailed {
			// Somebody else could have made the account with this address, and left a passkey.
			if link.User.EmailVerifiedAt == nil {
				if err := passkeys.Forget(ctx, link.User.ID); err != nil {
					return nil, err
				}
			}
			now := date.Now(ctx)
			link.User.EmailVerifiedAt = &now
		}

		return link.User, Set(ctx, link.User, password, 0)
	})
}

// Set stores a new password, and ends what the old one opened: every session but keep, and
// the links to choose another.
func Set(ctx context.Context, user *models.User, password string, keep int64) error {
	if services.From(ctx).Settings.Passwords.MaxAge > 0 && user.HasPassword() && hash.From(ctx).CheckLogin(password, user.Password) {
		same := &ordered.Map{}
		same.Set("password", []any{"different"})

		return api.Invalid(same)
	}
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
