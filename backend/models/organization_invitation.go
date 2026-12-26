package models

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
)

// InvitationDays is how long the link of an invitation works.
const InvitationDays = 7

// OrganizationInvitation is an address allowed to join. Its token is the credential, so
// it is never shown.
type OrganizationInvitation struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	Email          string     `json:"-"`
	Role           Role       `json:"-"`
	Token          string     `json:"-"`
	InvitedBy      *int64     `json:"-"`
	ExpiresAt      time.Time  `json:"-"`
	AcceptedAt     *time.Time `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`

	Organization *Organization `json:"-" model:"belongs_to"`
	Inviter      *User         `json:"-" model:"belongs_to,foreign_key=invited_by"`
}

func (i *OrganizationInvitation) SetOrganization(id int64) { i.OrganizationID = id }

func (i *OrganizationInvitation) Creating(ctx context.Context) error {
	var token [32]byte
	rand.Read(token[:])
	i.ULID, i.Token = newULID(ctx), hex.EncodeToString(token[:])

	return nil
}

// Open is false once the invitation was used or ran out.
func (i *OrganizationInvitation) Open(ctx context.Context) bool {
	return i.AcceptedAt == nil && i.ExpiresAt.After(date.Now(ctx))
}

// For says whether the invitation was sent to an address.
func (i *OrganizationInvitation) For(email string) bool {
	return strings.EqualFold(strings.TrimSpace(email), i.Email)
}
