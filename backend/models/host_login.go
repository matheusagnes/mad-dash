package models

import (
	"context"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// What a session in the page of another system may be given, besides opening the dashboards that
// the person sees.
const (
	// CanBrowse shows the collections and the lists of dashboards, and searches them.
	CanBrowse = "browse"
	// CanDownload makes files of what the person sees.
	CanDownload = "downloads"
	// CanFollow lets the person have a dashboard sent to them, and be told of a number.
	CanFollow = "notices"
)

var HostAbilities = []string{CanBrowse, CanDownload, CanFollow}

// Inside is what a session in the page of another system may do.
type Inside struct {
	Can      []string // of HostAbilities
	Customer int64    // the only one that it shows, or 0 for somebody of the organization
}

// HostLogin is an own system of the organization, which signs who somebody is with a secret that
// only it and this server have. Secret holds what is stored, which is encrypted.
type HostLogin struct {
	model.Model

	ID             int64
	ULID           string `db:"ulid"`
	OrganizationID int64
	CreatedBy      *int64
	Name           string
	Secret         string `json:"-"`
	Enabled        bool
	AddsPeople     bool              // whoever is not here yet comes in, to read
	OpensStudio    bool              // it also signs in to the studio, and not only inside a page
	Can            db.JSON[[]string] `db:"can_json"` // the most that a session may be given
	LastUsedAt     *time.Time
	// LastRefusal is why somebody that it signed for did not come in, for whoever connects it.
	LastRefusal   *string
	LastRefusedAt *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time

	Organization *Organization `model:"belongs_to"`
	Creator      *User         `model:"belongs_to,foreign_key=created_by"`
}

func (h *HostLogin) SetOrganization(id int64) { h.OrganizationID = id }

func (h *HostLogin) Creating(ctx context.Context) error {
	h.ULID = newULID(ctx)

	return nil
}
