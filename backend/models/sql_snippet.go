package models

import (
	"context"
	"encoding/json/jsontext"
	"time"

	"go.laravel.com/model"

	"app/api"
)

// SQLSnippet is a piece of SQL to paste in the editor. Nothing here runs it.
type SQLSnippet struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	Name           string     `json:"-"`
	Description    *string    `json:"-"`
	SQL            string     `json:"-" db:"sql"`
	CollectionID   *int64     `json:"-"`
	Params         string     `json:"-" db:"params_json"`
	CreatedBy      *int64     `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
	DeletedAt      *time.Time `json:"-"`
	DeletedBy      *int64     `json:"-"`
}

func (SQLSnippet) TableName() string { return "sql_snippets" }

func (s *SQLSnippet) SetOrganization(id int64) { s.OrganizationID = id }

func (s *SQLSnippet) Creating(ctx context.Context) error {
	s.ULID = newULID(ctx)

	return nil
}

type SQLSnippetSummary struct {
	ULID        string  `json:"ulid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	SQL         string  `json:"sql"`
	// Params are the :names of the SQL that whoever uses the snippet fills in.
	Params jsontext.Value `json:"params"`
	// Collection is the folder that says who sees it and who changes it. It is nil for everybody.
	Collection *SnippetFolder `json:"collection"`
	CanEdit    bool           `json:"canEdit"`
	CreatedAt  *string        `json:"createdAt"`
	UpdatedAt  *string        `json:"updatedAt"`
}

type SnippetFolder struct {
	ULID string `json:"ulid"`
	Name string `json:"name"`
}

func (s *SQLSnippet) Summary(folder *SnippetFolder, canEdit bool) SQLSnippetSummary {
	return SQLSnippetSummary{s.ULID, s.Name, s.Description, s.SQL, jsontext.Value(s.Params), folder, canEdit, api.Time(&s.CreatedAt), api.Time(&s.UpdatedAt)}
}
