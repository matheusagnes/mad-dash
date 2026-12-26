package models

import (
	"cmp"
	"context"
	"slices"
	"time"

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
	// AssistantMonthly is how many questions each of its people may ask the assistant in a month,
	// or nil when the group does not say.
	AssistantMonthly *int64    `json:"-"`
	CreatedAt        time.Time `json:"-"`
	UpdatedAt        time.Time `json:"-"`

	Members []User `json:"-" model:"belongs_to_many,table=access_group_members,parent_column=access_group_id,related_column=user_id"`
}

// AccessGroupSummary is what the API shows of a group.
type AccessGroupSummary struct {
	ULID        string  `json:"ulid"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Downloads   bool    `json:"downloads"`
	// AssistantMonthly is null when the group does not limit the questions to the assistant.
	AssistantMonthly *int64        `json:"assistantMonthly"`
	Members          []GroupMember `json:"members"`
}

type GroupMember struct {
	ULID  string `json:"ulid"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Summary needs the members loaded.
func (g *AccessGroup) Summary() AccessGroupSummary {
	members := make([]GroupMember, len(g.Members))
	for i, user := range g.Members {
		members[i] = GroupMember{user.ULID, user.Name, user.Email}
	}
	slices.SortStableFunc(members, func(a, b GroupMember) int { return cmp.Compare(a.Name, b.Name) })

	return AccessGroupSummary{g.ULID, g.Name, g.Description, !g.BlocksDownloads, g.AssistantMonthly, members}
}

func (g *AccessGroup) SetOrganization(id int64) { g.OrganizationID = id }

func (g *AccessGroup) Creating(ctx context.Context) error {
	g.ULID = newULID(ctx)

	return nil
}
