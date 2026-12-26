package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/saml"
)

// Method is how a person signed in.
type Method string

const (
	ByPassword  Method = "password"
	ByOIDC      Method = "oidc"
	BySAML      Method = "saml"
	ByLDAP      Method = "ldap"
	ByGoogle    Method = "google"
	ByMicrosoft Method = "microsoft"
	ByGitHub    Method = "github"
	// ByPasskey is both steps at once: having the device, and unlocking it.
	ByPasskey Method = "passkey"
	ByDemo    Method = "demo"
	// ByHost is the own system of the organization, which already knows the person.
	ByHost Method = "host"
	// The next ones are not of a sign-in, but of who changed an account for somebody.
	ByAdministrator Method = "administrator"
	ByServer        Method = "server"
)

// Checked are the ones where the only thing asked was a password, or an account that is not
// of the company. The second step is ours to ask then.
func (m Method) Checked() bool {
	switch m {
	case ByPassword, ByLDAP, ByGoogle, ByMicrosoft, ByGitHub:
		return true
	}

	return false
}

// AccessToken is a session of the studio. Only the sha256 of its secret is stored.
type AccessToken struct {
	model.Model

	ID     int64
	UserID int64
	Method Method
	Token  string `json:"-"`
	// OnlyIn is the one organization the session works in, for a provider that answers for
	// no other. EndedIn are the ones whose administrators ended it there.
	OnlyIn  *int64
	EndedIn *db.JSON[[]int64]
	// HostLoginID is the system of the organization that vouched for the person.
	HostLoginID *int64
	// Can is only of a session in the page of that system, which does nothing else. CustomerID is
	// the one customer that it shows, when the person is of one.
	Can        *db.JSON[[]string] `db:"can_json"`
	CustomerID *int64
	// Provider is the session of a SAML provider that this one began with, and ProviderDigest
	// finds it by who it is of.
	Provider       *db.JSON[ProviderSession]
	ProviderDigest *string
	IPAddress      *string
	Device         *string
	LastUsedAt     *time.Time
	ExpiresAt      *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (AccessToken) TableName() string { return "personal_access_tokens" }

// ProviderSession is one of the provider of a connection, by its ULID.
type ProviderSession struct {
	Connection string `json:"connection"`
	saml.Subject
}

// Used is the last sign of life of the session.
func (t *AccessToken) Used() time.Time {
	if t.LastUsedAt != nil {
		return *t.LastUsedAt
	}

	return t.CreatedAt
}

// Outcome is how an attempt to sign in ended, or what changed in how a person signs in.
type Outcome string

const (
	SignedIn       Outcome = "ok"
	WrongPassword  Outcome = "wrong_password"
	WrongCode      Outcome = "wrong_code"
	TooMany        Outcome = "too_many"
	FactorOn       Outcome = "factor_on"
	FactorOff      Outcome = "factor_off"
	FactorReset    Outcome = "factor_reset"
	PasskeyAdded   Outcome = "passkey_added"
	PasskeyRemoved Outcome = "passkey_removed"
	// The next ones are about the account of a person at Google, Microsoft or GitHub.
	ProviderLinked  Outcome = "provider_linked"
	ProviderRefused Outcome = "provider_refused"
	ProviderAllowed Outcome = "provider_allowed"
)

// Refused are the attempts that did not open anything.
var Refused = []Outcome{WrongPassword, WrongCode, TooMany}

// SignIn is an attempt to sign in. It has no user when nobody has the address: what was
// typed there is not stored, since people type passwords in the wrong field.
type SignIn struct {
	model.Model

	ID        int64
	UserID    *int64
	OnlyIn    *int64 // the organization that the provider answers for, if only one
	ByID      *int64 // who did it, when it was not the person
	Method    Method
	Outcome   Outcome
	IPAddress *string
	Device    *string
	CreatedAt time.Time

	User *User `model:"belongs_to"`
	By   *User `model:"belongs_to"`
}

// SocialAccount is the one that a person has at a provider that anybody may use. It is found
// by its id there, since the address may change hands.
type SocialAccount struct {
	model.Model

	ID         int64
	UserID     int64
	Provider   Method
	ProviderID string
	Email      *string // the address there when it was linked, to tell which one it is
	CreatedAt  time.Time

	User *User `model:"belongs_to"`
}

// PasswordLink lets somebody choose a password, once: who reads the emails of the person, or
// who knew the one that expired.
type PasswordLink struct {
	model.Model

	ID        int64
	UserID    int64
	TokenHash string `json:"-"`
	Emailed   bool   // using it proves whose the address is
	ExpiresAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time

	User *User `model:"belongs_to"`
}
