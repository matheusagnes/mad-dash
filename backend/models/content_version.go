package models

import (
	"time"

	"go.laravel.com/model"
)

// ContentVersion is a model or a widget as somebody saved it. It never changes, and the last
// one is the content of now.
type ContentVersion struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	SubjectType    Kind      `json:"-"`
	SubjectID      int64     `json:"-"`
	Version        int64     `json:"-"`
	Name           string    `json:"-"`
	Description    *string   `json:"-"`
	Body           string    `json:"-"` // JSON
	Changes        string    `json:"-"` // JSON, since the version before
	RestoredFrom   *int64    `json:"-"`
	CreatedBy      *int64    `json:"-"`
	CreatedAt      time.Time `json:"-"`

	Author *User `json:"-" model:"belongs_to,foreign_key=created_by"`
}

func (v *ContentVersion) SetOrganization(id int64) { v.OrganizationID = id }
