package models

import (
	"context"
	"encoding/json/v2"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/ordered"
)

type Organization struct {
	model.Model

	ID          int64   `json:"-"`
	ULID        string  `json:"-" db:"ulid"`
	Name        string  `json:"-"`
	Slug        string  `json:"-"`
	PlanCode    string  `json:"-" db:",default"`
	Settings    *string `json:"-"`
	CachePolicy *string `json:"-"` // JSON
	Timezone    *string `json:"-"`
	// TimelinesEpoch counts the changes to the timelines. It is nil until the first one.
	TimelinesEpoch *int64 `json:"-"`
	// RequiresSecondFactor keeps out whoever signs in with only a password.
	RequiresSecondFactor bool `json:"-"`
	// AllowedIPs are the networks that it opens from, or nil for any.
	AllowedIPs *db.JSON[[]string] `json:"-" db:"allowed_ips"`
	// OpenHours are when it opens for who is not an owner, or nil for always.
	OpenHours *db.JSON[[]Hours] `json:"-"`
	// RefusesPasswords only lets owners in with a password of here, while there is another way.
	RefusesPasswords bool       `json:"-"`
	CreatedAt        time.Time  `json:"-"`
	UpdatedAt        time.Time  `json:"-"`
	DeletedAt        *time.Time `json:"-"`
}

func (o *Organization) Creating(ctx context.Context) error {
	o.ULID = newULID(ctx)

	return nil
}

var Locales = []string{"pt-BR", "en", "es"}

// Locale is the language chosen for the whole organization, or nil.
func (o *Organization) Locale() *string {
	if o.Settings == nil {
		return nil
	}
	settings, err := ordered.Decode([]byte(*o.Settings))
	if err != nil {
		return nil
	}
	for key, value := range ordered.Entries(settings) {
		if locale, ok := value.(string); ok && key == "locale" && slices.Contains(Locales, locale) {
			return &locale
		}
	}

	return nil
}

// Speak chooses the language, or none with nil. The other settings stay.
func (o *Organization) Speak(locale *string) error {
	settings := &ordered.Map{}
	if o.Settings != nil {
		stored, err := ordered.Decode([]byte(*o.Settings))
		if err != nil {
			return err
		}
		for key, value := range ordered.Entries(stored) {
			if key != "locale" {
				settings.Set(key, value)
			}
		}
	}
	if locale != nil {
		settings.Set("locale", *locale)
	}
	text, err := json.Marshal(settings)
	o.Settings = new(string(text))

	return err
}

// Clock is the time zone of the organization, or UTC when none was chosen.
func (o *Organization) Clock() (*time.Location, error) {
	if o.Timezone == nil {
		return time.UTC, nil
	}

	return time.LoadLocation(*o.Timezone)
}

// OrganizationSummary is what the API shows of an organization.
type OrganizationSummary struct {
	ULID      string  `json:"ulid"`
	Name      string  `json:"name"`
	Slug      string  `json:"slug"`
	PlanCode  string  `json:"planCode"`
	Locale    *string `json:"locale"`
	Timezone  *string `json:"timezone"`
	CreatedAt *string `json:"createdAt"`
}

func (o *Organization) Summary() OrganizationSummary {
	return OrganizationSummary{o.ULID, o.Name, o.Slug, o.PlanCode, o.Locale(), o.Timezone, api.Time(&o.CreatedAt)}
}
