package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// PostLogin is somebody's account at a network, or at a place with files, through an app that may
// publish. It has nothing to do with a ConnectorConnection, which only reads. Secret is encrypted, and
// only package posting opens it. Its states are the ones of a connection.
type PostLogin struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	Service        string     `json:"-"`
	Identity       *string    `json:"-"`
	IdentityRef    *string    `json:"-"`
	Secret         string     `json:"-"`
	ClientID       string     `json:"-"`
	Status         string     `json:"-"`
	Error          *string    `json:"-"`
	ErrorReason    *string    `json:"-"`
	AccessUntil    *time.Time `json:"-"`
	RenewUntil     *time.Time `json:"-"`
	RenewedAt      *time.Time `json:"-"`
	CreatedBy      *int64     `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
}

func (l *PostLogin) SetOrganization(id int64) { l.OrganizationID = id }

func (l *PostLogin) Creating(ctx context.Context) error {
	l.ULID = newULID(ctx)

	return nil
}

// PostHandshake is somebody who went to a network to sign in, and did not come back yet.
type PostHandshake struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	UserID         int64     `json:"-"`
	StateHash      string    `json:"-"`
	Service        string    `json:"-"`
	PostLoginID    *int64    `json:"-"`
	Secret         string    `json:"-"`
	ExpiresAt      time.Time `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (h *PostHandshake) SetOrganization(id int64) { h.OrganizationID = id }

// PostProfile is a page or a channel where posts go. Nothing goes there until an administrator turns
// it on. It is of one customer, or of the organization itself.
type PostProfile struct {
	model.Model

	ID             int64                      `json:"-"`
	ULID           string                     `json:"-" db:"ulid"`
	OrganizationID int64                      `json:"-"`
	PostLoginID    int64                      `json:"-"`
	CustomerID     *int64                     `json:"-"`
	Network        string                     `json:"-"`
	Reference      string                     `json:"-"` // its id at the network
	Name           string                     `json:"-"`
	Details        db.JSON[map[string]string] `json:"-"`
	Enabled        bool                       `json:"-"`
	PerDay         int                        `json:"-"`
	EnabledBy      *int64                     `json:"-"`
	CreatedAt      time.Time                  `json:"-"`
	UpdatedAt      time.Time                  `json:"-"`
}

func (p *PostProfile) SetOrganization(id int64) { p.OrganizationID = id }

func (p *PostProfile) Creating(ctx context.Context) error {
	p.ULID = newULID(ctx)

	return nil
}

