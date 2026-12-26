package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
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

	ID              int64                      `json:"-"`
	ULID            string                     `json:"-" db:"ulid"`
	OrganizationID  int64                      `json:"-"`
	Connector       string                     `json:"-"`
	Name            string                     `json:"-"`
	Identity        *string                    `json:"-"` // whose it is, at the service
	IdentityRef     *string                    `json:"-"`
	Fields          db.JSON[map[string]string] `json:"-"` // the ones that are not secret
	Secret          string                     `json:"-"`
	OwnApp          bool                       `json:"-"`
	ClientID        *string                    `json:"-"` // of the app that it was made with
	Status          string                     `json:"-"`
	Error           *string                    `json:"-"` // a code
	ErrorReason     *string                    `json:"-"`
	AccessUntil     *time.Time                 `json:"-"`
	RenewUntil      *time.Time                 `json:"-"`
	RenewedAt       *time.Time                 `json:"-"`
	CreatedBy       *int64                     `json:"-"`
	ConnectorLinkID *int64                     `json:"-"` // that it was made with
	CreatedAt       time.Time                  `json:"-"`
	UpdatedAt       time.Time                  `json:"-"`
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
	ConnectorLinkID       *int64    `json:"-"` // that they came with, or nil for a member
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
	ExternalID            *string                    `json:"-"` // who it is of in another system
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
	Since *time.Time `json:"-"` // the beginning of what there is, without a hole
	// WholeAt is when a table of changes was read from the beginning the last time.
	WholeAt *time.Time `json:"-"`
	// Missing are the columns that the service does not give any more, and Fresh the names of
	// what it gives and nobody chose.
	Missing   db.JSON[[]string] `json:"-"`
	Fresh     db.JSON[[]string] `json:"-"`
	Version   *string           `json:"-"` // of what was read the last time
	ToldAt    *time.Time        `json:"-"` // when somebody heard that it is not being read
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
	RunAgain     = "again" // a period that somebody wants again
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
	Slot             *int64                     `json:"-"` // its place among the ones that run now
	OpenTableID      *int64                     `json:"-"`
	CreatedAt        time.Time                  `json:"-"`
	UpdatedAt        time.Time                  `json:"-"`
}

// ConnectorProgress is where a run is. A server that stops goes on from here.
type ConnectorProgress struct {
	Planned bool `json:"planned"`
	// Whole reads all of a table of changes, to find what was deleted.
	Whole bool `json:"whole"`
	// From and Until are what the run reads, and At where the next part begins.
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
	At    time.Time `json:"at"`
	Page  string    `json:"page"`
	Parts int       `json:"parts"`
	Tries int       `json:"tries"` // of the part that it is in
	// Seen is whether any row came, and Missing the columns that none of them had.
	Seen    bool     `json:"seen"`
	Missing []string `json:"missing"`
	Fresh   []string `json:"fresh"`
	// Notes are the ones of engine/connector, about why the rows may not add up.
	Notes []string `json:"notes"`
}

func (r *ConnectorRun) SetOrganization(id int64) { r.OrganizationID = id }

func (r *ConnectorRun) Creating(ctx context.Context) error {
	r.ULID = newULID(ctx)

	return nil
}

// ConnectorConnectionSummary says which secrets are stored, and never what they are.
type ConnectorConnectionSummary struct {
	ULID        string            `json:"ulid"`
	Connector   string            `json:"connector"`
	Name        string            `json:"name"`
	Identity    *string           `json:"identity"`
	Fields      map[string]string `json:"fields"`
	Status      string            `json:"status"`
	Error       *string           `json:"error"`
	ErrorReason *string           `json:"errorReason"`
	EndsAt      *string           `json:"endsAt"` // when nobody can renew it but a person
	Accounts    int               `json:"accounts"`
	CreatedAt   *string           `json:"createdAt"`
}

func (c *ConnectorConnection) Summary(accounts int) ConnectorConnectionSummary {
	shown := ConnectorConnectionSummary{
		ULID: c.ULID, Connector: c.Connector, Name: c.Name, Identity: c.Identity, Fields: c.Fields.V, Status: c.Status,
		Error: c.Error, ErrorReason: c.ErrorReason, Accounts: accounts, CreatedAt: api.Time(&c.CreatedAt),
	}
	if c.Status != ConnectionActive {
		shown.EndsAt = api.Time(c.RenewUntil)
	}

	return shown
}

