package models

import (
	"time"

	"go.laravel.com/model"
)

// Referral says which organization brought another one here.
type Referral struct {
	model.Model

	ID             int64
	OrganizationID int64 // who shared the link
	BroughtID      int64
	CreatedAt      time.Time

	Organization *Organization `model:"belongs_to"`
	Brought      *Organization `model:"belongs_to,foreign_key=brought_id"`
}

func (r *Referral) SetOrganization(id int64) { r.OrganizationID = id }
