package models

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	enginemodel "app/engine/model"
)

// Timeline is a list of events, such as releases or campaigns, drawn on the charts that
// have a time axis: all of the organization, or only those of a dashboard or of a model.
type Timeline struct {
	model.Model

	ID             int64   `json:"-"`
	ULID           string  `json:"-" db:"ulid"`
	OrganizationID int64   `json:"-"`
	Name           string  `json:"-"`
	Slug           string  `json:"-"` // what it is called in files
	Description    *string `json:"-"`
	Icon           string  `json:"-"`
	Color          string  `json:"-"`
	Archived       bool    `json:"-"` // kept, and not drawn
	// EmbedOrigins are the sites that may embed it, or nil for the ones of the installation.
	EmbedOrigins *db.JSON[[]string] `json:"-" db:"embed_origins_json"`
	DatasetID    *int64             `json:"-"`
	DashboardID  *int64             `json:"-"`
	CreatedBy    *int64             `json:"-"`
	CreatedAt    time.Time          `json:"-"`
	UpdatedAt    time.Time          `json:"-"`
	DeletedAt    *time.Time         `json:"-"`
	DeletedBy    *int64             `json:"-"`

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

	ID             int64     `json:"-"`
	ULID           string    `json:"-" db:"ulid"`
	OrganizationID int64     `json:"-"`
	TimelineID     int64     `json:"-"`
	Title          string    `json:"-"`
	Description    *string   `json:"-"`
	Icon           *string   `json:"-"`
	Color          *string   `json:"-"`
	OccurredAt     time.Time `json:"-"` // midnight in UTC of the date, when it is AllDay
	AllDay         bool      `json:"-"`
	// Number is what a card showed, or how a goal ended. WidgetID or GoalID is where it came from,
	// which decides who may see it.
	Number   *db.JSON[EventNumber] `json:"-"`
	WidgetID *int64                `json:"-"`
	GoalID   *int64                `json:"-"`
	// Period is the one of the goal that ended, as "month 2026-12-01".
	Period *string `json:"-"`
	// CustomerID is whose the number is, and nobody else sees the event.
	CustomerID *int64     `json:"-"`
	CreatedBy  *int64     `json:"-"`
	CreatedAt  time.Time  `json:"-"`
	UpdatedAt  time.Time  `json:"-"`
	DeletedAt  *time.Time `json:"-"`
	DeletedBy  *int64     `json:"-"`

	Timeline *Timeline `json:"-" model:"belongs_to"`
}

// EventNumber is a number at the moment of an event.
type EventNumber struct {
	Label  string              `json:"label"`
	Value  float64             `json:"value"`
	Format *enginemodel.Format `json:"format,omitzero"`
	// Filters are the ones of the dashboard that it was read with, each as "Region: South".
	Filters []string `json:"filters,omitzero"`
	// Target and State are the ones of a goal.
	Target *float64 `json:"target,omitzero"`
	State  string   `json:"state,omitzero"`
}

func (e *TimelineEvent) SetOrganization(id int64) { e.OrganizationID = id }

func (e *TimelineEvent) Creating(ctx context.Context) error {
	e.ULID = newULID(ctx)

	return nil
}
