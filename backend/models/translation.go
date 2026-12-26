package models

import (
	"time"

	"go.laravel.com/model"
)

// Translation is a text of the organization in another language, for who reads outside.
type Translation struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	Locale         string    `json:"-"`
	Hash           string    `json:"-"` // of Source, which is too long for an index
	Source         string    `json:"-"`
	Text           string    `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (t *Translation) SetOrganization(id int64) { t.OrganizationID = id }
