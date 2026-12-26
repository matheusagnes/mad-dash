package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

// Collection is a folder of dashboards, widgets and models.
type Collection struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	Name           string     `json:"-"`
	Slug           string     `json:"-"`
	Description    *string    `json:"-"`
	Color          *string    `json:"-"`
	Restricted     bool       `json:"-"`
	CustomerID     *int64     `json:"-"` // restricted, when there is one
	CreatedBy      *int64     `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
	DeletedAt      *time.Time `json:"-"`
	DeletedBy      *int64     `json:"-"`
}

// Colors a collection can have.
var Colors = []string{"blue", "teal", "amber", "violet", "pink", "green", "red", "slate"}

func (c *Collection) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}

func (c *Collection) SetOrganization(id int64) { c.OrganizationID = id }
