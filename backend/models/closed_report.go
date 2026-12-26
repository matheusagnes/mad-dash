package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// ClosedReport is a file that was kept as it was made. It has no way to change: package
// exports closes and deletes it.
type ClosedReport struct {
	model.Model

	ID             int64              `json:"-"`
	ULID           string             `json:"-" db:"ulid"`
	OrganizationID int64              `json:"-"`
	WidgetID       int64              `json:"-"`
	DataSourceID   *int64             `json:"-"` // the one that it was read from, which the widget may have left
	AnsweredBy     *int64             `json:"-"` // the same, or the one of a customer that answered in its place
	Name           string             `json:"-"`
	Format         string             `json:"-"`
	RowCount       int                `json:"-"`
	Bytes          int64              `json:"-"`
	Truncated      bool               `json:"-"`
	Scope          string             `json:"-"` // what whoever closed it could read
	Filters        *db.JSON[[]string] `json:"-"` // as in its export
	ClosedBy       *int64             `json:"-"`
	CreatedAt      time.Time          `json:"-"`
	UpdatedAt      time.Time          `json:"-"`

	Closer *User `json:"-" model:"belongs_to,foreign_key=closed_by"`
}

func (c *ClosedReport) SetOrganization(id int64) { c.OrganizationID = id }
