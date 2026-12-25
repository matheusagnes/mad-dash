package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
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
	CurrentOrganizationID *int64     `json:"-"`
	Locale                string     `json:"locale"`
	RememberToken         *string    `json:"-"`
	DeactivatedAt         *time.Time `json:"-"`
	DemoExpiresAt         *time.Time `json:"-"`
	CreatedAt             time.Time  `json:"-"`
	UpdatedAt             time.Time  `json:"-"`
}

var _ auth.Authenticatable = User{}

func (u User) AuthIdentifier() string    { return strconv.FormatInt(u.ID, 10) }
func (u User) AuthPassword() string      { return u.Password }
func (u User) AuthRememberToken() string { return "" }

func (u *User) Creating(ctx context.Context) error {
	u.ULID = newULID(ctx)

	return nil
}
