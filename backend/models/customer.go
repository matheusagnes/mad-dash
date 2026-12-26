package models

import (
	"context"
	"encoding/json/v2"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Customer is a client of the organization, or a branch, a unit, a project: something with
// its own connections, dashboards and people, that the others must not see.
type Customer struct {
	model.Model

	ID             int64  `json:"-"`
	ULID           string `json:"-" db:"ulid"`
	OrganizationID int64  `json:"-"`
	Name           string `json:"-"`
	// Code is how the systems of the organization know it, in the tables with rows of many.
	Code      *string          `json:"-"`
	BrandText string           `json:"-" db:"brand_json"`
	Paused    db.JSON[[]Pause] `json:"-" db:"paused_json"`
	// ArchivedAt closes everything of the customer to who is not an administrator.
	ArchivedAt *time.Time `json:"-"`
	CreatedBy  *int64     `json:"-"`
	CreatedAt  time.Time  `json:"-"`
	UpdatedAt  time.Time  `json:"-"`
}

// Pause is something that was sent by itself until the customer was archived. Somebody has to
// say that it goes on.
type Pause struct {
	Kind string `json:"kind"` // alert, outlet or subscription
	ULID string `json:"ulid"`
}

func (c *Customer) SetOrganization(id int64) { c.OrganizationID = id }

func (c *Customer) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}

// Brand has the logos and the color, and nothing of the rest.
func (c *Customer) Brand() Brand {
	var brand Brand
	if json.Unmarshal([]byte(c.BrandText), &brand) != nil {
		return Brand{}
	}

	return Brand{Accent: brand.Accent, Logo: brand.Logo, LogoDark: brand.LogoDark}
}

// Text is how it is kept.
func (b Brand) Text() (string, error) {
	text, err := json.Marshal(b)

	return string(text), err
}

// Over puts what a customer chose over the brand of the organization.
func (b Brand) Over(c *Customer) Brand {
	if c == nil {
		return b
	}
	own := c.Brand()
	if own.Accent != "" {
		b.Accent = own.Accent
	}
	// The dark one of the organization would be another logo.
	if own.Logo != nil || own.LogoDark != nil {
		b.Logo, b.LogoDark = own.Logo, own.LogoDark
	}

	return b
}
