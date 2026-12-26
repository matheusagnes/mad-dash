package models

import (
	"context"
	"encoding/json/jsontext"
	"time"

	"go.laravel.com/model"

	"app/api"
)

// UploadImport is a file that became a table. The last one of a table is its revision: what
// was read from the one before is not looked at again.
type UploadImport struct {
	model.Model

	ID                 int64     `json:"-"`
	ULID               string    `json:"-" db:"ulid"`
	OrganizationID     int64     `json:"-"`
	DataSourceID       *int64    `json:"-"`
	CreatedBy          *int64    `json:"-"`
	Imported           string    `json:"-" db:"table_name"`
	FileName           string    `json:"-"`
	FileHash           string    `json:"-"`
	SheetName          *string   `json:"-"`
	Mode               string    `json:"-"`
	RowCount           int       `json:"-"`
	Columns            string    `json:"-"` // JSON
	StorageFingerprint *string   `json:"-"`
	CreatedAt          time.Time `json:"-"`
	UpdatedAt          time.Time `json:"-"`
}

func (u *UploadImport) SetOrganization(id int64) { u.OrganizationID = id }

func (u *UploadImport) Creating(ctx context.Context) error {
	u.ULID = newULID(ctx)

	return nil
}

type UploadImportSummary struct {
	ULID      string         `json:"ulid"`
	Table     string         `json:"table"`
	FileName  string         `json:"fileName"`
	Sheet     *string        `json:"sheet"`
	Mode      string         `json:"mode"`
	RowCount  int            `json:"rowCount"`
	Columns   jsontext.Value `json:"columns"`
	CreatedAt *string        `json:"createdAt"`
}

func (u *UploadImport) Summary() UploadImportSummary {
	return UploadImportSummary{u.ULID, u.Imported, u.FileName, u.SheetName, u.Mode, u.RowCount, jsontext.Value(u.Columns), api.Time(&u.CreatedAt)}
}
