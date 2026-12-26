package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Comment is what a person wrote about a dashboard, or in answer to another comment of it. It is
// apart from the dashboard: it is in no version, file, link or embed.
type Comment struct {
	model.Model

	ID             int64  `json:"-"`
	ULID           string `json:"-" db:"ulid"`
	OrganizationID int64  `json:"-"`
	DashboardID    int64  `json:"-"`
	ParentID       *int64 `json:"-"` // nil for the one that begins a conversation
	// About is the widget or the note that it is about, and empty for the whole dashboard.
	About    string            `json:"-"`
	Text     string            `json:"-"`
	Mentions db.JSON[[]string] `json:"-"` // the ULIDs of the people
	AuthorID *int64            `json:"-"`
	EditedAt *time.Time        `json:"-"`
	// The rest is of the first one, for the whole conversation. CustomerID is the customer whose
	// people read it too. When the dashboard goes to another one, theirs do not.
	CustomerID *int64     `json:"-"`
	ResolvedAt *time.Time `json:"-"`
	ResolvedBy *int64     `json:"-"`
	CreatedAt  time.Time  `json:"-"`
	UpdatedAt  time.Time  `json:"-"`

	Author   *User `json:"-" model:"belongs_to,foreign_key=author_id"`
	Resolver *User `json:"-" model:"belongs_to,foreign_key=resolved_by"`
}

func (c *Comment) SetOrganization(id int64) { c.OrganizationID = id }

func (c *Comment) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}

// CommentFollow is what one person hears of a conversation, by its first comment.
type CommentFollow struct {
	model.Model

	ID             int64 `json:"-"`
	OrganizationID int64 `json:"-"`
	CommentID      int64 `json:"-"`
	UserID         int64 `json:"-"`
	// Following is nil for who did not choose: they hear of it once they write in it.
	Following *bool      `json:"-"`
	ToldAt    *time.Time `json:"-"` // the last email

	Comment *Comment `json:"-" model:"belongs_to"`
}

// CommentNotice is a comment that somebody was not told of yet.
type CommentNotice struct {
	model.Model

	ID             int64 `json:"-"`
	OrganizationID int64 `json:"-"`
	FollowID       int64 `json:"-"`
	CommentID      int64 `json:"-"`
}
