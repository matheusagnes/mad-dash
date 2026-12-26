package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// CustomerOverview has what an organization wants to know of each of its customers, side by side.
type CustomerOverview struct {
	model.Model

	ID             int64                `json:"-"`
	OrganizationID int64                `json:"-"`
	Indicators     db.JSON[[]Indicator] `json:"-" db:"indicators_json"`
	CreatedAt      time.Time            `json:"-"`
	UpdatedAt      time.Time            `json:"-"`
}

func (o *CustomerOverview) SetOrganization(id int64) { o.OrganizationID = id }

// Indicator is one number of each customer: the sum of some readings, or a formula over the other
// indicators.
type Indicator struct {
	Key      string    `json:"key"` // its name in the formulas
	Name     string    `json:"name"`
	Readings []Reading `json:"readings"`
	Formula  string    `json:"formula,omitzero"`
	Percent  bool      `json:"percent,omitzero"` // how to write the result of a formula
}

// Reading is a metric of a model, counted by a date.
type Reading struct {
	Dataset string `json:"dataset"` // ULID
	Metric  string `json:"metric"`
	Field   string `json:"field"`
	// By is the field with the code of the customer, in a table with the rows of many.
	By string `json:"by,omitzero"`
}
