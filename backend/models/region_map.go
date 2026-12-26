package models

import (
	"context"
	"time"

	"go.laravel.com/model"

	"app/api"
)

// MaxRegionMaps is how many an organization has.
const MaxRegionMaps = 50

// RegionMap is a map that an organization made: its stores, its sales areas, its city by
// neighborhoods.
type RegionMap struct {
	model.Model

	ID             int64      `json:"-"`
	ULID           string     `json:"-" db:"ulid"`
	OrganizationID int64      `json:"-"`
	Name           string     `json:"-"`
	Drawing        string     `json:"-"` // as places.Region has it, and nothing else of the file that was sent
	Places         int        `json:"-"`
	CreatedBy      *int64     `json:"-"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"-"`
	DeletedAt      *time.Time `json:"-"`
	DeletedBy      *int64     `json:"-"`
}

func (m *RegionMap) SetOrganization(id int64) { m.OrganizationID = id }

func (m *RegionMap) Creating(ctx context.Context) error {
	m.ULID = newULID(ctx)

	return nil
}

type RegionMapSummary struct {
	ULID      string  `json:"ulid"`
	Name      string  `json:"name"`
	Places    int     `json:"places"`
	UpdatedAt *string `json:"updatedAt"`
}

func (m *RegionMap) Summary() RegionMapSummary {
	return RegionMapSummary{ULID: m.ULID, Name: m.Name, Places: m.Places, UpdatedAt: api.Time(&m.UpdatedAt)}
}
