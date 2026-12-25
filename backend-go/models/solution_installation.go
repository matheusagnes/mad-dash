package models

import (
	"time"

	"go.laravel.com/model"
)

// SolutionInstallation remembers what a package made in an organization, so that the next
// version of the package updates it. Package solutions writes it.
type SolutionInstallation struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	Key            string    `json:"-"`
	Resources      string    `json:"-"` // JSON
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (i *SolutionInstallation) SetOrganization(id int64) { i.OrganizationID = id }
