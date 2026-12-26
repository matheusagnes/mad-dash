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
	Params    jsontext.Value `json:"params"`
	CreatedAt *string        `json:"createdAt"`
	UpdatedAt *string        `json:"updatedAt"`
}

func (s *SQLSnippet) Summary() SQLSnippetSummary {
	return SQLSnippetSummary{s.ULID, s.Name, s.Description, s.SQL, jsontext.Value(s.Params), api.Time(&s.CreatedAt), api.Time(&s.UpdatedAt)}
}
