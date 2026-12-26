package models

import (
	"time"

	"go.laravel.com/model"

	"app/api"
)

// ModelKey opens the account that somebody has at a provider of language models. A row
// may only have the model they chose.
type ModelKey struct {
	Provider     string  `json:"-"`
	EncryptedKey *string `json:"-"`
	KeySuffix    string  `json:"-"`
	DefaultModel *string `json:"-"`
	// SmallModel does the simple work, or nil for the other one to do it all.
	SmallModel *string `json:"-"`
	// Place is where the account is, at the providers that have to be told.
	Place string `json:"-"`
	// ChosenAt is when the person asked for this account: the last one is in use.
	ChosenAt  *time.Time `json:"-"`
	CreatedAt time.Time  `json:"-"`
	UpdatedAt time.Time  `json:"-"`
}

// PersonalModelKey is for what a person asks.
type PersonalModelKey struct {
	model.Model
	ID     int64 `json:"-"`
	UserID int64 `json:"-"`
	ModelKey
}

func (PersonalModelKey) TableName() string { return "user_llm_keys" }

// OrganizationModelKey is for the visitors of its dashboards and for its digests.
type OrganizationModelKey struct {
	model.Model
	ID             int64  `json:"-"`
	OrganizationID int64  `json:"-"`
	UpdatedBy      *int64 `json:"-"`
	ModelKey
}

func (OrganizationModelKey) TableName() string { return "organization_llm_keys" }

func (k *OrganizationModelKey) SetOrganization(id int64) { k.OrganizationID = id }

// ModelKeySummary never has the key.
type ModelKeySummary struct {
	Provider     string  `json:"provider"`
	HasKey       bool    `json:"hasKey"`
	KeySuffix    string  `json:"keySuffix"`
	DefaultModel *string `json:"defaultModel"`
	SmallModel   *string `json:"smallModel"`
	Place        string  `json:"place"`
	UpdatedAt    *string `json:"updatedAt"`
}

func (k *ModelKey) Summary() ModelKeySummary {
	return ModelKeySummary{k.Provider, k.EncryptedKey != nil, k.KeySuffix, k.DefaultModel, k.SmallModel, k.Place, api.Time(&k.UpdatedAt)}
}

// Conversation is of one person with the assistant, in one organization.
type Conversation struct {
	model.Model

	ID             string `json:"-"`
	OrganizationID int64  `json:"-"`
	UserID         int64  `json:"-"`
	Title          string `json:"-"`
	// Channel is the subject that the person chose, or empty.
	Channel   string    `json:"-"`
	Told      bool      `json:"-"` // as the message that began it
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`

	User *User `json:"-" model:"belongs_to"`
}

func (Conversation) TableName() string { return "agent_conversations" }

func (c *Conversation) SetOrganization(id int64) { c.OrganizationID = id }

// ConversationMessage is what a person wrote, or one answer of the model with what its
// tools gave.
type ConversationMessage struct {
	model.Model

	ID             string  `json:"-"`
	ConversationID string  `json:"-"`
	Role           string  `json:"-"`
	Content        string  `json:"-"`
	Attachments    string  `json:"-"`
	ToolCalls      string  `json:"-"`
	ToolResults    string  `json:"-"`
	Usage          string  `json:"-"`
	Meta           string  `json:"-"`
	ApprovalState  *string `json:"-"` // the calls that wait for the person
	// Rating is what the person thought of an answer, and Remark why.
	Rating *Rating `json:"-"`
	Remark *string `json:"-"`
	// Told is whether the person was reading, as this began, that administrators may read it.
	Told      bool      `json:"-"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
}

func (ConversationMessage) TableName() string { return "agent_conversation_messages" }

type Rating string

const (
	Good Rating = "up"
	Bad  Rating = "down"
)
