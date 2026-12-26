package models

import (
	"context"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
)

type User struct {
	model.Model

	ID                    int64      `json:"-"`
	ULID                  string     `json:"ulid" db:"ulid"`
	Name                  string     `json:"name"`
	Email                 string     `json:"email"`
	EmailVerifiedAt       *time.Time `json:"-"`
	Password              string     `json:"-"`
	PasswordChangedAt     *time.Time `json:"-"`
	CurrentOrganizationID *int64     `json:"-"`
	Locale                string     `json:"locale"`
	Service               bool       `json:"-"` // the account of a key, which nobody signs in to
	DeactivatedAt         *time.Time `json:"-"`
	DemoExpiresAt         *time.Time `json:"-"`
	QuietComments         bool       `json:"-"` // no emails about comments
	// RefusedProviders are the ones that the person does not want to open the account. Without
	// it, the next sign-in there would link the same address again.
	RefusedProviders *db.JSON[[]Method] `json:"-"`
	CreatedAt        time.Time          `json:"-"`
	UpdatedAt        time.Time          `json:"-"`

	// The next ones are about the session of the request. OnlyIn is the one organization it
	// works in, or zero for all the ones of the person but EndedIn.
	SessionID int64   `json:"-" db:"-"`
	Method    Method  `json:"-" db:"-"`
	OnlyIn    int64   `json:"-" db:"-"`
	EndedIn   []int64 `json:"-" db:"-"`
	// Inside is what a session in the page of another system may do, or nil for one of the studio.
	Inside *Inside `json:"-" db:"-"`
	// KeyID and Scopes are of a key of the API. Without scopes it may do all that its role does.
	KeyID  int64    `json:"-" db:"-"`
	Scopes []string `json:"-" db:"-"`
}

var _ auth.Authenticatable = User{}

func (u User) AuthIdentifier() string    { return strconv.FormatInt(u.ID, 10) }
func (u User) AuthPassword() string      { return u.Password }
func (u User) AuthRememberToken() string { return "" }

// SetPassword stores the hash of password. Bcrypt only looks at the first 72
// bytes, and the framework refuses more: here somebody may choose a longer one.
func (u *User) SetPassword(ctx context.Context, password string) (err error) {
	now := date.Now(ctx)
	u.PasswordChangedAt = &now
	u.Password, err = hash.Make(ctx, password[:min(len(password), hash.MaxBytes)])

	return err
}

// HasPassword is false for whoever only signs in at a provider. No password is the same as
// an empty hash.
func (u *User) HasPassword() bool { return u.Password != "" }

func (u *User) Refuses(provider Method) bool {
	return u.RefusedProviders != nil && slices.Contains(u.RefusedProviders.V, provider)
}

func (u *User) Creating(ctx context.Context) error {
	u.ULID = newULID(ctx)

	return nil
}
