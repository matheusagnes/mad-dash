package models

import (
	"time"

	"go.laravel.com/model"
)

// PushDevice is a browser where a person wants notices.
type PushDevice struct {
	model.Model

	ID     int64
	UserID int64
	// TokenID is the session that asked for it. Ending the session ends the notices, and one that
	// is only over with time leaves them, without a session.
	TokenID *int64
	// OnlyIn is the one organization that the session worked in, as in AccessToken.
	OnlyIn *int64
	Name   string // "Chrome, Android", or empty
	// Address is a notify.Device, encrypted, and AddressHash the sha256 of its endpoint.
	Address     string `json:"-"`
	AddressHash string `json:"-"`
	LastSentAt  *time.Time
	LastError   *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
