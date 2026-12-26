package models

import (
	"time"

	"go.laravel.com/model"
)

// ReaderFilters are the values that a person left in the filters of a dashboard.
type ReaderFilters struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	UserID         int64     `json:"-"`
	DashboardID    int64     `json:"-"`
	Chosen         string    `json:"-"` // JSON
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (ReaderFilters) TableName() string { return "reader_filters" }

func (f *ReaderFilters) SetOrganization(id int64) { f.OrganizationID = id }
