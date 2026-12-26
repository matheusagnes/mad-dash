package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

// Dashboard is a page of widgets. The layout and the filters here are the draft that
// editors work on. Everybody else reads the published version.
type Dashboard struct {
	model.Model
	Verification

	ID               int64   `json:"-"`
	ULID             string  `json:"-" db:"ulid"`
	OrganizationID   int64   `json:"-"`
	CollectionID     *int64  `json:"-"`
	Name             string  `json:"-"`
	Slug             string  `json:"-"`
	Description      *string `json:"-"`
	Layout           string  `json:"-" db:"layout_json"`
	Form             string  `json:"-"` // the one of the layout: empty, or document
	Filters          string  `json:"-" db:"filters_json"`
	Timelines        *string `json:"-" db:"timelines_json"`
	RefreshIntervalS *int64  `json:"-"`
	Template         bool    `json:"-"` // copies of it are made for the customers
	ThemeID          *int64  `json:"-"` // nil for the one of the brand
	CachePolicy      *string `json:"-"` // JSON
	// CacheClearedAt is when somebody asked for numbers of now: older answers are not given again.
	CacheClearedAt     *time.Time `json:"-"`
	CacheWarmedAt      *time.Time `json:"-"`
	PublishedVersionID *int64     `json:"-"`
	PublishedAt        *time.Time `json:"-"`
	DraftUpdatedAt     *time.Time `json:"-"`
	CreatedBy          *int64     `json:"-"`
	CreatedAt          time.Time  `json:"-"`
	UpdatedAt          time.Time  `json:"-"`
	DeletedAt          *time.Time `json:"-"`
	DeletedBy          *int64     `json:"-"`
}

func (d *Dashboard) SetOrganization(id int64) { d.OrganizationID = id }

func (d *Dashboard) Creating(ctx context.Context) error {
	d.ULID = newULID(ctx)

	return nil
}

// DashboardVersion is a dashboard as it was published, with the widgets and the models it
// had. It never changes.
type DashboardVersion struct {
	model.Model

	ID          int64     `json:"-"`
	ULID        string    `json:"-" db:"ulid"`
	DashboardID int64     `json:"-"`
	Version     int64     `json:"-"`
	Snapshot    string    `json:"-"` // JSON
	ContentHash string    `json:"-"`
	Source      string    `json:"-"` // publish or rollback
	Notes       *string   `json:"-"`
	CreatedBy   *int64    `json:"-"`
	CreatedAt   time.Time `json:"-"`

	Author *User `json:"-" model:"belongs_to,foreign_key=created_by"`
}

func (v *DashboardVersion) Creating(ctx context.Context) error {
	v.ULID = newULID(ctx)

	return nil
}
