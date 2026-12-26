package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Space is a copy of the content of an organization, to change it apart and bring the changes back.
// The copy is an organization by itself, that only the administrators of the first one enter.
type Space struct {
	model.Model

	ID             int64               `json:"-"`
	ULID           string              `json:"-" db:"ulid"`
	OrganizationID int64               `json:"-"`
	CopyID         int64               `json:"-"` // the organization that it is
	Name           string              `json:"-"`
	Started        db.JSON[SpaceStart] `json:"-"`
	LeftOut        db.JSON[[]string]   `json:"-"` // what was not copied: files, and connections by name
	CreatedBy      *int64              `json:"-"`
	CreatedAt      time.Time           `json:"-"`
	UpdatedAt      time.Time           `json:"-"`
}

// SpaceStart is what each side had when they were last the same, by file. The same content may be
// written in another way in each one.
type SpaceStart struct {
	Home map[string]string `json:"home"`
	Copy map[string]string `json:"copy"`
}

func (Space) TableName() string { return "content_spaces" }

func (s *Space) SetOrganization(id int64) { s.OrganizationID = id }

func (s *Space) Creating(ctx context.Context) error {
	s.ULID = newULID(ctx)

	return nil
}
