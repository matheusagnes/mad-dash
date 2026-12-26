package models

import (
	"time"

	"go.laravel.com/model"
)

// Kind is a kind of content: what people star, pin and verify.
type Kind string

const (
	DashboardKind  Kind = "dashboard"
	WidgetKind     Kind = "widget"
	DatasetKind    Kind = "dataset"
	CollectionKind Kind = "collection"
	SnippetKind    Kind = "snippet" // it only has a folder
	TimelineKind   Kind = "timeline"
	// TransformKind only has versions.
	TransformKind Kind = "transform"
	// MetricKind has a badge of its own, and nobody stars or pins one.
	MetricKind Kind = "metric"
)

var Kinds = []Kind{DashboardKind, WidgetKind, DatasetKind, CollectionKind}

// Verifiable tells whether content of the kind can have the badge.
func (k Kind) Verifiable() bool { return k == DashboardKind || k == DatasetKind }

// Verification is the badge an administrator gives to content that can be trusted. It is
// revoked when the content changes, until somebody looks again.
type Verification struct {
	VerifiedAt                *time.Time `json:"-"`
	VerifiedBy                *int64     `json:"-"`
	VerificationNote          *string    `json:"-"`
	VerificationRevokedAt     *time.Time `json:"-"`
	VerificationRevokedReason *string    `json:"-"`
}

// Stands tells whether there is a badge that was not revoked.
func (v *Verification) Stands() bool { return v.VerifiedAt != nil && v.VerificationRevokedAt == nil }

// VerificationEvent is one entry in the history of a badge.
type VerificationEvent struct {
	model.Model

	ID             int64     `json:"-"`
	OrganizationID int64     `json:"-"`
	SubjectType    Kind      `json:"-"`
	SubjectID      int64     `json:"-"`
	Action         string    `json:"-"`
	Reason         *string   `json:"-"`
	Note           *string   `json:"-"`
	ActorID        *int64    `json:"-"`
	OccurredAt     time.Time `json:"-"`

	Actor *User `json:"-" model:"belongs_to"`
}

func (v *VerificationEvent) SetOrganization(id int64) { v.OrganizationID = id }
