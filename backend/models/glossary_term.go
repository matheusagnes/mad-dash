package models

import (
	"context"
	"time"

	"go.laravel.com/model"

	"app/api"
)

// GlossaryTerm is what a word means in an organization.
type GlossaryTerm struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	Name           string     `json:"-"`
	Definition     string     `json:"-"`
	CreatedBy      *int64     `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
	DeletedAt      *time.Time `json:"-"`
	DeletedBy      *int64     `json:"-"`
}

func (t *GlossaryTerm) SetOrganization(id int64) { t.OrganizationID = id }

func (t *GlossaryTerm) Creating(ctx context.Context) error {
	t.ULID = newULID(ctx)

	return nil
}

type GlossaryTermSummary struct {
	ULID       string  `json:"ulid"`
	Name       string  `json:"name"`
	Definition string  `json:"definition"`
	UpdatedAt  *string `json:"updatedAt"`
}

func (t *GlossaryTerm) Summary() GlossaryTermSummary {
	return GlossaryTermSummary{t.ULID, t.Name, t.Definition, api.Time(&t.UpdatedAt)}
}
