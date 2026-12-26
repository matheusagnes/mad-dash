package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/lake"
)

// TransformWish is everything that a person decides about a table that is made of a query.
type TransformWish struct {
	Name          string       `json:"name"`
	Label         string       `json:"label"`
	Description   *string      `json:"description"`
	SQL           *string      `json:"sql"`
	DatasetULID   *string      `json:"datasetUlid"`
	Question      *string      `json:"question"`
	Mode          string       `json:"mode"`
	ChangedColumn *string      `json:"changedColumn"`
	Overlap       int64        `json:"overlap"`
	Key           []string     `json:"key"`
	Tags          []string     `json:"tags"`
	Checks        []lake.Check `json:"checks"`
}

// TransformPlan is a table that a program wants to be made or changed, and that waits for a person. It has
// what was asked for and names, and never a row.
type TransformPlan struct {
	model.Model

	ID             int64                   `json:"-"`
	ULID           string                  `json:"-" db:"ulid"`
	OrganizationID int64                   `json:"-"`
	DataSourceID   int64                   `json:"-"`
	Changes        bool                    `json:"-"` // a table that is there
	TransformID    *int64                  `json:"-"` // the one that it changes, or the one that was made of it
	Wish           db.JSON[TransformWish]  `json:"-"`
	Before         *db.JSON[TransformWish] `json:"-"`
	// Columns are the ones that the query gives. For who approves there may be more of them than for the
	// program, which does not see what is personal: then they read the plan again.
	Columns    db.JSON[[]string] `json:"-"`
	Seal       string            `json:"-"` // of all that is above
	Status     string            `json:"-"` // as a LakePlan
	ProposedBy *int64            `json:"-"`
	DecidedBy  *int64            `json:"-"`
	DecidedAt  *time.Time        `json:"-"`
	ExpiresAt  time.Time         `json:"-"`
	CreatedAt  time.Time         `json:"-"`
	UpdatedAt  time.Time         `json:"-"`
}

func (p *TransformPlan) SetOrganization(id int64) { p.OrganizationID = id }

func (p *TransformPlan) Creating(ctx context.Context) error {
	p.ULID = newULID(ctx)

	return nil
}

func (p *TransformPlan) State(now time.Time) string {
	if p.Status == LakePlanWaiting && !now.Before(p.ExpiresAt) {
		return LakePlanExpired
	}

	return p.Status
}

type TransformPlanSummary struct {
	ULID          string         `json:"ulid"`
	Status        string         `json:"status"`
	Changes       bool           `json:"changes"`
	TransformULID *string        `json:"transformUlid"`
	Wish          TransformWish  `json:"wish"`
	Before        *TransformWish `json:"before"`
	Columns       []string       `json:"columns"`
	Seal          string         `json:"seal"`
	ProposedBy    *string        `json:"proposedBy"`
	DecidedBy     *string        `json:"decidedBy"`
	DecidedAt     *string        `json:"decidedAt"`
	ExpiresAt     *string        `json:"expiresAt"`
	CreatedAt     *string        `json:"createdAt"`
}

func (p *TransformPlan) Summary(transform, proposed, decided *string, now time.Time) TransformPlanSummary {
	made := TransformPlanSummary{
		ULID: p.ULID, Status: p.State(now), Changes: p.Changes, TransformULID: transform, Wish: p.Wish.V, Columns: p.Columns.V, Seal: p.Seal,
		ProposedBy: proposed, DecidedBy: decided, DecidedAt: api.Time(p.DecidedAt), ExpiresAt: api.Time(&p.ExpiresAt), CreatedAt: api.Time(&p.CreatedAt),
	}
	if p.Before != nil {
		made.Before = &p.Before.V
	}

	return made
}
