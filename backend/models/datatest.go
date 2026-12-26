package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
)

// What the last look at a DataTest found. Without one nobody looked yet.
const (
	TestPassed = "passed"
	TestBroken = "broken" // the number is not the one that was expected
	TestFailed = "failed" // there is no number
)

// DataTest expects something of a number of a model: of a metric, or of how many rows there are. With a
// segment, it is only about the rows of it.
type DataTest struct {
	model.Model

	ID             int64    `json:"-"`
	ULID           string   `json:"-" db:"ulid"`
	OrganizationID int64    `json:"-"`
	DatasetID      int64    `json:"-"`
	Name           string   `json:"-"`
	Metric         *string  `json:"-"` // or nil for the rows
	Segment        *string  `json:"-"`
	Least          *float64 `json:"-"`
	Most           *float64 `json:"-"`
	// Rhythm is when somebody looks, or nil for only when they ask.
	Rhythm    *db.JSON[lake.Rhythm] `json:"-"`
	NextAt    *time.Time            `json:"-"`
	Status    *string               `json:"-"`
	Value     *float64              `json:"-"`
	Error     *string               `json:"-"`
	CheckedAt *time.Time            `json:"-"`
	CreatedBy *int64                `json:"-"`
	CreatedAt time.Time             `json:"-"`
	UpdatedAt time.Time             `json:"-"`
}

func (t *DataTest) SetOrganization(id int64) { t.OrganizationID = id }

func (t *DataTest) Creating(ctx context.Context) error {
	t.ULID = newULID(ctx)

	return nil
}

type DataTestSummary struct {
	ULID      string       `json:"ulid"`
	Name      string       `json:"name"`
	Metric    *string      `json:"metric"`
	Segment   *string      `json:"segment"`
	Least     *float64     `json:"least"`
	Most      *float64     `json:"most"`
	Rhythm    *lake.Rhythm `json:"schedule"`
	NextAt    *string      `json:"nextAt"`
	Status    *string      `json:"status"`
	Value     *float64     `json:"value"`
	Error     *string      `json:"error"`
	CheckedAt *string      `json:"checkedAt"`
}

func (t *DataTest) Summary() DataTestSummary {
	made := DataTestSummary{
		ULID: t.ULID, Name: t.Name, Metric: t.Metric, Segment: t.Segment, Least: t.Least, Most: t.Most, NextAt: api.Time(t.NextAt),
		Status: t.Status, Value: t.Value, Error: t.Error, CheckedAt: api.Time(t.CheckedAt),
	}
	if t.Rhythm != nil {
		made.Rhythm = &t.Rhythm.V
	}

	return made
}
