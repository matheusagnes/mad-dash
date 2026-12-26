package models

import (
	"context"
	"encoding/json/v2"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// OAuthClient is a program that asked to be known, so that people can connect it with their
// account. Any program can, so its name proves nothing.
type OAuthClient struct {
	model.Model

	ID           int64             `json:"-"`
	ULID         string            `json:"-" db:"ulid"` // its client_id
	Name         string            `json:"-"`
	RedirectURIs db.JSON[[]string] `json:"-" db:"redirect_uris"`
	CreatedAt    time.Time         `json:"-"`
	UpdatedAt    time.Time         `json:"-"`
}

func (OAuthClient) TableName() string { return "oauth_clients" }

func (c *OAuthClient) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}

// OAuthGrant is what a person let a program do in one organization. The program changes the
// code for an AgentToken, and renews that one with a secret that works once. Only the sha256
// of each secret is stored.
type OAuthGrant struct {
	model.Model

	ID             int64             `json:"-"`
	OrganizationID int64             `json:"-"`
	UserID         int64             `json:"-"`
	ClientID       int64             `json:"-"`
	TokenID        *int64            `json:"-"` // nil until the code is used
	Scopes         db.JSON[[]string] `json:"-"`
	RedirectURI    string            `json:"-"`
	Challenge      string            `json:"-"`
	CodeHash       string            `json:"-"`
	CodeExpiresAt  time.Time         `json:"-"`
	RenewalHash    *string           `json:"-"`
	// SpentHash is the one before. Whoever sends it again has a copy.
	SpentHash        *string    `json:"-"`
	RenewalExpiresAt *time.Time `json:"-"`
	CreatedAt        time.Time  `json:"-"`
	UpdatedAt        time.Time  `json:"-"`

	Organization *Organization `json:"-" model:"belongs_to"`
	User         *User         `json:"-" model:"belongs_to"`
	Client       *OAuthClient  `json:"-" model:"belongs_to"`
	Token        *AgentToken   `json:"-" model:"belongs_to"`
}

func (OAuthGrant) TableName() string { return "oauth_grants" }

func (g *OAuthGrant) SetOrganization(id int64) { g.OrganizationID = id }

// Programs says who may connect one with their account.
type Programs struct {
	// Everyone is for the ones who are not administrators, who always may.
	Everyone bool `json:"everyone,omitzero"`
}

func (o *Organization) Programs() Programs {
	var settings struct {
		Programs Programs `json:"programs"`
	}
	if o.Settings == nil || json.Unmarshal([]byte(*o.Settings), &settings) != nil {
		return Programs{}
	}

	return settings.Programs
}

func (o *Organization) ConnectPrograms(chosen Programs) error {
	if chosen == (Programs{}) {
		return o.set("programs", nil)
	}

	return o.set("programs", chosen)
}

// ConnectsPrograms needs the organization loaded. The people of a customer never connect one: a
// program would read for them outside of the pages that they have.
func (m *Membership) ConnectsPrograms() bool {
	return !m.External && (m.Role.Includes(Admin) || m.Organization.Programs().Everyone)
}
