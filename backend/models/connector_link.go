package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// ConnectorLink lets somebody without an account here connect their accounts of other services to
// the organization. Whoever has its address may use it until it expires.
type ConnectorLink struct {
	model.Model

	ID             int64             `json:"-"`
	ULID           string            `json:"-" db:"ulid"`
	OrganizationID int64             `json:"-"`
	TokenHash      string            `json:"-"`
	Name           string            `json:"-"` // of who it is for
	ExternalID     string            `json:"-"` // what the other system calls them
	Connectors     db.JSON[[]string] `json:"-"`
	CustomerID     *int64            `json:"-"`
	EveryHours     int               `json:"-"`
	ReturnURL      *string           `json:"-"`
	CreatedBy      int64             `json:"-"` // whose access it works with
	ExpiresAt      time.Time         `json:"-"`
	CreatedAt      time.Time         `json:"-"`
	UpdatedAt      time.Time         `json:"-"`
}

func (l *ConnectorLink) SetOrganization(id int64) { l.OrganizationID = id }

func (l *ConnectorLink) Creating(ctx context.Context) error {
	l.ULID = newULID(ctx)

	return nil
}
