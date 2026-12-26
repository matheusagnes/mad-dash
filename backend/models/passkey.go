package models

import (
	"time"

	"go.laravel.com/model"
)

// Passkey is a key that a device of the person keeps, and what checks its signature.
type Passkey struct {
	model.Model

	ID     int64
	UserID int64
	Name   string // given by the person
	// CredentialID is the sha256 of what the device calls it. Credential is the public key and what the
	// library remembers about it, in JSON.
	CredentialID string `json:"-"`
	Credential   string `json:"-"`
	LastUsedAt   *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time

	User *User `model:"belongs_to"`
}
