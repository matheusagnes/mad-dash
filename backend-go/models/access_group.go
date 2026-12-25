package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

// AccessGroup is a set of members that receives permissions together.
type AccessGroup struct {
	model.Model

	ID             int64     `json:"-"`
	ULID           string    `json:"-" db:"ulid"`
	OrganizationID int64     `json:"-"`
	Name           string    `json:"-"`
	Description    *string   `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`

	Members []User `json:"-" model:"belongs_to_many,table=access_group_members,parent_column=access_group_id,related_column=user_id"`
}

func (g *AccessGroup) SetOrganization(id int64) { g.OrganizationID = id }

func (g *AccessGroup) Creating(ctx context.Context) error {
	g.ULID = newULID(ctx)

	return nil
}
