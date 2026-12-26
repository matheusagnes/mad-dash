// Package factors is the second step of signing in with a password: a code of an app on the
// phone, or a recovery code when the phone is gone.
package factors

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/tenant"
)

// spares is how many recovery codes a person has.
const spares = 10

// ErrOn refuses to begin again when there is one already.
var ErrOn = errors.New("the second factor is on")

// Of is the one that a person confirmed, or nil.
func Of(ctx context.Context, user int64) (*models.SecondFactor, error) {
	return first(ctx, model.Query[models.SecondFactor]().WhereEq("user_id", user).WhereNotNull("confirmed_at"))
}

func first(ctx context.Context, query *model.Builder[models.SecondFactor]) (*models.SecondFactor, error) {
	found, err := query.First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &found, err
}

// Applies tells whether a person in this session answers for their own second factor. At the
// identity provider of a company that is up to the provider, and a key has nobody to ask.
func Applies(ctx context.Context, user *models.User, organization int64) (bool, error) {
	if user.Service || user.Method != "" {
		return !user.Service && user.Method.Checked(), nil
	}
	if user.HasPassword() {
		return true, nil
	}
	// A program came for them, with no session to tell how they sign in.
	social, err := model.Query[models.SocialAccount]().WhereEq("user_id", user.ID).Exists(ctx)
	if social || err != nil {
		return social, err
	}

	return tenant.Unscoped[models.Membership]("a program enters the organization of its token").
		WhereEq("user_id", user.ID).WhereEq("organization_id", organization).WhereEq("provision_source", models.LDAP).Exists(ctx)
}

// Missing tells whether the person may not enter an organization until they have one.
func Missing(ctx context.Context, user *models.User, organization *models.Organization) (bool, error) {
	if !organization.RequiresSecondFactor {
		return false, nil
	}
	if asked, err := Applies(ctx, user, organization.ID); !asked || err != nil {
		return false, err
	}
	factor, err := Of(ctx, user.ID)
	if factor != nil || err != nil || user.Method != "" {
		return factor == nil, err
	}
	// A program of who signs in with a passkey, which is both steps.
	passkey, err := model.Query[models.Passkey]().WhereEq("user_id", user.ID).Exists(ctx)

	return !passkey && err == nil, err
}

// Begin makes the secret to put in the app, in letters and as the address of a QR code.
// Nothing changes for the person until Confirm.
func Begin(ctx context.Context, user *models.User) (secret, uri string, err error) {
	random := make([]byte, 20)
	rand.Read(random)
	secret = alphabet.EncodeToString(random)
	sealed, err := crypt.EncryptString(ctx, secret)
	if err != nil {
		return "", "", err
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := Of(ctx, user.ID)
		if err != nil {
			return err
		}
		if existing != nil {
			return ErrOn
		}
		if _, err := model.Query[models.SecondFactor]().WhereEq("user_id", user.ID).WhereNull("confirmed_at").Delete(ctx); err != nil {
			return err
		}

		return model.Create(ctx, &models.SecondFactor{UserID: user.ID, Secret: sealed})
	})

	return secret, address(user.Email, secret), err
}

// Confirm turns it on with the first code of the app. It returns the recovery codes, or none
// when the code is wrong.
func Confirm(ctx context.Context, user int64, code string) ([]string, error) {
	return db.TransactionValue(ctx, func(ctx context.Context) ([]string, error) {
		factor, err := first(ctx, model.Query[models.SecondFactor]().WhereEq("user_id", user).WhereNull("confirmed_at"))
		if factor == nil || err != nil {
			return nil, err
		}
		if taken, err := take(ctx, factor, plain(code)); !taken || err != nil {
			return nil, err
		}
		now := date.Now(ctx)
		if err := model.Update(ctx, factor, db.Values{"confirmed_at": &now}); err != nil {
			return nil, err
		}

		return Renew(ctx, factor)
	})
}

// Check takes a code of the app or a recovery code. Either works only once.
func Check(ctx context.Context, factor *models.SecondFactor, code string) (bool, error) {
	code = plain(code)
	if len(code) == digits {
		return take(ctx, factor, code)
	}
	// Only one of two requests with the same code finds it to delete.
	gone, err := model.Query[models.RecoveryCode]().WhereEq("second_factor_id", factor.ID).WhereEq("hash", digest(code)).Delete(ctx)

	return gone > 0, err
}

// take refuses a code that was seen before, also when two requests bring it together.
func take(ctx context.Context, factor *models.SecondFactor, code string) (bool, error) {
	text, err := crypt.DecryptString(ctx, factor.Secret)
	if err != nil {
		return false, err
	}
	secret, err := alphabet.DecodeString(text)
	if err != nil {
		return false, err
	}
	at, ok := step(secret, code, date.Now(ctx), factor.LastStep)
	if !ok {
		return false, nil
	}
	changed, err := model.Query[models.SecondFactor]().WhereEq("id", factor.ID).Where("last_step", "<", at).
		Update(ctx, db.Values{"last_step": at})

	return changed > 0, err
}

// Renew replaces the recovery codes. They cannot be read again later.
func Renew(ctx context.Context, factor *models.SecondFactor) ([]string, error) {
	codes := make([]string, spares)

	return codes, db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := model.Query[models.RecoveryCode]().WhereEq("second_factor_id", factor.ID).Delete(ctx); err != nil {
			return err
		}
		for i := range codes {
			random := strings.ToLower(rand.Text()[:16])
			if err := model.Create(ctx, &models.RecoveryCode{SecondFactorID: factor.ID, Hash: digest(random)}); err != nil {
				return err
			}
			codes[i] = strings.Join(slices.Collect(chunks(random, 4)), "-")
		}

		return nil
	})
}

// Left is how many recovery codes were not used.
func Left(ctx context.Context, factor *models.SecondFactor) (int, error) {
	count, err := model.Query[models.RecoveryCode]().WhereEq("second_factor_id", factor.ID).Count(ctx)

	return int(count), err
}

// Remove turns it off. It returns false when there was none.
func Remove(ctx context.Context, user int64) (bool, error) {
	gone, err := model.Query[models.SecondFactor]().WhereEq("user_id", user).WhereNotNull("confirmed_at").Delete(ctx)

	return gone > 0, err
}

// PruneUnfinished forgets the secrets that nobody confirmed.
func PruneUnfinished(ctx context.Context) error {
	_, err := model.Query[models.SecondFactor]().WhereNull("confirmed_at").
		Where("created_at", "<=", date.Now(ctx).Add(-24*time.Hour)).Delete(ctx)

	return err
}

func chunks(text string, size int) func(func(string) bool) {
	return func(yield func(string) bool) {
		for part := range slices.Chunk([]byte(text), size) {
			if !yield(string(part)) {
				return
			}
		}
	}
}

// plain is a code as it was made: people type spaces and dashes.
func plain(code string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(code))
}

func digest(code string) string {
	sum := sha256.Sum256([]byte(code))

	return hex.EncodeToString(sum[:])
}
