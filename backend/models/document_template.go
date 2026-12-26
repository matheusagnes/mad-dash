package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/document"
)

// DocumentTemplate makes documents from the rows of one table: a file of a word processor with
// places for them, or a sheet of labels.
type DocumentTemplate struct {
	model.Model

	ID             int64                     `json:"-"`
	ULID           string                    `json:"-" db:"ulid"`
	OrganizationID int64                     `json:"-"`
	WidgetID       int64                     `json:"-"`
	Name           string                    `json:"-"`
	Word           []byte                    `json:"-"`
	Labels         *db.JSON[document.Labels] `json:"-"` // or else Word is there
	CreatedBy      *int64                    `json:"-"`
	CreatedAt      time.Time                 `json:"-"`
	UpdatedAt      time.Time                 `json:"-"`
}

func (d *DocumentTemplate) SetOrganization(id int64) { d.OrganizationID = id }

func (d *DocumentTemplate) Creating(ctx context.Context) error {
	d.ULID = newULID(ctx)

	return nil
}

type DocumentTemplateSummary struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
	Kind string `json:"kind"` // word or labels
	// Labels are only for who may change them: they name columns that others may not see.
	Labels *document.Labels `json:"labels,omitzero"`
}

func (d *DocumentTemplate) Summary(mayEdit bool) DocumentTemplateSummary {
	shown := DocumentTemplateSummary{ULID: d.ULID, Name: d.Name, Kind: "word"}
	if d.Labels != nil {
		shown.Kind = "labels"
		if mayEdit {
			shown.Labels = &d.Labels.V
		}
	}

	return shown
}
