package models

import (
	"time"

	"go.laravel.com/model"
)

// XrayRun remembers what was made together with a dashboard, so that all of it can be
// thrown away.
type XrayRun struct {
	model.Model

	ID               int64     `json:"-"`
	OrganizationID   int64     `json:"-"`
	DashboardID      int64     `json:"-"`
	DatasetID        *int64    `json:"-"`
	DatasetGenerated bool      `json:"-"`                   // the model was made for it
	WidgetULIDs      string    `json:"-" db:"widget_ulids"` // JSON
	SourceTable      *string   `json:"-"`
	CreatedBy        *int64    `json:"-"`
	CreatedAt        time.Time `json:"-"`
	UpdatedAt        time.Time `json:"-"`
}

func (x *XrayRun) SetOrganization(id int64) { x.OrganizationID = id }
