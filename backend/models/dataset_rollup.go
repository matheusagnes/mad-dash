package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/rollup"
	"app/engine/schedule"
)

// DatasetRollup is a table with some metrics of a model already added up by some of its
// fields.
type DatasetRollup struct {
	model.Model

	ID             int64                      `json:"-"`
	ULID           string                     `json:"-" db:"ulid"`
	OrganizationID int64                      `json:"-"`
	DatasetID      int64                      `json:"-"`
	CreatedBy      *int64                     `json:"-"`
	Name           string                     `json:"-"`
	Definition     db.JSON[rollup.Definition] `json:"-"`
	Schedule       db.JSON[schedule.Schedule] `json:"-"` // when the table is made again
	Status         string                     `json:"-"` // idle, ok or error
	LastRunAt      *time.Time                 `json:"-"`
	LastRowCount   *int64                     `json:"-"`
	Error          *string                    `json:"-"`
	Token          *string                    `json:"-"` // of the table, another one each time it is made
	DefinitionHash *string                    `json:"-"` // of all that the rows of the table came from
	CreatedAt      time.Time                  `json:"-"`
	UpdatedAt      time.Time                  `json:"-"`
}

func (r *DatasetRollup) SetOrganization(id int64) { r.OrganizationID = id }

func (r *DatasetRollup) Creating(ctx context.Context) error {
	r.ULID = newULID(ctx)

	return nil
}

// Fresh tells whether there is a table recent enough to answer. No age is no limit.
func (r *DatasetRollup) Fresh(now time.Time, age time.Duration) bool {
	return r.Status == "ok" && r.Token != nil && recent(r.LastRunAt, now, age)
}

func recent(at *time.Time, now time.Time, age time.Duration) bool {
	return at != nil && (age <= 0 || now.Sub(*at).Abs() <= age)
}

type DatasetRollupSummary struct {
	ULID       string            `json:"ulid"`
	Name       string            `json:"name"`
	Definition rollup.Definition `json:"definition"`
	Schedule   schedule.Schedule `json:"schedule"`
	Status     string            `json:"status"`
	LastRunAt  *string           `json:"lastRunAt"`
	RowCount   *int64            `json:"rowCount"`
	Error      *string           `json:"error"`
	Fresh      bool              `json:"fresh"`
}

func (r *DatasetRollup) Summary(now time.Time, age time.Duration) DatasetRollupSummary {
	return DatasetRollupSummary{
		ULID: r.ULID, Name: r.Name, Definition: r.Definition.V, Schedule: r.Schedule.V, Status: r.Status,
		LastRunAt: api.Time(r.LastRunAt), RowCount: r.LastRowCount, Error: r.Error, Fresh: r.Fresh(now, age),
	}
}

// NoTable are the values of a rollup whose table was not made yet.
func NoTable() db.Values {
	return db.Values{
		"status": "idle", "last_run_at": nil, "last_row_count": nil, "error": nil, "token": nil, "definition_hash": nil,
	}
}
