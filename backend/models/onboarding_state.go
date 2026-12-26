package models

import (
	"context"
	"time"

	"go.laravel.com/model"
)

// OnboardingState remembers what a member did in the first steps of an organization.
type OnboardingState struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	UserID         int64      `json:"-"`
	Steps          string     `json:"-"` // JSON, when each one was done
	Intent         *string    `json:"-"`
	StartedAt      *time.Time `json:"-"`
	SkippedAt      *time.Time `json:"-"`
	CompletedAt    *time.Time `json:"-"`
	SampleDataAt   *time.Time `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
}

func (o *OnboardingState) SetOrganization(id int64) { o.OrganizationID = id }

func (o *OnboardingState) Creating(ctx context.Context) error {
	o.ULID = newULID(ctx)

	return nil
}
