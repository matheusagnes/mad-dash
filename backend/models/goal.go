package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

// Goal is what an organization wants of a metric. Its numbers, one for each year, month or day,
// are in GoalTarget.
type Goal struct {
	model.Model

	ID             int64  `json:"-"`
	ULID           string `json:"-" db:"ulid"`
	OrganizationID int64  `json:"-"`
	DatasetID      int64  `json:"-"`
	Name           string `json:"-"`
	Metric         string `json:"-"` // of the dataset
	Field          string `json:"-"` // the date that says which period a row is in
	Kind           string `json:"-"` // of target.Kinds
	// By is the field that says which part a row is of, as a branch or somebody who sells, or
	// boards.EachCustomer. Nil is for goals of the whole.
	By *string `json:"-"`
	// TimelineID is where the end of each period is written, and MarksAsUserID who chose that:
	// the number is the one that they read.
	TimelineID    *int64     `json:"-"`
	MarksAsUserID *int64     `json:"-"`
	CreatedBy     *int64     `json:"-"`
	CreatedAt     time.Time  `json:"-"`
	UpdatedAt     time.Time  `json:"-"`
	DeletedAt     *time.Time `json:"-"`
	DeletedBy     *int64     `json:"-"`

	Dataset  *Dataset  `json:"-" model:"belongs_to"`
	Timeline *Timeline `json:"-" model:"belongs_to"`
}

// TableName is not a word of the API, or the test of the organizations would take each "goals"
// of an answer for a query.
func (Goal) TableName() string { return "metric_goals" }

func (g *Goal) SetOrganization(id int64) { g.OrganizationID = id }

func (g *Goal) Creating(ctx context.Context) error {
	g.ULID = newULID(ctx)

	return nil
}

// GoalTarget is the number of a goal for one period.
type GoalTarget struct {
	model.Model

	ID             int64   `json:"-"`
	OrganizationID int64   `json:"-"`
	GoalID         int64   `json:"-"`
	Part           string  `json:"-"` // a value of the field of By, or empty for the whole
	Unit           string  `json:"-"` // of target.Units
	StartsOn       string  `json:"-"` // the first day of the period, as 2026-12-01
	Value          float64 `json:"-"`
}

func (t *GoalTarget) SetOrganization(id int64) { t.OrganizationID = id }
