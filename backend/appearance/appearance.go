// Package appearance decides how what an organization shows looks: its brand, and the themes
// of its dashboards.
package appearance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/api"
	"app/engine/dashboard"
	"app/engine/font"
	"app/engine/look"
	"app/engine/media"
	"app/mails"
	"app/models"
	"app/services"
	"app/tenant"
)

// Look is how a dashboard looks: with the first of the themes that still exists, or else with
// the one of the brand. It is nil when nobody chose anything. The customer is the one that the
// dashboard is of, or nil.
func Look(ctx context.Context, customer *models.Customer, themes ...*int64) (*look.Look, error) {
	brand := Brand(ctx, customer)
	stored, usual, err := first(ctx, brand, themes)
	if err != nil {
		return nil, err
	}
	theme := brand.Colors()
	if stored != nil {
		if theme, err = stored.Look(); err != nil {
			return nil, err
		}
		if usual && customer != nil && customer.Brand().Accent != "" {
			// The theme is of the organization, and the color of the customer goes over it.
			theme.Light.Accent, theme.Dark.Accent = brand.Accent, ""
		}
		if theme.Light.Accent == "" {
			theme.Light.Accent = brand.Accent
		}
	} else if brand.Accent == "" {
		return nil, nil
	}
	all, _ := theme.Resolve()

	return &all, nil
}

// Brand is the one of the organization, with what a customer has of its own over it.
func Brand(ctx context.Context, customer *models.Customer) models.Brand {
	return tenant.Organization(ctx).Brand().Over(customer)
}

// first tells also whether the theme is only the usual one of the organization.
func first(ctx context.Context, brand models.Brand, themes []*int64) (theme *models.Theme, usual bool, err error) {
	for _, id := range themes {
		if id == nil {
			continue
		}
		if found, err := one(tenant.Query[models.Theme](ctx).WhereEq("id", *id).First(ctx)); found != nil || err != nil {
			return found, false, err
		}
	}
	if brand.Theme == "" {
		return nil, false, nil
	}
	theme, err = one(tenant.Query[models.Theme](ctx).WhereEq("ulid", brand.Theme).First(ctx))

	return theme, true, err
}

func one(theme models.Theme, err error) (*models.Theme, error) {
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &theme, nil
}

// Named is the theme that has a name, or nil: who asks for one that is not there gets the
// usual look, and not an error in the page of a customer.
func Named(ctx context.Context, name string) (*models.Theme, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}

	return one(tenant.Query[models.Theme](ctx).WhereEq("name", name).First(ctx))
}

// Doorstep is the organization whose brand is in the pages where nobody signed in yet, or nil.
// It is the one of MD_BRAND_ORGANIZATION, or the only one that there is: the name of any other
// would tell a stranger who uses the installation.
func Doorstep(ctx context.Context) (*models.Organization, error) {
	query := model.Query[models.Organization]().WhereNull("deleted_at")
	if slug := services.From(ctx).Settings.BrandOrganization; slug != "" {
		query = query.WhereEq("slug", slug)
	}
	found, err := query.OrderBy("id").Limit(2).Get(ctx)
	if err != nil || len(found) != 1 || services.From(ctx).Settings.Demo {
		return nil, err
	}

	return &found[0], nil
}

// DoorstepMail is who the emails about an account are from, which are of no organization.
func DoorstepMail(ctx context.Context) (mails.Brand, error) {
	organization, err := Doorstep(ctx)
	if err != nil || organization == nil {
		return mails.Brand{}, err
	}

	return Mail(ctx, organization, nil)
}

// maxMailLogo keeps an email small. A larger logo gives its place to the name.
const maxMailLogo = 100 << 10

