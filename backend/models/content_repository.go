package models

import (
	"time"

	"go.laravel.com/model"

	"app/api"
)

// ContentRepository is the git repository where an organization keeps its content as files.
type ContentRepository struct {
	model.Model

	ID             int64
	OrganizationID int64
	URL            string `db:"url"`
	Branch         string // the one that is read, and that nothing here writes to
	Folder         string // of the files, or empty for the root
	Username       string
	Token          *string // encrypted
	// AppliedCommit is the last one whose files were applied.
	AppliedCommit *string
	AppliedAt     *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (c *ContentRepository) SetOrganization(id int64) { c.OrganizationID = id }

type ContentRepositorySummary struct {
	URL           string  `json:"url"`
	Branch        string  `json:"branch"`
	Folder        string  `json:"folder"`
	Username      string  `json:"username"`
	HasToken      bool    `json:"hasToken"`
	AppliedCommit *string `json:"appliedCommit"`
	AppliedAt     *string `json:"appliedAt"`
}

func (c *ContentRepository) Summary() ContentRepositorySummary {
	return ContentRepositorySummary{c.URL, c.Branch, c.Folder, c.Username, c.Token != nil, c.AppliedCommit, api.Time(c.AppliedAt)}
}
