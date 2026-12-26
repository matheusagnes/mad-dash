package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// MetricDetails is what an organization says of a metric of a model, which is where the
// calculation is. A metric that nobody said anything about has none.
type MetricDetails struct {
	model.Model
	Verification

	ID             int64             `json:"-"`
	OrganizationID int64             `json:"-"`
	DatasetID      int64             `json:"-"`
	Metric         string            `json:"-"`
	OwnerID        *int64            `json:"-"`
	DateField      *string           `json:"-"` // the date that it is seen along
	Dimensions     db.JSON[[]string] `json:"-"` // the fields that it makes sense by, none for any
	InLibrary      bool              `json:"-"`
	CreatedAt      time.Time         `json:"-"`
	UpdatedAt      time.Time         `json:"-"`
}

func (MetricDetails) TableName() string { return "metric_details" }

func (m *MetricDetails) SetOrganization(id int64) { m.OrganizationID = id }
