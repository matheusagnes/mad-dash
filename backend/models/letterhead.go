package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/widget"
)

// Letterhead is what the reports of an organization share at the top and at the bottom of
// their pages.
type Letterhead struct {
	model.Model

	ID             int64                       `json:"-"`
	ULID           string                      `json:"-" db:"ulid"`
	OrganizationID int64                       `json:"-"`
	Name           string                      `json:"-"`
	Header         *db.JSON[widget.ReportBand] `json:"-"`
	Footer         *db.JSON[widget.ReportBand] `json:"-"`
	Logo           *string                     `json:"-"` // a PNG or JPEG as a data URI
	CreatedBy      *int64                      `json:"-"`
	CreatedAt      time.Time                   `json:"-"`
	UpdatedAt      time.Time                   `json:"-"`
	DeletedAt      *time.Time                  `json:"-"`
	DeletedBy      *int64                      `json:"-"`
}

func (l *Letterhead) SetOrganization(id int64) { l.OrganizationID = id }

func (l *Letterhead) Creating(ctx context.Context) error {
	l.ULID = newULID(ctx)

	return nil
}

type LetterheadSummary struct {
	ULID      string             `json:"ulid"`
	Name      string             `json:"name"`
	Header    *widget.ReportBand `json:"header"`
	Footer    *widget.ReportBand `json:"footer"`
	Logo      *string            `json:"logo"`
	UpdatedAt *string            `json:"updatedAt"`
}

func (l *Letterhead) Summary() LetterheadSummary {
	return LetterheadSummary{l.ULID, l.Name, bandOf(l.Header), bandOf(l.Footer), l.Logo, api.Time(&l.UpdatedAt)}
}

func bandOf(stored *db.JSON[widget.ReportBand]) *widget.ReportBand {
	if stored == nil {
		return nil
	}

	return &stored.V
}
