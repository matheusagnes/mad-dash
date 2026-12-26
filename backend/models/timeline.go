package models

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/model"
)

// Timeline is a list of events, such as releases or campaigns, drawn on the charts that
// have a time axis: all of the organization, or only those of a dashboard or of a model.
type Timeline struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	Name           string     `json:"-"`
	Slug           string     `json:"-"` // what it is called in files
	Description    *string    `json:"-"`
	Icon           string     `json:"-"`
	Color          string     `json:"-"`
	Archived       bool       `json:"-"` // kept, and not drawn
	DatasetID      *int64     `json:"-"`
	DashboardID    *int64     `json:"-"`
	CreatedBy      *int64     `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
	DeletedAt      *time.Time `json:"-"`
	DeletedBy      *int64     `json:"-"`

	Dataset   *Dataset   `json:"-" model:"belongs_to"`
	Dashboard *Dashboard `json:"-" model:"belongs_to"`
}

// TimelineIcons are the ones the studio can draw.
var TimelineIcons = []string{"flag", "rocket", "alert", "star", "bell", "cart", "wrench", "calendar"}

const (
	TimelineIcon  = "flag"
	TimelineColor = "var(--c-1)"
)

func (t *Timeline) SetOrganization(id int64) { t.OrganizationID = id }

func (t *Timeline) Creating(ctx context.Context) error {
	t.ULID = newULID(ctx)
	if t.Slug == "" {
		t.Slug = strings.ToLower(t.ULID)
	}

	return nil
}

// TimelineEvent is something that happened. Without an icon or a color of its own it has
// the ones of its timeline.
type TimelineEvent struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	TimelineID     int64      `json:"-"`
	Title          string     `json:"-"`
	Description    *string    `json:"-"`
	Icon           *string    `json:"-"`
	Color          *string    `json:"-"`
	OccurredAt     time.Time  `json:"-"` // midnight in UTC of the date, when it is AllDay
	AllDay         bool       `json:"-"`
	CreatedBy      *int64     `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
	DeletedAt      *time.Time `json:"-"`
	DeletedBy      *int64     `json:"-"`

	Timeline *Timeline `json:"-" model:"belongs_to"`
}

func (e *TimelineEvent) SetOrganization(id int64) { e.OrganizationID = id }

func (e *TimelineEvent) Creating(ctx context.Context) error {
	e.ULID = newULID(ctx)

	return nil
}