// Mail is who the emails of an organization are from. The customer is the one they are about, or
// nil.
func Mail(ctx context.Context, organization *models.Organization, customer *models.Customer) (mails.Brand, error) {
	brand := organization.Brand().Over(customer)
	shown := mails.Brand{Name: brand.Name}
	if brand.Accent != "" {
		all, _ := brand.Colors().Resolve()
		shown.Accent, shown.OnAccent = all.Light.Accent, all.Light.OnAccent
	}
	logo, err := Logo(ctx, brand)
	// Mail clients draw no SVG.
	if err == nil && logo != nil && logo.Type != media.SVG && len(logo.Content) <= maxMailLogo {
		shown.Logo, shown.LogoType = logo.Content, logo.Type
		shown.LogoWidth, shown.LogoHeight = fitted(logo.Width, logo.Height)
	}

	return shown, err
}

// Logo is the file of the one of a brand, or nil.
func Logo(ctx context.Context, brand models.Brand) (*models.Attachment, error) {
	return fileOf(ctx, brand.Logo)
}

// Font is what the files with a brand are written with. It is nil for the one of the
// product, also when the one that was chosen cannot be used: the file matters more.
func Font(ctx context.Context, brand models.Brand) (*font.Font, error) {
	stored, err := fileOf(ctx, brand.Font)
	if err != nil || stored == nil {
		return nil, err
	}
	press := services.From(ctx).Paper
	if press == nil {
		return nil, nil
	}
	read, err := press.Font(ctx, stored.Content)
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "the font of a brand was not used in a file", "file", stored.ULID, "error", err)

		return nil, nil
	}

	return read, err
}

func fileOf(ctx context.Context, chosen *models.BrandFile) (*models.Attachment, error) {
	if chosen == nil {
		return nil, nil
	}
	// The emails of a page where nobody signed in have a brand too.
	file, err := tenant.Unscoped[models.Attachment]("a brand is for everybody to see").WhereEq("purpose", models.ForBrand).
		WhereEq("ulid", chosen.ULID).First(ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &file, err
}

// fitted is the size of a logo on the top of an email.
func fitted(width, height int64) (int64, int64) {
	const widest, tallest = 200, 40
	if height > tallest {
		width, height = width*tallest/height, tallest
	}
	if width > widest {
		width, height = widest, height*widest/width
	}

	return max(width, 1), max(height, 1)
}

// maxAttachments is how many each organization keeps.
const maxAttachments = 1000

// Attach stores a file that engine/media cleaned. The same one twice is stored once.
func Attach(ctx context.Context, purpose string, file *media.File) (*models.Attachment, error) {
	sum := sha256.Sum256(file.Content)
	kept := &models.Attachment{
		Purpose: purpose, Type: file.Type, Width: int64(file.Width), Height: int64(file.Height),
		Digest: hex.EncodeToString(sum[:]), Content: file.Content, CreatedBy: tenant.Author(ctx),
	}
	if file.Name != "" {
		kept.Family = &file.Name
	}

	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		// The one of somebody else stays theirs: they are told apart by who may put them in a card.
		same, err := tenant.Query[models.Attachment](ctx).WhereEq("purpose", purpose).WhereEq("digest", kept.Digest).
			WhereEq("created_by", tenant.UserID(ctx)).First(ctx)
		if err == nil {
			kept = &same

			// It counts as new, or it could be deleted before it is used.
			return model.Update(ctx, kept, db.Values{"updated_at": date.Now(ctx)})
		}
		if !db.IsNotFound(err) {
			return err
		}
		count, err := tenant.Query[models.Attachment](ctx).Count(ctx)
		if err == nil && count >= maxAttachments {
			var gone int64
			gone, err = PrunePictures(ctx)
			count -= int(gone)
		}
		if err != nil {
			return err
		}
		if count >= maxAttachments {
			return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There are too many pictures.",
				map[string]any{"field": "file", "reason": "many"})
		}

		return tenant.Create(ctx, kept)
	})

	return kept, err
}

// File is one that somebody sent for the brand, or nil when there is no name of one. The error is
// about the field that has it. Only the font may be a font.
func File(ctx context.Context, field, ulid string) (*models.BrandFile, error) {
	if ulid == "" {
		return nil, nil
	}
	file, err := tenant.Query[models.Attachment](ctx).WhereEq("purpose", models.ForBrand).WhereEq("ulid", ulid).First(ctx)
	if db.IsNotFound(err) || err == nil && (file.Family != nil) != (field == "font") {
		return nil, Missing(field)
	}
	if err != nil {
		return nil, err
	}
	found := &models.BrandFile{ULID: file.ULID, Width: int(file.Width), Height: int(file.Height)}
	if file.Family != nil {
		found.Family = *file.Family
	}

	return found, nil
}

