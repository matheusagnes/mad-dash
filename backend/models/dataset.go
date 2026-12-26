package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

// Dataset is a semantic model: tables and how they join, with fields and metrics that have
// names people know. Package semantic writes it.
type Dataset struct {
	model.Model
	Verification

	ID             int64   `json:"-"`
	ULID           string  `json:"-" db:"ulid"`
	OrganizationID int64   `json:"-"`
	CollectionID   *int64  `json:"-"`
	DataSourceID   int64   `json:"-"`
	Name           string  `json:"-"`
	Slug           string  `json:"-"`
	Description    *string `json:"-"`
	Definition     string  `json:"-"` // JSON
	// DefinitionHash is of the canonical form. Version counts how many times it changed.
	DefinitionHash  string     `json:"-"`
	Version         int64      `json:"-"`
	Status          string     `json:"-"`
	Materialization *string    `json:"-"` // JSON
	SearchField     *string    `json:"-"` // whose values the search of the studio finds, nil for none
	CreatedBy       *int64     `json:"-"`
	OwnerID         *int64     `json:"-"` // who answers for it
	CreatedAt       time.Time  `json:"-"`
	UpdatedAt       time.Time  `json:"-"`
	DeletedAt       *time.Time `json:"-"`
	DeletedBy       *int64     `json:"-"`
}

func (d *Dataset) SetOrganization(id int64) { d.OrganizationID = id }

func (d *Dataset) Creating(ctx context.Context) error {
	d.ULID = newULID(ctx)

	return nil
}
