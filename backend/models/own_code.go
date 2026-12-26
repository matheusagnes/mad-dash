package models

import (
	"time"

	"go.laravel.com/model"
)

// OwnCode is a text that somebody let run in the cards of an organization. The text is where it is
// used, and here is only its hash.
type OwnCode struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	Hash           string    `json:"-"`
	UserID         *int64    `json:"-"`
	UserName       string    `json:"-"` // as it was
	CreatedAt      time.Time `json:"-"`
}

func (c *OwnCode) SetOrganization(id int64) { c.OrganizationID = id }
