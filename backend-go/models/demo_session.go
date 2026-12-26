package models

import (
	"time"

	"go.laravel.com/model"

	"app/api"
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

// DemoSummary is what the studio needs to show how long a visitor still has.
type DemoSummary struct {
	ExpiresAt     *string `json:"expiresAt"`
	DashboardULID string  `json:"dashboardUlid"`
}

func (d *DemoSession) Summary() *DemoSummary {
	return &DemoSummary{api.Time(&d.ExpiresAt), d.DashboardULID}
}
