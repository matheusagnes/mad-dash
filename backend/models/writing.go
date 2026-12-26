package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/writing"
)

// The kinds of a WriteTarget.
const (
	WriteTable     = "table"
	WriteProcedure = "procedure"
)

// WriteTarget is a table or a procedure of a customer that an administrator opened for writing.
// Who may use it is in the grants of WritingSubject.
type WriteTarget struct {
	model.Model

	ID             int64                    `json:"-"`
	ULID           string                   `json:"-" db:"ulid"`
	OrganizationID int64                    `json:"-"`
	DataSourceID   int64                    `json:"-"`
	Kind           string                   `json:"-"`
	Name           string                   `json:"-"`
	Description    *string                  `json:"-"`
	Subject        string                   `json:"-"` // the table, or the procedure with its schema
	Fields         db.JSON[[]writing.Field] `json:"-"`
	CanCreate      bool                     `json:"-"`
	CanUpdate      bool                     `json:"-"`
	CanDelete      bool                     `json:"-"`
	// Embeds: the token of an embed may name it.
	Embeds    bool      `json:"-"`
	MostRows  int64     `json:"-"` // in one action
	CreatedBy *int64    `json:"-"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func (t *WriteTarget) SetOrganization(id int64) { t.OrganizationID = id }

func (t *WriteTarget) Creating(ctx context.Context) error {
	t.ULID = newULID(ctx)

	return nil
}

// The states of a WriteChange. It is written down before the database of the customer keeps it, so
// that none is missing: one that stays Pending is one that nobody knows how it ended.
const (
	WritePending = "pending"
	WriteDone    = "done"
	WriteUnknown = "unknown"
	// WriteFailed is of a procedure, which may have kept something by itself before it failed.
	WriteFailed = "failed"
)

// The kinds of a WriteChange.
const (
	WriteRows = "rows"
	WriteCall = "call"
	WriteUndo = "undo"
)

// WriteChange is one time that somebody wrote.
type WriteChange struct {
	model.Model

	ID             int64  `json:"-"`
	ULID           string `json:"-" db:"ulid"`
	OrganizationID int64  `json:"-"`
	WriteTargetID  int64  `json:"-"`
	// DataSourceID is where it was written, which may be the database of a customer.
	DataSourceID int64   `json:"-"`
	UserID       *int64  `json:"-"`
	UserName     *string `json:"-"` // as it was
	EmbedTokenID *int64  `json:"-"`
	Kind         string  `json:"-"`
	Status       string  `json:"-"`
	RowCount     int     `json:"-"`
	// Entries has the rows before and after, encrypted.
	Entries    string `json:"-"`
	RequestKey string `json:"-"` // that the same request is not done twice
	// UndoesID is the one that this one undid.
	UndoesID  *int64    `json:"-"`
	CreatedAt time.Time `json:"-"`
}

func (c *WriteChange) SetOrganization(id int64) { c.OrganizationID = id }

func (c *WriteChange) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}
