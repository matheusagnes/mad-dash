package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
)

// The states of an Export.
const (
	ExportWaiting = "waiting"
	ExportRunning = "running"
	ExportReady   = "ready"
	ExportFailed  = "failed"
)

// Export is a file with all the rows of a table, or with a whole dashboard, made for one
// person, or for who has a public link or the token of an embed. Package exports writes it.
type Export struct {
	model.Model

	ID             int64   `json:"-"`
	ULID           string  `json:"-" db:"ulid"`
	OrganizationID int64   `json:"-"`
	UserID         *int64  `json:"-"`
	PublicLinkID   *int64  `json:"-"`
	EmbedTokenID   *int64  `json:"-"`
	WidgetULID     *string `json:"-" db:"widget_ulid"`    // of a table
	DashboardULID  *string `json:"-" db:"dashboard_ulid"` // of a whole dashboard
	CustomerID     *int64  `json:"-"`                     // whose databases it reads, where each customer has its own
	Title          string  `json:"-" db:"name"`
	Format         string  `json:"-"`
	Locale         *string `json:"-"` // nil when the numbers are for a machine
	Asked          string  `json:"-"` // JSON
	AskedHash      string  `json:"-"`
	Status         string  `json:"-"`
	RowCount       int     `json:"-"` // cards, of a dashboard
	Total          *int    `json:"-"` // of the table, when it is known
	Bytes          int64   `json:"-"`
	Truncated      bool    `json:"-"`
	Error          *string `json:"-"` // a code
	Scope          *string `json:"-"` // what the person could read when it was made
	// Filters are the ones that leave only some of the rows of a table in it, in words.
	Filters   *db.JSON[[]string] `json:"-"`
	ExpiresAt time.Time          `json:"-"`
	CreatedAt time.Time          `json:"-"`
	UpdatedAt time.Time          `json:"-"`
}

func (e *Export) SetOrganization(id int64) { e.OrganizationID = id }

func (e *Export) Creating(ctx context.Context) error {
	e.ULID = newULID(ctx)

	return nil
}

type ExportSummary struct {
	ULID       string  `json:"ulid"`
	WidgetULID *string `json:"widgetUlid"`
	// DashboardULID is for a whole dashboard, whose rows are its cards.
	DashboardULID *string `json:"dashboardUlid"`
	Name          string  `json:"name"`
	Format        string  `json:"format"`
	Raw           bool    `json:"raw"`
	Status        string  `json:"status"`
	Rows          int     `json:"rows"`
	Total         *int    `json:"total"`
	Bytes         int64   `json:"bytes"`
	Truncated     bool    `json:"truncated"` // the table has more rows than a file may
	Error         *string `json:"error"`
	ExpiresAt     *string `json:"expiresAt"`
	CreatedAt     *string `json:"createdAt"`
}

func (e *Export) Summary() ExportSummary {
	return ExportSummary{
		e.ULID, e.WidgetULID, e.DashboardULID, e.Title, e.Format, e.Locale == nil, e.Status, e.RowCount, e.Total, e.Bytes, e.Truncated,
		e.Error, api.Time(&e.ExpiresAt), api.Time(&e.CreatedAt),
	}
}
