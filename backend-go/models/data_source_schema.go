package models

import (
	"time"

	"go.laravel.com/model"
)

// DataSourceSchema keeps the tables of a data source as they were when last read.
type DataSourceSchema struct {
	model.Model

	ID             int64      `json:"-"`
	DataSourceID   int64      `json:"-"`
	SchemaJSON     string     `json:"-" db:"schema_json"`
	TablesCount    int        `json:"-"`
	IntrospectedAt *time.Time `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
}

func (DataSourceSchema) TableName() string { return "data_source_schemas" }

// BrowseTable is one table in the catalog that "Explore data" searches.
type BrowseTable struct {
	model.Model

	ID             int64      `json:"-"`
	OrganizationID int64      `json:"-"`
	DataSourceID   int64      `json:"-"`
	SchemaName     *string    `json:"-"`
	TableTitle     string     `json:"-" db:"table_name"`
	TableType      string     `json:"-"`
	RowEstimate    *int64     `json:"-"`
	ColumnsCount   int        `json:"-"`
	ColumnsJSON    string     `json:"-" db:"columns_json"`
	SearchText     string     `json:"-"`
	SyncedAt       *time.Time `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
}

func (b *BrowseTable) SetOrganization(id int64) { b.OrganizationID = id }
