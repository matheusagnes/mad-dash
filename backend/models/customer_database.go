package models

import "go.laravel.com/model"

// CustomerDatabase is the connection that a customer reads in place of one that says that each
// customer has its own.
type CustomerDatabase struct {
	model.Model

	ID             int64 `json:"-"`
	OrganizationID int64 `json:"-"`
	CustomerID     int64 `json:"-"`
	DataSourceID   int64 `json:"-"`
	TargetID       int64 `json:"-"`
}

func (d *CustomerDatabase) SetOrganization(id int64) { d.OrganizationID = id }
