package models

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"time"

	"go.laravel.com/model"

	"app/engine/meaning"
	engine "app/engine/model"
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

// TableColumn is a column in the catalog.
type TableColumn struct {
	Name      string `json:"name"`
	Type      string `json:"type"` // as the database calls it
	IsPrimary bool   `json:"isPrimary"`
	IsForeign bool   `json:"isForeign"`
	AllowNull bool   `json:"allowNull"`
	// ReadAs is what its values were found to be, when the type does not tell.
	ReadAs *engine.ReadAs `json:"readAs,omitzero"`
}

func (c *TableColumn) Meaning() meaning.Column {
	return meaning.Column{Name: c.Name, Native: c.Type, Key: c.IsPrimary || c.IsForeign, ReadAs: c.ReadAs}
}

// Keep leaves only some of the columns.
func (b *BrowseTable) Keep(which func(column string) bool) error {
	columns, err := b.Columns()
	if err != nil {
		return err
	}
	columns = slices.DeleteFunc(columns, func(c TableColumn) bool { return !which(c.Name) })
	kept, err := json.Marshal(columns)
	b.ColumnsJSON, b.ColumnsCount = string(kept), len(columns)

	return err
}

func (b *BrowseTable) Columns() ([]TableColumn, error) {
	var columns []TableColumn
	if err := json.Unmarshal([]byte(b.ColumnsJSON), &columns); err != nil {
		return nil, fmt.Errorf("the columns of the table %s: %w", b.TableTitle, err)
	}

	return columns, nil
}
