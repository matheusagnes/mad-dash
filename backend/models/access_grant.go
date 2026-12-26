package models

import (
	"time"

	"go.laravel.com/model"
)

// Subject is a kind of resource that can be restricted to some members. What is in a
// restricted one is hidden with it.
type Subject string

const (
	DataSourceSubject Subject = "datasource"
	CollectionSubject Subject = "collection"
	// WritingSubject is a WriteTarget. Nobody but administrators uses one without a grant.
	WritingSubject Subject = "writing"
)

// AccessGrant lets one member into a restricted resource. It stays when the resource is
// opened to everybody, to be there if it is restricted again.
type AccessGrant struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	SubjectType    Subject   `json:"-"`
	SubjectID      int64     `json:"-"`
	UserID         int64     `json:"-"`
	Permission     string    `json:"-"`
	Queries        string    `json:"-"` // of a connection: what they may ask it by themselves
	CreatedBy      *int64    `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`

	User *User `json:"-" model:"belongs_to"`
}

func (g *AccessGrant) SetOrganization(id int64) { g.OrganizationID = id }

// GroupAccessGrant lets the members of a group in.
type GroupAccessGrant struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	AccessGroupID  int64     `json:"-"`
	SubjectType    Subject   `json:"-"`
	SubjectID      int64     `json:"-"`
	Permission     string    `json:"-"`
	Queries        string    `json:"-"` // of a connection: what they may ask it by themselves
	CreatedBy      *int64    `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`

	Group *AccessGroup `json:"-" model:"belongs_to,foreign_key=access_group_id"`
}

func (g *GroupAccessGrant) SetOrganization(id int64) { g.OrganizationID = id }
