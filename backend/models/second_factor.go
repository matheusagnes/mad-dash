package models

import (
	"time"

	"go.laravel.com/model"
)

// SecondFactor is the app on the phone of a person that makes a code every 30 seconds. It
// counts once ConfirmedAt says that the app has the secret.
type SecondFactor struct {
	model.Model

	ID          int64
	UserID      int64
	Secret      string `json:"-"` // encrypted
	ConfirmedAt *time.Time
	// LastStep is the period of the last code that was taken. No code up to it works again.
	LastStep  int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// RecoveryCode is used once, in the place of a code of the app.
type RecoveryCode struct {
	model.Model

	ID             int64
	SecondFactorID int64
	Hash           string `json:"-"`
	CreatedAt      time.Time
}
