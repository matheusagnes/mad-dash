package models

import (
	"context"
	"strings"
	"time"

	"go.laravel.com/model"
)

// Widget is a question and how its answer is drawn.
type Widget struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	CollectionID   *int64     `json:"-"`
	DashboardID    *int64     `json:"-"` // the only one that it is for, nil in the library
	DatasetID      *int64     `json:"-"`
	DataSourceID   int64      `json:"-"`
	Kind           string     `json:"-"` // of widget.Kind
	Name           string     `json:"-"`
	Slug           string     `json:"-"` // what it is called in files
	Description    *string    `json:"-"`
	Spec           string     `json:"-"` // JSON
	SpecHash       string     `json:"-"`
	CreatedBy      *int64     `json:"-"`
	OwnerID        *int64     `json:"-"` // who answers for it
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
	DeletedAt      *time.Time `json:"-"`
	DeletedBy      *int64     `json:"-"`
}

func (w *Widget) SetOrganization(id int64) { w.OrganizationID = id }

func (w *Widget) Creating(ctx context.Context) error {
	w.ULID = newULID(ctx)
	if w.Slug == "" {
		w.Slug = strings.ToLower(w.ULID)
	}

	return nil
}
