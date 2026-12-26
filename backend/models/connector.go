package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// ConnectorApp is what an organization registered at a service, such as Google, for its
// people to connect their accounts through it. Secret is encrypted.
type ConnectorApp struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	App            string    `json:"-"`
	ClientID       string    `json:"-"`
	Secret         string    `json:"-"`
	CreatedBy      *int64    `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (a *ConnectorApp) SetOrganization(id int64) { a.OrganizationID = id }

// The states of a ConnectorConnection.
const (
	ConnectionActive    = "active"
	ConnectionExpiring  = "expiring"  // it still works, and nothing can renew it but a person
	ConnectionReconnect = "reconnect" // it does not work until a person connects again
)

// ConnectorConnection is a way into a service: a login or a key. Secret is encrypted, and only
// package connectors opens it, to talk to the service.
type ConnectorConnection struct {
	model.Model

	ID             int64                      `json:"-"`
	ULID           string                     `json:"-" db:"ulid"`
	OrganizationID int64                      `json:"-"`
	Connector      string                     `json:"-"`
	Name           string                     `json:"-"`
	Identity       *string                    `json:"-"` // whose it is, at the service
	IdentityRef    *string                    `json:"-"`
	Fields         db.JSON[map[string]string] `json:"-"` // the ones that are not secret
	Secret         string                     `json:"-"`
	OwnApp         bool                       `json:"-"`
	ClientID       *string                    `json:"-"` // of the app that it was made with
	Status         string                     `json:"-"`
	Error          *string                    `json:"-"` // a code
	ErrorReason    *string                    `json:"-"`
	AccessUntil    *time.Time                 `json:"-"`
	RenewUntil     *time.Time                 `json:"-"`
	RenewedAt      *time.Time                 `json:"-"`
	ToldAt         *time.Time                 `json:"-"` // when somebody was told that it needs them
	CreatedBy      *int64                     `json:"-"`
	CreatedAt      time.Time                  `json:"-"`
	UpdatedAt      time.Time                  `json:"-"`
}

func (c *ConnectorConnection) SetOrganization(id int64) { c.OrganizationID = id }

func (c *ConnectorConnection) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}

// ConnectorHandshake is somebody who went to a service to connect, and did not come back yet.
// It works once, and only for them.
type ConnectorHandshake struct {
	model.Model

	ID                    int64     `json:"-"`
	OrganizationID        int64     `json:"-"`
	UserID                int64     `json:"-"`
	StateHash             string    `json:"-"`
	Connector             string    `json:"-"`
	ConnectorConnectionID *int64    `json:"-"` // that is connected again, or nil for a new one
	Secret                string    `json:"-"`
	ExpiresAt             time.Time `json:"-"`
	CreatedAt             time.Time `json:"-"`
	UpdatedAt             time.Time `json:"-"`
}

func (h *ConnectorHandshake) SetOrganization(id int64) { h.OrganizationID = id }

// ConnectorAccount is an account that is read: an ad account, a shop, a sheet. Its tables are
// in a data source, together with the ones of other accounts that the same people see.
type ConnectorAccount struct {
	model.Model

	ID                    int64                      `json:"-"`
	ULID                  string                     `json:"-" db:"ulid"`
	OrganizationID        int64                      `json:"-"`
	ConnectorConnectionID int64                      `json:"-"`
	DataSourceID          int64                      `json:"-"`
	Connector             string                     `json:"-"`
	Reference             string                     `json:"-"` // its id at the service
	Name                  string                     `json:"-"`
	Currency              *string                    `json:"-"`
	Timezone              *string                    `json:"-"`
	Details               db.JSON[map[string]string] `json:"-"`
	Options               db.JSON[map[string]any]    `json:"-"`
	EveryHours            int                        `json:"-"`
	Enabled               bool                       `json:"-"`
	NextAt                *time.Time                 `json:"-"`
	CreatedBy             *int64                     `json:"-"`
	CreatedAt             time.Time                  `json:"-"`
	UpdatedAt             time.Time                  `json:"-"`
}

func (a *ConnectorAccount) SetOrganization(id int64) { a.OrganizationID = id }

func (a *ConnectorAccount) Creating(ctx context.Context) error {
	a.ULID = newULID(ctx)

	return nil
}

// ConnectorTable is a table of an account, and until where it was read.
type ConnectorTable struct {
	model.Model

	ID                 int64             `json:"-"`
	OrganizationID     int64             `json:"-"`
	ConnectorAccountID int64             `json:"-"`
	Stream             string            `json:"-"` // what the connector calls it
	Name               string            `json:"-" db:"table_name"`
	Enabled            bool              `json:"-"`
	Personal           db.JSON[[]string] `json:"-"` // the personal columns that somebody turned on
	// Mark is until when it was read, and only moves after the rows are delivered.
	Mark  *time.Time `json:"-"`
	Since *time.Time `json:"-"` // the beginning of what there is
	// Missing are the columns that the service does not give any more, and Fresh the names of
	// what it gives and nobody chose.
	Missing   db.JSON[[]string] `json:"-"`
	Fresh     db.JSON[[]string] `json:"-"`
	Rows      *int64            `json:"-"`
	SyncedAt  *time.Time        `json:"-"`
	LastRunID *int64            `json:"-"`
	CreatedAt time.Time         `json:"-"`
	UpdatedAt time.Time         `json:"-"`
}

func (t *ConnectorTable) SetOrganization(id int64) { t.OrganizationID = id }

// Why there is a ConnectorRun.
const (
	RunScheduled = "scheduled"
	RunAsked     = "asked"
	RunAgain     = "again" // a period that somebody wants again, which does not move the mark
)

// The states of a ConnectorRun.
const (
	RunWaiting   = "waiting" // for a worker, or for the service to take requests again
	RunReading   = "reading"
	RunDone      = "done"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// ConnectorRun is one reading of a table, in parts.
type ConnectorRun struct {
	model.Model

	ID               int64                      `json:"-"`
	ULID             string                     `json:"-" db:"ulid"`
	OrganizationID   int64                      `json:"-"`
	ConnectorTableID int64                      `json:"-"`
	Kind             string                     `json:"-"`
	Status           string                     `json:"-"`
	Progress         db.JSON[ConnectorProgress] `json:"-"`
	RowsRead         int64                      `json:"-"`
	Error            *string                    `json:"-"` // a code
	ErrorReason      *string                    `json:"-"`
	RequestedBy      *int64                     `json:"-"`
	ReadyAt          time.Time                  `json:"-"`
	StartedAt        *time.Time                 `json:"-"`
	FinishedAt       *time.Time                 `json:"-"`
	OpenTableID      *int64                     `json:"-"`
	CreatedAt        time.Time                  `json:"-"`
	UpdatedAt        time.Time                  `json:"-"`
}

// ConnectorProgress is where a run is. A server that stops goes on from here.
type ConnectorProgress struct {
	Planned bool `json:"planned"`
	// From and Until are what the run reads, and At where the next part begins.
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
	At    time.Time `json:"at"`
	Page  string    `json:"page"`
	Parts int       `json:"parts"`
	Tries int       `json:"tries"` // of the part that it is in
}

func (r *ConnectorRun) SetOrganization(id int64) { r.OrganizationID = id }

func (r *ConnectorRun) Creating(ctx context.Context) error {
	r.ULID = newULID(ctx)

	return nil
}
