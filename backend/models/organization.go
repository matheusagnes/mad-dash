package models

import (
	"context"
	"encoding/json/v2"
	"slices"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/locale"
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
	// ReferralCode is in the link that it shares, once it wants to.
	ReferralCode *string `json:"-"`
	// CacheClearedAt is when somebody asked for numbers of now: older answers are not given again.
	CacheClearedAt *time.Time `json:"-"`
	Timezone       *string    `json:"-"`
	// TimelinesEpoch counts the changes to the timelines. It is nil until the first one.
	TimelinesEpoch *int64 `json:"-"`
	// RequiresSecondFactor keeps out whoever signs in with only a password.
	RequiresSecondFactor bool `json:"-"`
	// AllowedIPs are the networks that it opens from, or nil for any.
	AllowedIPs *db.JSON[[]string] `json:"-" db:"allowed_ips"`
	// OpenHours are when it opens for who is not an owner, or nil for always.
	OpenHours *db.JSON[[]Hours] `json:"-"`
	// RefusesPasswords only lets owners in with a password of here, while there is another way.
	RefusesPasswords bool `json:"-"`
	// OwnCode lets the cards run the code that its people wrote.
	OwnCode bool `json:"-"`
	// SpaceOf is the organization that this one is a space of, or nil. Only its administrators enter.
	SpaceOf *int64 `json:"-"`
	// Python lets the tables of the lake be made by the code that its people wrote.
	Python    bool       `json:"-"`
	CreatedAt time.Time  `json:"-"`
	UpdatedAt time.Time  `json:"-"`
	DeletedAt *time.Time `json:"-"`
}

func (o *Organization) Creating(ctx context.Context) error {
	o.ULID = newULID(ctx)

	return nil
}

// Locales are the languages of the product.
var Locales = []string{"pt-BR", "en", "es", "fr"}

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

// Palette are the colors of the charts, or nil for the ones of the product.
func (o *Organization) Palette() []string {
	if o.Settings == nil {
		return nil
	}
	var settings struct {
		Palette []string `json:"palette"`
	}
	if json.Unmarshal([]byte(*o.Settings), &settings) != nil {
		return nil
	}

	return settings.Palette
}

// Speak chooses the language, or none with nil.
func (o *Organization) Speak(locale *string) error {
	if locale == nil {
		return o.set("locale", nil)
	}

	return o.set("locale", *locale)
}

// Paint chooses the colors of the charts, or the ones of the product with none.
func (o *Organization) Paint(palette []string) error {
	if len(palette) == 0 {
		return o.set("palette", nil)
	}

	return o.set("palette", palette)
}

// Formats is how its dates and numbers are written, and where its weeks begin.
func (o *Organization) Formats() locale.Formats {
	var settings struct {
		Formats locale.Formats `json:"formats"`
	}
	if o.Settings == nil || json.Unmarshal([]byte(*o.Settings), &settings) != nil {
		return locale.Formats{}
	}

	return settings.Formats
}

// Format chooses the formats, or the ones of each language with none.
func (o *Organization) Format(formats locale.Formats) error {
	if formats == (locale.Formats{}) {
		return o.set("formats", nil)
	}

	return o.set("formats", formats)
}

// HomePage is the dashboard that the studio opens with, by its ULID, or empty for none.
func (o *Organization) HomePage() string {
	if o.Settings == nil {
		return ""
	}
	var settings struct {
		HomePage string `json:"homePage"`
	}
	if json.Unmarshal([]byte(*o.Settings), &settings) != nil {
		return ""
	}

	return settings.HomePage
}

// OpenWith chooses that dashboard, or none with an empty text.
func (o *Organization) OpenWith(ulid string) error {
	if ulid == "" {
		return o.set("homePage", nil)
	}

	return o.set("homePage", ulid)
}

// set changes one of the settings, or removes it with nil. The others stay.
func (o *Organization) set(name string, chosen any) error {
	settings := &ordered.Map{}
	if o.Settings != nil {
		stored, err := ordered.Decode([]byte(*o.Settings))
		if err != nil {
			return err
		}
		for key, value := range ordered.Entries(stored) {
			if key != name {
				settings.Set(key, value)
			}
		}
	}
	if chosen != nil {
		settings.Set(name, chosen)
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
	ULID     string  `json:"ulid"`
	Name     string  `json:"name"`
	Slug     string  `json:"slug"`
	PlanCode string  `json:"planCode"`
	Locale   *string `json:"locale"`
	Timezone *string `json:"timezone"`
	// Palette takes the place of the first colors of the charts. It is left out when nobody chose.
	Palette []string `json:"palette,omitzero"`
	// Formats is left out when nobody chose anything, as is Brand.
	Formats   locale.Formats `json:"formats,omitzero"`
	Brand     *BrandSummary  `json:"brand,omitzero"`
	CreatedAt *string        `json:"createdAt"`
}

func (o *Organization) Summary() OrganizationSummary {
	return OrganizationSummary{o.ULID, o.Name, o.Slug, o.PlanCode, o.Locale(), o.Timezone, o.Palette(), o.Formats(), o.Brand().Summary(), api.Time(&o.CreatedAt)}
}
