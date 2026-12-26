package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// EmbedToken is the record of a token that a site embeds a dashboard with, or a timeline. The
// token itself is not stored.
type EmbedToken struct {
	model.Model

	ID                 int64   `json:"-"`
	JTI                string  `json:"-" db:"jti"`
	OrganizationID     int64   `json:"-"`
	DashboardID        *int64  `json:"-"`
	TimelineID         *int64  `json:"-"` // what it opens when it is not a dashboard
	DashboardVersionID *int64  `json:"-"` // nil follows what is published
	Subject            *string `json:"-"`
	Params             string  `json:"-" db:"params_json"`
	Allow              string  `json:"-" db:"allow_json"`
	AIEnabled          bool    `json:"-" db:"ai_enabled"`
	DownloadsEnabled   bool    `json:"-"`
	GoalsShown         bool    `json:"-"`
	NumbersShown       bool    `json:"-"` // of the events of a timeline
	// Can has the names of outside.Abilities that it was given.
	Can        *db.JSON[[]string] `json:"-" db:"can_json"`
	WidgetULID *string            `json:"-" db:"widget_ulid"` // the only card that it opens, or nil for all
	ThemeID    *int64             `json:"-"`                  // before the one of the dashboard
	CustomerID *int64             `json:"-"`                  // who it is for, and whose databases it reads
	// Customers are the ones that the dashboard had something of when it was made.
	Customers db.JSON[[]int64] `json:"-" db:"customers_json"`
	// Writes are the targets that the visitor may use.
	Writes     db.JSON[[]string] `json:"-" db:"writes_json"`
	StoppedAt  *time.Time        `json:"-"` // when somebody was told that no other is made
	IssuedBy   *int64            `json:"-"`
	ExpiresAt  time.Time         `json:"-"`
	RevokedAt  *time.Time        `json:"-"`
	LastUsedAt *time.Time        `json:"-"`
	CreatedAt  time.Time         `json:"-"`

	Dashboard *Dashboard        `json:"-" model:"belongs_to"`
	Timeline  *Timeline         `json:"-" model:"belongs_to"`
	Version   *DashboardVersion `json:"-" model:"belongs_to,foreign_key=dashboard_version_id"`
}

func (t *EmbedToken) SetOrganization(id int64) { t.OrganizationID = id }

// PublicLink opens the published version of a dashboard, or one card of it, to whoever has its
// address.
type PublicLink struct {
	model.Model

	ID             int64  `json:"-"`
	OrganizationID int64  `json:"-"`
	DashboardID    *int64 `json:"-"`
	TimelineID     *int64 `json:"-"` // what it opens when it is not a dashboard
	Token          string `json:"-"` // stored as it is, because the studio shows it again
	Enabled        bool   `json:"-"`
	AIEnabled      bool   `json:"-" db:"ai_enabled"`
	// DownloadsEnabled lets the page make files of what it shows.
	DownloadsEnabled bool    `json:"-"`
	GoalsShown       bool    `json:"-"`                  // the ones of the organization, in its charts
	NumbersShown     bool    `json:"-"`                  // the ones of the events, in a timeline
	WidgetULID       *string `json:"-" db:"widget_ulid"` // the only card that it opens, or nil for all
	Password         *string `json:"-"`                  // hashed
	// LastDay is the last one in which it works, in the time zone of the organization.
	LastDay *string `json:"-"`
	// CustomerID is who it is for, and whose databases it reads.
	CustomerID *int64 `json:"-"`
	// Visits are of people outside the organization, once for a while each.
	Visits        int64      `json:"-"`
	LastVisitedAt *time.Time `json:"-"`
	// Customers are the ones that it had something of when somebody last saved it.
	Customers db.JSON[[]int64] `json:"-" db:"customers_json"`
	StoppedAt *time.Time       `json:"-"` // when whoever made it was told that it is closed
	CreatedBy *int64           `json:"-"`
	RevokedAt *time.Time       `json:"-"`
	CreatedAt time.Time        `json:"-"`
	UpdatedAt time.Time        `json:"-"`
}

func (l *PublicLink) SetOrganization(id int64) { l.OrganizationID = id }
