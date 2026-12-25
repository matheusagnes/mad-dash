package models

import (
	"time"

	"go.laravel.com/model"
)

// AccessToken is a session of the studio or of an API client. Only the sha256 of its
// secret is stored.
type AccessToken struct {
	model.Model

	ID            int64      `json:"-"`
	TokenableType string     `json:"-"`
	TokenableID   int64      `json:"-"`
	Name          string     `json:"-"`
	Token         string     `json:"-"`
	Abilities     string     `json:"-"`
	LastUsedAt    *time.Time `json:"-"`
	ExpiresAt     *time.Time `json:"-"`
	CreatedAt     time.Time  `json:"-"`
	UpdatedAt     time.Time  `json:"-"`
}

func (AccessToken) TableName() string { return "personal_access_tokens" }
