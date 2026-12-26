package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
)

// AgentToken lets a program act as the person who made it, in one organization. Only the
// sha256 of the secret is stored, and a revoked token stays, to tell what was done with it.
type AgentToken struct {
	model.Model

	ID             int64              `json:"-"`
	OrganizationID int64              `json:"-"`
	CreatedBy      *int64             `json:"-"`
	Name           string             `json:"-"`
	TokenPrefix    string             `json:"-"`
	TokenHash      string             `json:"-"`
	AllowedTools   *db.JSON[[]string] `json:"-"` // nil for the ones that take nothing away
	// Scopes are for a program that a person connected, in place of a list of tools.
	Scopes     *db.JSON[[]string] `json:"-"`
	LastUsedAt *time.Time         `json:"-"`
	RevokedAt  *time.Time         `json:"-"`
	ExpiresAt  *time.Time         `json:"-"`
	CreatedAt  time.Time          `json:"-"`
	UpdatedAt  time.Time          `json:"-"`

	Organization *Organization `json:"-" model:"belongs_to"`
	Creator      *User         `json:"-" model:"belongs_to,foreign_key=created_by"`
}

func (AgentToken) TableName() string { return "mcp_access_tokens" }

func (t *AgentToken) SetOrganization(id int64) { t.OrganizationID = id }

// AgentTokenSummary is what the API shows of a token.
type AgentTokenSummary struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	TokenPrefix  string    `json:"tokenPrefix"`
	AllowedTools *[]string `json:"allowedTools"`
	// Scopes is null for a token that somebody copied into a program.
	Scopes     *[]string `json:"scopes"`
	LastUsedAt *string   `json:"lastUsedAt"`
	ExpiresAt  *string   `json:"expiresAt"`
	RevokedAt  *string   `json:"revokedAt"`
	CreatedAt  *string   `json:"createdAt"`
	CreatedBy  *string   `json:"createdBy"`
	// Mine tells the reader that it acts as them.
	Mine bool `json:"mine"`
}

// Summary needs the creator loaded.
func (t *AgentToken) Summary(reader int64) AgentTokenSummary {
	summary := AgentTokenSummary{
		ID: t.ID, Name: t.Name, TokenPrefix: t.TokenPrefix, LastUsedAt: api.Time(t.LastUsedAt),
		ExpiresAt: api.Time(t.ExpiresAt), RevokedAt: api.Time(t.RevokedAt), CreatedAt: api.Time(&t.CreatedAt),
		Mine: t.CreatedBy != nil && *t.CreatedBy == reader,
	}
	if t.AllowedTools != nil {
		summary.AllowedTools = &t.AllowedTools.V
	}
	if t.Scopes != nil {
		summary.Scopes, summary.ExpiresAt = &t.Scopes.V, nil // the program renews it
	}
	if t.Creator != nil {
		summary.CreatedBy = &t.Creator.Name
	}

	return summary
}

// AgentCall is one tool that was used with a token, whether it worked or not.
type AgentCall struct {
	model.Model

	ID             int64     `json:"id"`
	TokenID        int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	Tool           string    `json:"tool"`
	OK             bool      `json:"ok" db:"ok"`
	DurationMS     *int64    `json:"durationMs" db:"duration_ms"`
	ErrorCode      *string   `json:"errorCode"`
	ArgsSummary    *string   `json:"args"`
	CreatedAt      time.Time `json:"-"`
}

func (AgentCall) TableName() string { return "mcp_access_logs" }

func (c *AgentCall) SetOrganization(id int64) { c.OrganizationID = id }
