package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Method is how a person signed in.
type Method string

const (
	ByPassword Method = "password"
	ByOIDC     Method = "oidc"
	BySAML     Method = "saml"
	ByDemo     Method = "demo"
)

// AccessToken is a session of the studio. Only the sha256 of its secret is stored.
type AccessToken struct {
	model.Model

	ID     int64
	UserID int64
	Method Method
	Token  string `json:"-"`
	// OnlyIn is the one organization the session works in, for a provider that answers for
	// no other. EndedIn are the ones whose administrators ended it there.
	OnlyIn     *int64
	EndedIn    *db.JSON[[]int64]
	IPAddress  *string
	Device     *string
	LastUsedAt *time.Time
	ExpiresAt  *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (AccessToken) TableName() string { return "personal_access_tokens" }

// Used is the last sign of life of the session.
func (t *AccessToken) Used() time.Time {
	if t.LastUsedAt != nil {
		return *t.LastUsedAt
	}

	return t.CreatedAt
}

// Outcome is how an attempt to sign in ended.
type Outcome string

const (
	SignedIn      Outcome = "ok"
	WrongPassword Outcome = "wrong_password"
	TooMany       Outcome = "too_many"
)

// SignIn is an attempt to sign in. It has no user when nobody has the address: what was
// typed there is not stored, since people type passwords in the wrong field.
type SignIn struct {
	model.Model

	ID        int64
	UserID    *int64
	OnlyIn    *int64 // the organization that the provider answers for, if only one
	Method    Method
	Outcome   Outcome
	IPAddress *string
	Device    *string
	CreatedAt time.Time

	User *User `model:"belongs_to"`
}

// PasswordLink lets who reads the emails of a person choose their password, once.
type PasswordLink struct {
	model.Model

	ID        int64
	UserID    int64
	TokenHash string `json:"-"`
	ExpiresAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time

	User *User `model:"belongs_to"`
}
