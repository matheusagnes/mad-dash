package models

import (
	"time"

	"go.laravel.com/model"

	"app/api"
)

// APIKey lets the server of a customer use the API. It works as an account of its own,
// which is a member of the organization like any other: its role, its groups and what it
// may see are decided in the same places, and it goes on when who made it leaves.
type APIKey struct {
	model.Model

	ID             int64
	OrganizationID int64
	UserID         int64 // the account
	CreatedBy      *int64
	Prefix         string
	Hash           string
	LastUsedAt     *time.Time
	ExpiresAt      *time.Time
	RevokedAt      *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time

	User    *User `model:"belongs_to"`
	Creator *User `model:"belongs_to,foreign_key=created_by"`
}

func (APIKey) TableName() string { return "api_keys" }

func (k *APIKey) SetOrganization(id int64) { k.OrganizationID = id }

// APIKeySummary is what the API shows of a key.
type APIKeySummary struct {
	ID int64 `json:"id"`
	// Account is how the key is named where members are, such as in a group.
	Account    string  `json:"account"`
	Name       string  `json:"name"`
	Role       Role    `json:"role"`
	Prefix     string  `json:"prefix"`
	LastUsedAt *string `json:"lastUsedAt"`
	ExpiresAt  *string `json:"expiresAt"`
	CreatedAt  *string `json:"createdAt"`
	CreatedBy  *string `json:"createdBy"`
}

// Summary needs the account and the creator loaded.
func (k *APIKey) Summary(role Role) APIKeySummary {
	summary := APIKeySummary{
		ID: k.ID, Account: k.User.ULID, Name: k.User.Name, Role: role, Prefix: k.Prefix,
		LastUsedAt: api.Time(k.LastUsedAt), ExpiresAt: api.Time(k.ExpiresAt), CreatedAt: api.Time(&k.CreatedAt),
	}
	if k.Creator != nil {
		summary.CreatedBy = &k.Creator.Name
	}

	return summary
}
