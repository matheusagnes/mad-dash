package models

import (
	"time"

	"go.laravel.com/model"
)

// MemberAttributes is all that one origin says about a member.
type MemberAttributes struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	UserID         int64     `json:"-"`
	Source         Source    `json:"-"`
	Values         string    `json:"-" db:"attribute_values"` // lists by the name of the attribute, in JSON
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (MemberAttributes) TableName() string { return "member_attributes" }

func (a *MemberAttributes) SetOrganization(id int64) { a.OrganizationID = id }
