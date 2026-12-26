package models

import (
	"time"

	"go.laravel.com/model"
)

// TemplateCopy is the dashboard that a customer has of a template.
type TemplateCopy struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	TemplateID     int64     `json:"-"`
	CustomerID     int64     `json:"-"`
	CopyID         int64     `json:"-"`
	Key            string    `json:"-"` // of its installation, which tells what somebody changed
	Sources        string    `json:"-"` // JSON: the ULID of a connection for each one of the template
	Contents       string    `json:"-"` // a hash of what the template was
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (c *TemplateCopy) SetOrganization(id int64) { c.OrganizationID = id }
