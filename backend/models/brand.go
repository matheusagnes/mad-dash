package models

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"time"

	"go.laravel.com/model"

	"app/engine/look"
)

// Brand is how an organization wants to be seen. What is empty is of the product.
type Brand struct {
	Name     string     `json:"name,omitzero"` // in place of the name of the product
	Accent   string     `json:"accent,omitzero"`
	Logo     *BrandFile `json:"logo,omitzero"`
	LogoDark *BrandFile `json:"logoDark,omitzero"` // on a dark page, when the other one is not seen there
	Icon     *BrandFile `json:"icon,omitzero"`
	Font     *BrandFile `json:"font,omitzero"`
	// Theme is the ULID of the one of the dashboards that say none.
	Theme string `json:"theme,omitzero"`
}

// BrandFile is an attachment, with what is needed to show it without reading it.
type BrandFile struct {
	ULID   string `json:"ulid"`
	Width  int    `json:"width,omitzero"`
	Height int    `json:"height,omitzero"`
	Family string `json:"family,omitzero"` // of a font
}

// Files are the attachments that it uses.
func (b *Brand) Files() []string {
	var ulids []string
	for _, file := range []*BrandFile{b.Logo, b.LogoDark, b.Icon, b.Font} {
		if file != nil {
			ulids = append(ulids, file.ULID)
		}
	}

	return ulids
}

// Brand is empty when nobody chose anything.
func (o *Organization) Brand() Brand {
	var settings struct {
		Brand Brand `json:"brand"`
	}
	if o.Settings == nil || json.Unmarshal([]byte(*o.Settings), &settings) != nil {
		return Brand{}
	}

	return settings.Brand
}

func (o *Organization) Dress(brand Brand) error {
	if brand == (Brand{}) {
		return o.set("brand", nil)
	}

	return o.set("brand", brand)
}

// BrandFiles is where anybody gets a file of a brand: the page to sign in shows them.
const BrandFiles = "/api/public/v1/brand/"

type BrandImage struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type BrandFont struct {
	URL    string `json:"url"`
	Family string `json:"family"`
}

// BrandSummary is what the pages read of a brand.
type BrandSummary struct {
	Name     string      `json:"name,omitzero"`
	Logo     *BrandImage `json:"logo,omitzero"`
	LogoDark *BrandImage `json:"logoDark,omitzero"`
	Icon     *BrandImage `json:"icon,omitzero"`
	Font     *BrandFont  `json:"font,omitzero"`
	// Accent is left out when nobody chose one.
	Accent *BrandAccent `json:"accent,omitzero"`
}

// BrandAccent has the color in a light and in a dark page, and the one of a text on it.
type BrandAccent struct {
	Light   string `json:"light"`
	Dark    string `json:"dark"`
	OnLight string `json:"onLight"`
	OnDark  string `json:"onDark"`
}

// Summary is nil when nobody chose anything.
func (b Brand) Summary() *BrandSummary {
	b.Theme = "" // only of what is on a dashboard
	if b == (Brand{}) {
		return nil
	}
	picture := func(file *BrandFile) *BrandImage {
		if file == nil {
			return nil
		}

		return &BrandImage{BrandFiles + file.ULID, file.Width, file.Height}
	}
	shown := &BrandSummary{Name: b.Name, Logo: picture(b.Logo), LogoDark: picture(b.LogoDark), Icon: picture(b.Icon)}
	if b.Font != nil {
		shown.Font = &BrandFont{BrandFiles + b.Font.ULID, b.Font.Family}
	}
	if b.Accent != "" {
		all, _ := b.Colors().Resolve()
		shown.Accent = &BrandAccent{all.Light.Accent, all.Dark.Accent, all.Light.OnAccent, all.Dark.OnAccent}
	}

	return shown
}

// Colors is the theme that only has what the brand says.
func (b Brand) Colors() look.Theme {
	return look.Theme{Mode: look.Auto, Light: look.Colors{Accent: b.Accent}}
}

// Theme is a look with a name, for dashboards and embeds.
type Theme struct {
	model.Model

	ID             int64     `json:"-"`
	ULID           string    `json:"-" db:"ulid"`
	OrganizationID int64     `json:"-"`
	Name           string    `json:"-"`
	Body           string    `json:"-" db:"body_json"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

func (t *Theme) SetOrganization(id int64) { t.OrganizationID = id }

func (t *Theme) Creating(ctx context.Context) error {
	t.ULID = newULID(ctx)

	return nil
}

func (t *Theme) Look() (theme look.Theme, err error) {
	err = json.Unmarshal([]byte(t.Body), &theme)

	return theme, err
}

// What an attachment is for says who sees it.
const (
	// ForBrand is for anybody who has its address.
	ForBrand = "brand"
	// ForCard is for whoever opens a dashboard that shows it.
	ForCard = "card"
	// ForLetterhead is for whoever reads a report that has it.
	ForLetterhead = "letterhead"
)

// Attachment is a picture or a font, already cleaned by engine/media.
type Attachment struct {
	model.Model

	ID             int64     `json:"-"`
	ULID           string    `json:"-" db:"ulid"`
	OrganizationID int64     `json:"-"`
	Purpose        string    `json:"-"`
	Type           string    `json:"-"` // as in the header of an answer
	Width          int64     `json:"-"`
	Height         int64     `json:"-"`
	Family         *string   `json:"-"` // of a font
	Digest         string    `json:"-"`
	Content        []byte    `json:"-"`
	CreatedBy      *int64    `json:"-"`
	CreatedAt      time.Time `json:"-"`
	UpdatedAt      time.Time `json:"-"`
}

// DataURI is the whole file as an address.
func (a *Attachment) DataURI() string {
	return "data:" + a.Type + ";base64," + base64.StdEncoding.EncodeToString(a.Content)
}

func (a *Attachment) SetOrganization(id int64) { a.OrganizationID = id }

func (a *Attachment) Creating(ctx context.Context) error {
	a.ULID = newULID(ctx)

	return nil
}
