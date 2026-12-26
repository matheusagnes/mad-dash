package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

// Collection is a folder of dashboards, widgets and models.
type Collection struct {
	model.Model

	ID             int64   `json:"-"`
	ULID           string  `json:"-" db:"ulid"`
	OrganizationID int64   `json:"-"`
	Name           string  `json:"-"`
	Slug           string  `json:"-"`
	Description    *string `json:"-"`
	Color          *string `json:"-"`
	// ParentID is the folder that it is in.
	ParentID *int64 `json:"-"`
	// PersonID is whose folder it is. It is restricted too, so that it stays closed when they
	// are gone.
	PersonID   *int64 `json:"-"`
	Restricted bool   `json:"-"`
	// CustomerID is the one of the folder around it too. A folder that has one is restricted.
	CustomerID *int64 `json:"-"`
	// Official is for the folder with what the organization goes by. An administrator says so.
	Official  bool       `json:"-"`
	CreatedBy *int64     `json:"-"`
	CreatedAt time.Time  `json:"-"`
	UpdatedAt time.Time  `json:"-"`
	DeletedAt *time.Time `json:"-"`
	DeletedBy *int64     `json:"-"`
}

// Colors a collection can have.
var Colors = []string{"blue", "teal", "amber", "violet", "pink", "green", "red", "slate"}

func (c *Collection) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}

func (c *Collection) SetOrganization(id int64) { c.OrganizationID = id }
