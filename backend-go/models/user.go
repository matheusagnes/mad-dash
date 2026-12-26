package models

import (
	"context"
	"crypto/rand"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/hash"
	"go.laravel.com/model"
)

// UserType is how PHP names a person in a table that could be about something else.
const UserType = `App\Models\User`

type User struct {
	model.Model

	ID                    int64      `json:"-"`
	ULID                  string     `json:"ulid" db:"ulid"`
	Name                  string     `json:"name"`
	Email                 string     `json:"email"`
	EmailVerifiedAt       *time.Time `json:"-"`
	Password              string     `json:"-"`
	CurrentOrganizationID *int64     `json:"-"`
	Locale                string     `json:"locale"`
	RememberToken         *string    `json:"-"`
	DeactivatedAt         *time.Time `json:"-"`
	DemoExpiresAt         *time.Time `json:"-"`
	CreatedAt             time.Time  `json:"-"`
	UpdatedAt             time.Time  `json:"-"`

	// OnlyIn is the one organization the session of the request works in, or zero for all
	// the ones of the person.
	OnlyIn int64 `json:"-" db:"-"`
}

var _ auth.Authenticatable = User{}

func (u User) AuthIdentifier() string    { return strconv.FormatInt(u.ID, 10) }
func (u User) AuthPassword() string      { return u.Password }
func (u User) AuthRememberToken() string { return "" }

// SetPassword stores the hash of password. Bcrypt only looks at the first 72 bytes: PHP
// accepts longer ones, and the framework refuses them.
func (u *User) SetPassword(ctx context.Context, password string) (err error) {
	u.Password, err = hash.Make(ctx, password[:min(len(password), hash.MaxBytes)])

	return err
}

// SetNoPassword leaves one that nobody knows, for whoever signs in some other way.
func (u *User) SetNoPassword(ctx context.Context) error {
	return u.SetPassword(ctx, rand.Text()+rand.Text())
}

func (u *User) Creating(ctx context.Context) error {
	u.ULID = newULID(ctx)

	return nil
}
