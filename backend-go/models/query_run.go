package models

import (
	"time"

	"go.laravel.com/model"
)

// QueryRun is one execution on the database of a customer. It holds plain ids, to outlive
// what they point to.
type QueryRun struct {
	model.Model

	ID                int64     `json:"-"`
	OrganizationID    int64     `json:"-"`
	DataSourceID      int64     `json:"-"`
	WidgetID          *int64    `json:"-"`
	DashboardID       *int64    `json:"-"`
	DatasetID         *int64    `json:"-"`
	Source            string    `json:"-"` // what asked for it
	SourceFingerprint *string   `json:"-"`
	UserID            *int64    `json:"-"`
	EmbedJTI          *string   `json:"-" db:"embed_jti"`
	SQL               string    `json:"-" db:"sql"`
	BindingsCount     int       `json:"-"`
	Status            string    `json:"-"`
	RowCount          *int      `json:"-"`
	ExecMS            *int64    `json:"-" db:"exec_ms"`
	CacheHit          bool      `json:"-"`
	Error             *string   `json:"-"` // the words of the database
	ErrorCode         *string   `json:"-"` // what the API answered
	ErrorHint         *string   `json:"-"`
	CreatedAt         time.Time `json:"-"`
}

func (q *QueryRun) SetOrganization(id int64) { q.OrganizationID = id }
