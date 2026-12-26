package models

import (
	"cmp"
	"context"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// AccessGroup is a set of members that receives permissions together.
type AccessGroup struct {
	model.Model

	ID             int64   `json:"-"`
	ULID           string  `json:"-" db:"ulid"`
	OrganizationID int64   `json:"-"`
	Name           string  `json:"-"`
	Description    *string `json:"-"`
	// BlocksDownloads keeps its people from taking results out in a file, whatever their
	// other groups say.
	BlocksDownloads bool `json:"-"`
	// Abilities are the parts of administration that its editors have.
	Abilities *db.JSON[[]Ability] `json:"-"`
	// AssistantMonthly is how many questions each of its people may ask the assistant in a month,
	// or nil when the group does not say.
	AssistantMonthly *int64 `json:"-"`
	// AgentTools are the ones that its people may use through MCP, or nil when the group does not
	// say.
	AgentTools *db.JSON[[]string] `json:"-"`
	CustomerID *int64             `json:"-"`
	// Part is Team or People, of the customer.
	Part      *string   `json:"-" db:"customer_part"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`

	// Managers are the members who choose the others, once something asked for them.
	Managers []int64 `json:"-" db:"-"`

	Members []User `json:"-" model:"belongs_to_many,table=access_group_members,parent_column=access_group_id,related_column=user_id"`
}

// The two groups of a customer: who works for it, and its own people.
const (
	Team   = "team"
	People = "people"
)

// AccessGroupSummary is what the API shows of a group.
type AccessGroupSummary struct {
	ULID        string  `json:"ulid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Downloads   bool    `json:"downloads"`
	// AssistantMonthly is null when the group does not limit the questions to the assistant.
	AssistantMonthly *int64 `json:"assistantMonthly"`
	// AgentTools is null when the group does not choose what programs may do.
	AgentTools *[]string `json:"agentTools"`
	Abilities  []Ability `json:"abilities"`
	// Part is team or people in the groups of a customer, which are changed with it.
	Part    *string       `json:"part,omitzero"`
	Members []GroupMember `json:"members"`
}

type GroupMember struct {
	ULID  string `json:"ulid"`
	Name  string `json:"name"`
	Email string `json:"email"`
	// Manages is for the ones who choose the other members.
	Manages bool `json:"manages"`
}

// Summary needs the members loaded.
func (g *AccessGroup) Summary() AccessGroupSummary {
	members := make([]GroupMember, len(g.Members))
	for i, user := range g.Members {
		members[i] = GroupMember{user.ULID, user.Name, user.Email, slices.Contains(g.Managers, user.ID)}
	}
	slices.SortStableFunc(members, func(a, b GroupMember) int { return cmp.Compare(a.Name, b.Name) })

	var tools *[]string
	if g.AgentTools != nil {
		tools = &g.AgentTools.V
	}

	return AccessGroupSummary{g.ULID, g.Name, g.Description, !g.BlocksDownloads, g.AssistantMonthly, tools, g.Gives(), g.Part, members}
}

func (g *AccessGroup) Gives() []Ability {
	if g.Abilities == nil {
		return []Ability{}
	}

	return g.Abilities.V
}

func (g *AccessGroup) SetOrganization(id int64) { g.OrganizationID = id }

func (g *AccessGroup) Creating(ctx context.Context) error {
	g.ULID = newULID(ctx)

	return nil
}
