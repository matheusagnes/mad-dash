package models

import (
	"time"

	"go.laravel.com/model"
)

// Membership is the place of a user in an organization.
type Membership struct {
	model.Model

	ID             int64 `json:"-"`
	OrganizationID int64 `json:"-"`
	UserID         int64 `json:"-"`
	Role           Role  `json:"-"`
	// External is for the people of the customers, who only read what is of their customers.
	// The groups of the customers say which ones.
	External              bool       `json:"-"`
	InvitedAt             *time.Time `json:"-"`
	JoinedAt              *time.Time `json:"-"`
	DeactivatedAt         *time.Time `json:"-"`
	OperationalMonitoring bool       `json:"-"`
	MonitoringGrantedAt   *time.Time `json:"-"`
	MonitoringGrantedBy   *int64     `json:"-"`
	ProvisionSource       Source     `json:"-" db:",default"`
	ExternalID            *string    `json:"-"`
	CreatedAt             time.Time  `json:"-"`
	UpdatedAt             time.Time  `json:"-"`

	Organization *Organization `json:"-" model:"belongs_to"`
	User         *User         `json:"-" model:"belongs_to"`
}

func (Membership) TableName() string { return "organization_user" }

func (m *Membership) SetOrganization(id int64) { m.OrganizationID = id }

// Source is who put a member in the organization, and so who decides their role.
type Source string

const (
	Local Source = "local" // somebody of the organization
	SCIM  Source = "scim"
	SAML  Source = "saml"
	LDAP  Source = "ldap"
	OIDC  Source = "oidc" // puts nobody in an organization, and only says things about them
	Host  Source = "host" // the own system of the organization
)

// Role is what a member may do. Each one may do all that the ones before it may.
type Role string

const (
	Viewer Role = "viewer"
	Editor Role = "editor"
	Admin  Role = "admin"
	Owner  Role = "owner"
)

var ranks = map[Role]int{Viewer: 1, Editor: 2, Admin: 3, Owner: 4}

// Includes is false for a role that does not exist, on either side.
func (r Role) Includes(minimum Role) bool {
	return ranks[r] > 0 && ranks[minimum] > 0 && ranks[r] >= ranks[minimum]
}