// PostFile is a picture or a video. The content is in the disk, under its public id.
type PostFile struct {
	model.Model

	ID             int64     `json:"-"`
	ULID           string    `json:"-" db:"ulid"`
	OrganizationID int64     `json:"-"`
	CustomerID     *int64    `json:"-"`
	Name           string    `json:"-"`
	Kind           string    `json:"-"` // of engine/social
	Type           string    `json:"-"`
	Bytes          int64     `json:"-"`
	Width          int       `json:"-"`
	Height         int       `json:"-"`
	Seconds        float64   `json:"-"`
	Digest         string    `json:"-"`
	Origin         string    `json:"-"`
	CreatedBy      *int64    `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (f *PostFile) SetOrganization(id int64) { f.OrganizationID = id }

func (f *PostFile) Creating(ctx context.Context) error {
	if f.ULID == "" { // the content is there before the row
		f.ULID = newULID(ctx)
	}

	return nil
}

// The kinds of a PostSnippet.
const (
	SnippetHashtags  = "hashtags"
	SnippetSignature = "signature"
	SnippetVariable  = "variable" // {{name}} in a text is its text
)

var PostSnippetKinds = []string{SnippetHashtags, SnippetSignature, SnippetVariable}

// PostSnippet is a text that posts have again and again.
type PostSnippet struct {
	model.Model

	ID             int64     `json:"-"`
	ULID           string    `json:"-" db:"ulid"`
	OrganizationID int64     `json:"-"`
	CustomerID     *int64    `json:"-"`
	Kind           string    `json:"-"`
	Name           string    `json:"-"`
	Text           string    `json:"-"`
	CreatedBy      *int64    `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (s *PostSnippet) SetOrganization(id int64) { s.OrganizationID = id }

func (s *PostSnippet) Creating(ctx context.Context) error {
	s.ULID = newULID(ctx)

	return nil
}

// PostStatus is where a post is, or one of its targets.
type PostStatus string

const (
	PostDraft      PostStatus = "draft"
	PostInReview   PostStatus = "in_review" // only of a post, as the next one
	PostApproved   PostStatus = "approved"
	PostScheduled  PostStatus = "scheduled" // a person confirmed it
	PostPublishing PostStatus = "publishing"
	PostPublished  PostStatus = "published"
	PostFailed     PostStatus = "failed"  // for sure it is not out
	PostUnknown    PostStatus = "unknown" // it may be out, so nothing sends it again
)

var PostStatuses = []PostStatus{PostDraft, PostInReview, PostApproved, PostScheduled, PostPublishing, PostPublished, PostFailed, PostUnknown}

// What was said in a review.
const (
	ReviewAsked    = "asked"
	ReviewApproved = "approved"
	ReviewChanges  = "changes"
	ReviewComment  = "comment" // only in a note
)

// Post is what somebody wants to say in some networks.
type Post struct {
	model.Model

	ID             int64                `json:"-"`
	ULID           string               `json:"-" db:"ulid"`
	OrganizationID int64                `json:"-"`
	CustomerID     *int64               `json:"-"`
	Title          string               `json:"-"` // only for the calendar
	Text           string               `json:"-"`
	Files          db.JSON[[]PostMedia] `json:"-"`
	Review         string               `json:"-"`
	ReviewDigest   *string              `json:"-"`
	Status         PostStatus           `json:"-"`
	PublishAt      *time.Time           `json:"-"` // nil is as soon as it is confirmed
	CreatedBy      *int64               `json:"-"`
	UpdatedBy      *int64               `json:"-"`
	CreatedAt      time.Time            `json:"-"`
	UpdatedAt      time.Time            `json:"-"`
}

// PostMedia is a file in a post, with the words for who does not see it.
type PostMedia struct {
	File string `json:"file"`
	Alt  string `json:"alt"`
}

func (p *Post) SetOrganization(id int64) { p.OrganizationID = id }

func (p *Post) Creating(ctx context.Context) error {
	p.ULID = newULID(ctx)

	return nil
}

// The stages of a target that is being published. After StageSending began, the network may have the
// post, so from there on it is only asked for.
const (
	StagePreparing = "preparing"
	StageSending   = "sending"
	StageLooking   = "looking"
)

// PostTarget is one profile where a post goes. Only package posting changes its status.
type PostTarget struct {
	model.Model

	ID             int64                      `json:"-"`
	ULID           string                     `json:"-" db:"ulid"`
	OrganizationID int64                      `json:"-"`
	PostID         int64                      `json:"-"`
	PostProfileID  *int64                     `json:"-"` // nil when the profile was taken away
	Network        string                     `json:"-"`
	ProfileName    string                     `json:"-"`
	Kind           string                     `json:"-"`
	Text           *string                    `json:"-"` // nil is the one of the post
	Options        db.JSON[map[string]string] `json:"-"`
	Status         PostStatus                 `json:"-"`
	Digest         *string                    `json:"-"`
	ConfirmedBy    *int64                     `json:"-"`
	ConfirmedAt    *time.Time                 `json:"-"`
	Held           bool                       `json:"-"` // somebody asked for a change after it was confirmed
	Stage          string                     `json:"-"`
	NextAt         *time.Time                 `json:"-"` // when a server may take it
	DueAt          *time.Time                 `json:"-"` // when it has to go out
	Attempts       int                        `json:"-"`
	Looks          int                        `json:"-"`
	Reference      *string                    `json:"-"` // of what waits at the network, encrypted
	SentAt         *time.Time                 `json:"-"`
	PublishedAt    *time.Time                 `json:"-"`
	RemoteID       *string                    `json:"-"`
	URL            *string                    `json:"-" db:"url"`
	Error          *string                    `json:"-"`
	ErrorReason    *string                    `json:"-"`
	SentText       *string                    `json:"-"`
	CreatedAt      time.Time                  `json:"-"`
	UpdatedAt      time.Time                  `json:"-"`
}

func (t *PostTarget) SetOrganization(id int64) { t.OrganizationID = id }

func (t *PostTarget) Creating(ctx context.Context) error {
	t.ULID = newULID(ctx)

	return nil
}

// IsOut tells whether the network has it, or may have.
func (t *PostTarget) IsOut() bool {
	return t.Status == PostPublishing || t.Status == PostPublished || t.Status == PostUnknown
}

// PostNote is what somebody said of a post, about exactly what it was then.
type PostNote struct {
	model.Model

	ID             int64     `json:"-"`
	ULID           string    `json:"-" db:"ulid"`
	OrganizationID int64     `json:"-"`
	PostID         int64     `json:"-"`
	UserID         *int64    `json:"-"`
	Author         string    `json:"-"`
	Kind           string    `json:"-"`
	Text           string    `json:"-"`
	Digest         string    `json:"-"`
	PostLinkID     *int64    `json:"-"` // that somebody without an account wrote it through
	Shared         bool      `json:"-"` // who has a link to the post reads it too
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (n *PostNote) SetOrganization(id int64) { n.OrganizationID = id }

func (n *PostNote) Creating(ctx context.Context) error {
	n.ULID = newULID(ctx)

	return nil
}

// PostLink lets people without an account look at some posts of one customer, or of the organization,
// and say what they think of them. It publishes nothing.
type PostLink struct {
	model.Model

	ID             int64            `json:"-"`
	ULID           string           `json:"-" db:"ulid"`
	OrganizationID int64            `json:"-"`
	CustomerID     *int64           `json:"-"`
	Name           string           `json:"-"`
	Token          string           `json:"-"` // stored as it is, because the studio shows it again
	Password       *string          `json:"-"` // hashed
	LastDay        *string          `json:"-"` // in the time zone of the organization
	Posts          db.JSON[[]int64] `json:"-"`
	CreatedBy      *int64           `json:"-"`
	AnsweredAt     *time.Time       `json:"-"` // the first answer that nobody was told of
	StoppedAt      *time.Time       `json:"-"` // when whoever made it was told that it is closed
	RevokedAt      *time.Time       `json:"-"`
	CreatedAt      time.Time        `json:"-"`
	UpdatedAt      time.Time        `json:"-"`
}

func (l *PostLink) SetOrganization(id int64) { l.OrganizationID = id }

func (l *PostLink) Creating(ctx context.Context) error {
	l.ULID = newULID(ctx)

	return nil
}
