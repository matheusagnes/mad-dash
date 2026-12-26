package models

import (
	"encoding/json/v2"
	"time"

	"go.laravel.com/model"

	"app/api"
	engine "app/engine/model"
)

// TableMetadata is how an administrator wants a table of a customer to be shown. It never
// changes what a query answers. The table is known by name: the catalog is written again
// each time the database is read.
type TableMetadata struct {
	model.Model

	ID             int64      `json:"-"`
	OrganizationID int64      `json:"-"`
	DataSourceID   int64      `json:"-"`
	Table          string     `json:"-" db:"table_name"`
	DisplayName    *string    `json:"-"`
	Description    *string    `json:"-"`
	Hidden         bool       `json:"-" db:"is_hidden"`
	Internal       bool       `json:"-" db:"is_internal"` // only for who edits content
	InLibrary      bool       `json:"-"`
	Kind           *string    `json:"-"` // of TableKinds
	OwnerID        *int64     `json:"-"` // who answers for it
	LabelColumn    *string    `json:"-"` // what a row is known by
	OrphanedAt     *time.Time `json:"-"` // when the table was gone
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
}

// TableKinds are what the rows of a table can be.
var TableKinds = []string{"person", "product", "transaction", "event", "place", "reference"}

func (TableMetadata) TableName() string { return "table_metadata" }

func (t *TableMetadata) SetOrganization(id int64) { t.OrganizationID = id }

func (t *TableMetadata) Empty() bool {
	return t.DisplayName == nil && t.Description == nil && t.LabelColumn == nil && t.Kind == nil && t.OwnerID == nil &&
		!t.Hidden && !t.Internal && !t.InLibrary
}

// Title is the name to show.
func (t *TableMetadata) Title() string {
	if t.DisplayName != nil {
		return *t.DisplayName
	}

	return t.Table
}

type TableMetadataSummary struct {
	Table       string  `json:"table,omitzero"`
	DisplayName *string `json:"displayName"`
	Description *string `json:"description"`
	Hidden      bool    `json:"hidden"`
	Internal    bool    `json:"internal"`
	Library     bool    `json:"library"`
	Kind        *string `json:"kind"`
	LabelColumn *string `json:"labelColumn"`
	OrphanedAt  *string `json:"orphanedAt"`
}

func (t *TableMetadata) Summary() TableMetadataSummary {
	return TableMetadataSummary{
		t.Table, t.DisplayName, t.Description, t.Hidden, t.Internal, t.InLibrary, t.Kind, t.LabelColumn, api.Time(t.OrphanedAt),
	}
}

// ColumnMetadata is the same for a column. With a foreign key, the values are shown as
// the label of the row they point to.
type ColumnMetadata struct {
	model.Model

	ID             int64   `json:"-"`
	OrganizationID int64   `json:"-"`
	DataSourceID   int64   `json:"-"`
	Table          string  `json:"-" db:"table_name"`
	Column         string  `json:"-" db:"column_name"`
	DisplayName    *string `json:"-"`
	Description    *string `json:"-"`
	Hidden         bool    `json:"-" db:"is_hidden"`
	NotAdditive    bool    `json:"-"` // the sum of its numbers means nothing, and neither does their average
	SemanticType   *string `json:"-"`
	FormatOptions  *string `json:"-"` // JSON
	// ReadType and Reading are for a column with values that its type does not tell, as a date
	// in a text. They are both there or not.
	ReadType      *string    `json:"-"`
	Reading       *string    `json:"-"`
	FKTable       *string    `json:"-" db:"fk_table"`
	FKKeyColumn   *string    `json:"-" db:"fk_key_column"`
	FKLabelColumn *string    `json:"-" db:"fk_label_column"` // nil for the one of its table
	OrphanedAt    *time.Time `json:"-"`
	CreatedAt     time.Time  `json:"-"`
	UpdatedAt     time.Time  `json:"-"`
}

func (ColumnMetadata) TableName() string { return "column_metadata" }

func (c *ColumnMetadata) SetOrganization(id int64) { c.OrganizationID = id }

func (c *ColumnMetadata) Empty() bool {
	return c.DisplayName == nil && c.Description == nil && c.SemanticType == nil && c.Reading == nil && c.FKTable == nil && !c.Hidden && !c.NotAdditive
}

// Label is the name to show.
func (c *ColumnMetadata) Label() string {
	if c.DisplayName != nil {
		return *c.DisplayName
	}

	return c.Column
}

// ReadAs is a type and how a value of it is written in the column.
type ReadAs struct {
	Type engine.FieldType `json:"type"`
	Read engine.Reading   `json:"read"`
}

// ReadAs is nil when the type of the column says what its values are.
func (c *ColumnMetadata) ReadAs() *ReadAs {
	if c.Reading == nil || c.ReadType == nil {
		return nil
	}

	return &ReadAs{engine.FieldType(*c.ReadType), engine.Reading(*c.Reading)}
}

// Options is nil when nobody chose any.
func (c *ColumnMetadata) Options() *engine.FormatOptions {
	if c.FormatOptions == nil {
		return nil
	}
	options := &engine.FormatOptions{}
	if json.Unmarshal([]byte(*c.FormatOptions), options) != nil || *options == (engine.FormatOptions{}) {
		return nil
	}

	return options
}

type ColumnMetadataSummary struct {
	Table         string                `json:"table"`
	Column        string                `json:"column"`
	DisplayName   *string               `json:"displayName"`
	Description   *string               `json:"description"`
	Hidden        bool                  `json:"hidden"`
	SemanticType  *string               `json:"semanticType"`
	FormatOptions *engine.FormatOptions `json:"formatOptions"`
	ReadAs        *ReadAs               `json:"readAs,omitzero"`
	FK            *ForeignKey           `json:"fk"`
	OrphanedAt    *string               `json:"orphanedAt"`
	NotAdditive   bool                  `json:"notAdditive,omitzero"`
}

type ForeignKey struct {
	Table       string  `json:"table"`
	KeyColumn   *string `json:"keyColumn"`
	LabelColumn *string `json:"labelColumn"`
}

func (c *ColumnMetadata) ForeignKey() *ForeignKey {
	if c.FKTable == nil {
		return nil
	}

	return &ForeignKey{*c.FKTable, c.FKKeyColumn, c.FKLabelColumn}
}

func (c *ColumnMetadata) Summary() ColumnMetadataSummary {
	return ColumnMetadataSummary{
		c.Table, c.Column, c.DisplayName, c.Description, c.Hidden, c.SemanticType, c.Options(), c.ReadAs(), c.ForeignKey(), api.Time(c.OrphanedAt), c.NotAdditive,
	}
}
