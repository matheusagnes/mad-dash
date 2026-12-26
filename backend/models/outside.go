package models

import (
	"time"

	"go.laravel.com/model"
)

// EmbedToken is the record of a token that a site embeds a dashboard with. The token
// itself is not stored.
type EmbedToken struct {
	model.Model

	ID                 int64      `json:"-"`
	JTI                string     `json:"-" db:"jti"`
	OrganizationID     int64      `json:"-"`
	DashboardID        int64      `json:"-"`
	DashboardVersionID *int64     `json:"-"` // nil follows what is published
	Subject            *string    `json:"-"`
	Params             string     `json:"-" db:"params_json"`
	Allow              string     `json:"-" db:"allow_json"`
	AIEnabled          bool       `json:"-" db:"ai_enabled"`
	DownloadsEnabled   bool       `json:"-"`
	IssuedBy           *int64     `json:"-"`
	ExpiresAt          time.Time  `json:"-"`
	RevokedAt          *time.Time `json:"-"`
	LastUsedAt         *time.Time `json:"-"`
	CreatedAt          time.Time  `json:"-"`

	Dashboard *Dashboard        `json:"-" model:"belongs_to"`
	Version   *DashboardVersion `json:"-" model:"belongs_to,foreign_key=dashboard_version_id"`
}

func (t *EmbedToken) SetOrganization(id int64) { t.OrganizationID = id }

// PublicLink opens the published version of a dashboard to whoever has its address.
type PublicLink struct {
	model.Model

	ID             int64  `json:"-"`
	OrganizationID int64  `json:"-"`
	DashboardID    int64  `json:"-"`
	Token          string `json:"-"` // stored as it is, because the studio shows it again
	Enabled        bool   `json:"-"`
	AIEnabled      bool   `json:"-" db:"ai_enabled"`
	// DownloadsEnabled lets the page make files of what it shows.
	DownloadsEnabled bool       `json:"-"`
	CreatedBy        *int64     `json:"-"`
	RevokedAt        *time.Time `json:"-"`
	CreatedAt        time.Time  `json:"-"`
	UpdatedAt        time.Time  `json:"-"`
}

func (l *PublicLink) SetOrganization(id int64) { l.OrganizationID = id }
