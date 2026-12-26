package models

import (
	"time"

	"go.laravel.com/model"
)

// DataSourceRowRule opens a table of a protected data source: all of its rows, or the ones
// that somebody's grants tell by the value of a column. A table without a rule is closed.
type DataSourceRowRule struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	DataSourceID   int64     `json:"-"`
	SchemaName     string    `json:"-"` // empty for the default one
	Table          string    `json:"-" db:"table_name"`
	Mode           string    `json:"-"` // all or filter
	ColumnName     *string   `json:"-"`
	ColumnType     *string   `json:"-"`
	AttributeName  *string   `json:"-"` // of the members, whose values open rows too
	KnownColumns   *string   `json:"-"` // a list in JSON, when some column is hidden from somebody
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (r *DataSourceRowRule) SetOrganization(id int64) { r.OrganizationID = id }

// DataSourceRowGrant lets a member or a group read the rows with some values.
type DataSourceRowGrant struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	RowRuleID      int64     `json:"-"`
	UserID         *int64    `json:"-"`
	AccessGroupID  *int64    `json:"-"`
	AllowedValues  string    `json:"-"` // a list in JSON
	EveryRow       bool      `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (g *DataSourceRowGrant) SetOrganization(id int64) { g.OrganizationID = id }

// DataSourceHiddenColumn keeps a column of the table of a rule from the groups it names, or
// from everybody but them.
type DataSourceHiddenColumn struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	RowRuleID      int64     `json:"-"`
	ColumnName     string    `json:"-"`
	Everyone       bool      `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (c *DataSourceHiddenColumn) SetOrganization(id int64) { c.OrganizationID = id }