// ConnectorAccountSummary is what the API shows of an account.
type ConnectorAccountSummary struct {
	ULID      string `json:"ulid"`
	Connector string `json:"connector"`
	Name      string `json:"name"`
	Reference string `json:"reference"`
	// ExternalID is who it is of in the system that asked for it, or null.
	ExternalID *string        `json:"externalId"`
	Currency   *string        `json:"currency"`
	Timezone   *string        `json:"timezone"`
	Options    map[string]any `json:"options"` // only for who can change them
	EveryHours int            `json:"everyHours"`
	Enabled    bool           `json:"enabled"`
	NextAt     *string        `json:"nextAt"`
	DataSource ConnectorPlace `json:"dataSource"`
	// Customer is whose the data source is, or nil.
	Customer *ConnectorPlace `json:"customer"`
	// Ready tells whether there is a dashboard to make, and Dashboard is the one that was made.
	Ready      bool            `json:"ready"`
	Dashboard  *ConnectorPlace `json:"dashboard"`
	Connection ConnectorWay    `json:"connection"`
	// Titles are the names of its tables and columns in the language of who asks.
	Titles  map[string]string       `json:"titles"`
	Tables  []ConnectorTableSummary `json:"tables"`
	CanEdit bool                    `json:"canEdit"`
	// CanChange is whether the member may choose what is read: it needs the connection too.
	CanChange      bool `json:"canChange"`
	PersonalChoice bool `json:"personalChoice"` // whether personal columns can be turned on
}

type ConnectorPlace struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

// ConnectorWay is the state of the connection of an account. Whoever sees the account may not
// know the connection, so its ulid is only for who does.
type ConnectorWay struct {
	ULID   *string `json:"ulid"`
	Name   string  `json:"name"`
	Status string  `json:"status"`
}

type ConnectorTableSummary struct {
	Stream  string `json:"stream"`
	Name    string `json:"name"`
	Mode    string `json:"mode"`
	Enabled bool   `json:"enabled"`
	// Personal are the personal columns that are read, and PersonalColumns all that there are.
	Personal        []string             `json:"personal"`
	PersonalColumns []string             `json:"personalColumns"`
	Rows            *int64               `json:"rows"`
	Since           *string              `json:"since"`
	SyncedAt        *string              `json:"syncedAt"`
	Missing         []string             `json:"missing"`
	Fresh           []string             `json:"fresh"`
	LastRun         *ConnectorRunSummary `json:"lastRun"`
}

func (t *ConnectorTable) Summary(mode string, personal []string, last *ConnectorRun) ConnectorTableSummary {
	shown := ConnectorTableSummary{
		Stream: t.Stream, Name: t.Name, Mode: mode, Enabled: t.Enabled, Personal: t.Personal.V, PersonalColumns: personal,
		Rows: t.Rows, Since: api.Time(t.Since), SyncedAt: api.Time(t.SyncedAt), Missing: t.Missing.V, Fresh: t.Fresh.V,
	}
	if last != nil {
		shown.LastRun = new(last.Summary(t.Name))
	}

	return shown
}

type ConnectorRunSummary struct {
	ULID        string   `json:"ulid"`
	Table       string   `json:"table"`
	Kind        string   `json:"kind"`
	Status      string   `json:"status"`
	Rows        int64    `json:"rows"`
	Parts       int      `json:"parts"`
	From        *string  `json:"from"`
	Until       *string  `json:"until"`
	At          *string  `json:"at"`
	Error       *string  `json:"error"`
	ErrorReason *string  `json:"errorReason"`
	ReadyAt     *string  `json:"readyAt"`
	StartedAt   *string  `json:"startedAt"`
	FinishedAt  *string  `json:"finishedAt"`
	Notes       []string `json:"notes"`
}

func (r *ConnectorRun) Summary(table string) ConnectorRunSummary {
	progress := r.Progress.V
	at := func(t time.Time) *string {
		if t.IsZero() {
			return nil
		}

		return api.Time(&t)
	}

	return ConnectorRunSummary{
		ULID: r.ULID, Table: table, Kind: r.Kind, Status: r.Status, Rows: r.RowsRead, Parts: progress.Parts, From: at(progress.From), Until: at(progress.Until), At: at(progress.At),
		Error: r.Error, ErrorReason: r.ErrorReason, ReadyAt: api.Time(&r.ReadyAt), StartedAt: api.Time(r.StartedAt), FinishedAt: api.Time(r.FinishedAt),
		Notes: append([]string{}, progress.Notes...),
	}
}
