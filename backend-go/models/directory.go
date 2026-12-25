package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
)

// ScimToken is what the directory of an organization presents. Only the sha256 of the
// secret is stored, and a revoked token stays, to tell who provisioned whom.
type ScimToken struct {
	model.Model

	ID             int64      `json:"-"`
	OrganizationID int64      `json:"-"`
	CreatedBy      *int64     `json:"-"`
	Name           string     `json:"-"`
	TokenPrefix    string     `json:"-"`
	TokenHash      string     `json:"-"`
	LastUsedAt     *time.Time `json:"-"`
	RevokedAt      *time.Time `json:"-"`
	ExpiresAt      *time.Time `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`

	Organization *Organization `json:"-" model:"belongs_to"`
	Creator      *User         `json:"-" model:"belongs_to,foreign_key=created_by"`
}

func (t *ScimToken) SetOrganization(id int64) { t.OrganizationID = id }

// ScimTokenSummary is what the API shows of a token.
type ScimTokenSummary struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	TokenPrefix string  `json:"tokenPrefix"`
	LastUsedAt  *string `json:"lastUsedAt"`
	ExpiresAt   *string `json:"expiresAt"`
	RevokedAt   *string `json:"revokedAt"`
	CreatedAt   *string `json:"createdAt"`
	CreatedBy   *string `json:"createdBy"`
}

// Summary needs the creator loaded.
func (t *ScimToken) Summary() ScimTokenSummary {
	summary := ScimTokenSummary{
		ID: t.ID, Name: t.Name, TokenPrefix: t.TokenPrefix, LastUsedAt: api.Time(t.LastUsedAt),
		ExpiresAt: api.Time(t.ExpiresAt), RevokedAt: api.Time(t.RevokedAt), CreatedAt: api.Time(&t.CreatedAt),
	}
	if t.Creator != nil {
		summary.CreatedBy = &t.Creator.Name
	}

	return summary
}

// ScimGroup is a group of the directory. The role it gives is in the SsoConnection.
type ScimGroup struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	ULID           string    `json:"-" db:"ulid"`
	DisplayName    string    `json:"-"`
	ExternalID     *string   `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (g *ScimGroup) SetOrganization(id int64) { g.OrganizationID = id }

func (g *ScimGroup) Creating(ctx context.Context) error {
	g.ULID = newULID(ctx)

	return nil
}

// ScimGroupMember puts a person in a group. They may have left the organization since.
type ScimGroupMember struct {
	model.Model

	ID          int64     `json:"-"`
	ScimGroupID int64     `json:"-"`
	UserID      int64     `json:"-"`
	CreatedAt   time.Time `json:"-"`
	UpdatedAt   time.Time `json:"-"`

	User *User `json:"-" model:"belongs_to"`
}

func (ScimGroupMember) TableName() string { return "scim_group_user" }

// SsoConnection is how an organization trusts its identity provider.
type SsoConnection struct {
	model.Model

	ID             int64                     `json:"-"`
	OrganizationID int64                     `json:"-"`
	ULID           string                    `json:"-" db:"ulid"`
	GroupRoleMap   *db.JSON[map[string]Role] `json:"-"`
	DefaultRole    Role                      `json:"-" db:",default"`
	CreatedAt      time.Time                 `json:"-"`
	UpdatedAt      time.Time                 `json:"-"`
}

func (c *SsoConnection) SetOrganization(id int64) { c.OrganizationID = id }

func (c *SsoConnection) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}
