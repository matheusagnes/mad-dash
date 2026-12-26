package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

// ShareMode is who a dashboard is shared with.
type ShareMode string

const (
	OrganizationShare ShareMode = "org"
	EmbedShare        ShareMode = "embed"
)

// DashboardShare is one way a dashboard is shared, one for each mode.
type DashboardShare struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	DashboardID    int64      `json:"-"`
	Mode           ShareMode  `json:"-"`
	TokenHash      *string    `json:"-"`
	AllowedOrigins *string    `json:"-"` // JSON, the addresses that may embed it
	AllowParams    *string    `json:"-"` // JSON
	ExpiresAt      *time.Time `json:"-"`
	CreatedBy      *int64     `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
}

func (s *DashboardShare) Creating(ctx context.Context) error {
	s.ULID = newULID(ctx)

	return nil
}
