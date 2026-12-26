package models

import (
	"time"

	"go.laravel.com/model"
)

// Channel is where somebody saw content.
type Channel string

const (
	StudioChannel Channel = "studio"
	EmbedChannel  Channel = "embed"
	PublicChannel Channel = "public"

	// The next ones are only in the audit trail.
	KeyChannel       Channel = "api"       // with a key of the API
	AgentChannel     Channel = "mcp"       // a program, as the person who made its token
	AssistantChannel Channel = "assistant" // the chat of the studio, as the person who asks
	DirectoryChannel Channel = "scim"
	ServerChannel    Channel = "server" // what nobody was waiting for, like a subscription
)

// UsageEvent is one time that somebody saw something. UserID is nil for who has no
// account: the visitors of a public link or of an embed.
type UsageEvent struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	UserID         *int64    `json:"-"`
	Channel        Channel   `json:"-"`
	Kind           string    `json:"-"` // dashboard_view or widget_render
	SubjectType    Kind      `json:"-"`
	SubjectID      int64     `json:"-"`
	OccurredAt     time.Time `json:"-"`
	Meta           *string   `json:"-"` // JSON
}

func (u *UsageEvent) SetOrganization(id int64) { u.OrganizationID = id }
