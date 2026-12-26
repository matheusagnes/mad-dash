package models

import (
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"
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
	// PreviousHash is of the secret before this one, which works until PreviousUntil for whoever
	// still has to put the new one in a server.
	PreviousHash  *string
	PreviousUntil *time.Time
	Scopes        *db.JSON[[]string] // nil for all that the role may do
	LastUsedAt    *time.Time
	ExpiresAt     *time.Time
	RevokedAt     *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time

	User    *User `model:"belongs_to"`
	Creator *User `model:"belongs_to,foreign_key=created_by"`
}

func (APIKey) TableName() string { return "api_keys" }

func (k *APIKey) SetOrganization(id int64) { k.OrganizationID = id }

// The parts of the API that a key may be limited to. Package access has the routes of each.
const (
	DashboardsResource   = "dashboards"
	WidgetsResource      = "widgets"
	ModelsResource       = "models"
	SourcesResource      = "sources"
	ContentResource      = "content" // what is about every kind: collections, search, the trash
	CodeResource         = "code"    // the content as files, which have all of every kind
	SharingResource      = "sharing"
	FilesResource        = "files"
	DeliveriesResource   = "deliveries"
	WebhooksResource     = "webhooks"
	OrganizationResource = "organization"
	AssistantResource    = "assistant"
	OperationResource    = "operation"
	PostsResource        = "posts"     // writing them: no key publishes one
	CampaignsResource    = "campaigns" // proposing changes: no key makes one
)

const (
	ReadsScope  = ":read"
	WritesScope = ":write"
)

// KeyScopes are what a key may be given, such as dashboards:read. Writing includes reading.
var KeyScopes = scopesOf(
	DashboardsResource, WidgetsResource, ModelsResource, SourcesResource, ContentResource, CodeResource, SharingResource, FilesResource,
	DeliveriesResource, WebhooksResource, OrganizationResource, AssistantResource, OperationResource, PostsResource, CampaignsResource,
)

func scopesOf(resources ...string) []string {
	var all []string
	for _, resource := range resources {
		all = append(all, resource+ReadsScope, resource+WritesScope)
	}

	return all
}

// MayUse tells whether the key of a request was given for a scope.
func (u *User) MayUse(scope string) bool {
	resource, reads := strings.CutSuffix(scope, ReadsScope)

	return u.Scopes == nil || slices.Contains(u.Scopes, scope) || reads && slices.Contains(u.Scopes, resource+WritesScope)
}

// APIKeySummary is what the API shows of a key.
type APIKeySummary struct {
	ID int64 `json:"id"`
	// Account is how the key is named where members are, such as in a group.
	Account string `json:"account"`
	Name    string `json:"name"`
	Role    Role   `json:"role"`
	// Scopes is null for a key that may do all that its role does.
	Scopes     *[]string `json:"scopes"`
	Prefix     string    `json:"prefix"`
	LastUsedAt *string   `json:"lastUsedAt"`
	Requests   int       `json:"requests"` // of the last 30 days
	ExpiresAt  *string   `json:"expiresAt"`
	// PreviousUntil is until when the secret before this one also works, if it was left working.
	PreviousUntil *string `json:"previousUntil"`
	CreatedAt     *string `json:"createdAt"`
	CreatedBy     *string `json:"createdBy"`
}

// Summary needs the account and the creator loaded.
func (k *APIKey) Summary(role Role, now time.Time) APIKeySummary {
	summary := APIKeySummary{
		ID: k.ID, Account: k.User.ULID, Name: k.User.Name, Role: role, Prefix: k.Prefix,
		LastUsedAt: api.Time(k.LastUsedAt), ExpiresAt: api.Time(k.ExpiresAt), CreatedAt: api.Time(&k.CreatedAt),
	}
	if k.PreviousUntil != nil && k.PreviousUntil.After(now) {
		summary.PreviousUntil = api.Time(k.PreviousUntil)
	}
	if k.Scopes != nil {
		summary.Scopes = &k.Scopes.V
	}
	if k.Creator != nil {
		summary.CreatedBy = &k.Creator.Name
	}

	return summary
}
