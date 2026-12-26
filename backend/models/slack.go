package models

import (
	"time"

	"go.laravel.com/model"
)

// SlackApp is the app that an organization made in its Slack, for people to ask the assistant there.
type SlackApp struct {
	model.Model

	ID             int64
	OrganizationID int64
	TeamID         string
	TeamName       string
	BotID          string // the user that the app is there
	Secrets        string // encrypted: package slack opens them
	// InChannels lets it answer where others read, with what the one who asks may see.
	InChannels bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (a *SlackApp) SetOrganization(id int64) { a.OrganizationID = id }

// SlackPerson says who of here somebody of Slack is.
type SlackPerson struct {
	model.Model

	ID             int64
	OrganizationID int64
	SlackAppID     int64
	UserID         int64
	Member         string // their ID in Slack
	CreatedAt      time.Time
}

func (SlackPerson) TableName() string { return "slack_people" }

func (p *SlackPerson) SetOrganization(id int64) { p.OrganizationID = id }

// SlackThread is a conversation as one person has it in a thread.
type SlackThread struct {
	model.Model

	ID             int64
	SlackPersonID  int64
	Channel        string
	Thread         string
	ConversationID string
	CreatedAt      time.Time
}