// Missing is the error of a field with what does not exist here.
func Missing(field string) error {
	return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There is no such one.", map[string][]string{field: {"exists"}})
}

// Picture is one that the layout shows, or that the member sent and did not place yet.
func Picture(ctx context.Context, layout *dashboard.Layout, ulid string) (*models.Attachment, error) {
	query := tenant.Query[models.Attachment](ctx).WhereEq("purpose", models.ForCard).WhereEq("ulid", ulid)
	if layout == nil || !slices.Contains(layout.Pictures(), ulid) {
		author := tenant.Author(ctx)
		if author == nil {
			return nil, api.NotFound()
		}
		query = query.WhereEq("created_by", *author)
	}
	found, err := query.First(ctx)
	if db.IsNotFound(err) {
		err = api.NotFound()
	}

	return &found, err
}

// CheckPictures refuses a layout with a picture that was not in the one of before, unless the
// member sent it: the ULID alone does not open what somebody else sent.
func CheckPictures(ctx context.Context, before, after *dashboard.Layout) error {
	for _, ulid := range after.Pictures() {
		if _, err := Picture(ctx, before, ulid); err != nil {
			if refused, ok := errors.AsType[*api.Error](err); ok && refused.Status == http.StatusNotFound {
				return api.Fail(http.StatusUnprocessableEntity, api.ValidationFailed, "There is no such picture. Send it again.",
					map[string][]string{"layout.items.picture": {"exists"}})
			}

			return err
		}
	}

	return nil
}

func usedByCustomers(ctx context.Context) ([]string, error) {
	customers, err := tenant.Query[models.Customer](ctx).Get(ctx)
	var used []string
	for i := range customers {
		brand := customers[i].Brand()
		used = append(used, brand.Files()...)
	}

	return used, err
}

// Dress changes the brand of the organization.
func Dress(ctx context.Context, change func(ctx context.Context, brand *models.Brand) error) (*models.Organization, error) {
	return Change(ctx, func(ctx context.Context, organization *models.Organization) error {
		brand := organization.Brand()
		if err := change(ctx, &brand); err != nil {
			return err
		}

		return organization.Dress(brand)
	})
}

// Change makes a change to an organization, and deletes the files that it does not show any more.
func Change(ctx context.Context, change func(ctx context.Context, organization *models.Organization) error) (*models.Organization, error) {
	var organization models.Organization
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := tenant.Lock(ctx); err != nil {
			return err
		}
		var err error
		organization, err = model.Query[models.Organization]().WhereEq("id", tenant.Organization(ctx).ID).First(ctx)
		if err != nil {
			return err
		}
		before := organization.Files()
		if err := change(ctx, &organization); err != nil {
			return err
		}
		if err := model.Save(ctx, &organization); err != nil {
			return err
		}
		used, err := usedByCustomers(ctx)
		if err != nil {
			return err
		}
		used = append(used, organization.Files()...)
		left := slices.DeleteFunc(before, func(ulid string) bool { return slices.Contains(used, ulid) })
		// One that was just sent may be of a form that somebody still has open.
		unused := tenant.Query[models.Attachment](ctx).WhereEq("purpose", models.ForBrand).WhereNotIn("ulid", used).
			WhereGroup(func(q *model.Builder[models.Attachment]) *model.Builder[models.Attachment] {
				return q.WhereIn("ulid", left).OrWhereGroup(func(q *model.Builder[models.Attachment]) *model.Builder[models.Attachment] {
					return q.Where("updated_at", "<", date.Now(ctx).Add(-unusedLasts))
				})
			})
		_, err = unused.Delete(ctx)

		return err
	})

	return &organization, err
}
