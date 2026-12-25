package models

import (
	"time"

	"go.laravel.com/model"
)

// DemoSession is one visitor of the public demonstration, with an organization of
// their own that is deleted when it expires.
type DemoSession struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	UserID         int64     `json:"-"`
	DatabasePath   string    `json:"-"`
	DashboardULID  string    `json:"-" db:"dashboard_ulid"`
	ExpiresAt      time.Time `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}
