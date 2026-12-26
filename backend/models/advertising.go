package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/engine/advertising"
)

// AdAccount is where people change ads from here. Nothing is changed there until an administrator turns
// it on, and nothing that spends begins without the most for a month. It is of one customer, or of the
// organization itself.
type AdAccount struct {
	model.Model

	ID             int64              `json:"-"`
	ULID           string             `json:"-" db:"ulid"`
	OrganizationID int64              `json:"-"`
	PostLoginID    int64              `json:"-"`
	CustomerID     *int64             `json:"-"`
	Network        string             `json:"-"`
	Reference      string             `json:"-"` // its id at the network
	Name           string             `json:"-"`
	Currency       string             `json:"-"`
	Timezone       string             `json:"-"`
	Enabled        bool               `json:"-"`
	MonthlyCap     *advertising.Money `json:"-"`
	EnabledBy      *int64             `json:"-"`
	CreatedAt      time.Time          `json:"-"`
	UpdatedAt      time.Time          `json:"-"`
}

func (a *AdAccount) SetOrganization(id int64) { a.OrganizationID = id }

func (a *AdAccount) Creating(ctx context.Context) error {
	a.ULID = newULID(ctx)

	return nil
}

// AdStatus is where a change of the ads is.
type AdStatus string

const (
	AdDraft     AdStatus = "draft"
	AdWaiting   AdStatus = "confirmed" // a person confirmed it, and it was not sent yet
	AdSending   AdStatus = "sending"
	AdDone      AdStatus = "done"
	AdFailed    AdStatus = "failed"  // for sure nothing changed
	AdIsUnknown AdStatus = "unknown" // it may have changed, so nothing sends it again
)

var AdStatuses = []AdStatus{AdDraft, AdWaiting, AdSending, AdDone, AdFailed, AdIsUnknown}

// AdChange is one change of a campaign or of an ad. Only package adchanges changes its status.
type AdChange struct {
	model.Model

	ID             int64             `json:"-"`
	ULID           string            `json:"-" db:"ulid"`
	OrganizationID int64             `json:"-"`
	AdAccountID    *int64            `json:"-"` // nil when the account was taken away
	CustomerID     *int64            `json:"-"`
	Network        string            `json:"-"`
	AccountName    string            `json:"-"`
	Currency       string            `json:"-"`
	Kind           advertising.Kind  `json:"-"`
	Level          advertising.Level `json:"-"`
	Reference      string            `json:"-"`
	Why            string            `json:"-"` // of who proposed it
	// Found is how it was when somebody last looked, which is what the change is from.
	Found    db.JSON[advertising.Thing]     `json:"-"`
	Creative *db.JSON[advertising.Creative] `json:"-"`
	Boost    *db.JSON[advertising.Boost]    `json:"-"`
	// Campaign is the one that was made for the boost, paused, and MadeAt is when.
	Campaign *string            `json:"-"`
	MadeAt   *time.Time         `json:"-"`
	Spent    *advertising.Money `json:"-"`
	MaySpend advertising.Money  `json:"-"`
	ReadAt   time.Time          `json:"-"`

	Status      AdStatus   `json:"-"`
	Digest      *string    `json:"-"`
	ProposedBy  *int64     `json:"-"`
	ConfirmedBy *int64     `json:"-"`
	ConfirmedAt *time.Time `json:"-"`
	NextAt      *time.Time `json:"-"` // when a server may take it
	Attempts    int        `json:"-"`
	Looks       int        `json:"-"`
	SentAt      *time.Time `json:"-"`
	DoneAt      *time.Time `json:"-"`
	Error       *string    `json:"-"`
	ErrorReason *string    `json:"-"`
	CreatedAt   time.Time  `json:"-"`
	UpdatedAt   time.Time  `json:"-"`
}

func (c *AdChange) SetOrganization(id int64) { c.OrganizationID = id }

func (c *AdChange) Creating(ctx context.Context) error {
	c.ULID = newULID(ctx)

	return nil
}
